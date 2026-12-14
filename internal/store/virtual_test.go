package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestVirtualQueries(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "v.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	accountID, err := st.InsertAccount(ctx, Account{Email: "v@example.org", IMAPHost: "h", IMAPPort: 993, SMTPHost: "h", SMTPPort: 465})
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := st.UpsertFolder(ctx, Folder{AccountID: accountID, Name: "INBOX", Role: "inbox", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	archive, err := st.UpsertFolder(ctx, Folder{AccountID: accountID, Name: "Archive", Role: "archive", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	junk, err := st.UpsertFolder(ctx, Folder{AccountID: accountID, Name: "Junk", Role: "junk", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	labelID, err := st.CreateLabel(ctx, "work", "Работа", "blue")
	if err != nil {
		t.Fatal(err)
	}
	m1, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: inbox, UID: 1, Subject: "Счёт", Seen: false})
	if err := st.SetBody(ctx, m1, []byte("raw"), "счёт", true); err != nil {
		t.Fatal(err)
	}
	m2, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: inbox, UID: 2, Subject: "Новость", Seen: true})
	m3, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: archive, UID: 3, Subject: "Архив", Seen: false})
	if _, err := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: junk, UID: 4, Subject: "Спам", Seen: false}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMessageLabels(ctx, m1, []int64{labelID}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name  string
		rules VirtualRules
		want  []int64
	}{
		{"все входящие", VirtualRules{Scope: "inbox"}, []int64{m1, m2}},
		{"все кроме служебных", VirtualRules{Scope: "all"}, []int64{m1, m2, m3}},
		{"непрочитанные", VirtualRules{Scope: "all", Unread: true}, []int64{m1, m3}},
		{"с вложениями", VirtualRules{Scope: "all", HasAttach: true}, []int64{m1}},
		{"по метке", VirtualRules{Scope: "all", LabelIDs: []int64{labelID}}, []int64{m1}},
		{"по тексту", VirtualRules{Scope: "all", Text: "Новость"}, []int64{m2}},
		{"всё включая спам", VirtualRules{Scope: "any"}, []int64{m1, m2, m3, m1 + 3}},
	}
	for _, tc := range cases {
		got, err := st.ListMessagesVirtual(ctx, tc.rules, 0, 0, 50)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		ids := make(map[int64]bool, len(got))
		for _, m := range got {
			ids[m.ID] = true
		}
		for _, want := range tc.want {
			if !ids[want] {
				t.Errorf("%s: нет письма %d, получили %+v", tc.name, want, ids)
			}
		}
	}
}
