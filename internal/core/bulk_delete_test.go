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

// TestUnifiedDelete проверяет единственное правило удаления: вне Корзины
// письмо уходит в Корзину, в Корзине стирается навсегда. Интерфейс больше не
// выбирает между разными действиями и не спрашивает подтверждение.
func TestUnifiedDelete(t *testing.T) {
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

	session := &fakeDeleteSession{}
	svc.dialer = fakeDeleteDialer{session: session}

	// Массовое действие «delete» для письма из Корзины стирает навсегда.
	changed, err := svc.bulkActionOne(ctx, trashMessage, "delete", 0)
	if err != nil || !changed {
		t.Fatalf("delete в Корзине: changed=%v err=%v", changed, err)
	}
	if session.deleteCalls != 1 || session.moveCalls != 0 {
		t.Fatalf("сервер: delete=%d move=%d", session.deleteCalls, session.moveCalls)
	}
	if _, err := svc.st.GetMessage(ctx, trashMessage); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("письмо из Корзины осталось в базе: %v", err)
	}

	// То же действие для обычного письма перемещает в Корзину.
	changed, err = svc.bulkActionOne(ctx, inboxMessage, "delete", 0)
	if err != nil || !changed {
		t.Fatalf("delete вне Корзины: changed=%v err=%v", changed, err)
	}
	if session.moveCalls != 1 || session.deleteCalls != 1 {
		t.Fatalf("сервер: delete=%d move=%d", session.deleteCalls, session.moveCalls)
	}

	// Одиночное удаление работает по тому же правилу.
	trashMessage2 := addMessage(trashID, 3, "В корзине 2")
	if err := svc.deleteMessage(ctx, trashMessage2, false); err != nil {
		t.Fatalf("одиночное удаление из Корзины: %v", err)
	}
	if session.deleteCalls != 2 || session.moveCalls != 1 {
		t.Fatalf("сервер после удаления из Корзины: delete=%d move=%d", session.deleteCalls, session.moveCalls)
	}
	inboxMessage2 := addMessage(inboxID, 4, "Ещё входящее")
	if err := svc.deleteMessage(ctx, inboxMessage2, false); err != nil {
		t.Fatalf("одиночное удаление из Входящих: %v", err)
	}
	if session.moveCalls != 2 || session.deleteCalls != 2 {
		t.Fatalf("сервер после удаления из Входящих: delete=%d move=%d", session.deleteCalls, session.moveCalls)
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
