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
//
// Новые группы фильтра (state, flagged_state, attach_state, roles, account_ids)
// складываются через И, внутри группы значения объединяются через ИЛИ.
// Пустая группа означает «без ограничения». Старые поля scope/unread/flagged/
// has_attach/role/account_id оставлены для чтения сохранённых папок и
// переводятся в новые поля через normalized().
type VirtualRules struct {
	State        string   `json:"state,omitempty"`         // "" | read | unread
	FlaggedState string   `json:"flagged_state,omitempty"` // "" | yes | no
	AttachState  string   `json:"attach_state,omitempty"`  // "" | yes | no
	Roles        []string `json:"roles,omitempty"`         // inbox, sent, drafts, archive, junk, trash, other
	AccountIDs   []int64  `json:"account_ids,omitempty"`
	LabelIDs     []int64  `json:"label_ids,omitempty"`
	// Images политика внешних картинок в этой общей папке:
	// "" (как в ящике), "immediate" (сразу) или "on_demand" (по кнопке).
	Images string `json:"images,omitempty"`

	// Старые поля для совместимости с уже сохранёнными папками.
	Scope     string `json:"scope,omitempty"` // inbox, all, any
	Unread    bool   `json:"unread,omitempty"`
	Flagged   bool   `json:"flagged,omitempty"`
	HasAttach bool   `json:"has_attach,omitempty"`
	Text      string `json:"text,omitempty"`
	Role      string `json:"role,omitempty"`
	AccountID int64  `json:"account_id,omitempty"`
	Snoozed   bool   `json:"snoozed,omitempty"`
}

// normalized переводит старые условия в новые группы. Старое «все кроме
// служебных» становится входящими, архивом и другими папками, «входящие» —
// ролью inbox; иначе старые папки после обновления поменяли бы смысл.
func (r VirtualRules) normalized() VirtualRules {
	if r.State == "" && r.Unread {
		r.State = "unread"
	}
	if r.FlaggedState == "" && r.Flagged {
		r.FlaggedState = "yes"
	}
	if r.AttachState == "" && r.HasAttach {
		r.AttachState = "yes"
	}
	if len(r.Roles) == 0 {
		switch {
		case r.Role != "":
			r.Roles = []string{r.Role}
		case r.Scope == "inbox":
			r.Roles = []string{"inbox"}
		case r.Scope == "all":
			r.Roles = []string{"inbox", "archive", "other"}
		}
	}
	if len(r.AccountIDs) == 0 && r.AccountID > 0 {
		r.AccountIDs = []int64{r.AccountID}
	}
	return r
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
	rules = rules.normalized()
	raw, err := json.Marshal(rules)
	if err != nil {
		return 0, fmt.Errorf("store: правила запроса: %w", err)
	}
	var id int64
	err = s.withWrite(ctx, func(tx *sql.Tx) error {
		res, ierr := tx.ExecContext(ctx,
			"INSERT INTO virtual_folders(name, rules, created_at, position) VALUES(?, ?, ?, COALESCE((SELECT MAX(position) FROM virtual_folders), 0) + 1)",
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
		"SELECT id, name, rules, created_at FROM virtual_folders ORDER BY position, id")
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
		v.Rules = v.Rules.normalized()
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
	v.Rules = v.Rules.normalized()
	v.CreatedAt = time.Unix(created, 0)
	return v, nil
}

// UpdateVirtualFolder перезаписывает имя и правила запроса.
func (s *Store) UpdateVirtualFolder(ctx context.Context, id int64, name string, rules VirtualRules) error {
	rules = rules.normalized()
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

// SetVirtualOrder задаёт порядок общих папок (positions с единицы).
func (s *Store) SetVirtualOrder(ctx context.Context, ids []int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		for i, id := range ids {
			if _, err := tx.ExecContext(ctx, "UPDATE virtual_folders SET position = ? WHERE id = ?", i+1, id); err != nil {
				return fmt.Errorf("store: порядок общих папок: %w", err)
			}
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
	conditions, args := virtualConditions(rules)
	if len(conditions) == 0 {
		return " WHERE 1 = 1", args
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

// virtualConditions возвращает условия общей папки без префикса WHERE:
// их использует и список, и поиск в пределах открытого раздела.
func virtualConditions(rules VirtualRules) ([]string, []any) {
	rules = rules.normalized()
	conditions := make([]string, 0, 8)
	args := []any{}
	// Отложенные письма не показываем в общих папках до срока; старое
	// условие snoozed=true оставляет только отложенные.
	if rules.Snoozed {
		conditions = append(conditions, "m.snoozed_until > CAST(strftime('%s','now') AS INTEGER)")
	} else {
		conditions = append(conditions, "(m.snoozed_until = 0 OR m.snoozed_until <= CAST(strftime('%s','now') AS INTEGER))")
	}
	switch rules.State {
	case "read":
		conditions = append(conditions, "m.seen = 1")
	case "unread":
		conditions = append(conditions, "m.seen = 0")
	}
	switch rules.FlaggedState {
	case "yes":
		conditions = append(conditions, "m.flagged = 1")
	case "no":
		conditions = append(conditions, "m.flagged = 0")
	}
	switch rules.AttachState {
	case "yes":
		conditions = append(conditions, "m.has_attach = 1")
	case "no":
		conditions = append(conditions, "m.has_attach = 0")
	}
	if len(rules.Roles) > 0 {
		seen := map[string]bool{}
		roles := make([]string, 0, len(rules.Roles))
		for _, role := range rules.Roles {
			if role == "other" {
				role = ""
			}
			if seen[role] {
				continue
			}
			seen[role] = true
			roles = append(roles, role)
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(roles)), ",")
		conditions = append(conditions, "f.role IN ("+placeholders+")")
		for _, role := range roles {
			args = append(args, role)
		}
	}
	if len(rules.AccountIDs) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(rules.AccountIDs)), ",")
		conditions = append(conditions, "m.account_id IN ("+placeholders+")")
		for _, id := range rules.AccountIDs {
			args = append(args, id)
		}
	}
	if len(rules.LabelIDs) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(rules.LabelIDs)), ",")
		conditions = append(conditions, "EXISTS (SELECT 1 FROM message_labels ml WHERE ml.message_id = m.id AND ml.label_id IN ("+placeholders+"))")
		for _, id := range rules.LabelIDs {
			args = append(args, id)
		}
	}
	if text := strings.TrimSpace(rules.Text); text != "" {
		like := "%" + text + "%"
		conditions = append(conditions, "(m.subject LIKE ? OR m.from_name LIKE ? OR m.from_addr LIKE ? OR m.snippet LIKE ?)")
		args = append(args, like, like, like, like)
	}
	return conditions, args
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
