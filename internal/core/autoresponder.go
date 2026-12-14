package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	netmail "net/mail"
	"strings"
	"time"

	"github.com/emersion/go-message/mail"

	"mail2one/internal/messages"
	"mail2one/internal/store"
)

// AutoresponderConfig настройки автоответчика.
type AutoresponderConfig struct {
	Enabled   bool   `json:"enabled"`
	AccountID int64  `json:"account_id"`
	Subject   string `json:"subject"`
	Body      string `json:"body"`
	StartAt   int64  `json:"start_at"`
	EndAt     int64  `json:"end_at"`
	Since     int64  `json:"since"`
}

// ErrInvalidAutoresponder неверные настройки автоответчика.
var ErrInvalidAutoresponder = errors.New("core: неверные настройки автоответчика")

const metaAutoresponder = "autoresponder"

// Autoresponder отдаёт настройки автоответчика.
func (s *Service) Autoresponder(ctx context.Context) (AutoresponderConfig, error) {
	raw, ok, err := s.st.GetMeta(ctx, metaAutoresponder)
	if err != nil {
		return AutoresponderConfig{}, err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return AutoresponderConfig{}, nil
	}
	var cfg AutoresponderConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return AutoresponderConfig{}, fmt.Errorf("core: автоответчик: %w", err)
	}
	return cfg, nil
}

// SaveAutoresponder проверяет и сохраняет настройки автоответчика.
func (s *Service) SaveAutoresponder(ctx context.Context, cfg AutoresponderConfig) (AutoresponderConfig, error) {
	old, err := s.Autoresponder(ctx)
	if err != nil {
		return AutoresponderConfig{}, err
	}
	cfg.Subject = strings.TrimSpace(strings.ReplaceAll(cfg.Subject, "\r\n", "\n"))
	cfg.Body = strings.TrimSpace(strings.ReplaceAll(cfg.Body, "\r\n", "\n"))
	if cfg.Enabled {
		if cfg.Subject == "" {
			cfg.Subject = "Автоответ"
		}
		if cfg.Body == "" {
			return AutoresponderConfig{}, fmt.Errorf("%w: пустой текст автоответа", ErrInvalidAutoresponder)
		}
		if len([]rune(cfg.Subject)) > 200 {
			return AutoresponderConfig{}, fmt.Errorf("%w: тема слишком длинная", ErrInvalidAutoresponder)
		}
		if len([]rune(cfg.Body)) > 8000 {
			return AutoresponderConfig{}, fmt.Errorf("%w: текст слишком длинный", ErrInvalidAutoresponder)
		}
		if cfg.AccountID != 0 {
			if _, err := s.st.GetAccount(ctx, cfg.AccountID); err != nil {
				return AutoresponderConfig{}, fmt.Errorf("%w: ящик не найден", ErrInvalidAutoresponder)
			}
		}
		if cfg.StartAt < 0 || cfg.EndAt < 0 {
			return AutoresponderConfig{}, fmt.Errorf("%w: неверное время", ErrInvalidAutoresponder)
		}
		if cfg.StartAt > 0 && cfg.EndAt > 0 && cfg.EndAt <= cfg.StartAt {
			return AutoresponderConfig{}, fmt.Errorf("%w: конец раньше начала", ErrInvalidAutoresponder)
		}
		// Старые письма не получают автоответ: при включении или смене
		// текста/ящика отсчёт начинается заново.
		if !old.Enabled || old.AccountID != cfg.AccountID || old.Subject != cfg.Subject || old.Body != cfg.Body || old.Since == 0 {
			cfg.Since = time.Now().Unix()
		} else {
			cfg.Since = old.Since
		}
	} else {
		cfg.Since = 0
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return AutoresponderConfig{}, fmt.Errorf("core: автоответчик: %w", err)
	}
	if err := s.st.SetMeta(ctx, metaAutoresponder, string(raw)); err != nil {
		return AutoresponderConfig{}, err
	}
	return cfg, nil
}

// processAutoresponder отвечает на новые письма входящих по настройкам.
func (s *Service) processAutoresponder(ctx context.Context) {
	cfg, err := s.Autoresponder(ctx)
	if err != nil {
		s.log.Error("автоответчик", "error", err)
		return
	}
	if !cfg.Enabled || cfg.Since <= 0 {
		return
	}
	now := time.Now().Unix()
	if cfg.StartAt > 0 && now < cfg.StartAt {
		return
	}
	if cfg.EndAt > 0 && now > cfg.EndAt {
		return
	}
	accounts, err := s.st.ListAccounts(ctx)
	if err != nil {
		s.log.Error("автоответчик: ящики", "error", err)
		return
	}
	for _, account := range accounts {
		if !account.Enabled || (cfg.AccountID != 0 && account.ID != cfg.AccountID) {
			continue
		}
		// Не отвечаем только самому себе; письма с других наших ящиков
		// получают автоответ, как обычные внешние.
		own := map[string]bool{strings.ToLower(strings.TrimSpace(account.Email)): true}
		folders, err := s.st.ListFolders(ctx, account.ID)
		if err != nil {
			continue
		}
		var inbox *store.Folder
		for i := range folders {
			if folders[i].Role == "inbox" {
				inbox = &folders[i]
				break
			}
		}
		if inbox == nil {
			continue
		}
		candidates, err := s.st.ListAutoresponderCandidates(ctx, inbox.ID, cfg.Since, 20)
		if err != nil {
			s.log.Error("автоответчик: письма", "error", err)
			continue
		}
		if len(candidates) == 0 {
			continue
		}
		accountCfg, err := s.accountConfig(ctx, account)
		if err != nil {
			s.log.Warn("автоответчик: настройки ящика", "error", err)
			continue
		}
		for _, msg := range candidates {
			if ctx.Err() != nil {
				return
			}
			sender := strings.ToLower(strings.TrimSpace(msg.FromAddr))
			raw, gerr := s.st.GetBody(ctx, msg.ID)
			if gerr != nil {
				_ = s.st.RecordAutoReply(ctx, msg.ID, sender, 0)
				continue
			}
			parsed, perr := messages.Parse(raw)
			if perr != nil {
				_ = s.st.RecordAutoReply(ctx, msg.ID, sender, 0)
				continue
			}
			if autoReplySkipReason(msg, parsed.Headers, own, now) != "" {
				_ = s.st.RecordAutoReply(ctx, msg.ID, sender, 0)
				continue
			}
			recent, rerr := s.st.RecentAutoReplyTo(ctx, sender, now-24*3600)
			if rerr != nil {
				s.log.Warn("автоответчик: история", "error", rerr)
				continue
			}
			if recent {
				_ = s.st.RecordAutoReply(ctx, msg.ID, sender, 0)
				continue
			}
			if s.sender == nil {
				return
			}
			subject := strings.ReplaceAll(cfg.Subject, "{subject}", msg.Subject)
			reply, berr := buildAutoReply(account, sender, subject, cfg.Body)
			if berr != nil {
				s.log.Warn("автоответчик: сборка", "error", berr)
				_ = s.st.RecordAutoReply(ctx, msg.ID, sender, 0)
				continue
			}
			if serr := s.sender.Send(ctx, accountCfg.SMTP, account.Email, []string{sender}, reply); serr != nil {
				s.log.Warn("автоответчик: отправка", "error", serr)
				_ = s.addJournal(ctx, journalSendKind, account.ID, "Ошибка автоответа", serr.Error())
				_ = s.st.RecordAutoReply(ctx, msg.ID, sender, 0)
				continue
			}
			_ = s.st.RecordAutoReply(ctx, msg.ID, sender, now)
			_ = s.addJournal(ctx, journalSendKind, account.ID, "Отправлен автоответ", sender)
		}
	}
}

// autoReplySkipReason возвращает причину, по которой автоответ не отправляется.
func autoReplySkipReason(msg store.Message, headers []messages.Header, own map[string]bool, _ int64) string {
	parsed, err := netmail.ParseAddress(strings.TrimSpace(msg.FromAddr))
	if err != nil || parsed.Address == "" {
		return "sender"
	}
	sender := strings.ToLower(parsed.Address)
	if own[sender] {
		return "own"
	}
	local := sender
	if at := strings.IndexByte(sender, '@'); at >= 0 {
		local = sender[:at]
	}
	switch local {
	case "mailer-daemon", "postmaster", "no-reply", "noreply", "do-not-reply", "donotreply":
		return "system"
	}
	lowerHeaders := make(map[string]string, len(headers))
	for _, header := range headers {
		lowerHeaders[strings.ToLower(header.Name)] = strings.TrimSpace(header.Value)
	}
	if value, ok := lowerHeaders["auto-submitted"]; ok {
		if v := strings.ToLower(value); v != "" && v != "no" {
			return "auto-submitted"
		}
	}
	if _, ok := lowerHeaders["x-autoreply"]; ok {
		return "auto-reply"
	}
	if _, ok := lowerHeaders["x-autorespond"]; ok {
		return "auto-reply"
	}
	if value, ok := lowerHeaders["precedence"]; ok {
		switch strings.ToLower(value) {
		case "bulk", "list", "junk", "auto_reply":
			return "bulk"
		}
	}
	if _, ok := lowerHeaders["list-id"]; ok {
		return "list"
	}
	return ""
}

// buildAutoReply собирает простое текстовое письмо с защитой от петель.
func buildAutoReply(account store.Account, to, subject, body string) ([]byte, error) {
	var header mail.Header
	name := strings.TrimSpace(account.Name)
	header.SetAddressList("From", []*mail.Address{{Name: name, Address: account.Email}})
	header.SetAddressList("To", []*mail.Address{{Address: to}})
	header.SetSubject(subject)
	header.SetDate(time.Now())
	if err := header.GenerateMessageID(); err != nil {
		return nil, fmt.Errorf("core: автоответ, message-id: %w", err)
	}
	header.Set("Auto-Submitted", "auto-replied")
	header.Set("X-Auto-Response-Suppress", "All")
	header.Set("MIME-Version", "1.0")
	var buf bytes.Buffer
	writer, err := mail.CreateWriter(&buf, header)
	if err != nil {
		return nil, fmt.Errorf("core: автоответ: %w", err)
	}
	inline, err := writer.CreateInline()
	if err != nil {
		return nil, fmt.Errorf("core: автоответ: %w", err)
	}
	part, err := inline.CreatePart(mail.InlineHeader{})
	if err != nil {
		return nil, fmt.Errorf("core: автоответ: %w", err)
	}
	if _, err := part.Write([]byte(body)); err != nil {
		return nil, fmt.Errorf("core: автоответ: %w", err)
	}
	if err := part.Close(); err != nil {
		return nil, fmt.Errorf("core: автоответ: %w", err)
	}
	if err := inline.Close(); err != nil {
		return nil, fmt.Errorf("core: автоответ: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("core: автоответ: %w", err)
	}
	return buf.Bytes(), nil
}
