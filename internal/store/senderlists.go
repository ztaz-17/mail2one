package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// ListSenderListCandidates отдаёт письма из папки после since, ещё не
// обработанные списками отправителей.
func (s *Store) ListSenderListCandidates(ctx context.Context, folderID, since int64, limit int) ([]Message, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	query := messageListSelect + `
LEFT JOIN list_filters lf ON lf.message_id = m.id
WHERE m.folder_id = ? AND m.msg_date >= ? AND m.draft = 0 AND lf.message_id IS NULL
ORDER BY m.msg_date ASC, m.id ASC LIMIT ?`
	return s.queryMessages(ctx, query, folderID, since, limit)
}

// MarkSenderListProcessed запоминает, что письмо прошло через списки.
func (s *Store) MarkSenderListProcessed(ctx context.Context, messageID int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"INSERT OR IGNORE INTO list_filters(message_id, processed_at) VALUES(?, ?)",
			messageID, time.Now().Unix())
		if err != nil {
			return fmt.Errorf("store: список отправителей: %w", err)
		}
		return nil
	})
}
