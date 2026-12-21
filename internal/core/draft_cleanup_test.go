package core

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/store"
)

type cleanupSession struct {
	MailSession
	deleted  int
	appended int
}

func (s *cleanupSession) DeleteByMessageID(context.Context, string, string) error {
	s.deleted++
	return nil
}

func (s *cleanupSession) Append(context.Context, string, []byte, []string) error {
	s.appended++
	return nil
}

func (s *cleanupSession) Close() error { return nil }

type cleanupDialer struct{ session *cleanupSession }

func (d cleanupDialer) Open(context.Context, contracts.AccountConfig) (MailSession, error) {
	return d.session, nil
}

func seedDraftCopy(t *testing.T, svc *Service, accountID, draftsID, msgID int64, messageID string, uid uint32) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := svc.st.UpsertMessage(ctx, store.Message{
		AccountID: accountID, FolderID: draftsID, UID: uid, MessageID: messageID,
		Subject: "Черновик", FromAddr: "me@mail.ru", Date: time.Now(), Draft: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.st.EnsureSystemLabel(ctx, pendingKeyword, "", "teal", pendingKeyword); err != nil {
		t.Fatal(err)
	}
	labels, err := svc.st.ListLabels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var pendingID int64
	for _, label := range labels {
		if label.SystemKey == pendingKeyword {
			pendingID = label.ID
		}
	}
	if pendingID == 0 {
		t.Fatal("метка pending не найдена")
	}
	if err := svc.st.SetMessageLabels(ctx, id, []int64{pendingID}); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestSentDraftLeavesNoLocalCopy: после успешной отправки локальная копия
// черновика и метка «В ожидании» исчезают сразу, не дожидаясь синка.
func TestSentDraftLeavesNoLocalCopy(t *testing.T) {
	ctx := context.Background()
	svc, accountID, _ := newLocalLabelService(t)
	drafts, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Drafts", Role: "drafts", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Sent", Role: "sent", UIDValidity: 1}); err != nil {
		t.Fatal(err)
	}
	session := &cleanupSession{}
	svc.dialer = cleanupDialer{session: session}
	svc.sender = &recordingSender{}

	view, err := svc.SaveDraft(ctx, DraftInput{
		AccountID: accountID, FromName: "Я", FromAddr: "me@mail.ru",
		To: "to@example.org", Subject: "Тема", Text: "Текст",
	})
	if err != nil {
		t.Fatal(err)
	}
	localID := seedDraftCopy(t, svc, accountID, drafts, 1, view.MessageID, 10)
	// Планируем в будущем, чтобы фоновый воркер не отправил сам.
	if _, err := svc.ScheduleDraft(ctx, view.MessageID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	outbox, err := svc.st.GetOutbox(ctx, view.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	svc.processOutboxItem(ctx, outbox)

	if _, err := svc.st.GetDraft(ctx, view.MessageID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("черновик остался в базе: %v", err)
	}
	if _, err := svc.st.GetOutbox(ctx, view.MessageID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("outbox остался: %v", err)
	}
	if _, err := svc.st.GetMessage(ctx, localID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("локальная копия осталась в «Черновиках»: %v", err)
	}
	if list, _ := svc.st.ListMessages(ctx, drafts, 0, 0, 100); len(list) != 0 {
		t.Fatalf("в «Черновиках» остались строки: %+v", list)
	}
	if labels, _ := svc.st.MessageLabels(ctx, localID); len(labels) != 0 {
		t.Fatalf("метки черновика остались: %+v", labels)
	}
	if session.deleted != 1 || session.appended != 1 {
		t.Fatalf("IMAP: deleted=%d appended=%d, ожидалось 1/1", session.deleted, session.appended)
	}
	// Серверную копию подчистит действие, даже если прямая попытка не удалась.
	foundDelete := false
	for _, job := range queuedJobs(t, svc) {
		if job.Kind == contracts.ActionDraftDelete && job.MessageID == view.MessageID {
			foundDelete = true
		}
	}
	if !foundDelete {
		t.Fatalf("нет действия draft_delete (draft=%s)", view.MessageID)
	}
}

// TestPendingDraftCopiesReconciled: старый зависший черновик с «В ожидании»
// без записи черновика и outbox убирается фоновой сверкой.
func TestPendingDraftCopiesReconciled(t *testing.T) {
	ctx := context.Background()
	svc, accountID, _ := newLocalLabelService(t)
	drafts, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Drafts", Role: "drafts", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	session := &cleanupSession{}
	svc.dialer = cleanupDialer{session: session}
	view, err := svc.SaveDraft(ctx, DraftInput{
		AccountID: accountID, FromName: "Я", FromAddr: "me@mail.ru",
		To: "to@example.org", Subject: "Зависший", Text: "Текст",
	})
	if err != nil {
		t.Fatal(err)
	}
	localID := seedDraftCopy(t, svc, accountID, drafts, 2, view.MessageID, 11)
	// Черновик уже удалён (как после успешной отправки старой версией), outbox нет.
	if err := svc.st.DeleteDraft(ctx, view.MessageID); err != nil {
		t.Fatal(err)
	}
	svc.reconcileSentDrafts(ctx)
	if _, err := svc.st.GetMessage(ctx, localID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("зависшая копия не убрана: %v", err)
	}
	if labels, _ := svc.st.MessageLabels(ctx, localID); len(labels) != 0 {
		t.Fatalf("метки зависшей копии остались: %+v", labels)
	}
	found := false
	for _, job := range queuedJobs(t, svc) {
		if job.Kind == contracts.ActionDraftDelete && job.MessageID == view.MessageID {
			found = true
		}
	}
	if !found {
		t.Fatalf("нет действия удаления серверной копии")
	}
}

// TestCancelAndDeleteDraftClearLocalCopy: отмена снимает «В ожидании» сразу,
// а удаление черновика сразу убирает его локальную копию.
func TestCancelAndDeleteDraftClearLocalCopy(t *testing.T) {
	ctx := context.Background()
	svc, accountID, _ := newLocalLabelService(t)
	drafts, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Drafts", Role: "drafts", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	view, err := svc.SaveDraft(ctx, DraftInput{
		AccountID: accountID, FromName: "Я", FromAddr: "me@mail.ru",
		To: "to@example.org", Subject: "Отмена", Text: "Текст",
	})
	if err != nil {
		t.Fatal(err)
	}
	localID := seedDraftCopy(t, svc, accountID, drafts, 3, view.MessageID, 12)
	if _, err := svc.ScheduleDraft(ctx, view.MessageID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := svc.CancelDraftSend(ctx, view.MessageID); err != nil {
		t.Fatal(err)
	}
	if labels, _ := svc.st.MessageLabels(ctx, localID); len(labels) != 0 {
		t.Fatalf("после отмены осталась метка «В ожидании»: %+v", labels)
	}
	if _, err := svc.st.GetMessage(ctx, localID); err != nil {
		t.Fatalf("черновик должен остаться после отмены: %v", err)
	}
	if err := svc.DeleteDraft(ctx, view.MessageID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.st.GetMessage(ctx, localID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("после удаления черновика локальная копия осталась: %v", err)
	}
}

// TestEditMovedMessageAsDraft: письмо, перенесённое в «Черновики» из другой
// папки, открывается в редакторе; адреса, тема, текст и Bcc сохраняются,
// Bcc убирается из заголовков черновика.
func TestEditMovedMessageAsDraft(t *testing.T) {
	ctx := context.Background()
	svc, accountID, inboxID := newLocalLabelService(t)
	drafts, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Drafts", Role: "drafts", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("From: Test <test@example.org>\r\n" +
		"To: to@example.org\r\n" +
		"Cc: copy@example.org\r\n" +
		"Bcc: hidden@example.org\r\n" +
		"Subject: Перенесено из отправленных\r\n" +
		"Message-ID: <moved@test>\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n\r\n" +
		"Тело перенесённого письма")
	msgID, err := svc.st.UpsertMessage(ctx, store.Message{
		AccountID: accountID, FolderID: drafts, UID: 7, MessageID: "moved@test",
		Subject: "Перенесено из отправленных", FromName: "Test", FromAddr: "test@example.org",
		ToAddrs: "to@example.org", Date: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.st.SetBody(ctx, msgID, raw, "Тело перенесённого письма", false); err != nil {
		t.Fatal(err)
	}
	content, err := svc.EditMessageAsDraft(ctx, msgID)
	if err != nil {
		t.Fatal(err)
	}
	if content.MessageID != "moved@test" || content.Subject != "Перенесено из отправленных" {
		t.Fatalf("шапка черновика: %+v", content.DraftView)
	}
	if content.To != "to@example.org" || content.CcAddrs != "copy@example.org" || content.BccAddrs != "hidden@example.org" {
		t.Fatalf("адреса: to=%q cc=%q bcc=%q", content.To, content.CcAddrs, content.BccAddrs)
	}
	if content.FromName != "Test" || content.FromAddr != "test@example.org" {
		t.Fatalf("отправитель: %q <%q>", content.FromName, content.FromAddr)
	}
	if !strings.Contains(content.Text, "Тело перенесённого письма") {
		t.Fatalf("текст не перенесён: %q", content.Text)
	}
	draft, err := svc.st.GetDraft(ctx, "moved@test")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(draft.Raw, []byte("Bcc:")) {
		t.Fatal("Bcc остался в заголовках черновика")
	}
	// Повторное открытие не плодит записи.
	if _, err := svc.EditMessageAsDraft(ctx, msgID); err != nil {
		t.Fatal(err)
	}
	list, _ := svc.st.ListDrafts(ctx)
	if len(list) != 1 {
		t.Fatalf("ожидался один черновик, получилось %d", len(list))
	}
	// Письмо не из «Черновиков» в редактор так не открывается.
	other, err := svc.st.UpsertMessage(ctx, store.Message{
		AccountID: accountID, FolderID: inboxID, UID: 8, MessageID: "other@test",
		Subject: "Входящее", FromAddr: "a@example.org", ToAddrs: "me@mail.ru", Date: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EditMessageAsDraft(ctx, other); !errors.Is(err, ErrDraftNotFound) {
		t.Fatalf("письмо из INBOX не должно открываться как черновик: %v", err)
	}
}
