// Package imap клиент IMAP: соединение, папки, флаги, keywords, IDLE.
//
// Читает с сервера и отдаёт результат ядру командами. Сам в базу не пишет.
package imap

import "context"

// Client граница IMAP-клиента.
type Client interface {
	// Connect открывает соединение и проходит аутентификацию.
	Connect(ctx context.Context) error
	// Close закрывает соединение.
	Close() error
	// Capabilities отдаёт возможности сервера.
	Capabilities(ctx context.Context) ([]string, error)
}
