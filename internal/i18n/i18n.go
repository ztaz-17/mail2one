// Package i18n загружает переводы из JSON и отдаёт строки с фолбэком на en.
//
// Исходный язык английский: ключ сначала ищется в запрошенном языке,
// потом в en, и только потом возвращается сам ключ.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

//go:embed locales/*.json
var bundled embed.FS

// DefaultLang язык-источник.
const DefaultLang = "en"

// Bundle загруженные переводы.
type Bundle struct {
	fallback map[string]string
	locales  map[string]map[string]string
}

// New читает встроенные переводы из locales/.
func New() (*Bundle, error) {
	return Load(bundled, "locales")
}

// Load читает все *.json из каталога dir в файловой системе fsys.
func Load(fsys fs.FS, dir string) (*Bundle, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("i18n: чтение каталога: %w", err)
	}
	locales := make(map[string]map[string]string)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := fs.ReadFile(fsys, path.Join(dir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("i18n: чтение %s: %w", e.Name(), err)
		}
		var messages map[string]string
		if err := json.Unmarshal(raw, &messages); err != nil {
			return nil, fmt.Errorf("i18n: разбор %s: %w", e.Name(), err)
		}
		locales[strings.TrimSuffix(e.Name(), ".json")] = messages
	}
	fallback, ok := locales[DefaultLang]
	if !ok {
		return nil, fmt.Errorf("i18n: нет языка %q", DefaultLang)
	}
	return &Bundle{fallback: fallback, locales: locales}, nil
}

// T переводит ключ: язык, затем en, затем сам ключ.
func (b *Bundle) T(lang, key string) string {
	if lang != "" {
		if v, ok := b.locales[lang][key]; ok {
			return v
		}
	}
	if v, ok := b.fallback[key]; ok {
		return v
	}
	return key
}

// Has сообщает, есть ли ключ в языке. Нужно для проверки полноты переводов.
func (b *Bundle) Has(lang, key string) bool {
	_, ok := b.locales[lang][key]
	return ok
}
