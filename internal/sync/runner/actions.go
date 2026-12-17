package runner

import (
	"context"

	"mail2one/internal/contracts"
)

// remoteHost реализует actions.Host поверх внутреннего API core. Sync-воркер
// не знает про SQLite; он спрашивает задания и отчитывается командами.
type remoteHost struct {
	client  *Client
	trigger func()
}

func (h *remoteHost) NextActions(ctx context.Context, limit int) ([]contracts.ActionJob, error) {
	return h.client.NextActions(ctx, limit)
}

func (h *remoteHost) CompleteAction(ctx context.Context, job contracts.ActionJob) error {
	return h.client.CompleteAction(ctx, job)
}

func (h *remoteHost) FailAction(ctx context.Context, job contracts.ActionJob, cause error, permanent bool) error {
	return h.client.FailAction(ctx, job, cause, permanent)
}

func (h *remoteHost) AccountConfig(ctx context.Context, accountID int64) (contracts.AccountConfig, error) {
	return h.client.AccountConfig(ctx, accountID)
}

func (h *remoteHost) MarkLabelsLocalOnly(ctx context.Context, accountID int64) {
	_ = h.client.MarkLabelsLocalOnly(ctx, accountID)
}

func (h *remoteHost) ActionsProcessed(_ context.Context, _ int64, structural bool) {
	if structural && h.trigger != nil {
		// Структурное действие меняет папки на сервере: просим полный проход.
		h.trigger()
	}
}

// ActionsWake: сигнала из core нет, воркер просыпается по своему таймеру.
func (h *remoteHost) ActionsWake() <-chan struct{} { return nil }
