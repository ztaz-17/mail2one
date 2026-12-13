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
	m1, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: folderID, UID: 1, Subject: "Счёт за ноябрь"})
	m2, _ := st.UpsertMessage(ctx, Message{AccountID: accountID, FolderID: folderID, UID: 2, Subject: "Новость"})
	if err := st.IndexMessage(ctx, m1, "Счёт за ноябрь", "Оплатите счёт до пятницы", "Бухгалтерия", "buh@example.org"); err != nil {
		t.Fatal(err)
	}
	if err := st.IndexMessage(ctx, m2, "Новость", "Сегодня хорошая погода", "Редакция", "news@example.org"); err != nil {
		t.Fatal(err)
	}

	cases := map[string]int64{
		"счёт":        m1,
		"github":      0,
		"погода":      m2,
		"buh@example": m1,
		"Оплатите":    m1,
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
