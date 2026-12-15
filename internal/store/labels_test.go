package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestLabelsCRUD(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	id, err := st.CreateLabel(ctx, "work", "Работа", "blue")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateLabel(ctx, "work", "Ещё", "green"); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("ожидали ErrAlreadyExists, получили %v", err)
	}
	if err := st.UpdateLabelColor(ctx, id, "red"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateLabelName(ctx, id, "Работа важная"); err != nil {
		t.Fatal(err)
	}
	label, err := st.GetLabel(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if label.Color != "red" || label.Name != "Работа важная" || label.Keyword != "work" {
		t.Fatalf("метка не обновилась или изменился keyword: %+v", label)
	}
	list, err := st.ListLabels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("ожидали одну метку, получили %d", len(list))
	}
	if err := st.DeleteLabel(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetLabel(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ожидали ErrNotFound, получили %v", err)
	}
}

func TestMessageLabelsAndLabelList(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	accountID, err := st.InsertAccount(ctx, Account{Email: "t@example.org", IMAPHost: "h", IMAPPort: 993, SMTPHost: "h", SMTPPort: 465})
	if err != nil {
		t.Fatal(err)
	}
	folderID, err := st.UpsertFolder(ctx, Folder{AccountID: accountID, Name: "INBOX", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	messageID, err := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: folderID, UID: 1, Subject: "Тест"})
	if err != nil {
		t.Fatal(err)
	}
	labelID, err := st.CreateLabel(ctx, "work", "Работа", "blue")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetMessageLabels(ctx, messageID, []int64{labelID}); err != nil {
		t.Fatal(err)
	}
	labels, err := st.LabelsForMessages(ctx, []int64{messageID})
	if err != nil {
		t.Fatal(err)
	}
	if len(labels[messageID]) != 1 || labels[messageID][0].Keyword != "work" {
		t.Fatalf("метки письма: %+v", labels)
	}
	messages, err := st.ListMessagesByLabel(ctx, labelID, 0, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0].ID != messageID {
		t.Fatalf("письма по метке: %+v", messages)
	}
}
