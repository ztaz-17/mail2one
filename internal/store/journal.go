package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// JournalEntry запись журнала событий.
type JournalEntry struct {
	ID        int64
	At        time.Time
	Kind      string
	AccountID int64
	Message   string
	Detail    string
}

// AddJournal дописывает запись журнала.
func (s *Store) AddJournal(ctx context.Context, kind string, accountID int64, message, detail string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO journal(at, kind, account_id, message, detail) VALUES(?, ?, ?, ?, ?)",
			time.Now().Unix(), kind, accountID, message, detail)
		if err != nil {
			return fmt.Errorf("store: журнал: %w", err)
		}
		return nil
	})
}

// ListJournal отдаёт записи журнала, новые сверху. kind = "" значит все виды.
func (s *Store) ListJournal(ctx context.Context, kind string, limit int) ([]JournalEntry, error) {
	query := "SELECT id, at, kind, account_id, message, detail FROM journal"
	args := []any{}
	if kind != "" {
		query += " WHERE kind = ?"
		args = append(args, kind)
	}
	query += " ORDER BY at DESC, id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: журнал: %w", err)
	}
	defer rows.Close()
	var out []JournalEntry
	for rows.Next() {
		var e JournalEntry
		var at int64
		if err := rows.Scan(&e.ID, &at, &e.Kind, &e.AccountID, &e.Message, &e.Detail); err != nil {
			return nil, fmt.Errorf("store: чтение журнала: %w", err)
		}
		e.At = time.Unix(at, 0)
		out = append(out, e)
	}
	return out, rows.Err()
}

// TrimJournal оставляет последние max записей, старые удаляет.
func (s *Store) TrimJournal(ctx context.Context, max int) error {
	if max <= 0 {
		return nil
	}
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
DELETE FROM journal WHERE id NOT IN (SELECT id FROM journal ORDER BY id DESC LIMIT ?)`, max)
		if err != nil {
			return fmt.Errorf("store: обрезка журнала: %w", err)
		}
		return nil
	})
}

// ClearJournal удаляет все записи журнала и возвращает, сколько удалили.
func (s *Store) ClearJournal(ctx context.Context) (int64, error) {
	var removed int64
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM journal")
		if err != nil {
			return fmt.Errorf("store: очистка журнала: %w", err)
		}
		removed, err = res.RowsAffected()
		return err
	})
	return removed, err
}
