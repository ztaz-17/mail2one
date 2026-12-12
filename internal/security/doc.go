// Package security общие примитивы безопасности: проверка прав, токены,
// CSRF, санитайзер HTML, маскирование логов.
//
// Политика и чек-лист релиза описаны в docs/SECURITY.md.
package security

import "context"

// Actor тот, кто выполняет действие.
type Actor struct {
	ID     string
	Remote bool
}

// Guard проверяет право на действие.
type Guard interface {
	Allow(ctx context.Context, a Actor, action string) error
}
