// Package files файловый сервер (облако): папки, загрузка, скачивание и
// удаление файлов. Метаданные лежат в SQLite, содержимое - в data/files/blobs.
//
// Модуль не знает про HTTP и плагины; включается через internal/plugins и
// вызывается из core/api. Файлы пользователя никогда не попадают в путь на
// диске: имя blob генерируется случайно, а исходное имя хранится только в БД.
package files

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"mail2one/internal/plugins"
	"mail2one/internal/store"
)

// PluginID идентификатор плагина.
const PluginID = "files"

// TrashQuarantineDays срок хранения удалённых файлов в корзине облака.
const TrashQuarantineDays = 30

// DefaultRetentionDays срок хранения новых файлов по умолчанию.
const DefaultRetentionDays = 30

// defaultRetentionMeta ключ meta с общим сроком для новых загрузок.
const defaultRetentionMeta = "files_retention_days"

// Manifest описание плагина «Облако».
func Manifest() plugins.Manifest {
	return plugins.Manifest{
		ID: PluginID, Name: "Облако", Version: "1.0.0", Icon: "cloud",
		Description: "Файловый сервер: папки, загрузка, скачивание и удаление файлов.",
		Perms:       []string{"files"},
	}
}

var (
	ErrNotFound         = errors.New("files: файл или папка не найдены")
	ErrExists           = errors.New("files: файл или папка с таким именем уже есть")
	ErrFolderNotEmpty   = errors.New("files: папка не пуста")
	ErrTooLarge         = errors.New("files: файл больше допустимого размера")
	ErrQuota            = errors.New("files: закончилось место")
	ErrInvalidName      = errors.New("files: недопустимое имя")
	ErrInvalidRetention = errors.New("files: недопустимый срок хранения")
)

// Limits ограничения файлового сервера.
type Limits struct {
	Quota   int64
	MaxFile int64
}

// FolderView папка для API.
type FolderView struct {
	ID        int64  `json:"id"`
	ParentID  int64  `json:"parent_id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at,omitempty"`
}

// FileView файл для API.
type FileView struct {
	ID            int64  `json:"id"`
	FolderID      int64  `json:"folder_id"`
	Name          string `json:"name"`
	Size          int64  `json:"size"`
	MIME          string `json:"mime"`
	RetentionDays int    `json:"retention_days"` // -1: как в облаке, 0: не удалять, иначе дни
	DeletedAt     string `json:"deleted_at,omitempty"`
	DeleteAfter   string `json:"delete_after,omitempty"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at,omitempty"`
}

// Usage занятое место.
type Usage struct {
	Used    int64 `json:"used"`
	Quota   int64 `json:"quota"`
	MaxFile int64 `json:"max_file"`
}

// ListResult содержимое папки.
type ListResult struct {
	FolderID int64        `json:"folder_id"`
	Path     []FolderView `json:"path"`
	Folders  []FolderView `json:"folders"`
	Files    []FileView   `json:"files"`
	Usage    Usage        `json:"usage"`
}

// Service файловый сервер.
type Service struct {
	st      *store.Store
	root    string
	quota   int64
	maxFile int64
	mu      sync.Mutex // сериализует загрузки: место и имена не гоняются
}

// New создаёт сервис. dataDir - каталог данных приложения.
func New(st *store.Store, dataDir string, limits Limits) *Service {
	if limits.Quota <= 0 {
		limits.Quota = 5 << 30
	}
	if limits.MaxFile <= 0 {
		limits.MaxFile = 32 << 20
	}
	return &Service{st: st, root: filepath.Join(dataDir, "files"), quota: limits.Quota, maxFile: limits.MaxFile}
}

// EnsureStorage создаёт каталоги хранилища.
func (s *Service) EnsureStorage() error {
	if s.root == "" {
		return errors.New("files: не задан каталог данных")
	}
	for _, dir := range []string{s.root, filepath.Join(s.root, "blobs"), filepath.Join(s.root, "tmp")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("files: каталог %s: %w", dir, err)
		}
	}
	return nil
}

// Limits возвращает действующие ограничения.
func (s *Service) Limits() Limits { return Limits{Quota: s.quota, MaxFile: s.maxFile} }

// CleanTemp удаляет брошенные временные файлы загрузок старше maxAge.
// maxAge <= 0 удаляет все: вызывается при старте core, когда активных
// загрузок быть не может. Имена upload-* пишет сервис, multipart-* могли
// остаться от старой версии с ParseMultipartForm.
func (s *Service) CleanTemp(maxAge time.Duration) (int, error) {
	dir := filepath.Join(s.root, "tmp")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, fmt.Errorf("files: временные файлы: %w", err)
	}
	now := time.Now()
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "upload-") && !strings.HasPrefix(name, "multipart-") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if maxAge > 0 && now.Sub(info.ModTime()) < maxAge {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err == nil {
			removed++
		}
	}
	return removed, nil
}

// List отдаёт папки и файлы указанной папки (0 - корень).
func (s *Service) List(ctx context.Context, folderID int64) (ListResult, error) {
	path, err := s.pathTo(ctx, folderID)
	if err != nil {
		return ListResult{}, err
	}
	folders, err := s.st.ListFileFolders(ctx, folderID)
	if err != nil {
		return ListResult{}, err
	}
	entries, err := s.st.ListFiles(ctx, folderID)
	if err != nil {
		return ListResult{}, err
	}
	used, err := s.st.FileStorageUsed(ctx)
	if err != nil {
		return ListResult{}, err
	}
	out := ListResult{
		FolderID: folderID, Path: path,
		Folders: make([]FolderView, 0, len(folders)),
		Files:   make([]FileView, 0, len(entries)),
		Usage:   Usage{Used: used, Quota: s.quota, MaxFile: s.maxFile},
	}
	for _, f := range folders {
		out.Folders = append(out.Folders, folderView(f))
	}
	for _, f := range entries {
		out.Files = append(out.Files, fileView(f))
	}
	return out, nil
}

func (s *Service) pathTo(ctx context.Context, folderID int64) ([]FolderView, error) {
	if folderID == 0 {
		return []FolderView{}, nil
	}
	path := []FolderView{}
	seen := map[int64]bool{}
	id := folderID
	for id != 0 {
		if seen[id] {
			return nil, errors.New("files: цикл в папках")
		}
		seen[id] = true
		folder, err := s.st.GetFileFolder(ctx, id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, ErrNotFound
			}
			return nil, err
		}
		path = append([]FolderView{folderView(folder)}, path...)
		id = folder.ParentID
	}
	return path, nil
}

// CreateFolder создаёт папку.
func (s *Service) CreateFolder(ctx context.Context, parentID int64, name string) (FolderView, error) {
	name, err := cleanName(name, true)
	if err != nil {
		return FolderView{}, err
	}
	if parentID != 0 {
		if _, err := s.st.GetFileFolder(ctx, parentID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return FolderView{}, ErrNotFound
			}
			return FolderView{}, err
		}
	}
	if err := s.checkFolderName(ctx, parentID, name, 0); err != nil {
		return FolderView{}, err
	}
	folder, err := s.st.CreateFileFolder(ctx, parentID, name)
	if err != nil {
		return FolderView{}, mapStoreError(err)
	}
	return folderView(folder), nil
}

// RenameFolder переименовывает папку.
func (s *Service) RenameFolder(ctx context.Context, id int64, name string) (FolderView, error) {
	name, err := cleanName(name, true)
	if err != nil {
		return FolderView{}, err
	}
	folder, err := s.st.GetFileFolder(ctx, id)
	if err != nil {
		return FolderView{}, mapStoreError(err)
	}
	if err := s.checkFolderName(ctx, folder.ParentID, name, id); err != nil {
		return FolderView{}, err
	}
	updated, err := s.st.RenameFileFolder(ctx, id, name)
	if err != nil {
		return FolderView{}, mapStoreError(err)
	}
	return folderView(updated), nil
}

func (s *Service) checkFolderName(ctx context.Context, parentID int64, name string, exceptID int64) error {
	siblings, err := s.st.ListFileFolders(ctx, parentID)
	if err != nil {
		return err
	}
	for _, sibling := range siblings {
		if sibling.ID != exceptID && strings.EqualFold(sibling.Name, name) {
			return ErrExists
		}
	}
	return nil
}

// DeleteFolder удаляет пустую папку.
func (s *Service) DeleteFolder(ctx context.Context, id int64) error {
	if err := s.st.DeleteFileFolder(ctx, id); err != nil {
		return mapStoreError(err)
	}
	return nil
}

// RenameFile переименовывает файл.
func (s *Service) RenameFile(ctx context.Context, id int64, name string) (FileView, error) {
	name, err := cleanName(name, false)
	if err != nil {
		return FileView{}, err
	}
	entry, err := s.st.GetFile(ctx, id)
	if err != nil {
		return FileView{}, mapStoreError(err)
	}
	entries, err := s.st.ListFiles(ctx, entry.FolderID)
	if err != nil {
		return FileView{}, err
	}
	for _, other := range entries {
		if other.ID != id && strings.EqualFold(other.Name, name) {
			return FileView{}, ErrExists
		}
	}
	updated, err := s.st.RenameFile(ctx, id, name)
	if err != nil {
		return FileView{}, mapStoreError(err)
	}
	return fileView(updated), nil
}

// Upload сохраняет файл из потока. Имя очищается, содержимое пишется во
// временный файл и атомарно переносится в blobs; лимиты проверяются до
// появления метаданных в БД.
func (s *Service) Upload(ctx context.Context, folderID int64, rawName, declaredMIME string, r io.Reader) (FileView, error) {
	return s.upload(ctx, folderID, rawName, declaredMIME, r)
}

// UploadAttachment сохраняет файл, пришедший как вложение письма, в папке
// «Вложения». Срок хранения у него общий, как у всех файлов облака.
func (s *Service) UploadAttachment(ctx context.Context, folderID int64, rawName, declaredMIME string, r io.Reader) (FileView, error) {
	return s.upload(ctx, folderID, rawName, declaredMIME, r)
}

func (s *Service) upload(ctx context.Context, folderID int64, rawName, declaredMIME string, r io.Reader) (FileView, error) {
	name, err := cleanName(rawName, false)
	if err != nil {
		return FileView{}, err
	}
	if folderID != 0 {
		if _, err := s.st.GetFileFolder(ctx, folderID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return FileView{}, ErrNotFound
			}
			return FileView{}, err
		}
	}
	if err := s.EnsureStorage(); err != nil {
		return FileView{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Дубликат имени проверяем заранее; окончательную уникальность держит БД.
	entries, err := s.st.ListFiles(ctx, folderID)
	if err != nil {
		return FileView{}, err
	}
	for _, other := range entries {
		if strings.EqualFold(other.Name, name) {
			return FileView{}, ErrExists
		}
	}
	blob, err := randomHex(16)
	if err != nil {
		return FileView{}, err
	}
	tmp, err := os.CreateTemp(filepath.Join(s.root, "tmp"), "upload-*.tmp")
	if err != nil {
		return FileView{}, fmt.Errorf("files: временный файл: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	hasher := sha256.New()
	head := make([]byte, 512)
	headLen := 0
	written, err := io.Copy(io.MultiWriter(tmp, hasher, headWriter{head: head, n: &headLen}), io.LimitReader(r, s.maxFile+1))
	if err != nil {
		cleanup()
		return FileView{}, err
	}
	if written > s.maxFile {
		cleanup()
		return FileView{}, ErrTooLarge
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return FileView{}, err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return FileView{}, err
	}
	used, err := s.st.FileStorageUsed(ctx)
	if err != nil {
		_ = os.Remove(tmpName)
		return FileView{}, err
	}
	if used+written > s.quota {
		_ = os.Remove(tmpName)
		return FileView{}, ErrQuota
	}
	blobDir := filepath.Join(s.root, "blobs")
	if err := os.MkdirAll(blobDir, 0o700); err != nil {
		_ = os.Remove(tmpName)
		return FileView{}, err
	}
	blobPath := filepath.Join(blobDir, blob)
	if err := os.Rename(tmpName, blobPath); err != nil {
		_ = os.Remove(tmpName)
		return FileView{}, fmt.Errorf("files: сохранение файла: %w", err)
	}
	_ = os.Chmod(blobPath, 0o600)
	contentType := detectContentType(head[:headLen], declaredMIME, name)
	entry, err := s.st.CreateFile(ctx, store.FileEntry{
		FolderID: folderID, Name: name, Size: written, MIME: contentType,
		Blob: blob, SHA256: hex.EncodeToString(hasher.Sum(nil)), RetentionDays: s.defaultRetention(ctx),
	})
	if err != nil {
		_ = os.Remove(blobPath)
		return FileView{}, mapStoreError(err)
	}
	return fileView(entry), nil
}

// Open открывает файл для скачивания.
func (s *Service) Open(ctx context.Context, id int64) (FileView, *os.File, error) {
	entry, err := s.st.GetFile(ctx, id)
	if err != nil {
		return FileView{}, nil, mapStoreError(err)
	}
	if filepath.Base(entry.Blob) != entry.Blob || entry.Blob == "" {
		return FileView{}, nil, errors.New("files: повреждено имя blob")
	}
	file, err := os.Open(filepath.Join(s.root, "blobs", entry.Blob))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return FileView{}, nil, ErrNotFound
		}
		return FileView{}, nil, err
	}
	return fileView(entry), file, nil
}

// DeleteFile удаляет метаданные и blob.
// UniqueName подбирает имя файла в папке: если имя занято, добавляет
// « (2)», « (3)» и так далее. Нужно для вложений, которые разные письма
// приносят с одинаковым именем.
func (s *Service) UniqueName(ctx context.Context, folderID int64, rawName string) (string, error) {
	name, err := cleanName(rawName, false)
	if err != nil {
		return "", err
	}
	entries, err := s.st.ListFiles(ctx, folderID)
	if err != nil {
		return "", err
	}
	taken := func(candidate string) bool {
		for _, entry := range entries {
			if strings.EqualFold(entry.Name, candidate) {
				return true
			}
		}
		return false
	}
	if !taken(name) {
		return name, nil
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; i < 1000; i++ {
		candidate := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		if !taken(candidate) {
			return candidate, nil
		}
	}
	return "", ErrExists
}

// EnsureAttachmentsFolder находит или создаёт папку для вложений в корне.
// Имя локализовано; уже существующая папка на другом языке переиспользуется.
func (s *Service) EnsureAttachmentsFolder(ctx context.Context, preferred string) (FolderView, error) {
	preferred = strings.TrimSpace(preferred)
	if preferred == "" {
		preferred = "Вложения"
	}
	candidates := []string{preferred, "Вложения", "Attachments"}
	seen := map[string]bool{}
	for _, candidate := range candidates {
		key := strings.ToLower(candidate)
		if seen[key] {
			continue
		}
		seen[key] = true
		folders, err := s.st.ListFileFolders(ctx, 0)
		if err != nil {
			return FolderView{}, err
		}
		for _, folder := range folders {
			if strings.EqualFold(folder.Name, candidate) {
				return folderView(folder), nil
			}
		}
	}
	folder, err := s.st.CreateFileFolder(ctx, 0, preferred)
	if err != nil {
		if errors.Is(err, store.ErrFileExists) {
			// Параллельная загрузка успела создать папку: берём её.
			folders, lerr := s.st.ListFileFolders(ctx, 0)
			if lerr == nil {
				for _, f := range folders {
					if strings.EqualFold(f.Name, preferred) {
						return folderView(f), nil
					}
				}
			}
		}
		return FolderView{}, mapStoreError(err)
	}
	return folderView(folder), nil
}

// UpdateFile меняет имя и срок хранения файла. retentionDays = nil оставляет
// прежний срок; -1 значит «как в облаке», 0 - не удалять, иначе дни.
func (s *Service) UpdateFile(ctx context.Context, id int64, rawName string, retentionDays *int) (FileView, error) {
	name, err := cleanName(rawName, false)
	if err != nil {
		return FileView{}, err
	}
	entry, err := s.st.GetFile(ctx, id)
	if err != nil {
		return FileView{}, mapStoreError(err)
	}
	days := entry.RetentionDays
	if retentionDays != nil {
		if !validRetention(*retentionDays) {
			return FileView{}, ErrInvalidRetention
		}
		days = *retentionDays
	}
	entries, err := s.st.ListFiles(ctx, entry.FolderID)
	if err != nil {
		return FileView{}, err
	}
	for _, other := range entries {
		if other.ID != id && strings.EqualFold(other.Name, name) {
			return FileView{}, ErrExists
		}
	}
	updated, err := s.st.UpdateFile(ctx, id, name, days)
	if err != nil {
		return FileView{}, mapStoreError(err)
	}
	return fileView(updated), nil
}

func validRetention(days int) bool {
	switch days {
	case 0, 30, 90, 180, 360:
		return true
	default:
		return false
	}
}

// defaultRetention читает срок для новых загрузок. Он фиксируется у файла при
// загрузке и дальше не зависит от изменения общей настройки.
func (s *Service) defaultRetention(ctx context.Context) int {
	raw, ok, err := s.st.GetMeta(ctx, defaultRetentionMeta)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return DefaultRetentionDays
	}
	days, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || !validRetention(days) {
		return DefaultRetentionDays
	}
	return days
}

// MigrateInheritedRetention назначает старым файлам с «как в облаке» (−1)
// конкретный срок: общая настройка теперь действует только на новые загрузки.
func (s *Service) MigrateInheritedRetention(ctx context.Context, days int) (int64, error) {
	if !validRetention(days) {
		days = DefaultRetentionDays
	}
	return s.st.SetInheritedFileRetention(ctx, days)
}

// CleanupExpired переносит в корзину файлы, у которых вышел их собственный
// срок хранения. Для унаследованных записей (−1) берётся запасной общий срок.
func (s *Service) CleanupExpired(ctx context.Context, globalRetentionDays int) (int, error) {
	filesList, err := s.st.ListAllFiles(ctx)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	removed := 0
	for _, file := range filesList {
		days := file.RetentionDays
		if days < 0 {
			days = globalRetentionDays
		}
		if days <= 0 {
			continue
		}
		if file.CreatedAt.Add(time.Duration(days) * 24 * time.Hour).After(now) {
			continue
		}
		if _, err := s.TrashFile(ctx, file.ID); err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return removed, err
		}
		removed++
	}
	return removed, nil
}

// TrashFile переносит файл в корзину облака: ссылки сразу перестают работать,
// blob и запись живут до конца карантина.
func (s *Service) TrashFile(ctx context.Context, id int64) (FileView, error) {
	if _, err := s.st.TrashFile(ctx, id, time.Now()); err != nil {
		return FileView{}, mapStoreError(err)
	}
	if err := s.st.DeleteFileLinks(ctx, id); err != nil {
		return FileView{}, err
	}
	entry, err := s.st.GetFile(ctx, id)
	if err != nil {
		return FileView{}, mapStoreError(err)
	}
	return fileView(entry), nil
}

// RestoreFile возвращает файл из корзины в исходную папку (или в корень, если
// папку уже удалили). Имя при конфликте получает суффикс, срок начинается заново.
func (s *Service) RestoreFile(ctx context.Context, id int64) (FileView, error) {
	entry, err := s.st.GetFile(ctx, id)
	if err != nil {
		return FileView{}, mapStoreError(err)
	}
	if entry.DeletedAt.IsZero() {
		return FileView{}, ErrNotFound
	}
	folderID := entry.FolderID
	if folderID != 0 {
		if _, ferr := s.st.GetFileFolder(ctx, folderID); ferr != nil {
			folderID = 0
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	name, err := s.UniqueName(ctx, folderID, entry.Name)
	if err != nil {
		return FileView{}, err
	}
	updated, err := s.st.RestoreFile(ctx, id, folderID, name, time.Now())
	if err != nil {
		return FileView{}, mapStoreError(err)
	}
	return fileView(updated), nil
}

// DeleteFileOrTrash: активный файл уходит в корзину, файл из корзины стирается
// навсегда. Возвращает true, если файл только что перемещён в корзину.
func (s *Service) DeleteFileOrTrash(ctx context.Context, id int64) (bool, error) {
	entry, err := s.st.GetFile(ctx, id)
	if err != nil {
		return false, mapStoreError(err)
	}
	if entry.DeletedAt.IsZero() {
		if _, err := s.TrashFile(ctx, id); err != nil {
			return false, err
		}
		return true, nil
	}
	if err := s.DeleteFile(ctx, id); err != nil {
		return false, err
	}
	return false, nil
}

// ListTrash отдаёт содержимое корзины с датами удаления и окончательного
// удаления.
func (s *Service) ListTrash(ctx context.Context) ([]FileView, error) {
	entries, err := s.st.ListTrashFiles(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]FileView, 0, len(entries))
	for _, entry := range entries {
		out = append(out, fileView(entry))
	}
	return out, nil
}

// PurgeExpiredTrash удаляет навсегда файлы, пролежавшие в корзине дольше
// quarantineDays. Возвращает число удалённых.
func (s *Service) PurgeExpiredTrash(ctx context.Context, quarantineDays int) (int, error) {
	if quarantineDays <= 0 {
		return 0, nil
	}
	entries, err := s.st.ListTrashFiles(ctx)
	if err != nil {
		return 0, err
	}
	cutoff := time.Now().Add(-time.Duration(quarantineDays) * 24 * time.Hour)
	removed := 0
	for _, entry := range entries {
		if entry.DeletedAt.After(cutoff) {
			continue
		}
		if err := s.DeleteFile(ctx, entry.ID); err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return removed, err
		}
		removed++
	}
	return removed, nil
}

func (s *Service) DeleteFile(ctx context.Context, id int64) error {
	entry, err := s.st.DeleteFile(ctx, id)
	if err != nil {
		return mapStoreError(err)
	}
	if entry.Blob != "" && filepath.Base(entry.Blob) == entry.Blob {
		if rerr := os.Remove(filepath.Join(s.root, "blobs", entry.Blob)); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
			return fmt.Errorf("files: удаление blob: %w", rerr)
		}
	}
	return nil
}

type headWriter struct {
	head []byte
	n    *int
}

func (w headWriter) Write(p []byte) (int, error) {
	if *w.n < len(w.head) {
		copied := copy(w.head[*w.n:], p)
		*w.n += copied
	}
	return len(p), nil
}

func detectContentType(head []byte, declared, name string) string {
	declared = strings.TrimSpace(strings.Split(declared, ";")[0])
	if sniff := http.DetectContentType(head); sniff != "" && sniff != "application/octet-stream" {
		return sniff
	}
	if declared != "" {
		return declared
	}
	if byExt := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); byExt != "" {
		return byExt
	}
	return "application/octet-stream"
}

func folderView(f store.FileFolder) FolderView {
	return FolderView{ID: f.ID, ParentID: f.ParentID, Name: f.Name, CreatedAt: f.CreatedAt.UTC().Format(time.RFC3339)}
}

func fileView(f store.FileEntry) FileView {
	view := FileView{
		ID: f.ID, FolderID: f.FolderID, Name: f.Name, Size: f.Size, MIME: f.MIME,
		RetentionDays: f.RetentionDays,
		CreatedAt:     f.CreatedAt.UTC().Format(time.RFC3339), UpdatedAt: f.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if !f.DeletedAt.IsZero() {
		view.DeletedAt = f.DeletedAt.UTC().Format(time.RFC3339)
		view.DeleteAfter = f.DeletedAt.Add(TrashQuarantineDays * 24 * time.Hour).UTC().Format(time.RFC3339)
	}
	return view
}

func cleanName(raw string, folder bool) (string, error) {
	name := strings.TrimSpace(raw)
	if folder {
		if strings.ContainsAny(name, "/\\") {
			return "", ErrInvalidName
		}
	} else {
		name = strings.ReplaceAll(name, "\\", "/")
		if idx := strings.LastIndex(name, "/"); idx >= 0 {
			name = name[idx+1:]
		}
	}
	if name == "" || name == "." || name == ".." {
		return "", ErrInvalidName
	}
	if len([]rune(name)) > 200 {
		return "", ErrInvalidName
	}
	for _, char := range name {
		if unicode.IsControl(char) {
			return "", ErrInvalidName
		}
	}
	if strings.ContainsAny(name, "/\\") {
		return "", ErrInvalidName
	}
	if folder && (name == "." || name == "..") {
		return "", ErrInvalidName
	}
	return name, nil
}

func randomHex(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func mapStoreError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, store.ErrFileExists):
		return ErrExists
	case errors.Is(err, store.ErrFileFolderNotEmpty):
		return ErrFolderNotEmpty
	default:
		return err
	}
}
