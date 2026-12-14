package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	netmail "net/mail"
	"strings"
)

// Signature текстовая подпись письма.
type Signature struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	AccountID int64  `json:"account_id,omitempty"`
	Address   string `json:"address,omitempty"`
	Language  string `json:"language,omitempty"`
	Default   bool   `json:"default"`
}

// ErrInvalidSignature неверные данные подписи.
var ErrInvalidSignature = errors.New("core: неверная подпись")

const metaSignatures = "signatures"

// Signatures отдаёт сохранённые подписи.
func (s *Service) Signatures(ctx context.Context) ([]Signature, error) {
	raw, ok, err := s.st.GetMeta(ctx, metaSignatures)
	if err != nil {
		return nil, err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return []Signature{}, nil
	}
	var list []Signature
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, fmt.Errorf("core: подписи: %w", err)
	}
	if list == nil {
		list = []Signature{}
	}
	return list, nil
}

// SaveSignatures проверяет и сохраняет весь список подписей.
func (s *Service) SaveSignatures(ctx context.Context, list []Signature) ([]Signature, error) {
	if len(list) > 20 {
		return nil, fmt.Errorf("%w: слишком много подписей", ErrInvalidSignature)
	}
	out := make([]Signature, 0, len(list))
	used := make(map[string]bool, len(list))
	for _, sig := range list {
		sig.Title = strings.TrimSpace(sig.Title)
		sig.Body = strings.TrimSpace(strings.ReplaceAll(sig.Body, "\r\n", "\n"))
		if sig.Body == "" {
			return nil, fmt.Errorf("%w: пустой текст подписи", ErrInvalidSignature)
		}
		if len([]rune(sig.Body)) > 4000 {
			return nil, fmt.Errorf("%w: подпись слишком длинная", ErrInvalidSignature)
		}
		if len([]rune(sig.Title)) > 120 {
			return nil, fmt.Errorf("%w: название слишком длинное", ErrInvalidSignature)
		}
		sig.Language = strings.ToLower(strings.TrimSpace(sig.Language))
		switch sig.Language {
		case "", "ru", "en":
		default:
			return nil, fmt.Errorf("%w: язык подписи может быть ru или en", ErrInvalidSignature)
		}
		sig.Address = strings.TrimSpace(sig.Address)
		if sig.Address != "" {
			parsed, err := netmail.ParseAddress(sig.Address)
			if err != nil || parsed.Address == "" {
				return nil, fmt.Errorf("%w: неверный адрес привязки", ErrInvalidSignature)
			}
			sig.Address = strings.ToLower(parsed.Address)
		}
		if sig.AccountID != 0 {
			if _, err := s.st.GetAccount(ctx, sig.AccountID); err != nil {
				return nil, fmt.Errorf("%w: ящик не найден", ErrInvalidSignature)
			}
		}
		sig.ID = sanitizeSignatureID(sig.ID)
		if sig.ID == "" || used[sig.ID] {
			for {
				sig.ID = newSignatureID()
				if !used[sig.ID] {
					break
				}
			}
		}
		used[sig.ID] = true
		out = append(out, sig)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("core: подписи: %w", err)
	}
	if err := s.st.SetMeta(ctx, metaSignatures, string(raw)); err != nil {
		return nil, err
	}
	return out, nil
}

func sanitizeSignatureID(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 80 {
		return ""
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return ""
	}
	return value
}

func newSignatureID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("sig-%d", len(buf))
	}
	return "sig-" + hex.EncodeToString(buf)
}
