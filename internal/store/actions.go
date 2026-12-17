package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// PendingAction строка durable-очереди действий над письмами. Сеть по ней
// выполняет sync-процесс, локальную запись и очередь ведёт core.
type PendingAction struct {
	ID        int64
	AccountID int64
	Kind      string
	Payload   string
	Attempts  int
	NextAt    time.Time
	CreatedAt time.Time
}

// EnqueueAction кладёт действие в очередь. Вызывается в той же транзакции,
// что и локальное изменение (через core).
func (s *Store) EnqueueAction(ctx context.Context, accountID int64, kind, payload string, now time.Time) (int64, error) {
	var id int64
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
INSERT INTO action_queue(account_id, kind, payload, attempts, next_at, created_at)
VALUES(?, ?, ?, 0, ?, ?)`, accountID, kind, payload, now.Unix(), now.Unix())
		if err != nil {
			return fmt.Errorf("store: очередь действий: %w", err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// ListDueActions отдаёт действия, время которых пришло. Одно действие берёт
// один sync-воркер; при ошибке оно переносится на next_at.
func (s *Store) ListDueActions(ctx context.Context, now time.Time, limit int) ([]PendingAction, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.read.QueryContext(ctx, `
SELECT id, account_id, kind, payload, attempts, next_at, created_at
FROM action_queue WHERE next_at <= ? ORDER BY next_at, id LIMIT ?`, now.Unix(), limit)
	if err != nil {
		return nil, fmt.Errorf("store: очередь действий: %w", err)
	}
	return scanPendingActions(rows)
}

// ListPendingActions отдаёт очередь целиком (для диагностики и тестов).
func (s *Store) ListPendingActions(ctx context.Context, limit int) ([]PendingAction, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.read.QueryContext(ctx, `
SELECT id, account_id, kind, payload, attempts, next_at, created_at
FROM action_queue ORDER BY id LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: очередь действий: %w", err)
	}
	return scanPendingActions(rows)
}

func scanPendingActions(rows *sql.Rows) ([]PendingAction, error) {
	defer rows.Close()
	var out []PendingAction
	for rows.Next() {
		var a PendingAction
		var nextAt, created int64
		if err := rows.Scan(&a.ID, &a.AccountID, &a.Kind, &a.Payload, &a.Attempts, &nextAt, &created); err != nil {
			return nil, fmt.Errorf("store: очередь действий: %w", err)
		}
		a.NextAt = time.Unix(nextAt, 0)
		a.CreatedAt = time.Unix(created, 0)
		out = append(out, a)
	}
	return out, rows.Err()
}

// ActionCount количество действий в очереди.
func (s *Store) ActionCount(ctx context.Context) (int, error) {
	var count int
	if err := s.read.QueryRowContext(ctx, "SELECT COUNT(*) FROM action_queue").Scan(&count); err != nil {
		return 0, fmt.Errorf("store: очередь действий: %w", err)
	}
	return count, nil
}

// CompleteAction убирает выполненное действие.
func (s *Store) CompleteAction(ctx context.Context, id int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM action_queue WHERE id = ?", id); err != nil {
			return fmt.Errorf("store: очередь действий: %w", err)
		}
		return nil
	})
}

// FailAction планирует повтор: увеличивает число попыток и переносит next_at.
func (s *Store) FailAction(ctx context.Context, id int64, attempts int, nextAt time.Time) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE action_queue SET attempts = ?, next_at = ? WHERE id = ?", attempts, nextAt.Unix(), id)
		if err != nil {
			return fmt.Errorf("store: очередь действий: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}
