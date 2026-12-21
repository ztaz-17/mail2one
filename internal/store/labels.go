package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrAlreadyExists запись с таким ключом уже есть.
var ErrAlreadyExists = errors.New("store: уже существует")

// Label метка. Ключевое слово живёт на сервере в IMAP keywords,
// имя и цвет — локальные удобства отображения.
type Label struct {
	ID        int64
	Keyword   string
	Name      string
	Color     string
	SystemKey string
	CreatedAt time.Time
}

// CreateLabel создаёт метку с уникальным keyword.
func (s *Store) CreateLabel(ctx context.Context, keyword, name, color string) (int64, error) {
	var id int64
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			"INSERT INTO labels(keyword, name, color, system_key, created_at) VALUES(?, ?, ?, '', ?)",
			keyword, name, color, time.Now().Unix())
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return ErrAlreadyExists
			}
			return fmt.Errorf("store: метка: %w", err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// UpsertLabelByKeyword создаёт метку для keyword, если её ещё нет,
// и возвращает id. Нужен при синхронизации ключевых слов с сервера.
func (s *Store) UpsertLabelByKeyword(ctx context.Context, keyword, name, color string) (int64, error) {
	var id int64
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "SELECT id FROM labels WHERE keyword = ?", keyword).Scan(&id)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("store: метка %s: %w", keyword, err)
		}
		res, ierr := tx.ExecContext(ctx,
			"INSERT INTO labels(keyword, name, color, system_key, created_at) VALUES(?, ?, ?, '', ?)",
			keyword, name, color, time.Now().Unix())
		if ierr != nil {
			return fmt.Errorf("store: метка %s: %w", keyword, ierr)
		}
		id, ierr = res.LastInsertId()
		return ierr
	})
	return id, err
}

// ListLabels отдаёт все метки по имени.
func (s *Store) ListLabels(ctx context.Context) ([]Label, error) {
	rows, err := s.read.QueryContext(ctx,
		"SELECT id, keyword, name, color, system_key, created_at FROM labels ORDER BY name COLLATE NOCASE")
	if err != nil {
		return nil, fmt.Errorf("store: список меток: %w", err)
	}
	defer rows.Close()
	var out []Label
	for rows.Next() {
		var l Label
		var created int64
		if err := rows.Scan(&l.ID, &l.Keyword, &l.Name, &l.Color, &l.SystemKey, &created); err != nil {
			return nil, fmt.Errorf("store: чтение метки: %w", err)
		}
		l.CreatedAt = time.Unix(created, 0)
		out = append(out, l)
	}
	return out, rows.Err()
}

// GetLabel отдаёт метку по id.
func (s *Store) GetLabel(ctx context.Context, id int64) (Label, error) {
	var l Label
	var created int64
	err := s.read.QueryRowContext(ctx,
		"SELECT id, keyword, name, color, system_key, created_at FROM labels WHERE id = ?", id).
		Scan(&l.ID, &l.Keyword, &l.Name, &l.Color, &l.SystemKey, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Label{}, ErrNotFound
	}
	if err != nil {
		return Label{}, fmt.Errorf("store: метка %d: %w", id, err)
	}
	l.CreatedAt = time.Unix(created, 0)
	return l, nil
}

// EnsureSystemLabel создаёт системную метку или обновляет её ключ.
func (s *Store) EnsureSystemLabel(ctx context.Context, keyword, name, color, systemKey string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO labels(keyword, name, color, system_key, created_at)
VALUES(?, ?, ?, ?, ?)
ON CONFLICT(keyword) DO UPDATE SET system_key = excluded.system_key`,
			keyword, name, color, systemKey, time.Now().Unix())
		if err != nil {
			return fmt.Errorf("store: системная метка: %w", err)
		}
		return nil
	})
}

// RenameSystemLabelKeyword переносит системную метку на новый keyword.
func (s *Store) RenameSystemLabelKeyword(ctx context.Context, systemKey, oldKeyword, newKeyword string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"UPDATE labels SET keyword = ? WHERE system_key = ? AND keyword = ?",
			newKeyword, systemKey, oldKeyword)
		if err != nil {
			return fmt.Errorf("store: keyword системной метки: %w", err)
		}
		return nil
	})
}

// UpdateLabelName меняет отображаемое имя метки.
func (s *Store) UpdateLabelName(ctx context.Context, id int64, name string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE labels SET name = ? WHERE id = ?", name, id)
		if err != nil {
			return fmt.Errorf("store: имя метки: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// UpdateLabelColor меняет цвет метки.
func (s *Store) UpdateLabelColor(ctx context.Context, id int64, color string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE labels SET color = ? WHERE id = ?", color, id)
		if err != nil {
			return fmt.Errorf("store: цвет метки: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// DeleteLabel удаляет метку и её связи с письмами.
func (s *Store) DeleteLabel(ctx context.Context, id int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM labels WHERE id = ?", id); err != nil {
			return fmt.Errorf("store: удаление метки: %w", err)
		}
		return nil
	})
}

// SetMessageLabels заменяет набор меток письма.
func (s *Store) SetMessageLabels(ctx context.Context, messageID int64, labelIDs []int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM message_labels WHERE message_id = ?", messageID); err != nil {
			return fmt.Errorf("store: метки письма: %w", err)
		}
		for _, labelID := range labelIDs {
			if _, err := tx.ExecContext(ctx,
				"INSERT OR IGNORE INTO message_labels(message_id, label_id) VALUES(?, ?)",
				messageID, labelID); err != nil {
				return fmt.Errorf("store: метка письма: %w", err)
			}
		}
		return nil
	})
}

// MessageLabels отдаёт метки одного письма.
func (s *Store) MessageLabels(ctx context.Context, messageID int64) ([]Label, error) {
	rows, err := s.read.QueryContext(ctx, `
SELECT l.id, l.keyword, l.name, l.color, l.system_key, l.created_at
FROM message_labels ml JOIN labels l ON l.id = ml.label_id
WHERE ml.message_id = ? ORDER BY l.name COLLATE NOCASE`, messageID)
	if err != nil {
		return nil, fmt.Errorf("store: метки письма: %w", err)
	}
	defer rows.Close()
	var out []Label
	for rows.Next() {
		var l Label
		var created int64
		if err := rows.Scan(&l.ID, &l.Keyword, &l.Name, &l.Color, &l.SystemKey, &created); err != nil {
			return nil, fmt.Errorf("store: чтение метки письма: %w", err)
		}
		l.CreatedAt = time.Unix(created, 0)
		out = append(out, l)
	}
	return out, rows.Err()
}

// CountMessagesByLabel считает письма с меткой: всего и непрочитанных.
func (s *Store) CountMessagesByLabel(ctx context.Context, labelID int64) (total, unread int, err error) {
	const query = `SELECT COUNT(*), COALESCE(SUM(CASE WHEN m.seen = 0 THEN 1 ELSE 0 END), 0)
FROM message_labels ml JOIN messages m ON m.id = ml.message_id WHERE ml.label_id = ?`
	if err := s.read.QueryRowContext(ctx, query, labelID).Scan(&total, &unread); err != nil {
		return 0, 0, fmt.Errorf("store: счётчик метки: %w", err)
	}
	return total, unread, nil
}

// LabelsForMessages отдаёт метки для набора писем одним запросом.
func (s *Store) LabelsForMessages(ctx context.Context, ids []int64) (map[int64][]Label, error) {
	out := make(map[int64][]Label, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.read.QueryContext(ctx, `
SELECT ml.message_id, l.id, l.keyword, l.name, l.color, l.system_key, l.created_at
FROM message_labels ml JOIN labels l ON l.id = ml.label_id
WHERE ml.message_id IN (`+placeholders+`) ORDER BY ml.message_id, l.name COLLATE NOCASE`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: метки писем: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var messageID int64
		var l Label
		var created int64
		if err := rows.Scan(&messageID, &l.ID, &l.Keyword, &l.Name, &l.Color, &l.SystemKey, &created); err != nil {
			return nil, fmt.Errorf("store: чтение меток писем: %w", err)
		}
		l.CreatedAt = time.Unix(created, 0)
		out[messageID] = append(out[messageID], l)
	}
	return out, rows.Err()
}

// UpdateMessageFlags меняет локальные пометки письма.
func (s *Store) UpdateMessageFlags(ctx context.Context, id int64, seen, flagged *bool) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if seen != nil {
			if _, err := tx.ExecContext(ctx, "UPDATE messages SET seen = ? WHERE id = ?", boolInt(*seen), id); err != nil {
				return fmt.Errorf("store: пометка прочитано: %w", err)
			}
		}
		if flagged != nil {
			if _, err := tx.ExecContext(ctx, "UPDATE messages SET flagged = ? WHERE id = ?", boolInt(*flagged), id); err != nil {
				return fmt.Errorf("store: звёздочка: %w", err)
			}
		}
		return nil
	})
}

// RemoveSystemLabelsForMessage снимает локальные метки состояния черновика
// (pending/error) со всех копий письма с данным Message-ID. Нужно сразу после
// отправки или отмены, не дожидаясь синка.
func (s *Store) RemoveSystemLabelsForMessage(ctx context.Context, accountID int64, messageID string) (int64, error) {
	var removed int64
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
DELETE FROM message_labels
WHERE message_id IN (SELECT id FROM messages WHERE account_id = ? AND message_id = ?)
	AND label_id IN (SELECT id FROM labels WHERE system_key IN ('pending', 'error'))`, accountID, messageID)
		if err != nil {
			return fmt.Errorf("store: снятие меток состояния: %w", err)
		}
		removed, err = res.RowsAffected()
		return err
	})
	if err != nil {
		return 0, err
	}
	return removed, nil
}
