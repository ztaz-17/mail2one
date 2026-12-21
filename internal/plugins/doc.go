// Package plugins встроенные плагины, их манифесты и права.
//
// Плагин получает только то, что разрешено манифестом. Доступ к секретам
// и прямой записи в базу запрещён всегда. Сейчас плагины встроены в бинарник
// и включаются в настройках; загрузка сторонних модулей - отдельный этап.
package plugins

import "context"

// Host управляет набором плагинов.
type Host interface {
	List(ctx context.Context) ([]State, error)
	SetEnabled(ctx context.Context, id string, enabled bool) error
}
