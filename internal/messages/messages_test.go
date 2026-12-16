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

const htmlOnlyRaw = "From: Магазин <shop@example.org>\r\n" +
	"To: user@example.org\r\n" +
	"Subject: =?UTF-8?B?0KHQv9C10YbQuNCw0LvRjNC90L7QtSDQv9GA0LXQtNC70L7QttC10L3QuNC1?=\r\n" +
	"Date: Mon, 01 Dec 2025 11:00:00 +0300\r\n" +
	"MIME-Version: 1.0\r\n" +
	"Content-Type: text/html; charset=utf-8\r\n" +
	"Content-Transfer-Encoding: 8bit\r\n" +
	"\r\n" +
	"<html><head><style>@font-face{font-family:'X';src:url(face.woff2)}</style></head>" +
	"<body><p>&nbsp;</p><p>Счёт <b>за ноябрь</b></p><br><br><p>Оплатите до пятницы.</p></body></html>\r\n"

func TestParseHTMLEmptyPlainLines(t *testing.T) {
	parsed, err := Parse([]byte(htmlOnlyRaw))
	if err != nil {
		t.Fatal(err)
	}
	snippet := parsed.Snippet()
	if !strings.Contains(snippet, "Счёт за ноябрь") {
		t.Fatalf("сниппет HTML-письма %q", snippet)
	}
	if strings.Contains(snippet, "font-face") || strings.Contains(snippet, "<") {
		t.Fatalf("в сниппет попала разметка или CSS: %q", snippet)
	}
	body := parsed.BodyForText()
	if !strings.Contains(body, "Счёт за ноябрь") || strings.Contains(body, "font-face") {
		t.Fatalf("текст HTML-письма %q", body)
	}
	if strings.HasPrefix(body, "\n") || strings.HasSuffix(body, "\n") || strings.Contains(body, "\n\n\n") {
		t.Fatalf("пустые строки не обрезаны: %q", body)
	}
}

func TestParseForIndexCleansHTML(t *testing.T) {
	snippet, fullText, _, err := ParseForIndex([]byte(htmlOnlyRaw))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(snippet, "Счёт за ноябрь") {
		t.Fatalf("сниппет индекса %q", snippet)
	}
	if !strings.Contains(fullText, "Оплатите до пятницы") {
		t.Fatalf("текст индекса %q", fullText)
	}
	if strings.Contains(fullText, "font-face") || strings.Contains(fullText, "@font") {
		t.Fatalf("в индекс попал CSS: %q", fullText)
	}
}

func TestCleanTextCollapsesEmptyLines(t *testing.T) {
	got := cleanText("\r\n\r\n  Первая строка  \r\n\r\n\r\nВторая строка\r\n\r\n")
	want := "Первая строка\n\nВторая строка"
	if got != want {
		t.Fatalf("cleanText = %q, want %q", got, want)
	}
}

func TestParseForIndexKeepsLongSnippet(t *testing.T) {
	body := strings.Repeat("Длинное тело письма для превью в списке. ", 30)
	raw := "From: user@example.org\r\n" +
		"To: example@example.org\r\n" +
		"Subject: Long\r\n" +
		"Date: Mon, 01 Dec 2025 10:00:00 +0300\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\n" +
		"\r\n" + body
	snippet, _, _, err := ParseForIndex([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(snippet)) <= 200 {
		t.Fatalf("сниппет обрезан по-старому: %d символов", len([]rune(snippet)))
	}
	if !strings.HasSuffix(snippet, "…") {
		t.Fatalf("длинный сниппет должен заканчиваться многоточием")
	}
}

func TestParseKoi8rEncodedSubject(t *testing.T) {
	raw := "From: =?koi8-r?B?wcLD?= <billing@example.org>\r\n" +
		"To: user@example.org\r\n" +
		"Subject: =?koi8-r?B?9NLFws/Xwc7JxSDPwiDP0MzB1MUg2sHEz8zWxc7Oz9PUySDawSDV0w==?= =?koi8-r?B?zNXHySDv7+8gIvXrICLwwdLLz9fB0SI=?=\r\n" +
		"Date: Mon, 01 Dec 2025 10:00:00 +0300\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\n" +
		"\r\n" +
		"Текст письма.\r\n"
	parsed, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	want := `Требование об оплате задолженности за услуги ООО "УК "Парковая"`
	if parsed.Subject != want {
		t.Fatalf("тема %q, ожидали %q", parsed.Subject, want)
	}
}
