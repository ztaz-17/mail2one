package core

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	netmail "net/mail"
	"net/textproto"
	"net/url"
	"strings"
	"time"

	"mail2one/internal/contracts"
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
	BccAddrs    string `json:"bcc_addrs,omitempty"`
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
	Text             string                `json:"text"`
	HTML             string                `json:"html"`
	HasAttachments   bool                  `json:"has_attachments"`
	Attachments      []DraftAttachmentView `json:"attachments"`
	CloudAttachments []CloudAttachmentView `json:"cloud_attachments"`
}

// ErrDraftNotFound черновик не найден.
var ErrDraftNotFound = errors.New("core: черновик не найден")

// DraftInput данные сохранения черновика.
type DraftInput struct {
	DraftID          string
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
	PublicBase       string
	Locale           string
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
	var movedFrom *store.Draft
	if messageID != "" {
		existing, derr := s.st.GetDraft(ctx, messageID)
		if derr == nil && existing.AccountID != in.AccountID {
			// Пользователь сменил ящик у открытого черновика: старый черновик
			// переносим в новый ящик с новым Message-ID, чтобы не было двух
			// черновиков с одним ID в разных ящиках.
			old := existing
			movedFrom = &old
			messageID = s.newUniqueDraftMessageID(ctx)
		} else if derr != nil && !errors.Is(derr, store.ErrNotFound) {
			return DraftView{}, derr
		}
	}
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
	var bcc []string
	if strings.TrimSpace(in.Bcc) != "" {
		bcc, err = parseRecipients(in.Bcc)
		if err != nil {
			return DraftView{}, err
		}
	}
	cloudLinks, err := s.ResolveCloudAttachments(ctx, in.CloudAttachments, in.PublicBase)
	if err != nil {
		return DraftView{}, err
	}
	raw, err := buildMessageWithID(fromName, fromAddr, recipients, cc, SendInput{
		AccountID: in.AccountID, Subject: in.Subject, Text: in.Text, HTML: in.HTML, Attachments: in.Attachments,
		CloudLinks: cloudLinks, Locale: in.Locale,
	}, messageID)
	if err != nil {
		return DraftView{}, err
	}
	if err := s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.st.SaveDraft(tx, store.Draft{
			MessageID: messageID, AccountID: account.ID, FromName: fromName, FromAddr: fromAddr,
			ToAddrs: strings.Join(recipients, ", "), CcAddrs: strings.Join(cc, ", "),
			BccAddrs: strings.Join(bcc, ", "), Subject: in.Subject, Raw: raw,
		}); err != nil {
			return err
		}
		if err := s.enqueueAction(tx, account.ID, contracts.ActionJob{
			Kind: contracts.ActionDraftSave, Folder: draftsFolder.Name, MessageID: messageID, Raw: raw,
		}); err != nil {
			return err
		}
		if movedFrom != nil {
			if oldFolder, ferr := s.folderByRole(tx, movedFrom.AccountID, "drafts"); ferr == nil {
				if qerr := s.enqueueAction(tx, movedFrom.AccountID, contracts.ActionJob{
					Kind: contracts.ActionDraftDelete, Folder: oldFolder.Name, MessageID: movedFrom.MessageID,
				}); qerr != nil {
					return qerr
				}
				if _, derr := s.st.DeleteDraftCopies(tx, oldFolder.ID, movedFrom.MessageID); derr != nil {
					return derr
				}
			}
			if derr := s.st.DeleteOutbox(tx, movedFrom.MessageID); derr != nil {
				return derr
			}
			if _, lerr := s.st.RemoveSystemLabelsForMessage(tx, movedFrom.AccountID, movedFrom.MessageID); lerr != nil {
				return lerr
			}
			if derr := s.st.DeleteDraft(tx, movedFrom.MessageID); derr != nil {
				return derr
			}
			if jerr := s.addJournal(tx, journalSendKind, movedFrom.AccountID,
				"Черновик перенесён в другой ящик", movedFrom.Subject); jerr != nil {
				return jerr
			}
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	}); err != nil {
		return DraftView{}, err
	}
	return s.draftView(ctx, messageID)
}

// EditMessageAsDraft открывает письмо из папки «Черновики» в редакторе.
// Письмо могло попасть туда переносом из «Отправленных» или из другого
// клиента: записи в drafts ещё нет, поэтому создаём её из сырого письма,
// сохраняя адреса, тему, текст и вложения. Bcc из заголовков убираем, адреса
// держим в bcc_addrs, чтобы скрытая копия не утекла при отправке.
func (s *Service) EditMessageAsDraft(ctx context.Context, numericID int64) (DraftContent, error) {
	msg, err := s.st.GetMessage(ctx, numericID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return DraftContent{}, ErrDraftNotFound
		}
		return DraftContent{}, err
	}
	folder, err := s.st.GetFolder(ctx, msg.FolderID)
	if err != nil {
		return DraftContent{}, err
	}
	if folder.Role != "drafts" {
		return DraftContent{}, fmt.Errorf("%w: письмо не в черновиках", ErrDraftNotFound)
	}
	desiredID := strings.TrimSpace(msg.MessageID)
	collision := false
	if desiredID != "" {
		existing, derr := s.st.GetDraft(ctx, desiredID)
		if derr == nil {
			if existing.AccountID == msg.AccountID {
				return s.GetDraftContent(ctx, desiredID)
			}
			// Тот же Message-ID уже занят черновиком другого ящика. Это
			// бывает после смены ящика у черновика или копирования. Не
			// отдаём чужой черновик: перевыпускаем ID для этого письма.
			collision = true
		} else if !errors.Is(derr, store.ErrNotFound) {
			return DraftContent{}, derr
		}
	}
	raw, err := s.loadBody(ctx, numericID)
	if err != nil {
		return DraftContent{}, err
	}
	parsed, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return DraftContent{}, fmt.Errorf("core: разбор письма из черновиков: %w", err)
	}
	messageID := desiredID
	rekey := collision || messageID == ""
	if rekey {
		messageID = s.newUniqueDraftMessageID(ctx)
	}
	fromName, fromAddr := msg.FromName, msg.FromAddr
	if list, aerr := parsed.Header.AddressList("From"); aerr == nil && len(list) > 0 {
		if list[0].Name != "" {
			fromName = list[0].Name
		}
		if list[0].Address != "" {
			fromAddr = list[0].Address
		}
	}
	to := msg.ToAddrs
	if list, aerr := parsed.Header.AddressList("To"); aerr == nil && len(list) > 0 {
		to = joinAddressList(list)
	}
	cc := ""
	if list, aerr := parsed.Header.AddressList("Cc"); aerr == nil && len(list) > 0 {
		cc = joinAddressList(list)
	}
	bcc := ""
	if list, aerr := parsed.Header.AddressList("Bcc"); aerr == nil && len(list) > 0 {
		bcc = joinAddressList(list)
	}
	subject := msg.Subject
	if strings.TrimSpace(subject) == "" {
		subject = parsed.Header.Get("Subject")
	}
	// Bcc убираем из заголовков (адреса уже в bcc_addrs); при перевыпуске
	// ID меняем и Message-ID в сыром письме, чтобы серверная копия совпадала
	// с новой записью черновика.
	prepared := prepareDraftRaw(raw, messageID)
	draft := store.Draft{
		MessageID: messageID, AccountID: msg.AccountID, FromName: fromName, FromAddr: fromAddr,
		ToAddrs: to, CcAddrs: cc, BccAddrs: bcc, Subject: subject, Raw: prepared,
	}
	if rekey {
		err = s.st.WithTx(ctx, func(tx context.Context) error {
			if err := s.st.SaveDraft(tx, draft); err != nil {
				return err
			}
			if err := s.st.UpdateMessageMessageID(tx, numericID, messageID); err != nil {
				return err
			}
			if _, lerr := s.st.RemoveSystemLabelsForMessage(tx, msg.AccountID, desiredID); lerr != nil {
				return lerr
			}
			if desiredID != "" {
				// Убираем старую серверную копию с прежним Message-ID.
				if qerr := s.enqueueAction(tx, msg.AccountID, contracts.ActionJob{
					Kind: contracts.ActionDraftDelete, Folder: folder.Name, MessageID: desiredID,
				}); qerr != nil {
					return qerr
				}
			}
			// Кладём серверную копию с новым ID, чтобы «Черновики» не
			// потеряли письмо при следующем синке.
			if qerr := s.enqueueAction(tx, msg.AccountID, contracts.ActionJob{
				Kind: contracts.ActionDraftSave, Folder: folder.Name, MessageID: messageID, Raw: prepared,
			}); qerr != nil {
				return qerr
			}
			s.BroadcastEventCtx(tx, "mail")
			return nil
		})
	} else {
		err = s.st.SaveDraft(ctx, draft)
	}
	if err != nil {
		return DraftContent{}, err
	}
	return s.GetDraftContent(ctx, messageID)
}

func joinAddressList(list []*netmail.Address) string {
	out := make([]string, 0, len(list))
	for _, item := range list {
		if item == nil {
			continue
		}
		if item.Name != "" {
			out = append(out, item.Name+" <"+item.Address+">")
		} else {
			out = append(out, item.Address)
		}
	}
	return strings.Join(out, ", ")
}

// prepareDraftRaw убирает Bcc из сырого письма (адреса уже в bcc_addrs) и,
// если задан messageID, приводит заголовок Message-ID к нему.
func prepareDraftRaw(raw []byte, messageID string) []byte {
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return raw
	}
	header := make(textproto.MIMEHeader, len(msg.Header))
	for key, values := range msg.Header {
		header[key] = append([]string(nil), values...)
	}
	changed := false
	if header.Get("Bcc") != "" {
		header.Del("Bcc")
		changed = true
	}
	if strings.TrimSpace(messageID) != "" {
		header.Set("Message-Id", "<"+strings.TrimSpace(messageID)+">")
		changed = true
	}
	if !changed {
		return raw
	}
	var buf bytes.Buffer
	for key, values := range header {
		for _, value := range values {
			buf.WriteString(key)
			buf.WriteString(": ")
			buf.WriteString(value)
			buf.WriteString("\r\n")
		}
	}
	buf.WriteString("\r\n")
	if _, err := io.Copy(&buf, msg.Body); err != nil {
		return raw
	}
	return buf.Bytes()
}

// newUniqueDraftMessageID выдаёт Message-ID, которого нет среди локальных
// черновиков (и, на всякий случай, среди писем).
func (s *Service) newUniqueDraftMessageID(ctx context.Context) string {
	for i := 0; i < 8; i++ {
		id := generateMessageID()
		if _, err := s.st.GetDraft(ctx, id); !errors.Is(err, store.ErrNotFound) {
			continue
		}
		return id
	}
	return generateMessageID()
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
	content := DraftContent{DraftView: view, Attachments: []DraftAttachmentView{}, CloudAttachments: []CloudAttachmentView{}}
	if parsed, perr := messages.Parse(draft.Raw); perr == nil {
		cleanHTML, cleanText, cloudLinks := extractCloudAttachments(parsed.HTML, parsed.Text)
		for _, link := range cloudLinks {
			if _, err := s.st.GetFile(ctx, link.FileID); err != nil {
				continue
			}
			if _, err := s.st.GetFileLink(ctx, link.Token); err != nil {
				continue
			}
			content.CloudAttachments = append(content.CloudAttachments, link)
		}
		content.Text = cleanText
		if cleanHTML != "" {
			if html, herr := sanitizeOutgoingHTML(cleanHTML); herr == nil {
				content.HTML = html
			}
		}
		content.HasAttachments = len(parsed.Attachments) > 0
		for _, a := range parsed.Attachments {
			content.Attachments = append(content.Attachments, DraftAttachmentView{
				Index: a.Index, Filename: a.Filename, ContentType: a.ContentType, Size: a.Size,
				URL: fmt.Sprintf("%s/api/v1/drafts/%s/attachments/%d", s.cfg.BasePrefix(), url.PathEscape(draft.MessageID), a.Index),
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
	recipients := splitAddresses(draft.ToAddrs)
	recipients = append(recipients, splitAddresses(draft.CcAddrs)...)
	recipients = append(recipients, splitAddresses(draft.BccAddrs)...)
	folder, folderErr := s.folderByRole(ctx, account.ID, "drafts")
	if err := s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.st.UpsertOutbox(tx, store.Outbox{
			MessageID: messageID, AccountID: draft.AccountID, FromAddr: draft.FromAddr,
			Recipients: strings.Join(recipients, ", "), ScheduledAt: at,
			Status: "pending", Attempts: 0,
		}); err != nil {
			return err
		}
		if folderErr == nil {
			if qerr := s.enqueueAction(tx, account.ID, contracts.ActionJob{
				Kind: contracts.ActionDraftKeywords, Folder: folder.Name, MessageID: messageID,
				Add: []string{pendingKeyword}, Remove: []string{errorKeyword},
			}); qerr != nil {
				return qerr
			}
		}
		if err := s.addJournal(tx, journalSendKind, draft.AccountID, "Черновик поставлен в очередь", draft.Subject); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	}); err != nil {
		return DraftView{}, err
	}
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
	folder, folderErr := s.folderByRole(ctx, draft.AccountID, "drafts")
	return s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.st.DeleteOutbox(tx, messageID); err != nil {
			return err
		}
		if folderErr == nil {
			if qerr := s.enqueueAction(tx, draft.AccountID, contracts.ActionJob{
				Kind: contracts.ActionDraftKeywords, Folder: folder.Name, MessageID: messageID,
				Remove: []string{pendingKeyword, errorKeyword},
			}); qerr != nil {
				return qerr
			}
		}
		// Снимаем «В ожидании»/«Ошибка» сразу локально, не дожидаясь синка.
		if _, lerr := s.st.RemoveSystemLabelsForMessage(tx, draft.AccountID, messageID); lerr != nil {
			return lerr
		}
		if err := s.addJournal(tx, journalSendKind, draft.AccountID, "Отложенная отправка отменена", draft.Subject); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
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
	folder, folderErr := s.folderByRole(ctx, draft.AccountID, "drafts")
	return s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.st.DeleteOutbox(tx, messageID); err != nil {
			return err
		}
		if folderErr == nil {
			if qerr := s.enqueueAction(tx, draft.AccountID, contracts.ActionJob{
				Kind: contracts.ActionDraftDelete, Folder: folder.Name, MessageID: messageID,
			}); qerr != nil {
				return qerr
			}
		}
		if folderErr == nil {
			if _, derr := s.st.DeleteDraftCopies(tx, folder.ID, messageID); derr != nil {
				return derr
			}
		}
		if _, lerr := s.st.RemoveSystemLabelsForMessage(tx, draft.AccountID, messageID); lerr != nil {
			return lerr
		}
		if err := s.st.DeleteDraft(tx, messageID); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
}

// dropDraftStateTx убирает локальное состояние черновика, когда письмо
// уходит из папки «Черновики» обычным переносом или удалением (из списка,
// массовым действием, из другого клиента). Само письмо при этом двигает или
// удаляет ActionMove/ActionDelete, поэтому draft_delete здесь НЕ ставим.
// Outbox снимается: перенесённый или удалённый черновик отправлять нельзя.
func (s *Service) dropDraftStateTx(tx context.Context, message store.Message, sourceFolder string) error {
	if message.MessageID == "" {
		return nil
	}
	draft, err := s.st.GetDraft(tx, message.MessageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	if draft.AccountID != message.AccountID {
		return nil
	}
	hadOutbox := false
	if item, oerr := s.st.GetOutbox(tx, message.MessageID); oerr == nil && item.AccountID == message.AccountID {
		if derr := s.st.DeleteOutbox(tx, message.MessageID); derr != nil {
			return derr
		}
		hadOutbox = true
	}
	removedLabels, lerr := s.st.RemoveSystemLabelsForMessage(tx, message.AccountID, message.MessageID)
	if lerr != nil {
		return lerr
	}
	// Если на серверной копии могли остаться pending/error, снимаем их до
	// переноса/удаления письма. Действие ставится раньше ActionMove, чтобы
	// метка не уехала вместе с черновиком в другую папку.
	if sourceFolder != "" && (hadOutbox || removedLabels > 0) {
		if qerr := s.enqueueAction(tx, message.AccountID, contracts.ActionJob{
			Kind: contracts.ActionDraftKeywords, Folder: sourceFolder, MessageID: message.MessageID,
			Remove: []string{pendingKeyword, errorKeyword},
		}); qerr != nil {
			return qerr
		}
	}
	return s.st.DeleteDraft(tx, message.MessageID)
}

// dropDraftState применяет dropDraftStateTx вне уже открытой транзакции.
func (s *Service) dropDraftState(ctx context.Context, message store.Message, sourceFolder string) error {
	return s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.dropDraftStateTx(tx, message, sourceFolder); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
}

// pruneOrphanDrafts убирает записи черновиков, у которых давно нет ни
// локальной копии в «Черновиках», ни outbox, ни действий очереди. Страховка
// на случай, если черновик удалили или перенесли в другом клиенте.
func (s *Service) pruneOrphanDrafts(ctx context.Context) {
	orphans, err := s.st.ListOrphanDrafts(ctx, time.Now().Add(-time.Hour))
	if err != nil {
		s.log.Warn("черновики: поиск осиротевших", "error", err)
		return
	}
	for _, draft := range orphans {
		if derr := s.st.DeleteDraft(ctx, draft.MessageID); derr != nil {
			s.log.Warn("черновики: удаление осиротевшего", "message_id", draft.MessageID, "error", derr)
			continue
		}
		s.log.Info("черновики: убран осиротевший", "message_id", draft.MessageID, "subject", draft.Subject)
	}
}

// StartOutboxWorker запускает обработку отложенных писем.
func (s *Service) StartOutboxWorker(ctx context.Context) {
	go func() {
		s.restoreSnoozed(ctx)
		s.reconcileSentDrafts(ctx)
		s.pruneOrphanDrafts(ctx)
		timer := time.NewTicker(15 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				s.processOutbox(ctx)
				s.reconcileSentDrafts(ctx)
				s.pruneOrphanDrafts(ctx)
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
	if draft.AccountID != item.AccountID {
		_ = s.st.UpsertOutbox(ctx, store.Outbox{
			MessageID: item.MessageID, AccountID: item.AccountID, FromAddr: item.FromAddr,
			Recipients: item.Recipients, ScheduledAt: item.ScheduledAt, Attempts: item.Attempts,
			Status: "manual", LastError: "черновик из другого ящика",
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
	// Успех: письмо ушло. Сначала фиксируем результат (outbox/черновик), чтобы
	// повторный проход не отправил письмо ещё раз, затем убираем локальную
	// копию из «Черновиков» и метку «В ожидании», не дожидаясь синка.
	s.deleteDraftCopy(ctx, draft)
	if err := s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.st.DeleteOutbox(tx, item.MessageID); err != nil {
			return err
		}
		if err := s.st.DeleteDraft(tx, item.MessageID); err != nil {
			return err
		}
		s.trackAwaitingReply(tx, item.AccountID, draft)
		if err := s.addJournal(tx, journalSendKind, item.AccountID,
			"Письмо отправлено: "+item.Recipients, draft.Subject); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	}); err != nil {
		// Письмо уже ушло: что бы ни случилось с локальной записью, повторять
		// отправку нельзя. Убираем outbox/черновик отдельно и логируем.
		s.log.Error("отправка: фиксация результата", "message_id", item.MessageID, "error", err)
		_ = s.st.DeleteOutbox(ctx, item.MessageID)
		_ = s.st.DeleteDraft(ctx, item.MessageID)
	}
	s.cleanupSentDraft(ctx, item.AccountID, item.MessageID)
	s.appendSentCopy(ctx, item.AccountID, draft.Raw)
}

// cleanupSentDraft сразу убирает локальную копию отправленного черновика из
// «Черновиков» и метку состояния. Серверную копию удаляет действие
// ActionDraftDelete (если прямая попытка не удалась).
func (s *Service) cleanupSentDraft(ctx context.Context, accountID int64, messageID string) {
	folder, folderErr := s.folderByRole(ctx, accountID, "drafts")
	err := s.st.WithTx(ctx, func(tx context.Context) error {
		if folderErr == nil {
			if _, derr := s.st.DeleteDraftCopies(tx, folder.ID, messageID); derr != nil {
				return derr
			}
			if qerr := s.enqueueAction(tx, accountID, contracts.ActionJob{
				Kind: contracts.ActionDraftDelete, Folder: folder.Name, MessageID: messageID,
			}); qerr != nil {
				return qerr
			}
		}
		if _, lerr := s.st.RemoveSystemLabelsForMessage(tx, accountID, messageID); lerr != nil {
			return lerr
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
	if err != nil {
		s.log.Warn("отправка: уборка черновика", "message_id", messageID, "error", err)
	}
}

// reconcileSentDrafts подчищает копии, оставшиеся в «Черновиках» с меткой
// «В ожидании» после отправки или снятия: у них уже нет ни черновика, ни
// очереди. Вызывается при старте и по таймеру, лечит старые зависшие случаи.
func (s *Service) reconcileSentDrafts(ctx context.Context) {
	items, err := s.st.ListPendingDraftCopies(ctx)
	if err != nil {
		s.log.Warn("отправка: поиск оставшихся черновиков", "error", err)
		return
	}
	for _, item := range items {
		folder, ferr := s.st.GetFolder(ctx, item.FolderID)
		if ferr != nil {
			continue
		}
		err := s.st.WithTx(ctx, func(tx context.Context) error {
			if _, derr := s.st.DeleteDraftCopies(tx, item.FolderID, item.MessageID); derr != nil {
				return derr
			}
			if _, lerr := s.st.RemoveSystemLabelsForMessage(tx, item.AccountID, item.MessageID); lerr != nil {
				return lerr
			}
			if qerr := s.enqueueAction(tx, item.AccountID, contracts.ActionJob{
				Kind: contracts.ActionDraftDelete, Folder: folder.Name, MessageID: item.MessageID,
			}); qerr != nil {
				return qerr
			}
			s.BroadcastEventCtx(tx, "mail")
			return nil
		})
		if err != nil {
			s.log.Warn("отправка: уборка оставшегося черновика", "message_id", item.MessageID, "error", err)
			continue
		}
		s.log.Info("отправка: убран оставшийся черновик", "message_id", item.MessageID)
	}
}

func (s *Service) handleDraftSendError(ctx context.Context, item store.Outbox, draft store.Draft, sendErr error) {
	attempts := item.Attempts + 1
	// Неопределённый результат (обрыв после точки) не повторяем: письмо могло
	// уйти, автоматический повтор создал бы дубль. Пользователь сам проверит
	// «Отправленные» и решит, отправлять ли ещё раз.
	ambiguous := contracts.IsAmbiguousSendError(sendErr)
	permanent := permanentSendError(sendErr) || ambiguous
	status := "pending"
	next := time.Now()
	if permanent || attempts >= len(retryDelays)+1 {
		status = "error"
	} else {
		next = time.Now().Add(retryDelays[attempts-1])
	}
	folder, folderErr := s.folderByRole(ctx, item.AccountID, "drafts")
	_ = s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.st.UpsertOutbox(tx, store.Outbox{
			MessageID: item.MessageID, AccountID: item.AccountID, FromAddr: item.FromAddr,
			Recipients: item.Recipients, ScheduledAt: next, Attempts: attempts,
			Status: status, LastError: sendErr.Error(),
		}); err != nil {
			return err
		}
		if status == "error" && folderErr == nil {
			if qerr := s.enqueueAction(tx, item.AccountID, contracts.ActionJob{
				Kind: contracts.ActionDraftKeywords, Folder: folder.Name, MessageID: item.MessageID,
				Add: []string{errorKeyword}, Remove: []string{pendingKeyword},
			}); qerr != nil {
				return qerr
			}
		}
		if err := s.addJournal(tx, journalSendKind, item.AccountID, "Ошибка отправки черновика", sendErr.Error()); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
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
	folder, err := s.folderByRole(ctx, draft.AccountID, "drafts")
	if err != nil {
		return
	}
	session, serr := s.openAccountSession(ctx, draft.AccountID)
	if serr != nil {
		s.log.Warn("отправка: сессия для удаления черновика", "message_id", draft.MessageID, "error", serr)
		return
	}
	defer session.Close()
	if derr := session.DeleteByMessageID(ctx, folder.Name, draft.MessageID); derr != nil {
		s.log.Warn("отправка: серверная копия черновика не удалена, повторит очередь действий",
			"message_id", draft.MessageID, "error", derr)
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
		FromAddr: draft.FromAddr, To: draft.ToAddrs, CcAddrs: draft.CcAddrs, BccAddrs: draft.BccAddrs, Subject: draft.Subject,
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
