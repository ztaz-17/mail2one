package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSearchMessages(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	accountID, _ := st.InsertAccount(ctx, Account{Email: "s@example.org", IMAPHost: "h", IMAPPort: 993, SMTPHost: "h", SMTPPort: 465})
	folderID, _ := st.UpsertFolder(ctx, Folder{AccountID: accountID, Name: "INBOX", Role: "inbox", UIDValidity: 1})
	m1, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: folderID, UID: 1, Subject: "Счёт за ноябрь", FromName: "Бухгалтерия", FromAddr: "buh@example.org", ToAddrs: "boss@example.org"})
	m2, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: folderID, UID: 2, Subject: "Новость", FromName: "Редакция", FromAddr: "news@example.org"})
	if err := st.SetBody(ctx, m1, []byte("raw"), "оплатите счёт", true); err != nil {
		t.Fatal(err)
	}
	if err := st.IndexMessage(ctx, m1, "Счёт за ноябрь", "Оплатите счёт до пятницы", "Бухгалтерия", "buh@example.org"); err != nil {
		t.Fatal(err)
	}
	if err := st.IndexMessage(ctx, m2, "Новость", "Сегодня хорошая погода", "Редакция", "news@example.org"); err != nil {
		t.Fatal(err)
	}

	cases := map[string]int64{
		"счёт":                      m1,
		"github":                    0,
		"погода":                    0,
		"body:погода":               m2,
		"buh@example":               m1,
		"Оплатите":                  0,
		"body:Оплатите":             m1,
		"from:buh":                  m1,
		"from:face":                 0,
		"from:бухгалтерия":          m1,
		"to:boss":                   m1,
		"subject:счёт":              m1,
		"has:attachment":            m1,
		"is:unread subject:новость": m2,
		"from:nobody":               0,
	}
	got, err := st.SearchMessagesFiltered(ctx, "in:inbox", 0, 10)
	if err != nil {
		t.Fatalf("in:inbox: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("in:inbox: ожидали два письма, получили %d", len(got))
	}
	got, err = st.SearchMessagesFiltered(ctx, "in:архив", 0, 10)
	if err != nil || len(got) != 0 {
		t.Errorf("in:архив: ожидали пусто, получили %v err=%v", got, err)
	}
	got, err = st.SearchMessagesFiltered(ctx, "body:погода", folderID, 10)
	if err != nil {
		t.Fatalf("поиск по папке: %v", err)
	}
	if len(got) != 1 || got[0].ID != m2 {
		t.Errorf("поиск по папке: ожидали m2, получили %+v", got)
	}
	got, err = st.SearchMessagesFiltered(ctx, "body:погода", folderID+1, 10)
	if err != nil {
		t.Fatalf("поиск по чужой папке: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("поиск по чужой папке: ожидали пусто, получили %+v", got)
	}
	for query, wantID := range cases {
		got, err := st.SearchMessages(ctx, query, 10)
		if err != nil {
			t.Fatalf("%q: %v", query, err)
		}
		if wantID == 0 {
			if len(got) != 0 {
				t.Errorf("%q: ожидали пусто, получили %d", query, len(got))
			}
			continue
		}
		if len(got) == 0 || got[0].ID != wantID {
			t.Errorf("%q: ожидали письмо %d, получили %+v", query, wantID, got)
		}
	}
}

// TestSearchScopeCurrentView проверяет, что поиск в пределах открытого
// раздела не показывает письма из других папок: поиск во «Все входящие»
// не должен находить письма из Корзины, а поиск по метке — только с меткой.
func TestSearchScopeCurrentView(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	accountID, _ := st.InsertAccount(ctx, Account{Email: "s@example.org", IMAPHost: "h", IMAPPort: 993, SMTPHost: "h", SMTPPort: 465})
	inbox, _ := st.UpsertFolder(ctx, Folder{AccountID: accountID, Name: "INBOX", Role: "inbox", UIDValidity: 1})
	trash, _ := st.UpsertFolder(ctx, Folder{AccountID: accountID, Name: "Trash", Role: "trash", UIDValidity: 1})
	junk, _ := st.UpsertFolder(ctx, Folder{AccountID: accountID, Name: "Junk", Role: "junk", UIDValidity: 1})
	mInbox, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: inbox, UID: 1, Subject: "Bybit: вход", FromName: "Bybit", FromAddr: "no-reply@bybit.example"})
	mTrash, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: trash, UID: 1, Subject: "Bybit: старый вход", FromName: "Bybit", FromAddr: "no-reply@bybit.example"})
	mJunk, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: junk, UID: 1, Subject: "Bybit: спам", FromName: "Bybit", FromAddr: "no-reply@bybit.example"})
	for _, id := range []int64{mInbox, mTrash, mJunk} {
		if err := st.IndexMessage(ctx, id, "Bybit", "", "Bybit", "no-reply@bybit.example"); err != nil {
			t.Fatal(err)
		}
	}
	labelID, err := st.CreateLabel(ctx, "bybit", "Bybit", "blue")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetMessageLabels(ctx, mTrash, []int64{labelID}); err != nil {
		t.Fatal(err)
	}

	global, err := st.SearchMessages(ctx, "bybit", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(global) != 3 {
		t.Fatalf("глобальный поиск: ожидали 3 письма, получили %+v", global)
	}

	folder, err := st.SearchMessagesFiltered(ctx, "bybit", inbox, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(folder) != 1 || folder[0].ID != mInbox {
		t.Errorf("поиск по папке: ожидали только письмо из INBOX, получили %+v", folder)
	}

	inboxRules := VirtualRules{Roles: []string{"inbox"}}
	virtual, err := st.SearchMessagesScoped(ctx, "bybit", SearchScope{Virtual: &inboxRules}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(virtual) != 1 || virtual[0].ID != mInbox {
		t.Errorf("поиск во «Все входящие»: ожидали только INBOX, получили %+v", virtual)
	}

	byLabel, err := st.SearchMessagesScoped(ctx, "bybit", SearchScope{LabelID: labelID}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(byLabel) != 1 || byLabel[0].ID != mTrash {
		t.Errorf("поиск по метке: ожидали помеченное письмо, получили %+v", byLabel)
	}
}

// TestSearchStrictSender проверяет, что свободный запрос ищет по отправителю
// и теме, а не по телу: «face» находит письма от Facebook, а не каждое письмо,
// где слово face встречается в тексте или в CSS.
func TestSearchStrictSender(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	accountID, _ := st.InsertAccount(ctx, Account{Email: "s@example.org", IMAPHost: "h", IMAPPort: 993, SMTPHost: "h", SMTPPort: 465})
	folderID, _ := st.UpsertFolder(ctx, Folder{AccountID: accountID, Name: "INBOX", Role: "inbox", UIDValidity: 1})
	fb, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: folderID, UID: 1, Subject: "Новость", FromName: "Тульчинская на Facebook", FromAddr: "friendupdates@facebookmail.com", ToAddrs: "boss@example.org"})
	other, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: folderID, UID: 2, Subject: "Новость", FromName: "Редакция", FromAddr: "news@example.org", ToAddrs: "boss@example.org"})
	plain, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: folderID, UID: 3, Subject: "Счёт", FromName: "Бухгалтерия", FromAddr: "buh@example.org", ToAddrs: "boss@example.org"})
	for _, item := range []struct {
		id      int64
		body    string
		from    string
		subject string
	}{
		{fb, "face in body", "Тульчинская на Facebook", "Новость"},
		{other, "face in body", "Редакция", "Новость"},
		{plain, "face and @font-face in text", "Бухгалтерия", "Счёт"},
	} {
		if err := st.IndexMessage(ctx, item.id, item.subject, item.body, item.from, ""); err != nil {
			t.Fatal(err)
		}
	}

	got, err := st.SearchMessages(ctx, "face", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != fb {
		t.Fatalf("face: ожидали только письмо от Facebook (%d), получили %+v", fb, got)
	}
	got, err = st.SearchMessages(ctx, "body:face", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("body:face: ожидали три письма, получили %d", len(got))
	}
}
