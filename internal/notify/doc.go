// Package notify доставляет события клиенту: SSE, счётчики, позже нативные
// уведомления и push.
//
// Модуль только читает outbox и рассылает события. Состояние не меняет.
package notify

import (
	"context"

	"mail2one/internal/contracts"
)

// Subscriber подписка на события.
type Subscriber interface {
	// Subscribe отдаёт канал событий до отмены контекста.
	Subscribe(ctx context.Context) (<-chan contracts.Event, error)
}
