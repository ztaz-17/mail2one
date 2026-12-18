package core

import (
	"context"
	"testing"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/store"
)

type bodySession struct {
	MailSession
	raws      []contracts.RawMessage
	fetchUIDs []uint32
	fetches   int
}

func (b *bodySession) FetchRaw(_ context.Context, _ string, uids []uint32) ([]contracts.RawMessage, error) {
	b.fetches++
	b.fetchUIDs = append(b.fetchUIDs, uids...)
	return b.raws, nil
}

func (b *bodySession) Close() error { return nil }

type bodyDialer struct{ session *bodySession }

func (d bodyDialer) Open(context.Context, contracts.AccountConfig) (MailSession, error) {
	return d.session, nil
}

// TestBodyLoadsOnDemandWhileActionsPending: тело открытого письма догружается
// даже при паузе синка из-за очереди действий; пауза не мешает чтению.
func TestBodyLoadsOnDemandWhileActionsPending(t *testing.T) {
	ctx := context.Background()
	svc, accountID, folderID := newLocalLabelService(t)
	messageID, err := svc.st.UpsertMessage(ctx, store.Message{
		AccountID: accountID, FolderID: folderID, UID: 42, Subject: "Без тела",
		FromAddr: "a@example.org", Date: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	// Другое письмо ставит действие в очередь, чтобы синк был на паузе.
	otherID, err := svc.st.UpsertMessage(ctx, store.Message{
		AccountID: accountID, FolderID: folderID, UID: 43, Subject: "Другое",
		FromAddr: "a@example.org", Date: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	session := &bodySession{raws: []contracts.RawMessage{{UID: 42, Raw: []byte("Subject: Без тела\r\n\r\nПривет из тела")}}}
	svc.dialer = bodyDialer{session: session}
	if err := svc.SetMessageSeen(ctx, otherID, true); err != nil {
		t.Fatal(err)
	}
	if !svc.actionsPending(ctx) {
		t.Fatal("ожидалась пауза синка из-за очереди действий")
	}
	full, err := svc.Message(ctx, messageID)
	if err != nil {
		t.Fatalf("письмо без тела не открылось при паузе синка: %v", err)
	}
	if full.ID != messageID || session.fetches != 1 || len(session.fetchUIDs) != 1 || session.fetchUIDs[0] != 42 {
		t.Fatalf("тело не догружено: fetches=%d uids=%v", session.fetches, session.fetchUIDs)
	}
	raw, err := svc.st.GetBody(ctx, messageID)
	if err != nil || len(raw) == 0 {
		t.Fatalf("тело не сохранилось: %v", err)
	}
	// Пауза синка из-за очереди действий осталась.
	if !svc.actionsPending(ctx) {
		t.Fatal("очередь действий не должна была исчезнуть")
	}
	// Повторное чтение идёт из базы и не ходит в сеть.
	if _, err := svc.Message(ctx, messageID); err != nil {
		t.Fatal(err)
	}
	if session.fetches != 1 {
		t.Fatalf("повторное чтение сходило в сеть: %d", session.fetches)
	}
}
