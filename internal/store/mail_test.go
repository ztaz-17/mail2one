package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestListMessagesKeysetPagination(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	accountID, err := st.InsertAccount(ctx, Account{Email: "p@example.org", IMAPHost: "h", IMAPPort: 993, SMTPHost: "h", SMTPPort: 465})
	if err != nil {
		t.Fatal(err)
	}
	folderID, err := st.UpsertFolder(ctx, Folder{AccountID: accountID, Name: "INBOX", Role: "inbox", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	// Даты специально не совпадают с порядком id: старый код терял письма
	// при переходе на следующую страницу.
	seed := []struct {
		uid  uint32
		date int64
		subj string
	}{
		{1, 100, "один"},
		{2, 300, "два"},
		{3, 200, "три"},
		{4, 300, "четыре"},
		{5, 100, "пять"},
	}
	for _, item := range seed {
		if _, err := st.UpsertMessage(ctx, Message{
			AccountID: accountID, FolderID: folderID, UID: item.uid,
			Subject: item.subj, Date: time.Unix(item.date, 0),
		}); err != nil {
			t.Fatal(err)
		}
	}
	page1, err := st.ListMessages(ctx, folderID, 0, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page1) != 2 || page1[0].Subject != "четыре" || page1[1].Subject != "два" {
		t.Fatalf("страница 1: %+v", page1)
	}
	page2, err := st.ListMessages(ctx, folderID, page1[1].Date.Unix(), page1[1].ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page2) != 2 || page2[0].Subject != "три" || page2[1].Subject != "пять" {
		t.Fatalf("страница 2: %+v", page2)
	}
	page3, err := st.ListMessages(ctx, folderID, page2[1].Date.Unix(), page2[1].ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page3) != 1 || page3[0].Subject != "один" {
		t.Fatalf("страница 3: %+v", page3)
	}
}
