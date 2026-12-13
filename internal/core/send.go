package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/emersion/go-message/mail"

	"mail2one/internal/contracts"
)

// ErrOnlySelf отправка на первом этапе разрешена только себе.
var ErrOnlySelf = errors.New("core: на первом этапе письма можно отправлять только себе")

// MaxAttachmentBytes общий лимит вложений в одном письме.
const MaxAttachmentBytes = 25 << 20

// SendAttachment вложение для отправки.
type SendAttachment struct {
	Filename    string
	ContentType string
	Data        []byte
}

// SendInput данные формы отправки.
type SendInput struct {
	AccountID   int64
	To          string
	Subject     string
	Text        string
	Attachments []SendAttachment
}

// Send собирает письмо и отправляет его через SMTP.
func (s *Service) Send(ctx context.Context, in SendInput) error {
	cfg, err := s.AccountConfig(ctx, in.AccountID)
	if err != nil {
		return err
	}
	to := strings.TrimSpace(in.To)
	if to == "" {
		return errors.New("core: не указан получатель")
	}
	// На первом этапе отправляем только себе: так безопасно проверять отправку.
	if !strings.EqualFold(to, cfg.Email) {
		return ErrOnlySelf
	}
	if strings.TrimSpace(in.Subject) == "" && strings.TrimSpace(in.Text) == "" {
		return errors.New("core: пустое письмо")
	}
	total := 0
	for _, a := range in.Attachments {
		total += len(a.Data)
	}
	if total > MaxAttachmentBytes {
		return fmt.Errorf("core: вложения больше %d МБ", MaxAttachmentBytes>>20)
	}

	raw, err := buildMessage(cfg, to, in)
	if err != nil {
		return err
	}
	if err := s.sender.Send(ctx, cfg.SMTP, cfg.Email, []string{to}, raw); err != nil {
		_ = s.addJournal(ctx, journalSendKind, cfg.ID, "Ошибка отправки письма", err.Error())
		return err
	}
	_ = s.addJournal(ctx, journalSendKind, cfg.ID, "Письмо отправлено: "+to, in.Subject)
	return nil
}

func buildMessage(cfg contracts.AccountConfig, to string, in SendInput) ([]byte, error) {
	var header mail.Header
	header.SetAddressList("From", []*mail.Address{{Name: cfg.Name, Address: cfg.Email}})
	header.SetAddressList("To", []*mail.Address{{Address: to}})
	header.SetSubject(in.Subject)
	header.SetDate(time.Now())
	if err := header.GenerateMessageID(); err != nil {
		return nil, fmt.Errorf("core: message-id: %w", err)
	}
	header.Set("MIME-Version", "1.0")

	var buf bytes.Buffer
	writer, err := mail.CreateWriter(&buf, header)
	if err != nil {
		return nil, fmt.Errorf("core: начало письма: %w", err)
	}

	inline, err := writer.CreateInline()
	if err != nil {
		return nil, fmt.Errorf("core: текст письма: %w", err)
	}
	part, err := inline.CreatePart(mail.InlineHeader{})
	if err != nil {
		return nil, fmt.Errorf("core: часть текста: %w", err)
	}
	if _, err := part.Write([]byte(in.Text)); err != nil {
		return nil, fmt.Errorf("core: запись текста: %w", err)
	}
	if err := part.Close(); err != nil {
		return nil, fmt.Errorf("core: текст: %w", err)
	}
	if err := inline.Close(); err != nil {
		return nil, fmt.Errorf("core: конец текста: %w", err)
	}

	for _, a := range in.Attachments {
		ctype := a.ContentType
		if ctype == "" {
			ctype = "application/octet-stream"
		}
		var ah mail.AttachmentHeader
		ah.SetFilename(sanitizeFilename(a.Filename))
		ah.SetContentType(ctype, nil)
		pw, err := writer.CreateAttachment(ah)
		if err != nil {
			return nil, fmt.Errorf("core: вложение %s: %w", a.Filename, err)
		}
		if _, err := pw.Write(a.Data); err != nil {
			return nil, fmt.Errorf("core: запись вложения %s: %w", a.Filename, err)
		}
		if err := pw.Close(); err != nil {
			return nil, fmt.Errorf("core: конец вложения %s: %w", a.Filename, err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("core: конец письма: %w", err)
	}
	return buf.Bytes(), nil
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "\\", "_")
	name = strings.ReplaceAll(name, "/", "_")
	if name == "" {
		return "attachment"
	}
	if len([]rune(name)) > 120 {
		runes := []rune(name)
		name = string(runes[:120])
	}
	return name
}
