package core

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/store"
)

type captureSender struct {
	mu         sync.Mutex
	recipients []string
	raw        []byte
}

func (s *captureSender) Send(_ context.Context, _ contracts.ServerConfig, _ string, recipients []string, raw []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recipients = append([]string{}, recipients...)
	s.raw = append([]byte{}, raw...)
	return nil
}

// TestDraftBccEnvelope: скрытая копия сохраняется в черновике и попадает в
// конверт SMTP, но не в заголовки письма (иначе Bcc увидели бы получатели).
func TestDraftBccEnvelope(t *testing.T) {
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
	sender := &captureSender{}
	svc.sender = sender

	view, err := svc.SaveDraft(ctx, DraftInput{
		AccountID: accountID, FromName: "Я", FromAddr: "me@mail.ru",
		To: "to@example.org", Cc: "copy@example.org", Bcc: "hidden@example.org",
		Subject: "Скрытая копия", Text: "Текст",
	})
	if err != nil {
		t.Fatal(err)
	}
	content, err := svc.GetDraftContent(ctx, view.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	if content.To != "to@example.org" || content.CcAddrs != "copy@example.org" || content.BccAddrs != "hidden@example.org" {
		t.Fatalf("адреса черновика: to=%q cc=%q bcc=%q", content.To, content.CcAddrs, content.BccAddrs)
	}
	draft, err := svc.st.GetDraft(ctx, view.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(draft.Raw, []byte("Bcc:")) || bytes.Contains(draft.Raw, []byte("Bcc: ")) {
		t.Fatal("Bcc не должен попадать в заголовки черновика")
	}
	// Планируем в будущем, смотрим конверт outbox, потом отправляем вручную.
	if _, err := svc.ScheduleDraft(ctx, view.MessageID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	outbox, err := svc.st.GetOutbox(ctx, view.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"to@example.org", "copy@example.org", "hidden@example.org"} {
		if !strings.Contains(outbox.Recipients, want) {
			t.Fatalf("в получателях outbox нет %s: %q", want, outbox.Recipients)
		}
	}
	svc.processOutboxItem(ctx, outbox)
	sender.mu.Lock()
	recipients := append([]string{}, sender.recipients...)
	raw := append([]byte{}, sender.raw...)
	sender.mu.Unlock()
	for _, want := range []string{"to@example.org", "copy@example.org", "hidden@example.org"} {
		found := false
		for _, got := range recipients {
			if got == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("в конверте SMTP нет %s: %v", want, recipients)
		}
	}
	if bytes.Contains(raw, []byte("Bcc:")) {
		t.Fatal("Bcc попал в заголовки отправленного письма")
	}
	if session.appended == 0 {
		t.Fatal("копия в «Отправленные» не добавлена")
	}
	if _, err := svc.st.GetDraft(ctx, view.MessageID); err == nil {
		t.Fatal("черновик не удалён после отправки")
	}
	if list, _ := svc.st.ListMessages(ctx, drafts, 0, 0, 100); len(list) != 0 {
		t.Fatalf("в «Черновиках» остались строки: %+v", list)
	}
}
