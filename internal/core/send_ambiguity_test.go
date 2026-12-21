package core

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/store"
)

type ambiguousSender struct {
	mu    sync.Mutex
	calls int
	err   error
}

func (s *ambiguousSender) Send(context.Context, contracts.ServerConfig, string, []string, []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	return s.err
}

func (s *ambiguousSender) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// TestAmbiguousSendIsNotRetried: если связь оборвалась после финальной точки,
// письмо могло уйти. Автоматический повтор запрещён, иначе будет дубль.
func TestAmbiguousSendIsNotRetried(t *testing.T) {
	ctx := context.Background()
	svc, accountID, _ := newLocalLabelService(t)
	if _, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Drafts", Role: "drafts", UIDValidity: 1}); err != nil {
		t.Fatal(err)
	}
	sender := &ambiguousSender{err: &contracts.AmbiguousSendError{Err: errors.New("unexpected EOF")}}
	svc.sender = sender

	view, err := svc.SaveDraft(ctx, DraftInput{
		AccountID: accountID, FromName: "Я", FromAddr: "me@mail.ru",
		To: "to@example.org", Subject: "Тема", Text: "Текст",
	})
	if err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if _, err := svc.ScheduleDraft(ctx, view.MessageID, time.Now()); err != nil {
		t.Fatalf("ScheduleDraft: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	var item store.Outbox
	for time.Now().Before(deadline) {
		got, err := svc.st.GetOutbox(ctx, view.MessageID)
		if err == nil && sender.count() > 0 {
			item = got
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if sender.count() == 0 {
		t.Fatal("SMTP не вызывался")
	}
	if item.Status != "error" {
		t.Fatalf("неопределённая отправка должна сразу стать error, получено %+v", item)
	}
	if item.Attempts != 1 {
		t.Fatalf("должна быть одна попытка, получено %d", item.Attempts)
	}
	// Даже если очередь дёрнуть ещё раз, повторной отправки быть не должно.
	if item.ScheduledAt.Before(time.Now()) {
		svc.processOutbox(ctx)
	}
	if sender.count() != 1 {
		t.Fatalf("неопределённая отправка повторилась: вызовов %d", sender.count())
	}
}
