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

// SenderListsConfig чёрный и белый списки отправителей.
type SenderListsConfig struct {
	Deny  []string `json:"deny"`
	Allow []string `json:"allow"`
	Since int64    `json:"since"`
}

// ErrInvalidSenderList неверная запись списка отправителей.
var ErrInvalidSenderList = errors.New("core: неверная запись списка отправителей")

const metaSenderLists = "sender_lists"

// SenderLists отдаёт списки отправителей.
func (s *Service) SenderLists(ctx context.Context) (SenderListsConfig, error) {
	raw, ok, err := s.st.GetMeta(ctx, metaSenderLists)
	if err != nil {
		return SenderListsConfig{}, err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return SenderListsConfig{}, nil
	}
	var cfg SenderListsConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return SenderListsConfig{}, fmt.Errorf("core: списки отправителей: %w", err)
	}
	return cfg, nil
}

// SaveSenderLists нормализует и сохраняет списки. Списки действуют на новые
// письма: при изменении состава отсчёт начинается с текущего момента.
func (s *Service) SaveSenderLists(ctx context.Context, cfg SenderListsConfig) (SenderListsConfig, error) {
	old, err := s.SenderLists(ctx)
	if err != nil {
		return SenderListsConfig{}, err
	}
	deny, err := normalizeSenderEntries(cfg.Deny)
	if err != nil {
		return SenderListsConfig{}, err
	}
	allow, err := normalizeSenderEntries(cfg.Allow)
	if err != nil {
		return SenderListsConfig{}, err
	}
	cfg.Deny = deny
	cfg.Allow = allow
	changed := !sameStrings(old.Deny, cfg.Deny) || !sameStrings(old.Allow, cfg.Allow)
	if len(cfg.Deny) == 0 && len(cfg.Allow) == 0 {
		cfg.Since = 0
	} else if changed || old.Since == 0 {
		cfg.Since = time.Now().Unix()
	} else {
		cfg.Since = old.Since
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return SenderListsConfig{}, fmt.Errorf("core: списки отправителей: %w", err)
	}
	if err := s.st.SetMeta(ctx, metaSenderLists, string(raw)); err != nil {
		return SenderListsConfig{}, err
	}
	return cfg, nil
}

func normalizeSenderEntries(entries []string) ([]string, error) {
	out := make([]string, 0, len(entries))
	seen := make(map[string]bool, len(entries))
	for _, raw := range entries {
		entry := strings.ToLower(strings.TrimSpace(raw))
		if entry == "" {
			continue
		}
		entry = strings.TrimPrefix(entry, "*@")
		entry = strings.TrimPrefix(entry, "@")
		entry = strings.TrimSuffix(entry, ".")
		if entry == "" {
			return nil, fmt.Errorf("%w: пустая запись", ErrInvalidSenderList)
		}
		if len([]rune(entry)) > 254 {
			return nil, fmt.Errorf("%w: слишком длинная запись", ErrInvalidSenderList)
		}
		if strings.ContainsAny(entry, " \t\r\n,;<>\"'()[]/\\") {
			return nil, fmt.Errorf("%w: %s", ErrInvalidSenderList, raw)
		}
		if strings.Count(entry, "@") > 1 || strings.HasPrefix(entry, ".") || strings.Contains(entry, "..") {
			return nil, fmt.Errorf("%w: %s", ErrInvalidSenderList, raw)
		}
		if seen[entry] {
			continue
		}
		seen[entry] = true
		out = append(out, entry)
		if len(out) > 500 {
			return nil, fmt.Errorf("%w: слишком много записей", ErrInvalidSenderList)
		}
	}
	return out, nil
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// senderListMatches проверяет адрес или домен (с поддоменами).
func senderListMatches(patterns []string, addr string) bool {
	addr = strings.ToLower(strings.TrimSpace(addr))
	at := strings.LastIndexByte(addr, '@')
	if at < 0 || at == len(addr)-1 {
		return false
	}
	domain := addr[at+1:]
	for _, pattern := range patterns {
		pattern = strings.ToLower(strings.TrimSpace(pattern))
		pattern = strings.TrimPrefix(pattern, "*@")
		pattern = strings.TrimPrefix(pattern, "@")
		if pattern == "" {
			continue
		}
		if strings.Contains(pattern, "@") {
			if addr == pattern {
				return true
			}
			continue
		}
		if domain == pattern || strings.HasSuffix(domain, "."+pattern) {
			return true
		}
	}
	return false
}

// processSenderLists применяет чёрный и белый списки к новым письмам.
func (s *Service) processSenderLists(ctx context.Context) {
	cfg, err := s.SenderLists(ctx)
	if err != nil {
		s.log.Error("списки отправителей", "error", err)
		return
	}
	if cfg.Since <= 0 || (len(cfg.Deny) == 0 && len(cfg.Allow) == 0) {
		return
	}
	accounts, err := s.st.ListAccounts(ctx)
	if err != nil {
		s.log.Error("списки отправителей: ящики", "error", err)
		return
	}
	for _, account := range accounts {
		if !account.Enabled {
			continue
		}
		folders, err := s.st.ListFolders(ctx, account.ID)
		if err != nil {
			continue
		}
		var inbox, junk *store.Folder
		for i := range folders {
			switch folders[i].Role {
			case "inbox":
				inbox = &folders[i]
			case "junk":
				junk = &folders[i]
			}
		}
		if inbox == nil {
			continue
		}
		// Входящие: чёрный список отправляет в Спам, если белый не перекрывает.
		candidates, err := s.st.ListSenderListCandidates(ctx, inbox.ID, cfg.Since, 50)
		if err != nil {
			s.log.Error("списки отправителей: письма", "error", err)
		}
		for _, msg := range candidates {
			if ctx.Err() != nil {
				return
			}
			allow := senderListMatches(cfg.Allow, msg.FromAddr)
			deny := senderListMatches(cfg.Deny, msg.FromAddr)
			if deny && !allow && junk != nil && junk.ID != inbox.ID {
				if err := s.moveMessage(ctx, msg.ID, junk.ID, false); err != nil {
					s.log.Warn("списки отправителей: перенос в спам", "message_id", msg.ID, "error", err)
				} else {
					_ = s.addJournal(ctx, "action", account.ID, "Чёрный список: письмо в Спам", msg.FromAddr)
				}
			}
			_ = s.st.MarkSenderListProcessed(ctx, msg.ID)
		}
		// Спам: белый список возвращает письмо во Входящие.
		if junk != nil && len(cfg.Allow) > 0 {
			junkCandidates, err := s.st.ListSenderListCandidates(ctx, junk.ID, cfg.Since, 50)
			if err != nil {
				s.log.Error("списки отправителей: спам", "error", err)
			}
			for _, msg := range junkCandidates {
				if ctx.Err() != nil {
					return
				}
				if senderListMatches(cfg.Allow, msg.FromAddr) {
					if err := s.moveMessage(ctx, msg.ID, inbox.ID, false); err != nil {
						s.log.Warn("списки отправителей: возврат из спама", "message_id", msg.ID, "error", err)
					} else {
						_ = s.addJournal(ctx, "action", account.ID, "Белый список: письмо во Входящие", msg.FromAddr)
					}
				}
				_ = s.st.MarkSenderListProcessed(ctx, msg.ID)
			}
		}
	}
}
