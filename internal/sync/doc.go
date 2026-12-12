// Package sync координирует синхронизацию: планирует проходы и ставит задачи.
//
// Сам протокол живёт в подпакетах imap и smtp. Модуль не пишет состояние ядра:
// результат прохода превращается в команды.
package sync

import "context"

// Job единица фоновой работы.
type Job struct {
	AccountID string
	Folder    string
	Kind      string
}

// Scheduler выдаёт следующую задачу синхронизации.
type Scheduler interface {
	Next(ctx context.Context) (Job, error)
}
