// Package plugins загрузка плагинов, их манифесты и права.
//
// Плагин получает только то, что разрешено манифестом. Доступ к секретам
// и прямой записи в базу запрещён всегда.
package plugins

import "context"

// Manifest описание плагина.
type Manifest struct {
	ID      string
	Name    string
	Version string
	Perms   []string
}

// Host управляет набором плагинов.
type Host interface {
	List(ctx context.Context) ([]Manifest, error)
	Enable(ctx context.Context, id string) error
}
