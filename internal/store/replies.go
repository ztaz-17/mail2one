package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// AwaitingReply письмо, ожидающее ответа.
type AwaitingReply struct {
	ID         int64
	MessageID  string
	AccountID  int64
	Recipients string
	Subject    string
	ThreadKey  string
	SentAt     time.Time
	RemindedAt time.Time
	RepliedAt  time.Time
}

// UpsertAwaitingReply добавляет письмо в ожидающие ответа.
func (s *Store) UpsertAwaitingReply(ctx context.Context, item AwaitingReply) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO awaiting_replies(message_id, account_id, recipients, subject, thread_key, sent_at)
VALUES(?, ?, ?, ?, ?, ?)
ON CONFLICT(message_id) DO NOTHING`,
			item.MessageID, item.AccountID, item.Recipients, item.Subject, item.ThreadKey, item.SentAt.Unix())
		if err != nil {
			return fmt.Errorf("store: ожидающие ответа: %w", err)
		}
		return nil
	})
}

// ListAwaitingReplies отдаёт неотвеченные письма.
func (s *Store) ListAwaitingReplies(ctx context.Context) ([]AwaitingReply, error) {
	rows, err := s.read.QueryContext(ctx, `
SELECT id, message_id, account_id, recipients, subject, thread_key, sent_at, reminded_at, replied_at
FROM awaiting_replies WHERE replied_at = 0 ORDER BY sent_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: ожидающие ответа: %w", err)
	}
	defer rows.Close()
	var out []AwaitingReply
	for rows.Next() {
		var item AwaitingReply
		var sent, reminded, replied int64
		if err := rows.Scan(&item.ID, &item.MessageID, &item.AccountID, &item.Recipients,
			&item.Subject, &item.ThreadKey, &sent, &reminded, &replied); err != nil {
			return nil, fmt.Errorf("store: чтение ожидающих: %w", err)
		}
		item.SentAt = time.Unix(sent, 0)
		if reminded > 0 {
			item.RemindedAt = time.Unix(reminded, 0)
		}
		if replied > 0 {
			item.RepliedAt = time.Unix(replied, 0)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// MarkAwaitingReplied отмечает, что ответ пришёл.
func (s *Store) MarkAwaitingReplied(ctx context.Context, id int64, at time.Time) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE awaiting_replies SET replied_at = ? WHERE id = ?", at.Unix(), id); err != nil {
			return fmt.Errorf("store: ответ на письмо: %w", err)
		}
		return nil
	})
}

// MarkAwaitingReminded отмечает, что напоминание показано.
func (s *Store) MarkAwaitingReminded(ctx context.Context, id int64, at time.Time) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE awaiting_replies SET reminded_at = ? WHERE id = ?", at.Unix(), id); err != nil {
			return fmt.Errorf("store: напоминание: %w", err)
		}
		return nil
	})
}

// AwaitingCandidates ищет входящие письма от указанных адресатов после sentAt.
func (s *Store) AwaitingCandidates(ctx context.Context, recipients []string, sentAt time.Time) ([]Message, error) {
	if len(recipients) == 0 {
		return nil, nil
	}
	query := messageListSelect + " WHERE m.draft = 0 AND m.msg_date >= ? AND lower(m.from_addr) IN ("
	args := []any{sentAt.Unix()}
	for index, recipient := range recipients {
		if index > 0 {
			query += ", "
		}
		query += "?"
		args = append(args, recipient)
	}
	query += ") ORDER BY m.msg_date ASC LIMIT 500"
	return s.queryMessages(ctx, query, args...)
}
