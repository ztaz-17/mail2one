package store

import (
	"context"
	"testing"
)

func TestUpdateAccountSettings(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	id, err := st.InsertAccount(ctx, Account{
		Email: "old@example.org", Name: "Старое", Color: "#1a73e8", Enabled: true,
		IMAPHost: "imap.old", IMAPPort: 993, IMAPSecurity: "ssl", IMAPUser: "old@example.org", IMAPSecret: "enc-imap-old",
		SMTPHost: "smtp.old", SMTPPort: 465, SMTPSecurity: "ssl", SMTPUser: "old@example.org", SMTPSecret: "enc-smtp-old",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateAccountSettings(ctx, Account{
		ID: id, Email: "new@example.org", Name: "Новое", Color: "#188038", Enabled: false,
		IMAPHost: "imap.new", IMAPPort: 1993, IMAPSecurity: "starttls", IMAPUser: "new-user", IMAPSecret: "enc-imap-new",
		SMTPHost: "smtp.new", SMTPPort: 1465, SMTPSecurity: "starttls", SMTPUser: "new-smtp", SMTPSecret: "enc-smtp-new",
	}); err != nil {
		t.Fatal(err)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if a.Email != "new@example.org" || a.Name != "Новое" || a.Color != "#188038" || a.Enabled {
		t.Fatalf("базовые поля не обновились: %+v", a)
	}
	if a.IMAPHost != "imap.new" || a.IMAPPort != 1993 || a.IMAPSecurity != "starttls" || a.IMAPUser != "new-user" || a.IMAPSecret != "enc-imap-new" {
		t.Fatalf("IMAP не обновился: %+v", a)
	}
	if a.SMTPHost != "smtp.new" || a.SMTPPort != 1465 || a.SMTPSecurity != "starttls" || a.SMTPUser != "new-smtp" || a.SMTPSecret != "enc-smtp-new" {
		t.Fatalf("SMTP не обновился: %+v", a)
	}
}
