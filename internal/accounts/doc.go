// Package accounts ведёт ящики: адреса, серверы IMAP/SMTP, состояние подключения.
//
// Пароли и токены здесь не хранятся. Модуль держит только ссылку на секрет
// (SecretRef) в platform/secrets, сам секрет читает тот, кто открывает соединение.
package accounts

import (
	"context"
	"errors"
)

// ErrNotFound ящик не найден.
var ErrNotFound = errors.New("accounts: ящик не найден")

// Account описание ящика без секретов.
type Account struct {
	ID        string
	Address   string
	IMAPHost  string
	IMAPPort  int
	SMTPHost  string
	SMTPPort  int
	Enabled   bool
	SecretRef string
}

// Service граница модуля.
type Service interface {
	List(ctx context.Context) ([]Account, error)
	Get(ctx context.Context, id string) (Account, error)
}
