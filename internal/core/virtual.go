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

// VirtualFolderView виртуальная папка для интерфейса.
type VirtualFolderView struct {
	ID       string       `json:"id"`
	Name     string       `json:"name,omitempty"`
	TitleKey string       `json:"title_key,omitempty"`
	Builtin  bool         `json:"builtin"`
	Rules    VirtualRules `json:"rules"`
	Count    int          `json:"count"`
}

const customPrefix = "custom:"

func builtinVirtuals() []VirtualFolderView {
	return []VirtualFolderView{
		{
			ID: "all", TitleKey: "virtual.all", Builtin: true,
			Rules: VirtualRules{Scope: "inbox"},
		},
		{
			ID: "unread", TitleKey: "virtual.unread", Builtin: true,
			Rules: VirtualRules{Scope: "all", Unread: true},
		},
		{
			ID: "attachments", TitleKey: "virtual.attachments", Builtin: true,
			Rules: VirtualRules{Scope: "all", HasAttach: true},
		},
	}
}

// VirtualFolders отдаёт встроенные и сохранённые запросы.
func (s *Service) VirtualFolders(ctx context.Context) ([]VirtualFolderView, error) {
	out := builtinVirtuals()
	for i := range out {
		if count, err := s.st.CountMessagesVirtual(ctx, out[i].Rules); err == nil {
			out[i].Count = count
		}
	}
	saved, err := s.st.ListVirtualFolders(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range saved {
		view := VirtualFolderView{
			ID:      customPrefix + strconv.FormatInt(item.ID, 10),
			Name:    item.Name,
			Builtin: false,
			Rules:   item.Rules,
		}
		if count, err := s.st.CountMessagesVirtual(ctx, item.Rules); err == nil {
			view.Count = count
		}
		out = append(out, view)
	}
	return out, nil
}

// VirtualMessages отдаёт письма по условиям виртуальной папки.
func (s *Service) VirtualMessages(ctx context.Context, id string, beforeID int64, limit int) ([]MessageView, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rules, err := s.virtualRules(ctx, id)
	if err != nil {
		return nil, err
	}
	list, err := s.st.ListMessagesVirtual(ctx, rules, beforeID, limit)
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
	for _, item := range builtinVirtuals() {
		if item.ID == id {
			return item.Rules, nil
		}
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
	if len([]rune(rules.Text)) > 120 {
		return fmt.Errorf("%w: слишком длинный текст", ErrInvalidQuery)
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
