package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Draft сохранённый черновик локально. Копия письма лежит в папке черновиков.
type Draft struct {
	MessageID string
	AccountID int64
	FromName  string
	FromAddr  string
	ToAddrs   string
	CcAddrs   string
	BccAddrs  string
	Subject   string
	Raw       []byte
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SaveDraft создаёт или заменяет черновик по Message-ID.
func (s *Store) SaveDraft(ctx context.Context, draft Draft) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO drafts(message_id, account_id, from_name, from_addr, to_addrs, cc_addrs, bcc_addrs, subject, raw, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(message_id) DO UPDATE SET
	account_id = excluded.account_id, from_name = excluded.from_name, from_addr = excluded.from_addr,
	to_addrs = excluded.to_addrs, cc_addrs = excluded.cc_addrs, bcc_addrs = excluded.bcc_addrs,
	subject = excluded.subject, raw = excluded.raw, updated_at = excluded.updated_at`,
			draft.MessageID, draft.AccountID, draft.FromName, draft.FromAddr, draft.ToAddrs, draft.CcAddrs,
			draft.BccAddrs, draft.Subject, draft.Raw, time.Now().Unix(), time.Now().Unix())
		if err != nil {
			return fmt.Errorf("store: черновик: %w", err)
		}
		return nil
	})
}

// GetDraft отдаёт черновик по Message-ID.
func (s *Store) GetDraft(ctx context.Context, messageID string) (Draft, error) {
	var d Draft
	var created, updated int64
	err := s.read.QueryRowContext(ctx, `
SELECT message_id, account_id, from_name, from_addr, to_addrs, cc_addrs, bcc_addrs, subject, raw, created_at, updated_at
FROM drafts WHERE message_id = ?`, messageID).
		Scan(&d.MessageID, &d.AccountID, &d.FromName, &d.FromAddr, &d.ToAddrs, &d.CcAddrs, &d.BccAddrs,
			&d.Subject, &d.Raw, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Draft{}, ErrNotFound
	}
	if err != nil {
		return Draft{}, fmt.Errorf("store: черновик: %w", err)
	}
	d.CreatedAt = time.Unix(created, 0)
	d.UpdatedAt = time.Unix(updated, 0)
	return d, nil
}

// ListDrafts отдаёт локальные черновики по времени изменения.
func (s *Store) ListDrafts(ctx context.Context) ([]Draft, error) {
	rows, err := s.read.QueryContext(ctx, `
SELECT message_id, account_id, from_name, from_addr, to_addrs, cc_addrs, bcc_addrs, subject, created_at, updated_at
FROM drafts ORDER BY updated_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: черновики: %w", err)
	}
	defer rows.Close()
	var out []Draft
	for rows.Next() {
		var d Draft
		var created, updated int64
		if err := rows.Scan(&d.MessageID, &d.AccountID, &d.FromName, &d.FromAddr, &d.ToAddrs, &d.CcAddrs,
			&d.BccAddrs, &d.Subject, &created, &updated); err != nil {
			return nil, fmt.Errorf("store: чтение черновика: %w", err)
		}
		d.CreatedAt = time.Unix(created, 0)
		d.UpdatedAt = time.Unix(updated, 0)
		out = append(out, d)
	}
	return out, rows.Err()
}

// ListOrphanDrafts ищет черновики, которых уже нет в папке «Черновики»
// своего ящика: нет локальной копии, outbox и действий очереди, а запись
// старше olderThan. Нужно для уборки мусора после удаления/переноса
// черновика из списка или из другого клиента.
func (s *Store) ListOrphanDrafts(ctx context.Context, olderThan time.Time) ([]Draft, error) {
	rows, err := s.read.QueryContext(ctx, `
SELECT d.message_id, d.account_id, d.from_name, d.from_addr, d.to_addrs, d.cc_addrs, d.bcc_addrs, d.subject, d.created_at, d.updated_at
FROM drafts d
WHERE d.updated_at < ?
  AND NOT EXISTS (SELECT 1 FROM outbox o WHERE o.message_id = d.message_id)
  AND NOT EXISTS (SELECT 1 FROM action_queue a WHERE json_extract(a.payload, '$.message_id') = d.message_id)
  AND NOT EXISTS (
    SELECT 1 FROM messages m JOIN folders f ON f.id = m.folder_id
    WHERE f.role = 'drafts' AND m.message_id = d.message_id AND m.account_id = d.account_id
  )
  AND EXISTS (SELECT 1 FROM folders f WHERE f.account_id = d.account_id AND f.role = 'drafts')
ORDER BY d.updated_at`, olderThan.Unix())
	if err != nil {
		return nil, fmt.Errorf("store: осиротевшие черновики: %w", err)
	}
	defer rows.Close()
	var out []Draft
	for rows.Next() {
		var d Draft
		var created, updated int64
		if err := rows.Scan(&d.MessageID, &d.AccountID, &d.FromName, &d.FromAddr, &d.ToAddrs, &d.CcAddrs,
			&d.BccAddrs, &d.Subject, &created, &updated); err != nil {
			return nil, fmt.Errorf("store: чтение осиротевшего черновика: %w", err)
		}
		d.CreatedAt = time.Unix(created, 0)
		d.UpdatedAt = time.Unix(updated, 0)
		out = append(out, d)
	}
	return out, rows.Err()
}

// DeleteDraft удаляет черновик из локальной базы.
func (s *Store) DeleteDraft(ctx context.Context, messageID string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM drafts WHERE message_id = ?", messageID); err != nil {
			return fmt.Errorf("store: удаление черновика: %w", err)
		}
		return nil
	})
}

// Outbox запланированное письмо.
type Outbox struct {
	ID          int64
	MessageID   string
	AccountID   int64
	FromAddr    string
	Recipients  string
	ScheduledAt time.Time
	Attempts    int
	Status      string
	LastError   string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// UpsertOutbox создаёт или обновляет задание отправки.
func (s *Store) UpsertOutbox(ctx context.Context, item Outbox) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO outbox(message_id, account_id, from_addr, recipients, scheduled_at, attempts, status, last_error, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(message_id) DO UPDATE SET
	account_id = excluded.account_id, from_addr = excluded.from_addr, recipients = excluded.recipients,
	scheduled_at = excluded.scheduled_at, attempts = excluded.attempts, status = excluded.status,
	last_error = excluded.last_error, updated_at = excluded.updated_at`,
			item.MessageID, item.AccountID, item.FromAddr, item.Recipients, item.ScheduledAt.Unix(),
			item.Attempts, item.Status, item.LastError, time.Now().Unix(), time.Now().Unix())
		if err != nil {
			return fmt.Errorf("store: задание отправки: %w", err)
		}
		return nil
	})
}

// GetOutbox отдаёт задание по Message-ID.
func (s *Store) GetOutbox(ctx context.Context, messageID string) (Outbox, error) {
	var item Outbox
	var scheduled, created, updated int64
	err := s.read.QueryRowContext(ctx, `
SELECT id, message_id, account_id, from_addr, recipients, scheduled_at, attempts, status, last_error, created_at, updated_at
FROM outbox WHERE message_id = ?`, messageID).
		Scan(&item.ID, &item.MessageID, &item.AccountID, &item.FromAddr, &item.Recipients,
			&scheduled, &item.Attempts, &item.Status, &item.LastError, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Outbox{}, ErrNotFound
	}
	if err != nil {
		return Outbox{}, fmt.Errorf("store: задание отправки: %w", err)
	}
	item.ScheduledAt = time.Unix(scheduled, 0)
	item.CreatedAt = time.Unix(created, 0)
	item.UpdatedAt = time.Unix(updated, 0)
	return item, nil
}

// ListDueOutbox отдаёт задания, которым пора отправляться.
func (s *Store) ListDueOutbox(ctx context.Context, now time.Time) ([]Outbox, error) {
	rows, err := s.read.QueryContext(ctx, `
SELECT id, message_id, account_id, from_addr, recipients, scheduled_at, attempts, status, last_error, created_at, updated_at
FROM outbox WHERE status = 'pending' AND scheduled_at <= ? ORDER BY scheduled_at`, now.Unix())
	if err != nil {
		return nil, fmt.Errorf("store: очередь отправки: %w", err)
	}
	defer rows.Close()
	var out []Outbox
	for rows.Next() {
		var item Outbox
		var scheduled, created, updated int64
		if err := rows.Scan(&item.ID, &item.MessageID, &item.AccountID, &item.FromAddr, &item.Recipients,
			&scheduled, &item.Attempts, &item.Status, &item.LastError, &created, &updated); err != nil {
			return nil, fmt.Errorf("store: очередь отправки: %w", err)
		}
		item.ScheduledAt = time.Unix(scheduled, 0)
		item.CreatedAt = time.Unix(created, 0)
		item.UpdatedAt = time.Unix(updated, 0)
		out = append(out, item)
	}
	return out, rows.Err()
}

// DeleteOutbox убирает задание.
func (s *Store) DeleteOutbox(ctx context.Context, messageID string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM outbox WHERE message_id = ?", messageID); err != nil {
			return fmt.Errorf("store: удаление задания: %w", err)
		}
		return nil
	})
}
