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

func TestVirtualGroupsAndOrder(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "v2.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	first, err := st.InsertAccount(ctx, Account{Email: "one@example.org", IMAPHost: "h", IMAPPort: 993, SMTPHost: "h", SMTPPort: 465})
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.InsertAccount(ctx, Account{Email: "two@example.org", IMAPHost: "h", IMAPPort: 993, SMTPHost: "h", SMTPPort: 465})
	if err != nil {
		t.Fatal(err)
	}
	inbox1, _ := st.UpsertFolder(ctx, Folder{AccountID: first, Name: "INBOX", Role: "inbox", UIDValidity: 1})
	sent1, _ := st.UpsertFolder(ctx, Folder{AccountID: first, Name: "Sent", Role: "sent", UIDValidity: 1})
	other1, _ := st.UpsertFolder(ctx, Folder{AccountID: first, Name: "INBOX/News", Role: "", UIDValidity: 1})
	inbox2, _ := st.UpsertFolder(ctx, Folder{AccountID: second, Name: "INBOX", Role: "inbox", UIDValidity: 1})
	labelID, err := st.CreateLabel(ctx, "work", "Работа", "blue")
	if err != nil {
		t.Fatal(err)
	}

	unread := false
	flagged := true
	attach := true
	plain := false
	mInbox1, _ := st.UpsertMessage(ctx, Message{AccountID: first, FolderID: inbox1, UID: 1, Subject: "Входящее", Seen: unread, Flagged: flagged, HasAttach: attach})
	if err := st.SetBody(ctx, mInbox1, []byte("raw"), "входящее", true); err != nil {
		t.Fatal(err)
	}
	mSent1, _ := st.UpsertMessage(ctx, Message{AccountID: first, FolderID: sent1, UID: 2, Subject: "Отправленное", Seen: true})
	mOther1, _ := st.UpsertMessage(ctx, Message{AccountID: first, FolderID: other1, UID: 3, Subject: "Новости", Seen: unread})
	mInbox2, _ := st.UpsertMessage(ctx, Message{AccountID: second, FolderID: inbox2, UID: 4, Subject: "Второй ящик", Seen: true, Flagged: plain})
	if err := st.SetMessageLabels(ctx, mInbox1, []int64{labelID}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name  string
		rules VirtualRules
		want  []int64
		not   []int64
	}{
		{"роль inbox", VirtualRules{Roles: []string{"inbox"}}, []int64{mInbox1, mInbox2}, []int64{mSent1, mOther1}},
		{"прочитанные", VirtualRules{State: "read"}, []int64{mSent1, mInbox2}, []int64{mInbox1, mOther1}},
		{"непрочитанные", VirtualRules{State: "unread"}, []int64{mInbox1, mOther1}, []int64{mSent1, mInbox2}},
		{"со звёздочкой", VirtualRules{FlaggedState: "yes"}, []int64{mInbox1}, []int64{mInbox2, mSent1}},
		{"обычные", VirtualRules{FlaggedState: "no"}, []int64{mSent1, mOther1, mInbox2}, []int64{mInbox1}},
		{"с вложениями", VirtualRules{AttachState: "yes"}, []int64{mInbox1}, []int64{mSent1, mInbox2}},
		{"без вложений", VirtualRules{AttachState: "no"}, []int64{mSent1, mOther1, mInbox2}, []int64{mInbox1}},
		{"входящие плюс архив и другие", VirtualRules{Roles: []string{"inbox", "archive", "other"}}, []int64{mInbox1, mOther1, mInbox2}, []int64{mSent1}},
		{"роль и ящик", VirtualRules{Roles: []string{"inbox"}, AccountIDs: []int64{first}}, []int64{mInbox1}, []int64{mInbox2, mSent1}},
		{"метка и роль", VirtualRules{Roles: []string{"inbox"}, LabelIDs: []int64{labelID}}, []int64{mInbox1}, []int64{mInbox2}},
		{"всё пусто = все папки", VirtualRules{}, []int64{mInbox1, mSent1, mOther1, mInbox2}, nil},
		{"старое «кроме служебных»", VirtualRules{Scope: "all"}, []int64{mInbox1, mOther1, mInbox2}, []int64{mSent1}},
		{"старое «входящие»", VirtualRules{Scope: "inbox", Unread: true}, []int64{mInbox1}, []int64{mInbox2, mOther1}},
		{"старое поле role", VirtualRules{Role: "sent"}, []int64{mSent1}, []int64{mInbox1}},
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
		for _, not := range tc.not {
			if ids[not] {
				t.Errorf("%s: лишнее письмо %d, получили %+v", tc.name, not, ids)
			}
		}
	}

	// Пустая группа не должна считаться «без меток»: метка выбранная сужает,
	// а пустой список меток ничего не ограничивает.
	total, unreadCount, err := st.CountMessagesVirtual(ctx, VirtualRules{Roles: []string{"inbox"}, LabelIDs: []int64{labelID}})
	if err != nil || total != 1 || unreadCount != 1 {
		t.Fatalf("счётчик по метке: total=%d unread=%d err=%v", total, unreadCount, err)
	}

	a, _ := st.CreateVirtualFolder(ctx, "A", VirtualRules{Roles: []string{"inbox"}})
	b, _ := st.CreateVirtualFolder(ctx, "B", VirtualRules{Roles: []string{"sent"}})
	c, _ := st.CreateVirtualFolder(ctx, "C", VirtualRules{})
	if err := st.SetVirtualOrder(ctx, []int64{c, a, b}); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListVirtualFolders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].ID != c || list[1].ID != a || list[2].ID != b {
		t.Fatalf("порядок не сохранился: %+v", []int64{list[0].ID, list[1].ID, list[2].ID})
	}
}
