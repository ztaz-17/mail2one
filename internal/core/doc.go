// Package core ядро хаба и единственный писатель состояния.
//
// Ядро принимает команды из api, sync и worker, проверяет их, пишет изменения
// в store одной транзакцией и складывает события в outbox. Другие модули
// состояние не меняют: они читают и предлагают команды.
package core

import (
	"context"
	"errors"

	"mail2one/internal/contracts"
)

// ErrNotReady скелет: реализация ядра ещё не написана.
var ErrNotReady = errors.New("core: ещё не реализовано")

// Service граница ядра.
type Service interface {
	// Apply применяет команду и возвращает события, которые она породила.
	Apply(ctx context.Context, cmd contracts.Command) ([]contracts.Event, error)
}
