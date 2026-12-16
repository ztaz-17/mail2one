package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	netmail "net/mail"
	"net/url"
	"strings"
	"time"

	"mail2one/internal/messages"
	"mail2one/internal/store"
)

// DraftView черновик для интерфейса.
type DraftView struct {
	MessageID   string `json:"message_id"`
	AccountID   int64  `json:"account_id"`
	FromName    string `json:"from_name"`
	FromAddr    string `json:"from_addr"`
	To          string `json:"to"`
	CcAddrs     string `json:"cc_addrs,omitempty"`
	Subject     string `json:"subject"`
	UpdatedAt   string `json:"updated_at"`
	ScheduledAt int64  `json:"scheduled_at,omitempty"`
	Status      string `json:"status,omitempty"`
	Attempts    int    `json:"attempts"`
	LastError   string `json:"last_error,omitempty"`
}

// DraftAttachmentView вложение черновика для возврата в композер.
type DraftAttachmentView struct {
	Index       int    `json:"index"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	URL         string `json:"url"`
}

// DraftContent черновик с текстом для редактирования.
type DraftContent struct {
	DraftView
	Text           string                `json:"text"`
	HTML           string                `json:"html"`
	HasAttachments bool                  `json:"has_attachments"`
	Attachments    []DraftAttachmentView `json:"attachments"`
}

// ErrDraftNotFound черновик не найден.
var ErrDraftNotFound = errors.New("core: черновик не найден")

// DraftInput данные сохранения черновика.
type DraftInput struct {
	DraftID     string
	AccountID   int64
	FromName    string
	FromAddr    string
	To          string
	Cc          string
	Subject     string
	Text        string
	HTML        string
	Attachments []SendAttachment
}

const (
	pendingKeyword = "pending"
	errorKeyword   = "error"
)

var retryDelays = []time.Duration{
	10 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute,
	5 * time.Minute, 10 * time.Minute, 30 * time.Minute, time.Hour,
	3 * time.Hour, 6 * time.Hour,
}

// SaveDraft создаёт или обновляет черновик и его копию в папке черновиков.
func (s *Service) SaveDraft(ctx context.Context, in DraftInput) (DraftView, error) {
	account, err := s.st.GetAccount(ctx, in.AccountID)
	if err != nil {
		return DraftView{}, err
	}
	if !account.Enabled {
		return DraftView{}, fmt.Errorf("%w: ящик выключен", ErrAccountInvalid)
	}
	fromName, fromAddr, recipients, err := draftAddresses(in)
	if err != nil {
		return DraftView{}, err
	}
	total := 0
	for _, attachment := range in.Attachments {
		total += len(attachment.Data)
	}
	if total > MaxAttachmentBytes {
		return DraftView{}, fmt.Errorf("core: вложения больше %d МБ", MaxAttachmentBytes>>20)
	}
	draftsFolder, err := s.folderByRole(ctx, account.ID, "drafts")
	if err != nil {
		return DraftView{}, err
	}
	messageID := strings.TrimSpace(in.DraftID)
	if messageID == "" {
		messageID = generateMessageID()
	}
	var cc []string
	if strings.TrimSpace(in.Cc) != "" {
		cc, err = parseRecipients(in.Cc)
		if err != nil {
			return DraftView{}, err
		}
	}
	raw, err := buildMessageWithID(fromName, fromAddr, recipients, cc, SendInput{
		AccountID: in.AccountID, Subject: in.Subject, Text: in.Text, HTML: in.HTML, Attachments: in.Attachments,
	}, messageID)
	if err != nil {
		return DraftView{}, err
	}
	session, err := s.openAccountSession(ctx, account.ID)
	if err != nil {
		return DraftView{}, err
	}
	if err := session.DeleteByMessageID(ctx, draftsFolder.Name, messageID); err != nil {
		s.log.Warn("удаление старой копии черновика", "error", err)
	}
	if err := session.Append(ctx, draftsFolder.Name, raw, []string{"\\Draft"}); err != nil {
		_ = session.Close()
		return DraftView{}, fmt.Errorf("core: сохранение черновика: %w", err)
	}
	_ = session.Close()
	if err := s.st.SaveDraft(ctx, store.Draft{
		MessageID: messageID, AccountID: account.ID, FromName: fromName, FromAddr: fromAddr,
		ToAddrs: strings.Join(recipients, ", "), CcAddrs: strings.Join(cc, ", "), Subject: in.Subject, Raw: raw,
	}); err != nil {
		return DraftView{}, err
	}
	return s.draftView(ctx, messageID)
}

// GetDraftContent отдаёт черновик с текстом для редактирования.
func (s *Service) GetDraftContent(ctx context.Context, messageID string) (DraftContent, error) {
	draft, err := s.st.GetDraft(ctx, messageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return DraftContent{}, ErrDraftNotFound
		}
		return DraftContent{}, err
	}
	view, err := s.draftView(ctx, messageID)
	if err != nil {
		return DraftContent{}, err
	}
	content := DraftContent{DraftView: view, Attachments: []DraftAttachmentView{}}
	if parsed, perr := messages.Parse(draft.Raw); perr == nil {
		content.Text = parsed.Text
		if cleanHTML, herr := sanitizeOutgoingHTML(parsed.HTML); herr == nil {
			content.HTML = cleanHTML
		}
		content.HasAttachments = len(parsed.Attachments) > 0
		for _, a := range parsed.Attachments {
			content.Attachments = append(content.Attachments, DraftAttachmentView{
				Index: a.Index, Filename: a.Filename, ContentType: a.ContentType, Size: a.Size,
				URL: fmt.Sprintf("%s/api/v1/drafts/%s/attachments/%d", s.cfg.BasePath, url.PathEscape(draft.MessageID), a.Index),
			})
		}
	}
	return content, nil
}

// DraftAttachment отдаёт вложение черновика, чтобы композер мог вернуть его
// в редактируемое письмо. Опасные типы здесь не блокируются: пользователь
// должен иметь возможность открыть черновик и убрать вложение; отправка
// по-прежнему проверяет DangerousAttachment.
func (s *Service) DraftAttachment(ctx context.Context, messageID string, index int) (messages.Attachment, error) {
	draft, err := s.st.GetDraft(ctx, messageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return messages.Attachment{}, ErrDraftNotFound
		}
		return messages.Attachment{}, err
	}
	parsed, err := messages.Parse(draft.Raw)
	if err != nil {
		return messages.Attachment{}, err
	}
	for _, a := range parsed.Attachments {
		if a.Index == index {
			return a, nil
		}
	}
	return messages.Attachment{}, ErrNotFound
}

// ListDrafts отдаёт локальные черновики.
func (s *Service) ListDrafts(ctx context.Context) ([]DraftView, error) {
	list, err := s.st.ListDrafts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]DraftView, 0, len(list))
	for _, draft := range list {
		view, err := s.draftView(ctx, draft.MessageID)
		if err == nil {
			out = append(out, view)
		}
	}
	return out, nil
}

// ScheduleDraft ставит черновик на отправку.
func (s *Service) ScheduleDraft(ctx context.Context, messageID string, at time.Time) (DraftView, error) {
	draft, err := s.st.GetDraft(ctx, messageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return DraftView{}, ErrDraftNotFound
		}
		return DraftView{}, err
	}
	account, err := s.st.GetAccount(ctx, draft.AccountID)
	if err != nil {
		return DraftView{}, err
	}
	if !account.Enabled {
		return DraftView{}, fmt.Errorf("%w: ящик выключен", ErrAccountInvalid)
	}
	if at.IsZero() || at.Before(time.Now()) {
		at = time.Now()
	}
	session, err := s.openAccountSession(ctx, account.ID)
	if err != nil {
		return DraftView{}, err
	}
	if folder, ferr := s.folderByRole(ctx, account.ID, "drafts"); ferr == nil {
		if err := session.SetKeywordsByMessageID(ctx, folder.Name, messageID, []string{pendingKeyword}, []string{errorKeyword}); err != nil {
			s.log.Warn("метка pending", "error", err)
		}
	}
	_ = session.Close()
	recipients := splitAddresses(draft.ToAddrs)
	recipients = append(recipients, splitAddresses(draft.CcAddrs)...)
	if err := s.st.UpsertOutbox(ctx, store.Outbox{
		MessageID: messageID, AccountID: draft.AccountID, FromAddr: draft.FromAddr,
		Recipients: strings.Join(recipients, ", "), ScheduledAt: at,
		Status: "pending", Attempts: 0,
	}); err != nil {
		return DraftView{}, err
	}
	_ = s.addJournal(ctx, journalSendKind, draft.AccountID, "Черновик поставлен в очередь", draft.Subject)
	go s.processOutbox(context.Background())
	return s.draftView(ctx, messageID)
}

// CancelDraftSend снимает черновик с отправки.
func (s *Service) CancelDraftSend(ctx context.Context, messageID string) error {
	draft, err := s.st.GetDraft(ctx, messageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrDraftNotFound
		}
		return err
	}
	if err := s.st.DeleteOutbox(ctx, messageID); err != nil {
		return err
	}
	if folder, ferr := s.folderByRole(ctx, draft.AccountID, "drafts"); ferr == nil {
		session, serr := s.openAccountSession(ctx, draft.AccountID)
		if serr == nil {
			if kerr := session.SetKeywordsByMessageID(ctx, folder.Name, messageID, nil, []string{pendingKeyword, errorKeyword}); kerr != nil {
				s.log.Warn("снятие метки отправки", "error", kerr)
			}
			_ = session.Close()
		}
	}
	_ = s.addJournal(ctx, journalSendKind, draft.AccountID, "Отложенная отправка отменена", draft.Subject)
	return nil
}

// DeleteDraft удаляет черновик и его серверную копию.
func (s *Service) DeleteDraft(ctx context.Context, messageID string) error {
	draft, err := s.st.GetDraft(ctx, messageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrDraftNotFound
		}
		return err
	}
	_ = s.st.DeleteOutbox(ctx, messageID)
	if folder, ferr := s.folderByRole(ctx, draft.AccountID, "drafts"); ferr == nil {
		session, serr := s.openAccountSession(ctx, draft.AccountID)
		if serr == nil {
			if derr := session.DeleteByMessageID(ctx, folder.Name, messageID); derr != nil {
				s.log.Warn("удаление серверного черновика", "error", derr)
			}
			_ = session.Close()
		}
	}
	return s.st.DeleteDraft(ctx, messageID)
}

// StartOutboxWorker запускает обработку отложенных писем.
func (s *Service) StartOutboxWorker(ctx context.Context) {
	go func() {
		s.restoreSnoozed(ctx)
		timer := time.NewTicker(15 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				s.processOutbox(ctx)
				s.restoreSnoozed(ctx)
			}
		}
	}()
}

func (s *Service) processOutbox(ctx context.Context) {
	// Очередь могут дёрнуть воркер и немедленная отправка: не даём им
	// отправить один черновик дважды.
	s.outboxMu.Lock()
	defer s.outboxMu.Unlock()
	items, err := s.st.ListDueOutbox(ctx, time.Now())
	if err != nil {
		s.log.Error("очередь отправки", "error", err)
		return
	}
	for _, item := range items {
		if ctx.Err() != nil {
			return
		}
		s.processOutboxItem(ctx, item)
	}
}

func (s *Service) processOutboxItem(ctx context.Context, item store.Outbox) {
	draft, err := s.st.GetDraft(ctx, item.MessageID)
	if err != nil {
		_ = s.st.UpsertOutbox(ctx, store.Outbox{
			MessageID: item.MessageID, AccountID: item.AccountID, FromAddr: item.FromAddr,
			Recipients: item.Recipients, ScheduledAt: item.ScheduledAt, Attempts: item.Attempts,
			Status: "error", LastError: "черновик не найден",
		})
		return
	}
	account, err := s.st.GetAccount(ctx, item.AccountID)
	if err != nil {
		return
	}
	if !account.Enabled {
		_ = s.st.UpsertOutbox(ctx, store.Outbox{
			MessageID: item.MessageID, AccountID: item.AccountID, FromAddr: item.FromAddr,
			Recipients: item.Recipients, ScheduledAt: time.Now(), Attempts: item.Attempts,
			Status: "manual", LastError: "ящик выключен",
		})
		return
	}
	cfg, err := s.accountConfig(ctx, account)
	if err != nil {
		return
	}
	if s.sender == nil {
		return
	}
	recipients := strings.Split(item.Recipients, ",")
	for i := range recipients {
		recipients[i] = strings.TrimSpace(recipients[i])
	}
	if err := s.sender.Send(ctx, cfg.SMTP, item.FromAddr, recipients, draft.Raw); err != nil {
		s.handleDraftSendError(ctx, item, draft, err)
		return
	}
	// Успех: удаляем черновик, кладём копию в Sent.
	s.deleteDraftCopy(ctx, draft)
	_ = s.st.DeleteOutbox(ctx, item.MessageID)
	_ = s.st.DeleteDraft(ctx, item.MessageID)
	s.appendSentCopy(ctx, item.AccountID, draft.Raw)
	s.trackAwaitingReply(ctx, item.AccountID, draft)
	_ = s.addJournal(ctx, journalSendKind, item.AccountID,
		"Письмо отправлено: "+item.Recipients, draft.Subject)
}

func (s *Service) handleDraftSendError(ctx context.Context, item store.Outbox, draft store.Draft, sendErr error) {
	attempts := item.Attempts + 1
	permanent := permanentSendError(sendErr)
	status := "pending"
	next := time.Now()
	if permanent || attempts >= len(retryDelays)+1 {
		status = "error"
	} else {
		next = time.Now().Add(retryDelays[attempts-1])
	}
	_ = s.st.UpsertOutbox(ctx, store.Outbox{
		MessageID: item.MessageID, AccountID: item.AccountID, FromAddr: item.FromAddr,
		Recipients: item.Recipients, ScheduledAt: next, Attempts: attempts,
		Status: status, LastError: sendErr.Error(),
	})
	if folder, ferr := s.folderByRole(ctx, item.AccountID, "drafts"); ferr == nil {
		session, serr := s.openAccountSession(ctx, item.AccountID)
		if serr == nil {
			if status == "error" {
				if kerr := session.SetKeywordsByMessageID(ctx, folder.Name, item.MessageID, []string{errorKeyword}, []string{pendingKeyword}); kerr != nil {
					s.log.Warn("метка error", "error", kerr)
				}
			}
			_ = session.Close()
		}
	}
	_ = s.addJournal(ctx, journalSendKind, item.AccountID, "Ошибка отправки черновика", sendErr.Error())
}

func permanentSendError(err error) bool {
	text := strings.ToLower(err.Error())
	for _, word := range []string{"not permitted", "not allowed", "authentication", "auth", "invalid", "relay", "sender", "rejected", "5.7.", "5.1."} {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}

func (s *Service) deleteDraftCopy(ctx context.Context, draft store.Draft) {
	if folder, err := s.folderByRole(ctx, draft.AccountID, "drafts"); err == nil {
		session, serr := s.openAccountSession(ctx, draft.AccountID)
		if serr == nil {
			_ = session.DeleteByMessageID(ctx, folder.Name, draft.MessageID)
			_ = session.Close()
		}
	}
}

func (s *Service) draftView(ctx context.Context, messageID string) (DraftView, error) {
	draft, err := s.st.GetDraft(ctx, messageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return DraftView{}, ErrDraftNotFound
		}
		return DraftView{}, err
	}
	view := DraftView{
		MessageID: draft.MessageID, AccountID: draft.AccountID, FromName: draft.FromName,
		FromAddr: draft.FromAddr, To: draft.ToAddrs, CcAddrs: draft.CcAddrs, Subject: draft.Subject,
		UpdatedAt: draft.UpdatedAt.Format(time.RFC3339),
	}
	if item, err := s.st.GetOutbox(ctx, messageID); err == nil {
		view.ScheduledAt = item.ScheduledAt.Unix()
		view.Status = item.Status
		view.Attempts = item.Attempts
		view.LastError = item.LastError
	}
	return view, nil
}

func draftAddresses(in DraftInput) (string, string, []string, error) {
	fromName := strings.TrimSpace(in.FromName)
	fromAddr := strings.TrimSpace(in.FromAddr)
	if fromAddr == "" {
		return "", "", nil, fmt.Errorf("%w: пустой отправитель", ErrInvalidFrom)
	}
	parsed, err := netmail.ParseAddress(fromAddr)
	if err != nil {
		return "", "", nil, fmt.Errorf("%w: %v", ErrInvalidFrom, err)
	}
	var recipients []string
	if strings.TrimSpace(in.To) != "" {
		recipients, err = parseRecipients(in.To)
		if err != nil {
			return "", "", nil, err
		}
	}
	return fromName, parsed.Address, recipients, nil
}

func splitAddresses(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if value := strings.TrimSpace(part); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func generateMessageID() string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d@mail2one", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf) + "@mail2one"
}

func (s *Service) folderByRole(ctx context.Context, accountID int64, role string) (store.Folder, error) {
	folders, err := s.st.ListFolders(ctx, accountID)
	if err != nil {
		return store.Folder{}, err
	}
	for _, folder := range folders {
		if folder.Role == role {
			return folder, nil
		}
	}
	return store.Folder{}, fmt.Errorf("core: папка с ролью %s не найдена", role)
}
