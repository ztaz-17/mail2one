// Package store хранилище SQLite и миграции схемы.
//
// SQLite держит одного писателя. Писать разрешено только ядру и только
// короткими транзакциями. Остальные модули читают через свои интерфейсы.
package store

import "context"

// DB граница хранилища.
type DB interface {
	// Ready проверяет, что схема готова к работе.
	Ready(ctx context.Context) error
	Close() error
}
