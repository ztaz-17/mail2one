package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// VirtualRules условия виртуальной папки. Хранятся как JSON.
type VirtualRules struct {
	Scope     string  `json:"scope"` // inbox, all, any
	Unread    bool    `json:"unread"`
	Flagged   bool    `json:"flagged"`
	HasAttach bool    `json:"has_attach"`
	LabelIDs  []int64 `json:"label_ids"`
	Text      string  `json:"text"`
	Role      string  `json:"role"`
	AccountID int64   `json:"account_id"`
	Snoozed   bool    `json:"snoozed"`
}

// VirtualFolder сохранённый запрос.
type VirtualFolder struct {
	ID        int64
	Name      string
	Rules     VirtualRules
	CreatedAt time.Time
}

// CreateVirtualFolder сохраняет запрос.
func (s *Store) CreateVirtualFolder(ctx context.Context, name string, rules VirtualRules) (int64, error) {
	raw, err := json.Marshal(rules)
	if err != nil {
		return 0, fmt.Errorf("store: правила запроса: %w", err)
	}
	var id int64
	err = s.withWrite(ctx, func(tx *sql.Tx) error {
		res, ierr := tx.ExecContext(ctx,
			"INSERT INTO virtual_folders(name, rules, created_at) VALUES(?, ?, ?)",
			name, string(raw), time.Now().Unix())
		if ierr != nil {
			return fmt.Errorf("store: виртуальная папка: %w", ierr)
		}
		id, ierr = res.LastInsertId()
		return ierr
	})
	return id, err
}

// ListVirtualFolders отдаёт сохранённые запросы.
func (s *Store) ListVirtualFolders(ctx context.Context) ([]VirtualFolder, error) {
	rows, err := s.read.QueryContext(ctx,
		"SELECT id, name, rules, created_at FROM virtual_folders ORDER BY name COLLATE NOCASE")
	if err != nil {
		return nil, fmt.Errorf("store: виртуальные папки: %w", err)
	}
	defer rows.Close()
	var out []VirtualFolder
	for rows.Next() {
		var v VirtualFolder
		var raw string
		var created int64
		if err := rows.Scan(&v.ID, &v.Name, &raw, &created); err != nil {
			return nil, fmt.Errorf("store: чтение запроса: %w", err)
		}
		if err := json.Unmarshal([]byte(raw), &v.Rules); err != nil {
			return nil, fmt.Errorf("store: разбор правил запроса: %w", err)
		}
		v.CreatedAt = time.Unix(created, 0)
		out = append(out, v)
	}
	return out, rows.Err()
}

// GetVirtualFolder отдаёт запрос по id.
func (s *Store) GetVirtualFolder(ctx context.Context, id int64) (VirtualFolder, error) {
	var v VirtualFolder
	var raw string
	var created int64
	err := s.read.QueryRowContext(ctx,
		"SELECT id, name, rules, created_at FROM virtual_folders WHERE id = ?", id).
		Scan(&v.ID, &v.Name, &raw, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return VirtualFolder{}, ErrNotFound
	}
	if err != nil {
		return VirtualFolder{}, fmt.Errorf("store: запрос %d: %w", id, err)
	}
	if err := json.Unmarshal([]byte(raw), &v.Rules); err != nil {
		return VirtualFolder{}, fmt.Errorf("store: правила запроса: %w", err)
	}
	v.CreatedAt = time.Unix(created, 0)
	return v, nil
}

// UpdateVirtualFolder перезаписывает имя и правила запроса.
func (s *Store) UpdateVirtualFolder(ctx context.Context, id int64, name string, rules VirtualRules) error {
	raw, err := json.Marshal(rules)
	if err != nil {
		return fmt.Errorf("store: правила запроса: %w", err)
	}
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			"UPDATE virtual_folders SET name = ?, rules = ? WHERE id = ?", name, string(raw), id)
		if err != nil {
			return fmt.Errorf("store: виртуальная папка: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// DeleteVirtualFolder удаляет запрос.
func (s *Store) DeleteVirtualFolder(ctx context.Context, id int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM virtual_folders WHERE id = ?", id); err != nil {
			return fmt.Errorf("store: удаление запроса: %w", err)
		}
		return nil
	})
}

// CountMessagesVirtual считает письма под условия запроса: всего и
// непрочитанных. Оба числа нужны дереву.
func (s *Store) CountMessagesVirtual(ctx context.Context, rules VirtualRules) (total, unread int, err error) {
	where, args := virtualWhere(rules)
	query := "SELECT COUNT(*), COALESCE(SUM(CASE WHEN m.seen = 0 THEN 1 ELSE 0 END), 0) FROM messages m JOIN folders f ON f.id = m.folder_id" + where
	if err := s.read.QueryRowContext(ctx, query, args...).Scan(&total, &unread); err != nil {
		return 0, 0, fmt.Errorf("store: счётчик запроса: %w", err)
	}
	return total, unread, nil
}

func virtualWhere(rules VirtualRules) (string, []any) {
	query := " WHERE 1 = 1"
	args := []any{}
	switch rules.Scope {
	case "inbox":
		query += " AND f.role = 'inbox'"
	case "all":
		query += " AND f.role NOT IN ('junk', 'trash', 'sent', 'drafts')"
	case "any":
		// все папки
	}
	if rules.Snoozed {
		query += " AND m.snoozed_until > CAST(strftime('%s','now') AS INTEGER)"
	} else {
		query += " AND (m.snoozed_until = 0 OR m.snoozed_until <= CAST(strftime('%s','now') AS INTEGER))"
	}
	if rules.Unread {
		query += " AND m.seen = 0"
	}
	if rules.Flagged {
		query += " AND m.flagged = 1"
	}
	if rules.HasAttach {
		query += " AND m.has_attach = 1"
	}
	if rules.Role != "" {
		query += " AND f.role = ?"
		args = append(args, rules.Role)
	}
	if rules.AccountID > 0 {
		query += " AND m.account_id = ?"
		args = append(args, rules.AccountID)
	}
	if len(rules.LabelIDs) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(rules.LabelIDs)), ",")
		query += " AND EXISTS (SELECT 1 FROM message_labels ml WHERE ml.message_id = m.id AND ml.label_id IN (" + placeholders + "))"
		for _, id := range rules.LabelIDs {
			args = append(args, id)
		}
	}
	if text := strings.TrimSpace(rules.Text); text != "" {
		like := "%" + text + "%"
		query += " AND (m.subject LIKE ? OR m.from_name LIKE ? OR m.from_addr LIKE ? OR m.snippet LIKE ?)"
		args = append(args, like, like, like, like)
	}
	return query, args
}

// ListMessagesVirtual выполняет запрос по локальной копии.
func (s *Store) ListMessagesVirtual(ctx context.Context, rules VirtualRules, beforeDate, beforeID int64, limit int) ([]Message, error) {
	where, args := virtualWhere(rules)
	query := messageListSelect + where
	if beforeID > 0 {
		query += paginationCondition("m", beforeDate, beforeID)
		args = append(args, paginationArgs(beforeDate, beforeID)...)
	}
	query += " ORDER BY m.msg_date DESC, m.id DESC LIMIT ?"
	args = append(args, limit)
	return s.queryMessages(ctx, query, args...)
}
