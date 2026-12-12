// Package smtp отправка писем и проверка SMTP-соединения.
//
// Модуль ничего не хранит: черновик и копия в Отправленные появляются
// командами через ядро.
package smtp

import "context"

// RawMessage готовое письмо в виде байтов.
type RawMessage []byte

// Sender граница отправки.
type Sender interface {
	// Send отправляет письмо ящика accountID.
	Send(ctx context.Context, accountID string, msg RawMessage) error
}
