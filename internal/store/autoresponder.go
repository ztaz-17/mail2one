package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ListAutoresponderCandidates отдаёт письма из папки после since, на которые
// ещё не было автоответа (или они уже обработаны).
func (s *Store) ListAutoresponderCandidates(ctx context.Context, folderID, since int64, limit int) ([]Message, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	query := messageListSelect + `
LEFT JOIN auto_replies ar ON ar.message_id = m.id
WHERE m.folder_id = ? AND m.msg_date >= ? AND m.draft = 0 AND m.snoozed_until = 0 AND ar.message_id IS NULL
ORDER BY m.msg_date ASC, m.id ASC LIMIT ?`
	return s.queryMessages(ctx, query, folderID, since, limit)
}

// RecentAutoReplyTo проверяет, отвечал ли автоответчик этому адресату после since.
func (s *Store) RecentAutoReplyTo(ctx context.Context, sender string, since int64) (bool, error) {
	var id int64
	err := s.read.QueryRowContext(ctx,
		"SELECT message_id FROM auto_replies WHERE sender = ? AND replied_at >= ? LIMIT 1",
		sender, since).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: автоответы: %w", err)
	}
	return true, nil
}

// RecordAutoReply запоминает обработанное письмо. at = 0 значит «не отвечали».
func (s *Store) RecordAutoReply(ctx context.Context, messageID int64, sender string, at int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO auto_replies(message_id, sender, replied_at) VALUES(?, ?, ?)
ON CONFLICT(message_id) DO UPDATE SET sender = excluded.sender, replied_at = excluded.replied_at`,
			messageID, sender, at)
		if err != nil {
			return fmt.Errorf("store: автоответ: %w", err)
		}
		return nil
	})
}
