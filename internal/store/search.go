package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// IndexMessage обновляет полнотекстовый индекс письма.
func (s *Store) IndexMessage(ctx context.Context, messageID int64, subject, body, fromName, fromAddr string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM messages_fts WHERE message_id = ?", messageID); err != nil {
			return fmt.Errorf("store: индекс письма: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO messages_fts(message_id, subject, body, from_name, from_addr) VALUES(?, ?, ?, ?, ?)`,
			messageID, subject, body, fromName, fromAddr); err != nil {
			return fmt.Errorf("store: индекс письма: %w", err)
		}
		return nil
	})
}

// DeleteSearchIndex убирает письмо из индекса.
func (s *Store) DeleteSearchIndex(ctx context.Context, messageID int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM messages_fts WHERE message_id = ?", messageID); err != nil {
			return fmt.Errorf("store: удаление из индекса: %w", err)
		}
		return nil
	})
}

// ListMessagesWithoutSearch отдаёт письма, которых нет в индексе.
func (s *Store) ListMessagesWithoutSearch(ctx context.Context, limit int) ([]Message, error) {
	rows, err := s.read.QueryContext(ctx, `
SELECT m.id
FROM messages m
JOIN bodies b ON b.message_id = m.id
LEFT JOIN messages_fts f ON CAST(f.message_id AS INTEGER) = m.id
WHERE f.message_id IS NULL
ORDER BY m.id LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: письма без индекса: %w", err)
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID); err != nil {
			return nil, fmt.Errorf("store: письмо без индекса: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SearchMessages ищет письма по индексу FTS5.
func (s *Store) SearchMessages(ctx context.Context, query string, limit int) ([]Message, error) {
	match := sanitizeSearchQuery(query)
	if match == "" {
		return nil, nil
	}
	sqlQuery := messageListSelect + `
JOIN (SELECT CAST(message_id AS INTEGER) AS id, rank FROM messages_fts WHERE messages_fts MATCH ?) ft
	ON ft.id = m.id
ORDER BY ft.rank, m.msg_date DESC
LIMIT ?`
	return s.queryMessages(ctx, sqlQuery, match, limit)
}

// sanitizeSearchQuery превращает пользовательскую строку в безопасный запрос FTS5:
// каждый термин в кавычках, между ними AND. Так спецсимволы не ломают синтаксис.
func sanitizeSearchQuery(query string) string {
	fields := strings.Fields(query)
	if len(fields) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.ReplaceAll(field, `"`, `""`)
		parts = append(parts, `"`+field+`"`)
	}
	return strings.Join(parts, " AND ")
}

var _ = errors.Is
