// Package journal журнал событий и аудита.
//
// Записи только добавляются: правок и удалений нет. Сюда попадают входы,
// ошибки отправки, прогоны правил, изменения настроек.
package journal

import (
	"context"
	"time"
)

// Entry запись журнала.
type Entry struct {
	At        time.Time
	Kind      string
	AccountID string
	Message   string
}

// Writer дописывает запись в журнал.
type Writer interface {
	Append(ctx context.Context, e Entry) error
}
