package core

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"mail2one/internal/store"
)

// RuleConditions условия правила (алиас store для границы api).
type RuleConditions = store.RuleConditions

// RuleAction действие правила (алиас store для границы api).
type RuleAction = store.RuleAction

// RuleView правило для интерфейса.
type RuleView struct {
	ID         int64                `json:"id"`
	Name       string               `json:"name"`
	Enabled    bool                 `json:"enabled"`
	AccountID  int64                `json:"account_id"`
	Stop       bool                 `json:"stop"`
	Conditions store.RuleConditions `json:"conditions"`
	Actions    []store.RuleAction   `json:"actions"`
}

// RuleInput данные создания и изменения правила.
type RuleInput struct {
	Name       string
	Enabled    bool
	AccountID  int64
	Stop       bool
	Conditions store.RuleConditions
	Actions    []store.RuleAction
}

// RulePreview предпросмотр правила по локальной копии.
type RulePreview struct {
	Matches int           `json:"matches"`
	Samples []MessageView `json:"samples"`
}

// RuleApplyResult результат прогона правила.
type RuleApplyResult struct {
	Matched int      `json:"matched"`
	Applied int      `json:"applied"`
	Failed  int      `json:"failed"`
	Errors  []string `json:"errors"`
}

// ErrInvalidRule неверное правило.
var ErrInvalidRule = errors.New("core: неверное правило")

const (
	ruleApplyLimit = 50
	ruleAutoLimit  = 20
)

func toRuleView(rule store.Rule) RuleView {
	return RuleView{
		ID: rule.ID, Name: rule.Name, Enabled: rule.Enabled, AccountID: rule.AccountID,
		Stop: rule.Stop, Conditions: rule.Conditions, Actions: rule.Actions,
	}
}

// Rules отдаёт все правила по порядку.
func (s *Service) Rules(ctx context.Context) ([]RuleView, error) {
	list, err := s.st.ListRules(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RuleView, 0, len(list))
	for _, rule := range list {
		out = append(out, toRuleView(rule))
	}
	return out, nil
}

// CreateRule создаёт правило.
func (s *Service) CreateRule(ctx context.Context, in RuleInput) (RuleView, error) {
	if err := s.validateRule(ctx, in); err != nil {
		return RuleView{}, err
	}
	id, err := s.st.CreateRule(ctx, store.Rule{
		Name: in.Name, Enabled: in.Enabled, AccountID: in.AccountID, Stop: in.Stop,
		Conditions: in.Conditions, Actions: in.Actions,
	})
	if err != nil {
		return RuleView{}, err
	}
	_ = s.addJournal(ctx, "rule", in.AccountID, "Создано правило "+in.Name, "")
	rule, err := s.st.GetRule(ctx, id)
	if err != nil {
		return RuleView{}, err
	}
	return toRuleView(rule), nil
}

// UpdateRule перезаписывает правило.
func (s *Service) UpdateRule(ctx context.Context, id int64, in RuleInput) (RuleView, error) {
	if err := s.validateRule(ctx, in); err != nil {
		return RuleView{}, err
	}
	if err := s.st.UpdateRule(ctx, store.Rule{
		ID: id, Name: in.Name, Enabled: in.Enabled, AccountID: in.AccountID, Stop: in.Stop,
		Conditions: in.Conditions, Actions: in.Actions,
	}); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return RuleView{}, ErrNotFound
		}
		return RuleView{}, err
	}
	rule, err := s.st.GetRule(ctx, id)
	if err != nil {
		return RuleView{}, err
	}
	return toRuleView(rule), nil
}

// SetRuleEnabled включает и выключает правило.
func (s *Service) SetRuleEnabled(ctx context.Context, id int64, enabled bool) error {
	if err := s.st.SetRuleEnabled(ctx, id, enabled); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

// DeleteRule удаляет правило.
func (s *Service) DeleteRule(ctx context.Context, id int64) error {
	if err := s.st.DeleteRule(ctx, id); err != nil {
		return err
	}
	_ = s.addJournal(ctx, "rule", 0, "Удалено правило", fmt.Sprintf("id=%d", id))
	return nil
}

// PreviewRule показывает, сколько писем попадёт под правило.
func (s *Service) PreviewRule(ctx context.Context, id int64) (RulePreview, error) {
	rule, err := s.rule(ctx, id)
	if err != nil {
		return RulePreview{}, err
	}
	matches, err := s.st.CountRuleMatches(ctx, rule)
	if err != nil {
		return RulePreview{}, err
	}
	list, err := s.st.ListRuleMatches(ctx, rule, 20)
	if err != nil {
		return RulePreview{}, err
	}
	samples, err := s.attachLabels(ctx, list)
	if err != nil {
		return RulePreview{}, err
	}
	return RulePreview{Matches: matches, Samples: samples}, nil
}

// ApplyRule применяет правило к подходящим письмам.
// Перед массовым прогоном снимается бэкап базы (ADR-017).
func (s *Service) ApplyRule(ctx context.Context, id int64) (RuleApplyResult, error) {
	rule, err := s.rule(ctx, id)
	if err != nil {
		return RuleApplyResult{}, err
	}
	if matches, err := s.st.CountRuleMatches(ctx, rule); err == nil && matches > 0 {
		if _, err := s.Backup(ctx); err != nil {
			s.log.Warn("бэкап перед правилом", "error", err)
		}
	}
	return s.applyRule(ctx, rule, ruleApplyLimit)
}

// ruleHasMailboxActions сообщает, меняет ли правило место письма.
func ruleHasMailboxActions(rule store.Rule) bool {
	for _, action := range rule.Actions {
		if action.Type == "move" || action.Type == "trash" {
			return true
		}
	}
	return false
}

func (s *Service) applyRule(ctx context.Context, rule store.Rule, limit int) (RuleApplyResult, error) {
	messages, err := s.st.ListRuleMatches(ctx, rule, limit)
	if err != nil {
		return RuleApplyResult{}, err
	}
	result := RuleApplyResult{Matched: len(messages)}
	for _, message := range messages {
		if err := s.applyRuleToMessage(ctx, rule, message); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, err.Error())
			_ = s.addJournal(ctx, "rule", message.AccountID,
				"Ошибка правила "+rule.Name, err.Error())
			continue
		}
		if err := s.st.RecordRuleRun(ctx, rule.ID, message.ID); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, err.Error())
			continue
		}
		result.Applied++
	}
	if result.Applied > 0 {
		_ = s.addJournal(ctx, "rule", rule.AccountID,
			fmt.Sprintf("Правило %s применено к %d письмам", rule.Name, result.Applied), "")
	}
	// Применение правила могло изменить счётчики папок.
	for _, message := range messages {
		_ = s.st.RecalcFolderCounts(ctx, message.FolderID)
	}
	return result, nil
}

// applyRuleToMessage выполняет действия в безопасном порядке:
// сначала метки и пометки, перемещение последним.
func (s *Service) applyRuleToMessage(ctx context.Context, rule store.Rule, message store.Message) error {
	var moveFolderID int64
	var moveToTrash bool
	for _, action := range rule.Actions {
		switch action.Type {
		case "label_add":
			if err := s.AddMessageLabels(ctx, message.ID, []int64{action.LabelID}); err != nil {
				return fmt.Errorf("метка: %w", err)
			}
		case "label_remove":
			if err := s.RemoveMessageLabels(ctx, message.ID, []int64{action.LabelID}); err != nil {
				return fmt.Errorf("снятие метки: %w", err)
			}
		case "mark_read":
			if err := s.SetMessageSeen(ctx, message.ID, true); err != nil {
				return fmt.Errorf("прочитано: %w", err)
			}
		case "mark_unread":
			if err := s.SetMessageSeen(ctx, message.ID, false); err != nil {
				return fmt.Errorf("непрочитано: %w", err)
			}
		case "star":
			if err := s.SetMessageFlagged(ctx, message.ID, true); err != nil {
				return fmt.Errorf("звёздочка: %w", err)
			}
		case "unstar":
			if err := s.SetMessageFlagged(ctx, message.ID, false); err != nil {
				return fmt.Errorf("снятие звёздочки: %w", err)
			}
		case "move":
			moveFolderID = action.FolderID
		case "trash":
			moveToTrash = true
		default:
			return fmt.Errorf("неизвестное действие %q", action.Type)
		}
	}
	if moveToTrash {
		trash, err := s.trashFolder(ctx, message.AccountID)
		if err != nil {
			return err
		}
		moveFolderID = trash.ID
	}
	if moveFolderID > 0 {
		if err := s.MoveMessage(ctx, message.ID, moveFolderID); err != nil {
			return fmt.Errorf("перемещение: %w", err)
		}
	}
	return nil
}

// ApplyEnabledRules прогоняет включённые правила после синхронизации.
func (s *Service) ApplyEnabledRules(ctx context.Context) {
	if s.Locked() {
		return
	}
	rules, err := s.st.ListRules(ctx)
	if err != nil {
		s.log.Error("правила", "error", err)
		return
	}
	// Перед автоматическим перемещением писем снимаем один бэкап на проход.
	needsBackup := false
	for _, rule := range rules {
		if !rule.Enabled || !ruleHasMailboxActions(rule) {
			continue
		}
		if matches, err := s.st.CountRuleMatches(ctx, rule); err == nil && matches > 0 {
			needsBackup = true
			break
		}
	}
	if needsBackup {
		if _, err := s.Backup(ctx); err != nil {
			s.log.Warn("бэкап перед правилами", "error", err)
		}
	}
	skip := make(map[int64]bool)
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		messages, err := s.st.ListRuleMatches(ctx, rule, ruleAutoLimit)
		if err != nil {
			s.log.Error("правила", "rule", rule.Name, "error", err)
			continue
		}
		for _, message := range messages {
			if skip[message.ID] {
				continue
			}
			if err := s.applyRuleToMessage(ctx, rule, message); err != nil {
				_ = s.addJournal(ctx, "rule", message.AccountID,
					"Ошибка правила "+rule.Name, err.Error())
				continue
			}
			_ = s.st.RecordRuleRun(ctx, rule.ID, message.ID)
			if rule.Stop {
				skip[message.ID] = true
			}
		}
	}
}

func (s *Service) rule(ctx context.Context, id int64) (store.Rule, error) {
	rule, err := s.st.GetRule(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.Rule{}, ErrNotFound
		}
		return store.Rule{}, err
	}
	return rule, nil
}

func (s *Service) validateRule(ctx context.Context, in RuleInput) error {
	if strings.TrimSpace(in.Name) == "" {
		return fmt.Errorf("%w: пустое имя", ErrInvalidRule)
	}
	if len([]rune(in.Name)) > 64 {
		return fmt.Errorf("%w: имя слишком длинное", ErrInvalidRule)
	}
	if in.AccountID > 0 {
		if _, err := s.st.GetAccount(ctx, in.AccountID); err != nil {
			return fmt.Errorf("%w: ящик не найден", ErrInvalidRule)
		}
	}
	if len(in.Actions) == 0 {
		return fmt.Errorf("%w: нет действий", ErrInvalidRule)
	}
	if len(in.Actions) > 10 {
		return fmt.Errorf("%w: слишком много действий", ErrInvalidRule)
	}
	for _, action := range in.Actions {
		switch action.Type {
		case "label_add", "label_remove":
			if action.LabelID <= 0 {
				return fmt.Errorf("%w: не выбрана метка", ErrInvalidRule)
			}
			if _, err := s.st.GetLabel(ctx, action.LabelID); err != nil {
				return fmt.Errorf("%w: метка не найдена", ErrInvalidRule)
			}
		case "move":
			if action.FolderID <= 0 {
				return fmt.Errorf("%w: не выбрана папка", ErrInvalidRule)
			}
			if _, err := s.st.GetFolder(ctx, action.FolderID); err != nil {
				return fmt.Errorf("%w: папка не найдена", ErrInvalidRule)
			}
		case "trash", "mark_read", "mark_unread", "star", "unstar":
		default:
			return fmt.Errorf("%w: неизвестное действие %q", ErrInvalidRule, action.Type)
		}
	}
	return nil
}
