package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// FileLink публичная ссылка на файл облака. Срок жизни вычисляется из
// настройки хранения вложений, поэтому в записи только момент создания.
type FileLink struct {
	Token     string
	FileID    int64
	CreatedAt time.Time
}

// CreateFileLink сохраняет публичный токен файла.
func (s *Store) CreateFileLink(ctx context.Context, token string, fileID int64, createdAt time.Time) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO file_links(token, file_id, created_at) VALUES(?, ?, ?)",
			token, fileID, createdAt.Unix()); err != nil {
			return fmt.Errorf("store: ссылка на файл: %w", err)
		}
		return nil
	})
}

// GetFileLink отдаёт ссылку по токену.
func (s *Store) GetFileLink(ctx context.Context, token string) (FileLink, error) {
	var link FileLink
	var created int64
	err := s.reader(ctx).QueryRowContext(ctx,
		"SELECT token, file_id, created_at FROM file_links WHERE token = ?", token).
		Scan(&link.Token, &link.FileID, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return FileLink{}, ErrNotFound
	}
	if err != nil {
		return FileLink{}, fmt.Errorf("store: ссылка на файл: %w", err)
	}
	link.CreatedAt = time.Unix(created, 0)
	return link, nil
}
