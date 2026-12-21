package core

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"mail2one/internal/store"
)

// VirtualRules условия виртуальной папки.
type VirtualRules = store.VirtualRules

// Ошибки виртуальных папок.
var (
	ErrInvalidQuery = errors.New("core: неверные условия запроса")
	ErrBuiltinQuery = errors.New("core: встроенную папку удалить нельзя")
)

// VirtualFolderView общая папка для интерфейса.
type VirtualFolderView struct {
	ID     string       `json:"id"`
	Name   string       `json:"name,omitempty"`
	Rules  VirtualRules `json:"rules"`
	Count  int          `json:"count"`
	Unread int          `json:"unread"`
}

const customPrefix = "custom:"

// VirtualFolders отдаёт сохранённые общие папки.
func (s *Service) VirtualFolders(ctx context.Context) ([]VirtualFolderView, error) {
	out := []VirtualFolderView{}
	saved, err := s.st.ListVirtualFolders(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range saved {
		view := VirtualFolderView{
			ID:    customPrefix + strconv.FormatInt(item.ID, 10),
			Name:  item.Name,
			Rules: item.Rules,
		}
		if total, unread, err := s.st.CountMessagesVirtual(ctx, item.Rules); err == nil {
			view.Count = total
			view.Unread = unread
		}
		out = append(out, view)
	}
	return out, nil
}

// VirtualMessages отдаёт письма по условиям виртуальной папки.
func (s *Service) VirtualMessages(ctx context.Context, id string, beforeDate, beforeID int64, limit int) ([]MessageView, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rules, err := s.virtualRules(ctx, id)
	if err != nil {
		return nil, err
	}
	list, err := s.st.ListMessagesVirtual(ctx, rules, beforeDate, beforeID, limit)
	if err != nil {
		return nil, err
	}
	return s.attachLabels(ctx, list)
}

func (s *Service) virtualRules(ctx context.Context, id string) (VirtualRules, error) {
	if strings.HasPrefix(id, customPrefix) {
		raw := strings.TrimPrefix(id, customPrefix)
		number, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return VirtualRules{}, ErrNotFound
		}
		item, err := s.st.GetVirtualFolder(ctx, number)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return VirtualRules{}, ErrNotFound
			}
			return VirtualRules{}, err
		}
		return item.Rules, nil
	}
	return VirtualRules{}, ErrNotFound
}

// CreateVirtualFolder сохраняет пользовательский запрос.
func (s *Service) CreateVirtualFolder(ctx context.Context, name string, rules VirtualRules) (VirtualFolderView, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return VirtualFolderView{}, fmt.Errorf("%w: пустое имя", ErrInvalidQuery)
	}
	if len([]rune(name)) > 64 {
		return VirtualFolderView{}, fmt.Errorf("%w: имя слишком длинное", ErrInvalidQuery)
	}
	if err := s.validateVirtualRules(ctx, rules); err != nil {
		return VirtualFolderView{}, err
	}
	id, err := s.st.CreateVirtualFolder(ctx, name, rules)
	if err != nil {
		return VirtualFolderView{}, err
	}
	_ = s.addJournal(ctx, "action", 0, "Создана виртуальная папка "+name, "")
	return VirtualFolderView{
		ID: customPrefix + strconv.FormatInt(id, 10), Name: name, Rules: rules,
	}, nil
}

func (s *Service) validateVirtualRules(ctx context.Context, rules VirtualRules) error {
	switch rules.Scope {
	case "", "inbox", "all", "any":
	default:
		return fmt.Errorf("%w: неизвестная область", ErrInvalidQuery)
	}
	switch rules.Role {
	case "", "inbox", "sent", "drafts", "archive", "junk", "trash":
	default:
		return fmt.Errorf("%w: неизвестная роль папки", ErrInvalidQuery)
	}
	switch rules.State {
	case "", "read", "unread":
	default:
		return fmt.Errorf("%w: неизвестное условие прочитанности", ErrInvalidQuery)
	}
	switch rules.FlaggedState {
	case "", "yes", "no":
	default:
		return fmt.Errorf("%w: неизвестное условие звёздочки", ErrInvalidQuery)
	}
	switch rules.AttachState {
	case "", "yes", "no":
	default:
		return fmt.Errorf("%w: неизвестное условие вложений", ErrInvalidQuery)
	}
	switch rules.Images {
	case "", "immediate", "on_demand":
	default:
		return fmt.Errorf("%w: неизвестная политика картинок", ErrInvalidQuery)
	}
	for _, role := range rules.Roles {
		switch role {
		case "inbox", "sent", "drafts", "archive", "junk", "trash", "other":
		default:
			return fmt.Errorf("%w: неизвестная системная папка", ErrInvalidQuery)
		}
	}
	if len([]rune(rules.Text)) > 120 {
		return fmt.Errorf("%w: слишком длинный текст", ErrInvalidQuery)
	}
	for _, accountID := range rules.AccountIDs {
		if accountID <= 0 {
			return fmt.Errorf("%w: неверный ящик", ErrInvalidQuery)
		}
		if _, err := s.st.GetAccount(ctx, accountID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return fmt.Errorf("%w: ящик не найден", ErrInvalidQuery)
			}
			return err
		}
	}
	for _, labelID := range rules.LabelIDs {
		if _, err := s.st.GetLabel(ctx, labelID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return fmt.Errorf("%w: метка не найдена", ErrInvalidQuery)
			}
			return err
		}
	}
	return nil
}

// ReorderVirtualFolders задаёт порядок общих папок. Нужен полный список:
// иначе потерянные папки остались бы с прежними позициями и перемешались.
func (s *Service) ReorderVirtualFolders(ctx context.Context, ids []string) error {
	existing, err := s.st.ListVirtualFolders(ctx)
	if err != nil {
		return err
	}
	if len(ids) != len(existing) {
		return fmt.Errorf("%w: неполный порядок общих папок", ErrInvalidQuery)
	}
	known := make(map[int64]bool, len(existing))
	for _, item := range existing {
		known[item.ID] = true
	}
	order := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, raw := range ids {
		if !strings.HasPrefix(raw, customPrefix) {
			return fmt.Errorf("%w: неизвестная общая папка", ErrInvalidQuery)
		}
		number, err := strconv.ParseInt(strings.TrimPrefix(raw, customPrefix), 10, 64)
		if err != nil || !known[number] || seen[number] {
			return fmt.Errorf("%w: неизвестная общая папка", ErrInvalidQuery)
		}
		seen[number] = true
		order = append(order, number)
	}
	if err := s.st.SetVirtualOrder(ctx, order); err != nil {
		return err
	}
	_ = s.addJournal(ctx, "action", 0, "Изменён порядок общих папок", "")
	return nil
}

// UpdateVirtualFolder меняет пользовательский запрос.
func (s *Service) UpdateVirtualFolder(ctx context.Context, id, name string, rules VirtualRules) (VirtualFolderView, error) {
	if !strings.HasPrefix(id, customPrefix) {
		return VirtualFolderView{}, ErrBuiltinQuery
	}
	number, err := strconv.ParseInt(strings.TrimPrefix(id, customPrefix), 10, 64)
	if err != nil {
		return VirtualFolderView{}, ErrNotFound
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return VirtualFolderView{}, fmt.Errorf("%w: пустое имя", ErrInvalidQuery)
	}
	if len([]rune(name)) > 64 {
		return VirtualFolderView{}, fmt.Errorf("%w: имя слишком длинное", ErrInvalidQuery)
	}
	if err := s.validateVirtualRules(ctx, rules); err != nil {
		return VirtualFolderView{}, err
	}
	if err := s.st.UpdateVirtualFolder(ctx, number, name, rules); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return VirtualFolderView{}, ErrNotFound
		}
		return VirtualFolderView{}, err
	}
	_ = s.addJournal(ctx, "action", 0, "Изменена виртуальная папка "+name, "")
	return VirtualFolderView{ID: id, Name: name, Rules: rules}, nil
}

// DeleteVirtualFolder удаляет пользовательский запрос.
func (s *Service) DeleteVirtualFolder(ctx context.Context, id string) error {
	if !strings.HasPrefix(id, customPrefix) {
		return ErrBuiltinQuery
	}
	number, err := strconv.ParseInt(strings.TrimPrefix(id, customPrefix), 10, 64)
	if err != nil {
		return ErrNotFound
	}
	if err := s.st.DeleteVirtualFolder(ctx, number); err != nil {
		return err
	}
	_ = s.addJournal(ctx, "action", 0, "Удалена виртуальная папка", id)
	return nil
}
