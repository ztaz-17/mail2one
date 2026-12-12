// Package worker выполняет фоновые задания: индексацию, бэкап, отложенную
// отправку, обслуживание кэша.
//
// Задания приходят из очереди, результат уходит командами ядру. Модуль не
// держит состояние сам и не ходит в IMAP/SMTP напрямую.
package worker

import "context"

// Task единица фоновой работы.
type Task struct {
	ID   string
	Kind string
}

// Pool забирает и выполняет задачи.
type Pool interface {
	// Run обрабатывает задачи до отмены контекста.
	Run(ctx context.Context) error
}
