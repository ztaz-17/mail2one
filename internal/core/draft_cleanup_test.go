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

// TestDraftSameMessageIDAcrossAccounts: одинаковый Message-ID у черновиков
// разных ящиков не должен открывать чужой черновик. Письмо из «Черновиков»
// первого ящика перевыпускает ID, старый черновик второго остаётся своим.
func TestDraftSameMessageIDAcrossAccounts(t *testing.T) {
	ctx := context.Background()
	svc, account1, _ := newLocalLabelService(t)
	drafts1, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: account1, Name: "Drafts", Role: "drafts", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	account2, err := svc.st.InsertAccount(ctx, store.Account{
		Email: "other@example.org", Name: "Other", Color: "#188038", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: account2, Name: "Drafts", Role: "drafts", UIDValidity: 1}); err != nil {
		t.Fatal(err)
	}
	// Черновик второго ящика занимает общий Message-ID.
	if _, err := svc.SaveDraft(ctx, DraftInput{
		DraftID: "shared@test", AccountID: account2, FromName: "Other", FromAddr: "other@example.org",
		To: "to@example.org", Subject: "Чужой черновик", Text: "Текст второго ящика",
	}); err != nil {
		t.Fatal(err)
	}
	raw := []byte("From: ztaz <ztaz@unr.ru>\r\nTo: to@example.org\r\nSubject: Черновик unr\r\nMessage-ID: <shared@test>\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nТекст первого ящика")
	msgID, err := svc.st.UpsertMessage(ctx, store.Message{
		AccountID: account1, FolderID: drafts1, UID: 5, MessageID: "shared@test",
		Subject: "Черновик unr", FromName: "ztaz", FromAddr: "ztaz@unr.ru", ToAddrs: "to@example.org", Date: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.st.SetBody(ctx, msgID, raw, "Текст первого ящика", false); err != nil {
		t.Fatal(err)
	}
	content, err := svc.EditMessageAsDraft(ctx, msgID)
	if err != nil {
		t.Fatal(err)
	}
	if content.MessageID == "shared@test" {
		t.Fatal("конфликтный черновик должен получить новый Message-ID")
	}
	if content.AccountID != account1 || content.FromAddr != "ztaz@unr.ru" || content.FromName != "ztaz" {
		t.Fatalf("открылся чужой черновик: %+v", content.DraftView)
	}
	if content.Subject != "Черновик unr" || !strings.Contains(content.Text, "Текст первого ящика") {
		t.Fatalf("содержимое первого ящика потеряно: %+v", content)
	}
	old, err := svc.st.GetDraft(ctx, "shared@test")
	if err != nil || old.AccountID != account2 {
		t.Fatalf("черновик второго ящика пострадал: %+v, %v", old, err)
	}
	fresh, err := svc.st.GetDraft(ctx, content.MessageID)
	if err != nil || fresh.AccountID != account1 || fresh.FromAddr != "ztaz@unr.ru" {
		t.Fatalf("новый черновик первого ящика: %+v, %v", fresh, err)
	}
	if !bytes.Contains(fresh.Raw, []byte("<"+content.MessageID+">")) {
		t.Fatalf("в сыром черновике старый Message-ID: %s", fresh.Raw[:minInt(len(fresh.Raw), 200)])
	}
	msg, _ := svc.st.GetMessage(ctx, msgID)
	if msg.MessageID != content.MessageID {
		t.Fatalf("локальная копия не переведена на новый ID: %q", msg.MessageID)
	}
	if !msg.Seen {
		t.Fatal("черновик после смены ящика не должен становиться непрочитанным")
	}
	jobs := queuedJobs(t, svc)
	foundDelete, foundSave := false, false
	for _, job := range jobs {
		if job.AccountID != account1 {
			continue
		}
		if job.Kind == contracts.ActionDraftDelete && job.MessageID == "shared@test" {
			foundDelete = true
		}
		if job.Kind == contracts.ActionDraftSave && job.MessageID == content.MessageID {
			foundSave = true
		}
	}
	if !foundDelete || !foundSave {
		t.Fatalf("ожидались draft_delete старого и draft_save нового ID: %+v", jobs)
	}
}

// TestSaveDraftSwitchAccountMovesDraft: смена ящика у черновика переносит его
// в новый ящик с новым Message-ID, убирает старую копию и не оставляет дубль.
func TestSaveDraftSwitchAccountMovesDraft(t *testing.T) {
	ctx := context.Background()
	svc, account1, _ := newLocalLabelService(t)
	drafts1, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: account1, Name: "Drafts", Role: "drafts", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	account2, err := svc.st.InsertAccount(ctx, store.Account{
		Email: "other@example.org", Name: "Other", Color: "#188038", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: account2, Name: "Drafts", Role: "drafts", UIDValidity: 1}); err != nil {
		t.Fatal(err)
	}
	first, err := svc.SaveDraft(ctx, DraftInput{
		AccountID: account1, FromName: "ztaz", FromAddr: "ztaz@unr.ru",
		To: "to@example.org", Subject: "Исходный", Text: "Текст",
	})
	if err != nil {
		t.Fatal(err)
	}
	localID := seedDraftCopy(t, svc, account1, drafts1, 9, first.MessageID, 20)
	// Меняем ящик и сохраняем тот же DraftID.
	moved, err := svc.SaveDraft(ctx, DraftInput{
		DraftID: first.MessageID, AccountID: account2, FromName: "Other", FromAddr: "other@example.org",
		To: "to@example.org", Subject: "Перенесённый", Text: "Текст",
	})
	if err != nil {
		t.Fatal(err)
	}
	if moved.MessageID == first.MessageID || moved.AccountID != account2 {
		t.Fatalf("перенос черновика: %+v", moved)
	}
	if _, err := svc.st.GetDraft(ctx, first.MessageID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("старый черновик остался: %v", err)
	}
	if _, err := svc.st.GetMessage(ctx, localID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("старая локальная копия осталась: %v", err)
	}
	if labels, _ := svc.st.MessageLabels(ctx, localID); len(labels) != 0 {
		t.Fatalf("метки старой копии остались: %+v", labels)
	}
	saved, err := svc.st.GetDraft(ctx, moved.MessageID)
	if err != nil || saved.AccountID != account2 || saved.FromAddr != "other@example.org" {
		t.Fatalf("новый черновик: %+v, %v", saved, err)
	}
	jobs := queuedJobs(t, svc)
	foundDelete, foundSave := false, false
	for _, job := range jobs {
		if job.Kind == contracts.ActionDraftDelete && job.AccountID == account1 && job.MessageID == first.MessageID {
			foundDelete = true
		}
		if job.Kind == contracts.ActionDraftSave && job.AccountID == account2 && job.MessageID == moved.MessageID {
			foundSave = true
		}
	}
	if !foundDelete || !foundSave {
		t.Fatalf("ожидались удаление старой копии и сохранение новой: %+v", jobs)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TestDraftMoveFromListClearsDraftState: перенос черновика из списка в другую
// папку убирает запись drafts, outbox и метки, но НЕ ставит draft_delete:
// само письмо переносит ActionMove, серверная копия остаётся в новой папке.
func TestDraftMoveFromListClearsDraftState(t *testing.T) {
	ctx := context.Background()
	svc, accountID, inboxID := newLocalLabelService(t)
	drafts, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Drafts", Role: "drafts", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	view, err := svc.SaveDraft(ctx, DraftInput{
		AccountID: accountID, FromName: "me", FromAddr: "me@mail.ru",
		To: "to@example.org", Subject: "Черновик из списка", Text: "Текст",
	})
	if err != nil {
		t.Fatal(err)
	}
	localID := seedDraftCopy(t, svc, accountID, drafts, 11, view.MessageID, 30)
	if err := svc.st.UpsertOutbox(ctx, store.Outbox{
		MessageID: view.MessageID, AccountID: accountID, FromAddr: "me@mail.ru",
		Recipients: "to@example.org", ScheduledAt: time.Now().Add(time.Minute), Status: "pending",
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.MoveMessage(ctx, localID, inboxID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.st.GetDraft(ctx, view.MessageID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("запись черновика осталась после переноса: %v", err)
	}
	if _, err := svc.st.GetOutbox(ctx, view.MessageID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("outbox остался после переноса: %v", err)
	}
	if _, err := svc.st.GetMessage(ctx, localID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("локальная копия осталась: %v", err)
	}
	if labels, _ := svc.st.MessageLabels(ctx, localID); len(labels) != 0 {
		t.Fatalf("метки остались: %+v", labels)
	}
	jobs := queuedJobs(t, svc)
	foundMove, foundKeywords := false, false
	var moveID, keywordsID int64
	for _, job := range jobs {
		if job.Kind == contracts.ActionDraftDelete && job.MessageID == view.MessageID {
			t.Fatalf("перенос черновика не должен ставить draft_delete: %+v", job)
		}
		if job.Kind == contracts.ActionDraftKeywords && job.MessageID == view.MessageID && job.Folder == "Drafts" {
			hasPending, hasError := false, false
			for _, key := range job.Remove {
				if key == pendingKeyword {
					hasPending = true
				}
				if key == errorKeyword {
					hasError = true
				}
			}
			if hasPending && hasError {
				foundKeywords = true
				keywordsID = job.ID
			}
		}
		if job.Kind == contracts.ActionMove && job.MessageID == view.MessageID && job.Target == "INBOX" {
			foundMove = true
			moveID = job.ID
		}
	}
	if !foundMove {
		t.Fatalf("ожидался ActionMove в INBOX: %+v", jobs)
	}
	if !foundKeywords || keywordsID > moveID {
		t.Fatalf("снятие pending/error должно идти до переноса: %+v", jobs)
	}
}

// TestDraftDeleteFromListClearsDraftState: удаление черновика из списка
// (в Корзину) отменяет отложенную отправку и убирает запись drafts/метки,
// не ставя отдельный draft_delete.
func TestDraftDeleteFromListClearsDraftState(t *testing.T) {
	ctx := context.Background()
	svc, accountID, _ := newLocalLabelService(t)
	drafts, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Drafts", Role: "drafts", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Trash", Role: "trash", UIDValidity: 1}); err != nil {
		t.Fatal(err)
	}
	view, err := svc.SaveDraft(ctx, DraftInput{
		AccountID: accountID, FromName: "me", FromAddr: "me@mail.ru",
		To: "to@example.org", Subject: "Удаляемый черновик", Text: "Текст",
	})
	if err != nil {
		t.Fatal(err)
	}
	localID := seedDraftCopy(t, svc, accountID, drafts, 12, view.MessageID, 31)
	if err := svc.st.UpsertOutbox(ctx, store.Outbox{
		MessageID: view.MessageID, AccountID: accountID, FromAddr: "me@mail.ru",
		Recipients: "to@example.org", ScheduledAt: time.Now().Add(time.Minute), Status: "pending",
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteMessage(ctx, localID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.st.GetDraft(ctx, view.MessageID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("запись черновика осталась после удаления: %v", err)
	}
	if _, err := svc.st.GetOutbox(ctx, view.MessageID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("outbox остался после удаления: %v", err)
	}
	jobs := queuedJobs(t, svc)
	for _, job := range jobs {
		if job.Kind == contracts.ActionDraftDelete && job.MessageID == view.MessageID {
			t.Fatalf("удаление черновика в Корзину не должно ставить draft_delete: %+v", job)
		}
	}
}
