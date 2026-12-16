package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/store"
)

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

func TestBulkDeleteRespectsTrashRole(t *testing.T) {
	ctx := context.Background()
	svc, accountID, inboxID := newLocalLabelService(t)
	trashID, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Trash", Role: "trash", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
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
	trashMessage2 := addMessage(trashID, 3, "В корзине 2")

	// Сводка списка знает роль папки: по ней интерфейс выбирает
	// «в корзину» или «навсегда».
	list, err := svc.st.ListMessages(ctx, trashID, 0, 0, 10)
	if err != nil || len(list) != 2 || list[0].FolderRole != "trash" {
		t.Fatalf("роль папки в списке: %+v, %v", list, err)
	}

	session := &fakeDeleteSession{}
	svc.dialer = fakeDeleteDialer{session: session}

	// Письмо из Корзины удаляется навсегда.
	changed, err := svc.bulkActionOne(ctx, trashMessage, "delete_forever", 0)
	if err != nil || !changed {
		t.Fatalf("delete_forever в Корзине: changed=%v err=%v", changed, err)
	}
	if session.deleteCalls != 1 || session.moveCalls != 0 {
		t.Fatalf("сервер: delete=%d move=%d", session.deleteCalls, session.moveCalls)
	}
	if _, err := svc.st.GetMessage(ctx, trashMessage); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("письмо из Корзины осталось в базе: %v", err)
	}

	// Обычное письмо уходит в Корзину, а не удаляется.
	changed, err = svc.bulkActionOne(ctx, inboxMessage, "trash", 0)
	if err != nil || !changed {
		t.Fatalf("trash вне Корзины: changed=%v err=%v", changed, err)
	}
	if session.moveCalls != 1 || session.deleteCalls != 1 {
		t.Fatalf("сервер: delete=%d move=%d", session.deleteCalls, session.moveCalls)
	}

	// Старый сценарий «trash» для письма из Корзины — ошибка, поэтому
	// интерфейс обязан выбирать delete_forever по роли папки.
	if _, err := svc.bulkActionOne(ctx, trashMessage2, "trash", 0); !errors.Is(err, ErrAlreadyTrash) {
		t.Fatalf("trash для письма из Корзины: %v", err)
	}
	// И наоборот: delete_forever вне Корзины не должен ничего удалять.
	// (Письмо уже перенесено, проверяем на новом входящем.)
	other := addMessage(inboxID, 4, "Ещё входящее")
	if _, err := svc.bulkActionOne(ctx, other, "delete_forever", 0); !errors.Is(err, ErrNotInTrash) {
		t.Fatalf("delete_forever вне Корзины: %v", err)
	}
}
