package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestWithTxAtomicChangeAndEvent: локальное изменение и событие либо
// коммитятся вместе, либо откатываются вместе.
func TestWithTxAtomicChangeAndEvent(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	accountID, err := st.InsertAccount(ctx, Account{Email: "tx@example.org", IMAPHost: "h", IMAPPort: 993, SMTPHost: "h", SMTPPort: 465})
	if err != nil {
		t.Fatal(err)
	}
	folderID, err := st.UpsertFolder(ctx, Folder{AccountID: accountID, Name: "INBOX", Role: "inbox", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	messageID, err := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: folderID, UID: 1, Subject: "Письмо"})
	if err != nil {
		t.Fatal(err)
	}

	// Ошибка после записи: не должно остаться ни флага, ни события.
	sentinel := errors.New("сбой после записи")
	err = st.WithTx(ctx, func(txCtx context.Context) error {
		seen := true
		if err := st.UpdateMessageFlags(txCtx, messageID, &seen, nil); err != nil {
			return err
		}
		if _, err := st.AddEvent(txCtx, "mail", "", time.Now()); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("ожидалась ошибка callback: %v", err)
	}
	m, err := st.GetMessage(ctx, messageID)
	if err != nil {
		t.Fatal(err)
	}
	if m.Seen {
		t.Fatal("флаг прочитанности не откатился")
	}
	if events, err := st.MaxEventSeq(ctx); err != nil || events != 0 {
		t.Fatalf("событие не откатилось: seq=%d err=%v", events, err)
	}

	// Успешная транзакция коммитит и изменение, и событие.
	if err := st.WithTx(ctx, func(txCtx context.Context) error {
		seen := true
		if err := st.UpdateMessageFlags(txCtx, messageID, &seen, nil); err != nil {
			return err
		}
		if _, err := st.AddEvent(txCtx, "mail", "", time.Now()); err != nil {
			return err
		}
		// Вложенный WithTx присоединяется к внешней транзакции.
		return st.WithTx(txCtx, func(innerCtx context.Context) error {
			return st.RecalcFolderCounts(innerCtx, folderID)
		})
	}); err != nil {
		t.Fatal(err)
	}
	m, _ = st.GetMessage(ctx, messageID)
	if !m.Seen {
		t.Fatal("флаг не сохранился")
	}
	if events, err := st.MaxEventSeq(ctx); err != nil || events != 1 {
		t.Fatalf("событие не сохранилось: seq=%d err=%v", events, err)
	}
	f, _ := st.GetFolder(ctx, folderID)
	if f.Unread != 0 {
		t.Fatalf("счётчик папки не обновился: %+v", f)
	}
}
