package core

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"mail2one/internal/files"
	"mail2one/internal/store"
)

const (
	// DefaultFilesRetentionDays срок хранения файлов, отправленных вложениями.
	DefaultFilesRetentionDays = 30
	metaFilesRetentionDays    = "files_retention_days"

	cloudBlockStart = "<!--m2o-cloud-start-->"
	cloudBlockEnd   = "<!--m2o-cloud-end-->"
)

var (
	// ErrCloudAttachment файл из облака больше недоступен для письма.
	ErrCloudAttachment = errors.New("core: вложение из облака недоступно")
	// ErrInvalidFilesRetention недопустимый срок хранения вложений.
	ErrInvalidFilesRetention = errors.New("core: недопустимый срок хранения вложений")

	allowedRetentionDays = map[int]bool{0: true, 30: true, 90: true, 180: true, 360: true}
)

// CloudAttachmentRef ссылка из композера/черновика: id файла и токен ссылки.
type CloudAttachmentRef struct {
	FileID int64  `json:"file_id"`
	Token  string `json:"token"`
}

// CloudAttachmentView облачное вложение для API, черновика и письма.
type CloudAttachmentView struct {
	FileID    int64  `json:"file_id"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Token     string `json:"token"`
	URL       string `json:"url"`
	CreatedAt string `json:"created_at,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
}

// FilesRetentionDays возвращает срок автоудаления вложений из облака.
// 0 значит «не удалять».
func (s *Service) FilesRetentionDays(ctx context.Context) (int, error) {
	raw, ok, err := s.st.GetMeta(ctx, metaFilesRetentionDays)
	if err != nil {
		return DefaultFilesRetentionDays, err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return DefaultFilesRetentionDays, nil
	}
	days, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || !allowedRetentionDays[days] {
		return DefaultFilesRetentionDays, nil
	}
	return days, nil
}

// SetFilesRetentionDays сохраняет срок и сразу переносит просроченные файлы в
// корзину, а также чистит старую корзину.
func (s *Service) SetFilesRetentionDays(ctx context.Context, days int) (int, int, error) {
	if !allowedRetentionDays[days] {
		return 0, 0, ErrInvalidFilesRetention
	}
	if err := s.st.SetMeta(ctx, metaFilesRetentionDays, strconv.Itoa(days)); err != nil {
		return 0, 0, err
	}
	return s.CleanupExpiredAttachments(ctx)
}

// CleanupExpiredAttachments переносит просроченные файлы в корзину и удаляет
// то, что пролежало в корзине дольше карантина. Возвращает (в корзину, из
// корзины).
func (s *Service) CleanupExpiredAttachments(ctx context.Context) (int, int, error) {
	days, err := s.FilesRetentionDays(ctx)
	if err != nil {
		return 0, 0, err
	}
	moved, err := s.files.CleanupExpired(ctx, days)
	if err != nil {
		return moved, 0, err
	}
	purged, err := s.files.PurgeExpiredTrash(ctx, files.TrashQuarantineDays)
	return moved, purged, err
}

// EnsureAttachmentsFolder находит или создаёт папку вложений по языку.
func (s *Service) EnsureAttachmentsFolder(ctx context.Context, locale string) (files.FolderView, error) {
	name := "Вложения"
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "en") {
		name = "Attachments"
	}
	return s.files.EnsureAttachmentsFolder(ctx, name)
}

// CreateFileLink создаёт публичную ссылку на файл облака.
func (s *Service) CreateFileLink(ctx context.Context, fileID int64, publicBase string) (CloudAttachmentView, error) {
	file, err := s.st.GetFile(ctx, fileID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return CloudAttachmentView{}, ErrNotFound
		}
		return CloudAttachmentView{}, err
	}
	if !file.DeletedAt.IsZero() {
		return CloudAttachmentView{}, ErrNotFound
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return CloudAttachmentView{}, fmt.Errorf("core: токен ссылки: %w", err)
	}
	token := hex.EncodeToString(raw)
	createdAt := time.Now()
	if err := s.st.CreateFileLink(ctx, token, file.ID, createdAt); err != nil {
		return CloudAttachmentView{}, err
	}
	days, err := s.fileRetentionDays(ctx, file)
	if err != nil {
		return CloudAttachmentView{}, err
	}
	return s.cloudAttachmentView(file, token, createdAt, days, publicBase), nil
}

// fileRetentionDays: индивидуальный срок файла, если задан, иначе общий.
func (s *Service) fileRetentionDays(ctx context.Context, file store.FileEntry) (int, error) {
	if file.RetentionDays >= 0 {
		return file.RetentionDays, nil
	}
	return s.FilesRetentionDays(ctx)
}

// ResolveCloudAttachments проверяет ссылки из композера и подставляет
// актуальные имя, размер, адрес и срок жизни.
func (s *Service) ResolveCloudAttachments(ctx context.Context, refs []CloudAttachmentRef, publicBase string) ([]CloudAttachmentView, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	seen := map[string]bool{}
	out := make([]CloudAttachmentView, 0, len(refs))
	for _, ref := range refs {
		token := strings.TrimSpace(ref.Token)
		if token == "" || ref.FileID <= 0 {
			return nil, fmt.Errorf("%w: неполная ссылка", ErrCloudAttachment)
		}
		if seen[token] {
			continue
		}
		seen[token] = true
		link, err := s.st.GetFileLink(ctx, token)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, fmt.Errorf("%w: ссылка не найдена", ErrCloudAttachment)
			}
			return nil, err
		}
		if link.FileID != ref.FileID {
			return nil, fmt.Errorf("%w: ссылка от другого файла", ErrCloudAttachment)
		}
		file, err := s.st.GetFile(ctx, ref.FileID)
		if err != nil || !file.DeletedAt.IsZero() {
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return nil, err
			}
			return nil, fmt.Errorf("%w: файл удалён", ErrCloudAttachment)
		}
		days, derr := s.fileRetentionDays(ctx, file)
		if derr != nil {
			return nil, derr
		}
		out = append(out, s.cloudAttachmentView(file, token, link.CreatedAt, days, publicBase))
	}
	return out, nil
}

// PublicFile отдаёт файл по публичной ссылке без входа. Ссылка и
// автоудаляемое вложение проверяются на срок хранения.
func (s *Service) PublicFile(ctx context.Context, token string) (files.FileView, *os.File, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return files.FileView{}, nil, ErrNotFound
	}
	link, err := s.st.GetFileLink(ctx, token)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return files.FileView{}, nil, ErrNotFound
		}
		return files.FileView{}, nil, err
	}
	file, err := s.st.GetFile(ctx, link.FileID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return files.FileView{}, nil, ErrNotFound
		}
		return files.FileView{}, nil, err
	}
	if !file.DeletedAt.IsZero() {
		return files.FileView{}, nil, ErrNotFound
	}
	days, err := s.fileRetentionDays(ctx, file)
	if err != nil {
		return files.FileView{}, nil, err
	}
	now := time.Now()
	if days > 0 {
		if !link.CreatedAt.Add(time.Duration(days) * 24 * time.Hour).After(now) {
			return files.FileView{}, nil, ErrNotFound
		}
		if !file.CreatedAt.Add(time.Duration(days) * 24 * time.Hour).After(now) {
			return files.FileView{}, nil, ErrNotFound
		}
	}
	view, f, err := s.files.Open(ctx, file.ID)
	if err != nil {
		if errors.Is(err, files.ErrNotFound) {
			return files.FileView{}, nil, ErrNotFound
		}
		return files.FileView{}, nil, err
	}
	return view, f, nil
}

func (s *Service) cloudAttachmentView(file store.FileEntry, token string, createdAt time.Time, days int, publicBase string) CloudAttachmentView {
	base := strings.TrimRight(strings.TrimSpace(publicBase), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(s.cfg.PublicURL), "/")
	}
	if base == "" {
		base = strings.TrimRight(s.cfg.BasePath, "/")
	}
	view := CloudAttachmentView{
		FileID: file.ID, Name: file.Name, Size: file.Size, Token: token,
		URL:       base + "/api/v1/public/files/" + token,
		CreatedAt: createdAt.UTC().Format(time.RFC3339),
	}
	if days > 0 {
		view.ExpiresAt = createdAt.Add(time.Duration(days) * 24 * time.Hour).UTC().Format(time.RFC3339)
	}
	return view
}

func normalizeCloudLocale(locale string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "en") {
		return "en"
	}
	return "ru"
}

var cloudMetaRE = regexp.MustCompile(`<!--m2o-cloud-meta:([A-Za-z0-9+/=]+)-->`)
var cloudBlockRE = regexp.MustCompile(`(?s)<!--m2o-cloud-start-->.*?<!--m2o-cloud-end-->`)

// appendCloudAttachments добавляет к письму отдельный блок-плашку со
// ссылками на файлы в облаке. В HTML прячет метаданные в комментарий, чтобы
// при открытии черновика вернуть плашки в композер.
func appendCloudAttachments(htmlBody, textBody string, links []CloudAttachmentView, locale string) (string, string) {
	if len(links) == 0 {
		return htmlBody, textBody
	}
	if strings.TrimSpace(htmlBody) == "" {
		htmlBody = "<p>" + html.EscapeString(textBody) + "</p>"
	}
	locale = normalizeCloudLocale(locale)
	meta, err := json.Marshal(links)
	if err != nil {
		return htmlBody, textBody
	}
	title := "Файлы в облаке"
	until := "Ссылка действует до %s"
	forever := "Ссылка действует, пока файл лежит в облаке"
	if locale == "en" {
		title = "Files in the cloud"
		until = "Link valid until %s"
		forever = "Link stays active while the file is in the cloud"
	}
	var hb strings.Builder
	hb.WriteString("\n\n" + cloudBlockStart)
	hb.WriteString("<!--m2o-cloud-meta:" + base64.StdEncoding.EncodeToString(meta) + "-->")
	hb.WriteString(`<div class="m2o-cloud-attachments">`)
	hb.WriteString(`<p style="margin:0 0 8px;font-weight:600;font-size:14px;">` + html.EscapeString(title) + `</p>`)
	for _, link := range links {
		expiry := forever
		if link.ExpiresAt != "" {
			expiry = fmt.Sprintf(until, formatLinkDate(link.ExpiresAt, locale))
		}
		hb.WriteString(`<div class="m2o-cloud-attachment" style="margin:6px 0;">`)
		hb.WriteString(`<a href="` + html.EscapeString(link.URL) + `" target="_blank" rel="noopener noreferrer">` + html.EscapeString(link.Name) + `</a>`)
		hb.WriteString(` <span style="color:#6b7280;font-size:12px;">` + humanFileSize(link.Size) + `</span>`)
		hb.WriteString(` <span style="color:#6b7280;font-size:12px;">` + html.EscapeString(expiry) + `</span>`)
		hb.WriteString(`</div>`)
	}
	hb.WriteString(`</div>` + cloudBlockEnd)

	var tb strings.Builder
	tb.WriteString("\n\n" + title + ":\n")
	for _, link := range links {
		expiry := forever
		if link.ExpiresAt != "" {
			expiry = fmt.Sprintf(until, formatLinkDate(link.ExpiresAt, locale))
		}
		tb.WriteString("- " + link.Name + " (" + humanFileSize(link.Size) + "): " + link.URL + " (" + expiry + ")\n")
	}
	return htmlBody + hb.String(), strings.TrimRight(textBody+tb.String(), "\n")
}

// extractCloudAttachments вынимает плашки из тела черновика и возвращает
// чистый текст/HTML для редактора плюс метаданные для композера.
func extractCloudAttachments(htmlBody, textBody string) (string, string, []CloudAttachmentView) {
	var links []CloudAttachmentView
	if m := cloudMetaRE.FindStringSubmatch(htmlBody); len(m) == 2 {
		if raw, err := base64.StdEncoding.DecodeString(m[1]); err == nil {
			_ = json.Unmarshal(raw, &links)
		}
	}
	cleanHTML := htmlBody
	if cloudBlockRE.MatchString(htmlBody) {
		cleanHTML = strings.TrimRight(cloudBlockRE.ReplaceAllString(htmlBody, ""), "\n")
	}
	cleanText := textBody
	for _, heading := range []string{"Файлы в облаке:\n", "Files in the cloud:\n"} {
		if idx := strings.LastIndex(cleanText, heading); idx >= 0 && (idx == 0 || cleanText[idx-1] == '\n') {
			cleanText = strings.TrimRight(cleanText[:idx], "\n")
			break
		}
	}
	return cleanHTML, cleanText, links
}

func formatLinkDate(raw, locale string) string {
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return raw
	}
	if locale == "en" {
		return t.Format("Jan 2, 2006")
	}
	return t.Format("02.01.2006")
}

func humanFileSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	}
	if n < 1024*1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
	return fmt.Sprintf("%.2f GB", float64(n)/(1024*1024*1024))
}
