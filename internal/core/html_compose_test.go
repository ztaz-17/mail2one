package core

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"mail2one/internal/messages"
	"mail2one/internal/store"
)

// TestBuildMessageHTMLAlternative: с HTML письмо уходит как
// multipart/alternative с text/plain и text/html; скрипты и опасные ссылки
// вычищаются, форматирование остаётся.
func TestBuildMessageHTMLAlternative(t *testing.T) {
	raw, err := buildMessageWithID("Я", "me@example.org", []string{"to@example.org"}, nil, SendInput{
		Subject: "HTML-письмо",
		Text:    "Привет, это текстовая версия",
		HTML:    `<p><b>Привет</b>, <i>это HTML</i></p><script>alert(1)</script><a href="javascript:alert(2)">ссылка</a>`,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("multipart/alternative")) || !bytes.Contains(raw, []byte("text/html")) {
		t.Fatalf("нет multipart/alternative с HTML:\n%s", raw[:min(len(raw), 600)])
	}
	parsed, err := messages.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(parsed.Text, "текстовая версия") {
		t.Fatalf("text/plain не сохранился: %q", parsed.Text)
	}
	if !strings.Contains(parsed.HTML, "<b>Привет</b>") || !strings.Contains(parsed.HTML, "<i>это HTML</i>") {
		t.Fatalf("форматирование потерялось: %q", parsed.HTML)
	}
	lower := strings.ToLower(parsed.HTML)
	if strings.Contains(lower, "<script") || strings.Contains(lower, "javascript:") || strings.Contains(lower, "alert(") {
		t.Fatalf("опасный HTML не вычищен: %q", parsed.HTML)
	}
}

// TestBuildMessageTextOnly: без HTML остаётся только текстовый part.
func TestBuildMessageTextOnly(t *testing.T) {
	raw, err := buildMessageWithID("Я", "me@example.org", []string{"to@example.org"}, nil, SendInput{
		Subject: "Текст", Text: "Только текст",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("text/html")) {
		t.Fatalf("неожиданный text/html без HTML:\n%s", raw)
	}
	parsed, err := messages.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.HTML != "" || !strings.Contains(parsed.Text, "Только текст") {
		t.Fatalf("неожиданный разбор: text=%q html=%q", parsed.Text, parsed.HTML)
	}
}

// TestDraftHTMLRoundTrip: HTML черновика сохраняется в raw и возвращается в
// DraftContent для редактирования (F-052/F-053).
func TestDraftHTMLRoundTrip(t *testing.T) {
	ctx := context.Background()
	svc := newAuthService(t)
	const messageID = "draft-html@mail2one"
	raw, err := buildMessageWithID("Я", "me@example.org", []string{"to@example.org"}, nil, SendInput{
		AccountID: 1, Subject: "Черновик HTML", Text: "Привет", HTML: `<div><b>Привет</b>, <a href="https://example.org">ссылка</a></div>`,
	}, messageID)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.st.SaveDraft(ctx, store.Draft{
		MessageID: messageID, AccountID: 1, FromName: "Я", FromAddr: "me@example.org",
		ToAddrs: "to@example.org", Subject: "Черновик HTML", Raw: raw,
	}); err != nil {
		t.Fatal(err)
	}
	content, err := svc.GetDraftContent(ctx, messageID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content.HTML, "<b>Привет</b>") || !strings.Contains(content.HTML, "https://example.org") {
		t.Fatalf("HTML черновика не вернулся: %q", content.HTML)
	}
	if !strings.Contains(content.Text, "Привет") {
		t.Fatalf("текст черновика не вернулся: %q", content.Text)
	}
}
