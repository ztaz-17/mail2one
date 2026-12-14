package messages

import (
	"strings"
	"testing"
)

const sampleRaw = "From: Пользователь <user@example.org>\r\n" +
	"To: example@example.org\r\n" +
	"Subject: =?UTF-8?B?0J/RgNC40LLQtdGC?=\r\n" +
	"Date: Mon, 01 Dec 2025 10:00:00 +0300\r\n" +
	"Content-Type: text/plain; charset=utf-8\r\n" +
	"Content-Transfer-Encoding: 8bit\r\n" +
	"\r\n" +
	"Привет!\r\nЭто тестовое письмо.\r\n"

func TestParsePlainMessage(t *testing.T) {
	parsed, err := Parse([]byte(sampleRaw))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Subject != "Привет" {
		t.Fatalf("тема %q", parsed.Subject)
	}
	if parsed.FromAddr != "user@example.org" {
		t.Fatalf("адрес отправителя %q", parsed.FromAddr)
	}
	if !strings.Contains(parsed.Text, "тестовое письмо") {
		t.Fatalf("текст %q", parsed.Text)
	}
	if !strings.Contains(parsed.Snippet(), "тестовое письмо") {
		t.Fatalf("сниппет %q", parsed.Snippet())
	}
}

func TestParseForIndex(t *testing.T) {
	snippet, fullText, hasAttach, err := ParseForIndex([]byte(sampleRaw))
	if err != nil {
		t.Fatal(err)
	}
	if hasAttach {
		t.Fatal("у простого письма не должно быть вложений")
	}
	if !strings.Contains(snippet, "тестовое письмо") {
		t.Fatalf("сниппет %q", snippet)
	}
	if !strings.Contains(fullText, "Это тестовое письмо") {
		t.Fatalf("полный текст %q", fullText)
	}
}
