package core

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"mail2one/internal/platform/config"
	"mail2one/internal/store"
)

func TestNormalizeThreadKey(t *testing.T) {
	cases := map[string]string{
		"Re: Тема":        "тема",
		"Fwd: Re: Тема":   "тема",
		"Ответ: Тема":     "тема",
		"Пересл: Тема":    "тема",
		"Re[2]: Тема":     "тема",
		"  Тема  письма ": "тема письма",
		"response":        "response",
	}
	for input, want := range cases {
		if got := normalizeThreadKey(input); got != want {
			t.Errorf("normalizeThreadKey(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestTrackAndResolveAwaitingReply(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	accountID, err := st.InsertAccount(ctx, store.Account{Email: "me@example.org", IMAPHost: "h", IMAPPort: 993, SMTPHost: "h", SMTPPort: 465})
	if err != nil {
		t.Fatal(err)
	}
	folderID, err := st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "INBOX", Role: "inbox", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := New(st, config.Config{}, nil, nil, log)
	if _, err := svc.SaveReplyReminder(ctx, ReplyReminderConfig{Enabled: true, Days: 3}); err != nil {
		t.Fatal(err)
	}
	svc.trackAwaitingReply(ctx, accountID, store.Draft{
		MessageID: "m1", ToAddrs: "a@example.org", CcAddrs: "b@example.org", Subject: "Re: Тема",
	})
	list, err := st.ListAwaitingReplies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Recipients != "a@example.org, b@example.org" || list[0].ThreadKey != "тема" {
		t.Fatalf("ожидающие: %+v", list)
	}
	// Ответа ещё нет, напоминание не снимается.
	svc.resolveAwaitingReplies(ctx)
	if list, _ := st.ListAwaitingReplies(ctx); len(list) != 1 {
		t.Fatalf("напоминание снялось без ответа: %+v", list)
	}
	// Пришёл ответ от одного из адресатов по той же теме.
	if _, err := st.UpsertMessage(ctx, store.Message{
		AccountID: accountID, FolderID: folderID, UID: 1, Subject: "Re: Тема",
		FromAddr: "a@example.org", Date: time.Now().Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	svc.resolveAwaitingReplies(ctx)
	if list, _ := st.ListAwaitingReplies(ctx); len(list) != 0 {
		t.Fatalf("ответ не снял напоминание: %+v", list)
	}
}
