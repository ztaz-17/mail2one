// Package messages читает и разбирает письма: заголовки, тело, вложения, .eml.
//
// Модуль только читает. Любое изменение письма идёт командой через ядро.
package messages

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound письмо не найдено.
var ErrNotFound = errors.New("messages: письмо не найдено")

// Message карточка письма для списка.
type Message struct {
	ID        string
	AccountID string
	Folder    string
	Subject   string
	From      string
	Date      time.Time
	Unread    bool
	Starred   bool
	HasAttach bool
}

// Query фильтр списка писем.
type Query struct {
	AccountID string
	Folder    string
	Limit     int
	Cursor    string
}

// Reader граница чтения писем.
type Reader interface {
	List(ctx context.Context, q Query) ([]Message, error)
	Get(ctx context.Context, id string) (Message, error)
}
