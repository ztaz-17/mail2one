package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// MailTemplate шаблон письма.
type MailTemplate struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// ErrInvalidTemplate неверные данные шаблона.
var ErrInvalidTemplate = errors.New("core: неверный шаблон")

const metaTemplates = "mail_templates"

// Templates отдаёт сохранённые шаблоны писем.
func (s *Service) Templates(ctx context.Context) ([]MailTemplate, error) {
	raw, ok, err := s.st.GetMeta(ctx, metaTemplates)
	if err != nil {
		return nil, err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return []MailTemplate{}, nil
	}
	var list []MailTemplate
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, fmt.Errorf("core: шаблоны: %w", err)
	}
	if list == nil {
		list = []MailTemplate{}
	}
	return list, nil
}

// SaveTemplates проверяет и сохраняет весь список шаблонов.
func (s *Service) SaveTemplates(ctx context.Context, list []MailTemplate) ([]MailTemplate, error) {
	if len(list) > 50 {
		return nil, fmt.Errorf("%w: слишком много шаблонов", ErrInvalidTemplate)
	}
	out := make([]MailTemplate, 0, len(list))
	used := make(map[string]bool, len(list))
	for _, item := range list {
		item.Title = strings.TrimSpace(item.Title)
		item.Body = strings.TrimSpace(strings.ReplaceAll(item.Body, "\r\n", "\n"))
		if item.Title == "" {
			return nil, fmt.Errorf("%w: пустое название", ErrInvalidTemplate)
		}
		if item.Body == "" {
			return nil, fmt.Errorf("%w: пустой текст шаблона", ErrInvalidTemplate)
		}
		if len([]rune(item.Title)) > 120 {
			return nil, fmt.Errorf("%w: название слишком длинное", ErrInvalidTemplate)
		}
		if len([]rune(item.Body)) > 8000 {
			return nil, fmt.Errorf("%w: шаблон слишком длинный", ErrInvalidTemplate)
		}
		item.ID = sanitizeSignatureID(item.ID)
		if item.ID == "" || used[item.ID] {
			for {
				item.ID = newTemplateID()
				if !used[item.ID] {
					break
				}
			}
		}
		used[item.ID] = true
		out = append(out, item)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("core: шаблоны: %w", err)
	}
	if err := s.st.SetMeta(ctx, metaTemplates, string(raw)); err != nil {
		return nil, err
	}
	return out, nil
}

func newTemplateID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "tpl-fallback"
	}
	return "tpl-" + hex.EncodeToString(buf)
}
