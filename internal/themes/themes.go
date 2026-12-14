// Package themes управляет пакетами оформления: стандартная тема встроена,
// пользовательские ставятся ZIP-архивом в data/themes.
package themes

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

//go:embed default
var defaultFS embed.FS

const (
	// MaxArchiveSize предел ZIP-архива темы.
	MaxArchiveSize = 20 << 20
	// MaxFilesSize предел распакованного пакета.
	MaxFilesSize = 60 << 20
	defaultID    = "default"
)

var (
	// ErrNotFound тема не найдена.
	ErrNotFound = errors.New("themes: тема не найдена")
	// ErrInvalidTheme неверный пакет темы.
	ErrInvalidTheme = errors.New("themes: неверная тема")
	// ErrDefaultTheme стандартную тему нельзя заменить или удалить.
	ErrDefaultTheme = errors.New("themes: стандартную тему менять нельзя")
)

// OptionValue вариант выбора в настройках темы.
type OptionValue struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Option описание настройки темы.
type Option struct {
	Type    string        `json:"type"`
	Title   string        `json:"title"`
	Default any           `json:"default"`
	Values  []OptionValue `json:"values,omitempty"`
}

// Manifest theme.json.
type Manifest struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Author      string            `json:"author,omitempty"`
	Description string            `json:"description,omitempty"`
	CSS         string            `json:"css"`
	Preview     string            `json:"preview,omitempty"`
	Options     map[string]Option `json:"options,omitempty"`
	Templates   map[string]string `json:"templates,omitempty"`
}

// Theme описание установленной темы.
type Theme struct {
	Manifest
	PreviewURL string `json:"preview_url,omitempty"`
	CSSURL     string `json:"css_url"`
	Active     bool   `json:"active"`
}

// State активная тема и настройки по темам.
type State struct {
	Active  string                    `json:"active"`
	Options map[string]map[string]any `json:"options"`
}

// Manager файловое хранилище тем.
type Manager struct {
	dir   string
	state State
	mu    sync.Mutex
}

// New создаёт менеджер тем и раскладывает стандартную тему.
func New(dataDir string) (*Manager, error) {
	dir := filepath.Join(dataDir, "themes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("themes: каталог тем: %w", err)
	}
	m := &Manager{dir: dir}
	if err := m.restoreDefault(); err != nil {
		return nil, err
	}
	if err := m.loadState(); err != nil {
		return nil, err
	}
	if m.state.Active == "" {
		m.state.Active = defaultID
	}
	if _, err := m.manifest(m.state.Active); err != nil {
		m.state.Active = defaultID
	}
	if m.state.Options == nil {
		m.state.Options = map[string]map[string]any{}
	}
	if err := m.saveState(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) restoreDefault() error {
	return fs.WalkDir(defaultFS, "default", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(name, "default/")
		if rel == "" {
			return nil
		}
		target := filepath.Join(m.dir, defaultID, filepath.FromSlash(rel))
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := defaultFS.ReadFile(name)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func (m *Manager) statePath() string { return filepath.Join(m.dir, "state.json") }

func (m *Manager) loadState() error {
	data, err := os.ReadFile(m.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("themes: состояние: %w", err)
	}
	if err := json.Unmarshal(data, &m.state); err != nil {
		return fmt.Errorf("themes: разбор состояния: %w", err)
	}
	return nil
}

func (m *Manager) saveState() error {
	data, err := json.MarshalIndent(m.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.statePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, m.statePath())
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// ValidateManifest проверяет theme.json.
func ValidateManifest(manifest Manifest) error {
	if !idPattern.MatchString(manifest.ID) {
		return fmt.Errorf("%w: id темы латиницей, до 40 символов", ErrInvalidTheme)
	}
	if manifest.ID == defaultID {
		return ErrDefaultTheme
	}
	if strings.TrimSpace(manifest.Name) == "" {
		return fmt.Errorf("%w: пустое имя", ErrInvalidTheme)
	}
	if manifest.CSS == "" {
		manifest.CSS = "theme.css"
	}
	if path.Clean(manifest.CSS) != manifest.CSS || strings.Contains(manifest.CSS, "..") {
		return fmt.Errorf("%w: неверный путь css", ErrInvalidTheme)
	}
	for name, rel := range manifest.Templates {
		if name == "" || !idPattern.MatchString(name) {
			return fmt.Errorf("%w: неверное имя шаблона %s", ErrInvalidTheme, name)
		}
		clean := path.Clean(rel)
		if clean != rel || strings.Contains(rel, "..") || path.IsAbs(rel) {
			return fmt.Errorf("%w: неверный путь шаблона %s", ErrInvalidTheme, name)
		}
		if strings.ToLower(path.Ext(rel)) != ".html" {
			return fmt.Errorf("%w: шаблон %s должен быть .html", ErrInvalidTheme, name)
		}
	}

	for key, option := range manifest.Options {
		if key == "" {
			return fmt.Errorf("%w: пустой ключ настройки", ErrInvalidTheme)
		}
		switch option.Type {
		case "select":
			if len(option.Values) == 0 {
				return fmt.Errorf("%w: у настройки %s нет вариантов", ErrInvalidTheme, key)
			}
			if _, ok := option.Default.(string); !ok {
				return fmt.Errorf("%w: у настройки %s нет значения по умолчанию", ErrInvalidTheme, key)
			}
		case "boolean":
			if _, ok := option.Default.(bool); !ok {
				return fmt.Errorf("%w: у настройки %s нет значения по умолчанию", ErrInvalidTheme, key)
			}
		default:
			return fmt.Errorf("%w: неизвестный тип настройки %s", ErrInvalidTheme, key)
		}
	}
	return nil
}

// manifest читает theme.json темы.
func (m *Manager) manifest(id string) (Manifest, error) {
	if !idPattern.MatchString(id) {
		return Manifest{}, ErrNotFound
	}
	data, err := os.ReadFile(filepath.Join(m.dir, id, "theme.json"))
	if errors.Is(err, os.ErrNotExist) {
		return Manifest{}, ErrNotFound
	}
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("%w: theme.json: %v", ErrInvalidTheme, err)
	}
	if manifest.ID != id {
		return Manifest{}, fmt.Errorf("%w: id не совпадает с папкой", ErrInvalidTheme)
	}
	if manifest.CSS == "" {
		manifest.CSS = "theme.css"
	}
	return manifest, nil
}

// List отдаёт установленные темы, активную и её настройки.
func (m *Manager) List() ([]Theme, string, map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		return nil, "", nil, err
	}
	var list []Theme
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		manifest, err := m.manifest(entry.Name())
		if err != nil {
			continue
		}
		item := Theme{Manifest: manifest, CSSURL: "/api/v1/themes/" + manifest.ID + "/files/" + manifest.CSS + "?v=" + manifest.Version}
		item.Active = manifest.ID == m.state.Active
		if manifest.Preview != "" {
			item.PreviewURL = "/api/v1/themes/" + manifest.ID + "/files/" + manifest.Preview
		}
		list = append(list, item)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].ID == defaultID {
			return true
		}
		if list[j].ID == defaultID {
			return false
		}
		return list[i].Name < list[j].Name
	})
	activeManifest, manifestErr := m.manifest(m.state.Active)
	if manifestErr != nil {
		activeManifest, _ = m.manifest(defaultID)
	}
	return list, m.state.Active, m.optionsFor(activeManifest), nil
}

// optionsFor собирает значения по умолчанию и сохранённые.
func (m *Manager) optionsFor(manifest Manifest) map[string]any {
	out := make(map[string]any, len(manifest.Options))
	for key, option := range manifest.Options {
		out[key] = option.Default
	}
	for key, value := range m.state.Options[manifest.ID] {
		if _, ok := manifest.Options[key]; ok {
			out[key] = value
		}
	}
	return out
}

// Active отдаёт активную тему и её настройки.
func (m *Manager) Active() (Theme, map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	manifest, err := m.manifest(m.state.Active)
	if err != nil {
		manifest, err = m.manifest(defaultID)
		if err != nil {
			return Theme{}, nil, err
		}
	}
	item := Theme{Manifest: manifest, CSSURL: "/api/v1/themes/" + manifest.ID + "/files/" + manifest.CSS + "?v=" + manifest.Version, Active: true}
	if manifest.Preview != "" {
		item.PreviewURL = "/api/v1/themes/" + manifest.ID + "/files/" + manifest.Preview
	}
	return item, m.optionsFor(manifest), nil
}

// ActiveTemplates читает HTML-шаблоны активной темы.
func (m *Manager) ActiveTemplates(id string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	manifest, err := m.manifest(id)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(manifest.Templates))
	for name, rel := range manifest.Templates {
		data, err := os.ReadFile(filepath.Join(m.dir, id, filepath.FromSlash(rel)))
		if err != nil {
			return nil, fmt.Errorf("themes: шаблон %s: %w", name, err)
		}
		out[name] = string(data)
	}
	return out, nil
}

// SetActive включает тему.
func (m *Manager) SetActive(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.manifest(id); err != nil {
		return err
	}
	m.state.Active = id
	return m.saveState()
}

// Delete удаляет установленную тему. Стандартную удалить нельзя.
func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == defaultID {
		return ErrDefaultTheme
	}
	if _, err := m.manifest(id); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(m.dir, id)); err != nil {
		return err
	}
	delete(m.state.Options, id)
	if m.state.Active == id {
		m.state.Active = defaultID
	}
	return m.saveState()
}

// SetOptions сохраняет настройки темы с проверкой по manifest.
func (m *Manager) SetOptions(id string, values map[string]any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	manifest, err := m.manifest(id)
	if err != nil {
		return err
	}
	clean := make(map[string]any, len(values))
	for key, value := range values {
		option, ok := manifest.Options[key]
		if !ok {
			return fmt.Errorf("%w: неизвестная настройка %s", ErrInvalidTheme, key)
		}
		switch option.Type {
		case "boolean":
			if _, ok := value.(bool); !ok {
				return fmt.Errorf("%w: настройка %s должна быть да/нет", ErrInvalidTheme, key)
			}
		case "select":
			text, ok := value.(string)
			if !ok {
				return fmt.Errorf("%w: настройка %s должна быть строкой", ErrInvalidTheme, key)
			}
			found := false
			for _, variant := range option.Values {
				if variant.Value == text {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("%w: недопустимое значение %s", ErrInvalidTheme, key)
			}
		}
		clean[key] = value
	}
	if m.state.Options == nil {
		m.state.Options = map[string]map[string]any{}
	}
	m.state.Options[id] = clean
	return m.saveState()
}

// File отдаёт файл темы по относительному пути.
func (m *Manager) File(id, rel string) (string, error) {
	if !idPattern.MatchString(id) {
		return "", ErrNotFound
	}
	clean := path.Clean("/" + rel)
	if clean == "/" || strings.Contains(clean, "..") {
		return "", ErrNotFound
	}
	full := filepath.Join(m.dir, id, filepath.FromSlash(strings.TrimPrefix(clean, "/")))
	info, err := os.Stat(full)
	if errors.Is(err, os.ErrNotExist) || (err == nil && info.IsDir()) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return full, nil
}

// InstallZIP распаковывает и проверяет пакет темы.
func (m *Manager) InstallZIP(data []byte) (Manifest, error) {
	if len(data) > MaxArchiveSize {
		return Manifest{}, fmt.Errorf("%w: архив больше %d МБ", ErrInvalidTheme, MaxArchiveSize>>20)
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Manifest{}, fmt.Errorf("%w: не ZIP", ErrInvalidTheme)
	}
	tmp, err := os.MkdirTemp(m.dir, "install-")
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(tmp)
	var total int64
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		name := path.Clean(file.Name)
		if strings.HasPrefix(name, "../") || path.IsAbs(name) || strings.Contains(name, "\\") {
			return Manifest{}, fmt.Errorf("%w: неверный путь %s", ErrInvalidTheme, file.Name)
		}
		ext := strings.ToLower(path.Ext(name))
		switch ext {
		case ".js", ".mjs", ".cjs", ".ts", ".tsx", ".go", ".exe", ".sh":
			return Manifest{}, fmt.Errorf("%w: скрипты в теме запрещены (%s)", ErrInvalidTheme, name)
		}
		total += int64(file.UncompressedSize64)
		if total > MaxFilesSize {
			return Manifest{}, fmt.Errorf("%w: распакованный пакет больше %d МБ", ErrInvalidTheme, MaxFilesSize>>20)
		}
		target := filepath.Join(tmp, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return Manifest{}, err
		}
		src, err := file.Open()
		if err != nil {
			return Manifest{}, err
		}
		if _, err := copyLimited(target, src, file.UncompressedSize64); err != nil {
			_ = src.Close()
			return Manifest{}, err
		}
		_ = src.Close()
	}
	// theme.json может лежать в корне или в единственной вложенной папке.
	root := tmp
	if _, err := os.Stat(filepath.Join(tmp, "theme.json")); errors.Is(err, os.ErrNotExist) {
		entries, err := os.ReadDir(tmp)
		if err == nil && len(entries) == 1 && entries[0].IsDir() {
			root = filepath.Join(tmp, entries[0].Name())
		}
	}
	manifest, err := readManifest(root)
	if err != nil {
		return Manifest{}, err
	}
	if err := ValidateManifest(manifest); err != nil {
		return Manifest{}, err
	}
	target := filepath.Join(m.dir, manifest.ID)
	if _, err := os.Stat(target); err == nil {
		if err := os.RemoveAll(target); err != nil {
			return Manifest{}, err
		}
	}
	if err := os.Rename(root, target); err != nil {
		return Manifest{}, err
	}
	m.mu.Lock()
	if m.state.Options == nil {
		m.state.Options = map[string]map[string]any{}
	}
	m.state.Options[manifest.ID] = map[string]any{}
	_ = m.saveState()
	m.mu.Unlock()
	return manifest, nil
}

func copyLimited(target string, src io.Reader, limit uint64) (int64, error) {
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	written, err := io.Copy(out, io.LimitReader(src, int64(limit)))
	if err != nil {
		return written, err
	}
	return written, nil
}

func readManifest(root string) (Manifest, error) {
	data, err := os.ReadFile(filepath.Join(root, "theme.json"))
	if errors.Is(err, os.ErrNotExist) {
		return Manifest{}, fmt.Errorf("%w: нет theme.json", ErrInvalidTheme)
	}
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("%w: theme.json: %v", ErrInvalidTheme, err)
	}
	if manifest.CSS == "" {
		manifest.CSS = "theme.css"
	}
	return manifest, nil
}

// ZIP собирает пакет темы в архив.
func (m *Manager) ZIP(id string) ([]byte, error) {
	if _, err := m.manifest(id); err != nil {
		return nil, err
	}
	root := filepath.Join(m.dir, id)
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		header.Method = zip.Deflate
		dst, err := writer.CreateHeader(header)
		if err != nil {
			return err
		}
		src, err := os.Open(name)
		if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.Copy(dst, src)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}
