package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	netmail "net/mail"
	"strings"
	"time"

	"github.com/emersion/go-message/mail"

	"mail2one/internal/security"
	"mail2one/internal/store"
)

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
	AccountID        int64
	FromName         string
	FromAddr         string
	To               string
	Cc               string
	Bcc              string
	Subject          string
	Text             string
	HTML             string
	Attachments      []SendAttachment
	CloudAttachments []CloudAttachmentRef
	// CloudLinks и PublicBase/Locale заполняет core: ссылки уже проверены,
	// базовый адрес нужен для карточек в письме.
	CloudLinks []CloudAttachmentView
	PublicBase string
	Locale     string
}

// ErrInvalidFrom неверный адрес отправителя.
var ErrInvalidFrom = errors.New("core: неверный адрес отправителя")

// Send собирает письмо и отправляет его через SMTP. После успешной отправки
// кладёт копию в «Отправленные», если эта папка назначена.
func (s *Service) Send(ctx context.Context, in SendInput) error {
	account, err := s.st.GetAccount(ctx, in.AccountID)
	if err != nil {
		return err
	}
	if !account.Enabled {
		return fmt.Errorf("%w: ящик выключен", ErrAccountInvalid)
	}
	cfg, err := s.accountConfig(ctx, account)
	if err != nil {
		return err
	}
	to := strings.TrimSpace(in.To)
	if to == "" {
		return errors.New("core: не указан получатель")
	}
	recipients, err := parseRecipients(to)
	if err != nil {
		return err
	}
	var cc []string
	if strings.TrimSpace(in.Cc) != "" {
		cc, err = parseRecipients(in.Cc)
		if err != nil {
			return err
		}
	}
	var bcc []string
	if strings.TrimSpace(in.Bcc) != "" {
		bcc, err = parseRecipients(in.Bcc)
		if err != nil {
			return err
		}
	}
	envelope := append(append([]string{}, recipients...), cc...)
	envelope = append(envelope, bcc...)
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
	cloudLinks, err := s.ResolveCloudAttachments(ctx, in.CloudAttachments, in.PublicBase)
	if err != nil {
		return err
	}
	in.CloudLinks = cloudLinks

	fromName := strings.TrimSpace(in.FromName)
	fromAddr := strings.TrimSpace(in.FromAddr)
	if fromAddr == "" {
		fromAddr = cfg.Email
	}
	parsedFrom, err := netmail.ParseAddress(fromAddr)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidFrom, err)
	}
	fromAddr = parsedFrom.Address
	if fromName == "" {
		fromName = cfg.Name
	}

	messageID := generateMessageID()
	raw, err := buildMessageWithID(fromName, fromAddr, recipients, cc, in, messageID)
	if err != nil {
		return err
	}
	// Локально принимаем письмо в outbox и сразу отвечаем. SMTP выполнит
	// sync-процесс в фоне; ошибка отправки останется в статусе черновика.
	if err := s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.st.SaveDraft(tx, store.Draft{
			MessageID: messageID, AccountID: account.ID, FromName: fromName, FromAddr: fromAddr,
			ToAddrs: strings.Join(recipients, ", "), CcAddrs: strings.Join(cc, ", "),
			BccAddrs: strings.Join(bcc, ", "), Subject: in.Subject, Raw: raw,
		}); err != nil {
			return err
		}
		if err := s.st.UpsertOutbox(tx, store.Outbox{
			MessageID: messageID, AccountID: account.ID, FromAddr: fromAddr,
			Recipients: strings.Join(envelope, ", "), ScheduledAt: time.Now(),
			Status: "pending", Attempts: 0,
		}); err != nil {
			return err
		}
		if err := s.addJournal(tx, journalSendKind, cfg.ID,
			"Письмо поставлено в очередь: "+strings.Join(envelope, ", "), in.Subject); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	}); err != nil {
		return err
	}
	go s.processOutbox(context.Background())
	return nil
}

func parseRecipients(raw string) ([]string, error) {
	parts := strings.FieldsFunc(raw, func(char rune) bool {
		return char == ',' || char == ';' || char == '\n'
	})
	var out []string
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		address, err := netmail.ParseAddress(part)
		if err != nil {
			return nil, fmt.Errorf("core: неверный получатель %q: %w", part, err)
		}
		out = append(out, address.Address)
	}
	if len(out) == 0 {
		return nil, errors.New("core: не указан получатель")
	}
	return out, nil
}

// appendSentCopy кладёт копию в папку «Отправленные», если она есть.
// Ошибку не возвращаем: письмо уже ушло, копия вторична.
func (s *Service) appendSentCopy(ctx context.Context, accountID int64, raw []byte) {
	folders, err := s.st.ListFolders(ctx, accountID)
	if err != nil {
		return
	}
	var sentName string
	for _, folder := range folders {
		if folder.Role == "sent" {
			sentName = folder.Name
			break
		}
	}
	if sentName == "" {
		return
	}
	session, err := s.openAccountSession(ctx, accountID)
	if err != nil {
		s.log.Warn("копия в отправленные", "error", err)
		return
	}
	defer session.Close()
	if err := session.Append(ctx, sentName, raw, []string{"\\Seen"}); err != nil {
		s.log.Warn("копия в отправленные", "error", err)
	}
}

func buildMessageWithID(fromName, fromAddr string, recipients, cc []string, in SendInput, messageID string) ([]byte, error) {
	var header mail.Header
	header.SetAddressList("From", []*mail.Address{{Name: fromName, Address: fromAddr}})
	addresses := make([]*mail.Address, 0, len(recipients))
	for _, address := range recipients {
		addresses = append(addresses, &mail.Address{Address: address})
	}
	header.SetAddressList("To", addresses)
	if len(cc) > 0 {
		copies := make([]*mail.Address, 0, len(cc))
		for _, address := range cc {
			copies = append(copies, &mail.Address{Address: address})
		}
		header.SetAddressList("Cc", copies)
	}
	header.SetSubject(in.Subject)
	header.SetDate(time.Now())
	if messageID != "" {
		if !strings.HasPrefix(messageID, "<") {
			messageID = "<" + messageID + ">"
		}
		header.Set("Message-Id", messageID)
	} else if err := header.GenerateMessageID(); err != nil {
		return nil, fmt.Errorf("core: message-id: %w", err)
	}
	header.Set("MIME-Version", "1.0")

	var buf bytes.Buffer
	writer, err := mail.CreateWriter(&buf, header)
	if err != nil {
		return nil, fmt.Errorf("core: начало письма: %w", err)
	}

	htmlBody, err := sanitizeOutgoingHTML(in.HTML)
	if err != nil {
		return nil, fmt.Errorf("core: HTML письма: %w", err)
	}
	htmlBody, textBody := appendCloudAttachments(htmlBody, in.Text, in.CloudLinks, in.Locale)
	inline, err := writer.CreateInline()
	if err != nil {
		return nil, fmt.Errorf("core: текст письма: %w", err)
	}
	writePart := func(contentType, body string) error {
		var h mail.InlineHeader
		if contentType != "" {
			h.Set("Content-Type", contentType)
		}
		part, err := inline.CreatePart(h)
		if err != nil {
			return fmt.Errorf("core: часть текста: %w", err)
		}
		if _, err := part.Write([]byte(body)); err != nil {
			return fmt.Errorf("core: запись текста: %w", err)
		}
		if err := part.Close(); err != nil {
			return fmt.Errorf("core: текст: %w", err)
		}
		return nil
	}
	// Без HTML оставляем ровно один текстовый part, как раньше: старые
	// тесты и письма не меняются. С HTML собираем multipart/alternative:
	// сначала text/plain, затем text/html.
	if htmlBody == "" {
		if err := writePart("", textBody); err != nil {
			return nil, err
		}
	} else {
		if err := writePart("text/plain; charset=utf-8", textBody); err != nil {
			return nil, err
		}
		if err := writePart("text/html; charset=utf-8", htmlBody); err != nil {
			return nil, err
		}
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

// sanitizeOutgoingHTML очищает HTML композера перед отправкой и сохранением
// черновика: скрипты, обработчики и опасные ссылки вырезаются, базовое
// форматирование и картинки сохраняются.
func sanitizeOutgoingHTML(body string) (string, error) {
	if strings.TrimSpace(body) == "" {
		return "", nil
	}
	clean, err := security.SanitizeHTML(body, security.SanitizeOptions{AllowRemoteImages: true})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(clean), nil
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
