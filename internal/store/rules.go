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

// RuleConditions условия правила. Пустое поле не участвует в отборе.
type RuleConditions struct {
	From      string `json:"from"`
	Subject   string `json:"subject"`
	Text      string `json:"text"`
	HasAttach *bool  `json:"has_attach,omitempty"`
}

// RuleAction действие правила.
type RuleAction struct {
	Type     string `json:"type"` // label_add, label_remove, move, trash, mark_read, mark_unread, star, unstar
	LabelID  int64  `json:"label_id,omitempty"`
	FolderID int64  `json:"folder_id,omitempty"`
}

// Rule правило обработки писем.
type Rule struct {
	ID         int64
	Name       string
	Enabled    bool
	AccountID  int64 // 0 = все ящики
	Stop       bool
	Conditions RuleConditions
	Actions    []RuleAction
	CreatedAt  time.Time
}

// CreateRule сохраняет правило.
func (s *Store) CreateRule(ctx context.Context, rule Rule) (int64, error) {
	conds, err := json.Marshal(rule.Conditions)
	if err != nil {
		return 0, fmt.Errorf("store: условия правила: %w", err)
	}
	actions, err := json.Marshal(rule.Actions)
	if err != nil {
		return 0, fmt.Errorf("store: действия правила: %w", err)
	}
	var id int64
	err = s.withWrite(ctx, func(tx *sql.Tx) error {
		res, ierr := tx.ExecContext(ctx, `
INSERT INTO rules(name, enabled, account_id, stop, conditions, actions, created_at, position)
VALUES(?, ?, ?, ?, ?, ?, ?, COALESCE((SELECT MAX(position) FROM rules), 0) + 1)`,
			rule.Name, boolInt(rule.Enabled), rule.AccountID, boolInt(rule.Stop),
			string(conds), string(actions), time.Now().Unix())
		if ierr != nil {
			return fmt.Errorf("store: правило: %w", ierr)
		}
		id, ierr = res.LastInsertId()
		return ierr
	})
	return id, err
}

// ListRules отдаёт правила по порядку создания.
func (s *Store) ListRules(ctx context.Context) ([]Rule, error) {
	rows, err := s.read.QueryContext(ctx,
		"SELECT id, name, enabled, account_id, stop, conditions, actions, created_at FROM rules ORDER BY position, id")
	if err != nil {
		return nil, fmt.Errorf("store: правила: %w", err)
	}
	defer rows.Close()
	var out []Rule
	for rows.Next() {
		rule, err := scanRule(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, rule)
	}
	return out, rows.Err()
}

// GetRule отдаёт правило по id.
func (s *Store) GetRule(ctx context.Context, id int64) (Rule, error) {
	row := s.read.QueryRowContext(ctx,
		"SELECT id, name, enabled, account_id, stop, conditions, actions, created_at FROM rules WHERE id = ?", id)
	var (
		rule    Rule
		enabled int
		stop    int
		conds   string
		actions string
		created int64
	)
	err := row.Scan(&rule.ID, &rule.Name, &enabled, &rule.AccountID, &stop, &conds, &actions, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Rule{}, ErrNotFound
	}
	if err != nil {
		return Rule{}, fmt.Errorf("store: правило %d: %w", id, err)
	}
	rule.Enabled = enabled != 0
	rule.Stop = stop != 0
	rule.CreatedAt = time.Unix(created, 0)
	if err := json.Unmarshal([]byte(conds), &rule.Conditions); err != nil {
		return Rule{}, err
	}
	if err := json.Unmarshal([]byte(actions), &rule.Actions); err != nil {
		return Rule{}, err
	}
	return rule, nil
}

// UpdateRule перезаписывает правило целиком.
func (s *Store) UpdateRule(ctx context.Context, rule Rule) error {
	conds, err := json.Marshal(rule.Conditions)
	if err != nil {
		return fmt.Errorf("store: условия правила: %w", err)
	}
	actions, err := json.Marshal(rule.Actions)
	if err != nil {
		return fmt.Errorf("store: действия правила: %w", err)
	}
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
UPDATE rules SET name = ?, enabled = ?, account_id = ?, stop = ?, conditions = ?, actions = ?
WHERE id = ?`,
			rule.Name, boolInt(rule.Enabled), rule.AccountID, boolInt(rule.Stop),
			string(conds), string(actions), rule.ID)
		if err != nil {
			return fmt.Errorf("store: правило: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// SetRuleEnabled включает и выключает правило.
func (s *Store) SetRuleEnabled(ctx context.Context, id int64, enabled bool) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE rules SET enabled = ? WHERE id = ?", boolInt(enabled), id)
		if err != nil {
			return fmt.Errorf("store: правило: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// DeleteRule удаляет правило и историю его прогонов.
func (s *Store) DeleteRule(ctx context.Context, id int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM rules WHERE id = ?", id); err != nil {
			return fmt.Errorf("store: удаление правила: %w", err)
		}
		return nil
	})
}

// CountRuleMatches считает письма под правило, ещё не обработанные им.
func (s *Store) CountRuleMatches(ctx context.Context, rule Rule) (int, error) {
	where, args := ruleMatchWhere(rule, true)
	query := "SELECT COUNT(*) FROM messages m JOIN folders f ON f.id = m.folder_id" + where
	var count int
	if err := s.read.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: счётчик правила: %w", err)
	}
	return count, nil
}

// ListRuleMatches отдаёт письма под правило.
func (s *Store) ListRuleMatches(ctx context.Context, rule Rule, limit int) ([]Message, error) {
	where, args := ruleMatchWhere(rule, true)
	query := messageListSelect + where + " ORDER BY m.msg_date DESC, m.id DESC LIMIT ?"
	args = append(args, limit)
	return s.queryMessages(ctx, query, args...)
}

// RecordRuleRun фиксирует, что правило уже обработало письмо.
func (s *Store) RecordRuleRun(ctx context.Context, ruleID, messageID int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO rule_runs(rule_id, message_id, applied_at) VALUES(?, ?, ?)
ON CONFLICT(rule_id, message_id) DO NOTHING`,
			ruleID, messageID, time.Now().Unix()); err != nil {
			return fmt.Errorf("store: прогон правила: %w", err)
		}
		return nil
	})
}

func ruleMatchWhere(rule Rule, excludeApplied bool) (string, []any) {
	query := " WHERE 1 = 1"
	args := []any{}
	if rule.AccountID > 0 {
		query += " AND m.account_id = ?"
		args = append(args, rule.AccountID)
	}
	conds := rule.Conditions
	if from := strings.TrimSpace(conds.From); from != "" {
		like := "%" + from + "%"
		query += " AND (m.from_name LIKE ? OR m.from_addr LIKE ?)"
		args = append(args, like, like)
	}
	if subject := strings.TrimSpace(conds.Subject); subject != "" {
		query += " AND m.subject LIKE ?"
		args = append(args, "%"+subject+"%")
	}
	if text := strings.TrimSpace(conds.Text); text != "" {
		like := "%" + text + "%"
		query += " AND (m.subject LIKE ? OR m.from_name LIKE ? OR m.snippet LIKE ?)"
		args = append(args, like, like, like)
	}
	if conds.HasAttach != nil {
		if *conds.HasAttach {
			query += " AND m.has_attach = 1"
		} else {
			query += " AND m.has_attach = 0"
		}
	}
	if excludeApplied {
		query += " AND NOT EXISTS (SELECT 1 FROM rule_runs rr WHERE rr.rule_id = ? AND rr.message_id = m.id)"
		args = append(args, rule.ID)
	}
	return query, args
}

func scanRule(scan func(...any) error) (Rule, error) {
	var (
		rule    Rule
		enabled int
		stop    int
		conds   string
		actions string
		created int64
	)
	if err := scan(&rule.ID, &rule.Name, &enabled, &rule.AccountID, &stop, &conds, &actions, &created); err != nil {
		return Rule{}, fmt.Errorf("store: чтение правила: %w", err)
	}
	rule.Enabled = enabled != 0
	rule.Stop = stop != 0
	rule.CreatedAt = time.Unix(created, 0)
	if err := json.Unmarshal([]byte(conds), &rule.Conditions); err != nil {
		return Rule{}, fmt.Errorf("store: условия правила: %w", err)
	}
	if err := json.Unmarshal([]byte(actions), &rule.Actions); err != nil {
		return Rule{}, fmt.Errorf("store: действия правила: %w", err)
	}
	return rule, nil
}

// ReorderRules задаёт порядок правил по списку id.
func (s *Store) ReorderRules(ctx context.Context, ids []int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		for index, id := range ids {
			result, err := tx.ExecContext(ctx, "UPDATE rules SET position = ? WHERE id = ?", index+1, id)
			if err != nil {
				return fmt.Errorf("store: порядок правил: %w", err)
			}
			if affected, _ := result.RowsAffected(); affected == 0 {
				return ErrNotFound
			}
		}
		return nil
	})
}
