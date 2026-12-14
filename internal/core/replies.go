package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"mail2one/internal/store"
)

// ReplyReminderConfig настройки напоминания о неответе.
type ReplyReminderConfig struct {
	Enabled bool `json:"enabled"`
	Days    int  `json:"days"`
}

// ReminderView напоминание о письме без ответа.
type ReminderView struct {
	ID         int64     `json:"id"`
	MessageID  string    `json:"message_id"`
	AccountID  int64     `json:"account_id"`
	Recipients string    `json:"recipients"`
	Subject    string    `json:"subject"`
	SentAt     time.Time `json:"sent_at"`
	Days       int       `json:"days"`
	Reminded   bool      `json:"reminded"`
}

// ErrInvalidReminder неверные настройки напоминания.
var ErrInvalidReminder = errors.New("core: неверные настройки напоминания")

const metaReplyReminder = "reply_reminder"

// ReplyReminder отдаёт настройки напоминания о неответе.
func (s *Service) ReplyReminder(ctx context.Context) (ReplyReminderConfig, error) {
	raw, ok, err := s.st.GetMeta(ctx, metaReplyReminder)
	if err != nil {
		return ReplyReminderConfig{}, err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return ReplyReminderConfig{Days: 3}, nil
	}
	var cfg ReplyReminderConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return ReplyReminderConfig{}, fmt.Errorf("core: напоминание: %w", err)
	}
	if cfg.Days <= 0 {
		cfg.Days = 3
	}
	return cfg, nil
}

// SaveReplyReminder сохраняет настройки напоминания.
func (s *Service) SaveReplyReminder(ctx context.Context, cfg ReplyReminderConfig) (ReplyReminderConfig, error) {
	if cfg.Days < 1 || cfg.Days > 30 {
		return ReplyReminderConfig{}, fmt.Errorf("%w: срок от 1 до 30 дней", ErrInvalidReminder)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return ReplyReminderConfig{}, fmt.Errorf("core: напоминание: %w", err)
	}
	if err := s.st.SetMeta(ctx, metaReplyReminder, string(raw)); err != nil {
		return ReplyReminderConfig{}, err
	}
	return cfg, nil
}

// Reminders отдаёт письма, на которые нет ответа дольше срока.
func (s *Service) Reminders(ctx context.Context) ([]ReminderView, error) {
	cfg, err := s.ReplyReminder(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return []ReminderView{}, nil
	}
	list, err := s.st.ListAwaitingReplies(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]ReminderView, 0, len(list))
	for _, item := range list {
		if now.Sub(item.SentAt) < time.Duration(cfg.Days)*24*time.Hour {
			continue
		}
		out = append(out, ReminderView{
			ID: item.ID, MessageID: item.MessageID, AccountID: item.AccountID,
			Recipients: item.Recipients, Subject: item.Subject, SentAt: item.SentAt,
			Days: int(now.Sub(item.SentAt).Hours() / 24), Reminded: !item.RemindedAt.IsZero(),
		})
	}
	return out, nil
}

// DismissReminder отмечает напоминание показанным.
func (s *Service) DismissReminder(ctx context.Context, id int64) error {
	return s.st.MarkAwaitingReminded(ctx, id, time.Now())
}

// trackAwaitingReply запоминает отправленное письмо для напоминания.
func (s *Service) trackAwaitingReply(ctx context.Context, accountID int64, draft store.Draft) {
	cfg, err := s.ReplyReminder(ctx)
	if err != nil || !cfg.Enabled {
		return
	}
	recipients := splitAddresses(draft.ToAddrs)
	recipients = append(recipients, splitAddresses(draft.CcAddrs)...)
	filtered := recipients[:0]
	for _, recipient := range recipients {
		if recipient != "" {
			filtered = append(filtered, strings.ToLower(recipient))
		}
	}
	if len(filtered) == 0 {
		return
	}
	item := store.AwaitingReply{
		MessageID: draft.MessageID, AccountID: accountID,
		Recipients: strings.Join(filtered, ", "), Subject: draft.Subject,
		ThreadKey: normalizeThreadKey(draft.Subject), SentAt: time.Now(),
	}
	if err := s.st.UpsertAwaitingReply(ctx, item); err != nil {
		s.log.Warn("напоминание о неответе", "error", err)
	}
}

// resolveAwaitingReplies снимает напоминания, когда пришёл ответ.
func (s *Service) resolveAwaitingReplies(ctx context.Context) {
	list, err := s.st.ListAwaitingReplies(ctx)
	if err != nil {
		s.log.Warn("напоминания: список", "error", err)
		return
	}
	for _, item := range list {
		recipients := splitAddresses(item.Recipients)
		candidates, err := s.st.AwaitingCandidates(ctx, recipients, item.SentAt)
		if err != nil {
			s.log.Warn("напоминания: письма", "error", err)
			continue
		}
		for _, candidate := range candidates {
			if normalizeThreadKey(candidate.Subject) == item.ThreadKey {
				_ = s.st.MarkAwaitingReplied(ctx, item.ID, time.Now())
				break
			}
		}
	}
}

// normalizeThreadKey приводит тему к виду без Re/Fwd/Ответ/Пересл.
func normalizeThreadKey(subject string) string {
	value := strings.ToLower(strings.TrimSpace(subject))
	for {
		previous := value
		for _, prefix := range []string{"re", "fwd", "fw", "ответ", "пересл"} {
			if strings.HasPrefix(value, prefix) {
				rest := strings.TrimSpace(value[len(prefix):])
				if strings.HasPrefix(rest, "[") {
					if end := strings.Index(rest, "]"); end > 0 {
						rest = strings.TrimSpace(rest[end+1:])
					}
				}
				if strings.HasPrefix(rest, ":") {
					rest = strings.TrimSpace(rest[1:])
				} else {
					rest = ""
				}
				if rest != "" {
					value = rest
				}
			}
		}
		if value == previous {
			break
		}
	}
	return strings.Join(strings.Fields(value), " ")
}
