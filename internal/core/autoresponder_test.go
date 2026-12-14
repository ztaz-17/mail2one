package core

import (
	"testing"

	"mail2one/internal/messages"
	"mail2one/internal/store"
)

func TestAutoReplySkipReason(t *testing.T) {
	own := map[string]bool{"me@example.org": true}
	base := store.Message{FromAddr: "sender@example.org"}
	cases := []struct {
		name    string
		msg     store.Message
		headers []messages.Header
		want    string
	}{
		{"обычное письмо", base, nil, ""},
		{"свой адрес", store.Message{FromAddr: "me@example.org"}, nil, "own"},
		{"автоответ", base, []messages.Header{{Name: "Auto-Submitted", Value: "auto-replied"}}, "auto-submitted"},
		{"auto-submitted no", base, []messages.Header{{Name: "Auto-Submitted", Value: "no"}}, ""},
		{"рассылка", base, []messages.Header{{Name: "Precedence", Value: "bulk"}}, "bulk"},
		{"список", base, []messages.Header{{Name: "List-Id", Value: "list.example.org"}}, "list"},
		{"служебный", store.Message{FromAddr: "mailer-daemon@example.org"}, nil, "system"},
		{"кривой адрес", store.Message{FromAddr: "not-an-address"}, nil, "sender"},
		{"x-autoreply", base, []messages.Header{{Name: "X-Autoreply", Value: "yes"}}, "auto-reply"},
	}
	for _, item := range cases {
		if got := autoReplySkipReason(item.msg, item.headers, own, 0); got != item.want {
			t.Errorf("%s: got %q, want %q", item.name, got, item.want)
		}
	}
}

func TestBuildAutoReplyHeaders(t *testing.T) {
	raw, err := buildAutoReply(store.Account{Name: "Ящик", Email: "me@example.org"}, "sender@example.org", "Автоответ: тема", "Текст")
	if err != nil {
		t.Fatalf("сборка: %v", err)
	}
	parsed, err := messages.Parse(raw)
	if err != nil {
		t.Fatalf("разбор: %v", err)
	}
	foundSubmitted := false
	foundSuppress := false
	for _, header := range parsed.Headers {
		if header.Name == "Auto-Submitted" && header.Value == "auto-replied" {
			foundSubmitted = true
		}
		if header.Name == "X-Auto-Response-Suppress" && header.Value == "All" {
			foundSuppress = true
		}
	}
	if !foundSubmitted || !foundSuppress {
		t.Fatalf("нет защитных заголовков: %+v", parsed.Headers)
	}
	if parsed.Subject != "Автоответ: тема" || parsed.FromAddr != "me@example.org" {
		t.Fatalf("неверные поля: %q %q", parsed.Subject, parsed.FromAddr)
	}
}
