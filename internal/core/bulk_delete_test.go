package core

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/store"
)

// queuedJobs читает action_queue как задания sync-воркеру.
func queuedJobs(t *testing.T, svc *Service) []contracts.ActionJob {
	t.Helper()
	rows, err := svc.st.ListPendingActions(context.Background(), 1000)
	if err != nil {
		t.Fatal(err)
	}
	jobs := make([]contracts.ActionJob, 0, len(rows))
	for _, row := range rows {
		var job contracts.ActionJob
		if err := json.Unmarshal([]byte(row.Payload), &job); err != nil {
			t.Fatalf("payload очереди: %v", err)
		}
		job.ID = row.ID
		job.AccountID = row.AccountID
		jobs = append(jobs, job)
	}
	return jobs
}

// TestUnifiedDelete проверяет единственное правило удаления и локальную
// запись: вне Корзины письмо уходит в Корзину, в Корзине стирается навсегда.
// HTTP-ответ не ждёт IMAP: локальная база меняется сразу, сеть - в очереди.
func TestUnifiedDelete(t *testing.T) {
	ctx := context.Background()
	svc, accountID, inboxID := newLocalLabelService(t)
	trashID, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Trash", Role: "trash", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	// Сервер недоступен: локальные действия не должны от него зависеть.
	svc.dialer = fakeDeleteDialer{session: &fakeDeleteSession{}}
	addMessage := func(folderID int64, uid uint32, subject string) int64 {
		t.Helper()
		id, err := svc.st.UpsertMessage(ctx, store.Message{
			AccountID: accountID, FolderID: folderID, UID: uid, Subject: subject,
			FromAddr: "a@example.org", Date: time.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	inboxMessage := addMessage(inboxID, 1, "Входящее")
	trashMessage := addMessage(trashID, 2, "В корзине")

	// Массовое действие «delete» для письма из Корзины стирает локально сразу.
	changed, err := svc.bulkActionOne(ctx, trashMessage, "delete", 0)
	if err != nil || !changed {
		t.Fatalf("delete в Корзине: changed=%v err=%v", changed, err)
	}
	if _, err := svc.st.GetMessage(ctx, trashMessage); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("письмо из Корзины осталось в базе: %v", err)
	}
	jobs := queuedJobs(t, svc)
	if len(jobs) != 1 || jobs[0].Kind != contracts.ActionDelete || jobs[0].UID != 2 || jobs[0].Folder != "Trash" {
		t.Fatalf("ожидалось удаление на сервере в очереди: %+v", jobs)
	}

	// То же действие для обычного письма локально убирает его из Входящих и
	// ставит перенос в Корзину в очередь; счётчик Корзины обновляется сразу.
	changed, err = svc.bulkActionOne(ctx, inboxMessage, "delete", 0)
	if err != nil || !changed {
		t.Fatalf("delete вне Корзины: changed=%v err=%v", changed, err)
	}
	if _, err := svc.st.GetMessage(ctx, inboxMessage); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("письмо осталось во Входящих: %v", err)
	}
	trashFolder, err := svc.st.GetFolder(ctx, trashID)
	if err != nil {
		t.Fatal(err)
	}
	if trashFolder.Total != 1 {
		t.Fatalf("счётчик Корзины не обновился оптимистично: %d", trashFolder.Total)
	}
	jobs = queuedJobs(t, svc)
	if len(jobs) != 2 || jobs[1].Kind != contracts.ActionMove || jobs[1].Target != "Trash" || jobs[1].UID != 1 {
		t.Fatalf("ожидался перенос в Корзину в очереди: %+v", jobs)
	}

	// Одиночное удаление работает по тому же правилу и тоже без сети.
	trashMessage2 := addMessage(trashID, 3, "В корзине 2")
	if err := svc.deleteMessage(ctx, trashMessage2, false); err != nil {
		t.Fatalf("одиночное удаление из Корзины: %v", err)
	}
	inboxMessage2 := addMessage(inboxID, 4, "Ещё входящее")
	if err := svc.deleteMessage(ctx, inboxMessage2, false); err != nil {
		t.Fatalf("одиночное удаление из Входящих: %v", err)
	}
	if _, err := svc.st.GetMessage(ctx, trashMessage2); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("одиночное удаление из Корзины не локальное: %v", err)
	}
	if _, err := svc.st.GetMessage(ctx, inboxMessage2); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("одиночное удаление из Входящих не локальное: %v", err)
	}
	if len(queuedJobs(t, svc)) != 4 {
		t.Fatalf("ожидалось 4 задания в очереди: %+v", queuedJobs(t, svc))
	}

	// Разных действий «trash»/«delete_forever» больше нет.
	other := addMessage(inboxID, 5, "Старое действие")
	if _, err := svc.bulkActionOne(ctx, other, "trash", 0); !errors.Is(err, ErrInvalidBulkAction) {
		t.Fatalf("старое действие trash должно быть неизвестно: %v", err)
	}
	if _, err := svc.bulkActionOne(ctx, other, "delete_forever", 0); !errors.Is(err, ErrInvalidBulkAction) {
		t.Fatalf("старое действие delete_forever должно быть неизвестно: %v", err)
	}
}

type fakeDeleteSession struct {
	MailSession
	moveCalls   int
	deleteCalls int
}

func (f *fakeDeleteSession) MoveMessage(_ context.Context, _, _ string, _ uint32, _ string) error {
	f.moveCalls++
	return nil
}

func (f *fakeDeleteSession) DeleteMessage(_ context.Context, _ string, _ uint32) error {
	f.deleteCalls++
	return nil
}

func (f *fakeDeleteSession) Close() error { return nil }

type fakeDeleteDialer struct {
	session *fakeDeleteSession
}

func (d fakeDeleteDialer) Open(_ context.Context, _ contracts.AccountConfig) (MailSession, error) {
	return d.session, nil
}
