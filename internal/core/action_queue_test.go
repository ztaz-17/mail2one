package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/store"
)

type failDialer struct{}

func (failDialer) Open(context.Context, contracts.AccountConfig) (MailSession, error) {
	return nil, errors.New("сеть не должна вызываться из локального действия")
}

// TestFlagActionIsLocalFirst: прочитанность и звезда меняются в локальной
// базе сразу, а команда IMAP уходит в очередь; недоступный сервер не мешает.
func TestFlagActionIsLocalFirst(t *testing.T) {
	ctx := context.Background()
	svc, accountID, folderID := newLocalLabelService(t)
	messageID, err := svc.st.UpsertMessage(ctx, store.Message{
		AccountID: accountID, FolderID: folderID, UID: 7, Subject: "Письмо",
		FromAddr: "a@example.org", Date: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.dialer = failDialer{}
	if err := svc.SetMessageFlagged(ctx, messageID, true); err != nil {
		t.Fatalf("звезда не должна зависеть от сети: %v", err)
	}
	if err := svc.SetMessageSeen(ctx, messageID, true); err != nil {
		t.Fatalf("прочитанность не должна зависеть от сети: %v", err)
	}
	message, err := svc.st.GetMessage(ctx, messageID)
	if err != nil {
		t.Fatal(err)
	}
	if !message.Flagged || !message.Seen {
		t.Fatalf("локальные флаги не изменились: %+v", message)
	}
	jobs := queuedJobs(t, svc)
	if len(jobs) != 2 {
		t.Fatalf("ожидалось 2 задания в очереди: %+v", jobs)
	}
	for _, job := range jobs {
		if job.Kind != contracts.ActionFlags || job.Folder != "INBOX" || job.UID != 7 {
			t.Fatalf("неверное задание флагов: %+v", job)
		}
	}
	// Воркер получает задания и убирает их после выполнения.
	due, err := svc.NextActions(ctx, 10)
	if err != nil || len(due) != 2 {
		t.Fatalf("NextActions: %v, %d", err, len(due))
	}
	for _, job := range due {
		if err := svc.CompleteAction(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	if left := svc.PendingActionsCount(ctx); left != 0 {
		t.Fatalf("очередь не опустела: %d", left)
	}
}

// TestBulkFolderMarkReadLocal: «вся папка прочитана» применяется локально и
// ставит одно задание flags с UID-ами, а не открывает IMAP на каждое письмо.
func TestBulkFolderMarkReadLocal(t *testing.T) {
	ctx := context.Background()
	svc, accountID, folderID := newLocalLabelService(t)
	for i := 1; i <= 3; i++ {
		if _, err := svc.st.UpsertMessage(ctx, store.Message{
			AccountID: accountID, FolderID: folderID, UID: uint32(i), Subject: "Письмо",
			FromAddr: "a@example.org", Date: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	svc.dialer = failDialer{}
	result, err := svc.BulkFolderAction(ctx, folderID, "mark_read")
	if err != nil || result.Updated != 3 {
		t.Fatalf("массовое прочтение: %+v, %v", result, err)
	}
	folder, err := svc.st.GetFolder(ctx, folderID)
	if err != nil || folder.Unread != 0 {
		t.Fatalf("непрочитанных осталось: %+v, %v", folder, err)
	}
	jobs := queuedJobs(t, svc)
	if len(jobs) != 1 || jobs[0].Kind != contracts.ActionFlags || len(jobs[0].UIDs) != 3 {
		t.Fatalf("ожидалось одно задание flags на 3 письма: %+v", jobs)
	}
}

// TestSyncDeferredWhileActionsPending: пока в action_queue есть локальные
// изменения, проход синка не должен затирать их устаревшими данными с сервера.
func TestSyncDeferredWhileActionsPending(t *testing.T) {
	ctx := context.Background()
	svc, accountID, folderID := newLocalLabelService(t)
	messageID, err := svc.st.UpsertMessage(ctx, store.Message{
		AccountID: accountID, FolderID: folderID, UID: 9, Subject: "Письмо",
		FromAddr: "a@example.org", Date: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.dialer = failDialer{}
	if err := svc.SetMessageSeen(ctx, messageID, true); err != nil {
		t.Fatal(err)
	}
	account, err := svc.st.GetAccount(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.syncAccountFolders(ctx, account, ""); !errors.Is(err, errSyncDeferred) {
		t.Fatalf("синхронизация должна отложиться при очереди действий: %v", err)
	}
	// После выполнения очереди синк снова разрешён.
	jobs := queuedJobs(t, svc)
	if len(jobs) != 1 {
		t.Fatalf("ожидалось одно задание: %+v", jobs)
	}
	if err := svc.CompleteAction(ctx, jobs[0]); err != nil {
		t.Fatal(err)
	}
	if svc.actionsPending(ctx) {
		t.Fatal("очередь должна быть пуста")
	}
}

// TestLocalActionWritesEventOutbox: локальное действие пишет событие mail в
// SQLite-Outbox, чтобы web-процесс отдал SSE без памяти core.
func TestLocalActionWritesEventOutbox(t *testing.T) {
	ctx := context.Background()
	svc, accountID, folderID := newLocalLabelService(t)
	messageID, err := svc.st.UpsertMessage(ctx, store.Message{
		AccountID: accountID, FolderID: folderID, UID: 11, Subject: "Письмо",
		FromAddr: "a@example.org", Date: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetMessageSeen(ctx, messageID, true); err != nil {
		t.Fatal(err)
	}
	events, err := svc.EventsAfter(ctx, 0, 10)
	if err != nil || len(events) == 0 {
		t.Fatalf("событие не записано: %+v, %v", events, err)
	}
	last := events[len(events)-1]
	if last.Type != "mail" {
		t.Fatalf("ожидалось событие mail, получили %q", last.Type)
	}
}
