package core

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/platform/config"
	"mail2one/internal/store"
)

type failingDialer struct{}

func (failingDialer) Open(context.Context, contracts.AccountConfig) (MailSession, error) {
	return nil, os.ErrInvalid
}

func TestApplyRuleTakesBackup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := config.Config{
		Addr: "127.0.0.1:0", DataDir: dir, Mode: config.ModeAll, LogLevel: "error",
		SyncEvery: time.Minute, BackupDir: filepath.Join(dir, "backup"), BackupKeep: 3,
		BasePath: "/mail2one",
	}
	svc := New(st, cfg, failingDialer{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))

	accountID, _ := st.InsertAccount(ctx, store.Account{Email: "b@example.org", IMAPHost: "h", IMAPPort: 993, SMTPHost: "h", SMTPPort: 465})
	folderID, _ := st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "INBOX", Role: "inbox", UIDValidity: 1})
	if _, err := st.UpsertMessage(ctx, store.Message{AccountID: accountID, FolderID: folderID, UID: 1, Subject: "Нужен бэкап"}); err != nil {
		t.Fatal(err)
	}
	rule, err := svc.CreateRule(ctx, RuleInput{
		Name: "Бэкап", Enabled: false,
		Conditions: store.RuleConditions{Subject: "Нужен бэкап"},
		Actions:    []store.RuleAction{{Type: "star"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApplyRule(ctx, rule.ID); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "backup"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("перед применением правила бэкап не создан")
	}
}
