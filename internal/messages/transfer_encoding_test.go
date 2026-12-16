package messages

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestParseUnknownTransferEncoding(t *testing.T) {
	raw := "From: alert@example.test\r\n" +
		"To: user@example.test\r\n" +
		"Subject: spam\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/digest; boundary=\"----=_Part_test\"\r\n" +
		"\r\n" +
		"--" + "----=_Part_test\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: amazonses\r\n" +
		"\r\n" +
		"<html><body>Hello from spam</body></html>\r\n" +
		"--" + "----=_Part_test--\r\n"
	parsed, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !strings.Contains(parsed.HTML, "Hello from spam") {
		t.Fatalf("HTML = %q", parsed.HTML)
	}
}

func TestParseRandomTransferEncoding(t *testing.T) {
	raw := "From: alert@example.test\r\n" +
		"To: user@example.test\r\n" +
		"Subject: spam\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: 9P2hj4iJlF\r\n" +
		"\r\n" +
		"<p>raw html</p>\r\n"
	parsed, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !strings.Contains(parsed.HTML, "raw html") {
		t.Fatalf("HTML = %q", parsed.HTML)
	}
	snippet, body, _, err := ParseForIndex([]byte(raw))
	if err != nil {
		t.Fatalf("ParseForIndex: %v", err)
	}
	if !strings.Contains(snippet, "raw html") || !strings.Contains(body, "raw html") {
		t.Fatalf("snippet=%q body=%q", snippet, body)
	}
}

func TestValidTransferEncodingStillDecoded(t *testing.T) {
	raw := "From: sender@example.test\r\n" +
		"To: user@example.test\r\n" +
		"Subject: normal\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"\r\n" +
		"SGVsbG8gZnJvbSBiYXNlNjQ=\r\n"
	parsed, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !strings.Contains(parsed.Text, "Hello from base64") {
		t.Fatalf("Text = %q", parsed.Text)
	}
}

func TestFoldedTransferEncoding(t *testing.T) {
	raw := "From: sender@example.test\r\n" +
		"To: user@example.test\r\n" +
		"Subject: folded\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding:\r\n" +
		" amazonses\r\n" +
		"\r\n" +
		"folded body\r\n"
	parsed, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !strings.Contains(parsed.Text, "folded body") {
		t.Fatalf("Text = %q", parsed.Text)
	}
}

// TestDKIMContinuationDoesNotBreakBase64: продолжение DKIM-Signature h= может
// содержать строку "Content-Transfer-Encoding:Content-Type;". Это не заголовок
// письма; раньше санитайзер принимал её за CTE, менял base64 на 8bit, и тело
// открывалось как base64-мусор (письмо 2198).
func TestDKIMContinuationDoesNotBreakBase64(t *testing.T) {
	body := base64.StdEncoding.EncodeToString([]byte("<!DOCTYPE html><html><body>Привет из base64</body></html>"))
	raw := "DKIM-Signature: v=1; a=rsa-sha256; d=example.test; s=mail;\r\n" +
		"\th=From:To:Subject:MIME-Version:\r\n" +
		"\t Content-Transfer-Encoding:Content-Type;\r\n" +
		"\tbh=abc=; b=def\r\n" +
		"From: sender@example.test\r\n" +
		"To: user@example.test\r\n" +
		"Subject: base64 с DKIM\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"Content-Type: text/html;\r\n" +
		"  charset=\"utf-8\"\r\n" +
		"\r\n" +
		body + "\r\n"
	sanitized := string(sanitizeTransferEncoding([]byte(raw)))
	if !strings.Contains(sanitized, "Content-Transfer-Encoding: base64\r\n") {
		t.Fatalf("CTE испорчен: %q", sanitized[:min(len(sanitized), 420)])
	}
	if strings.Contains(sanitized, "Content-Transfer-Encoding: 8bit") {
		t.Fatalf("в письме появился лишний CTE 8bit")
	}
	parsed, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if strings.HasPrefix(strings.TrimSpace(parsed.HTML), "PCFET0NU") || !strings.Contains(parsed.HTML, "Привет из base64") {
		t.Fatalf("HTML не декодирован: %q", parsed.HTML[:min(len(parsed.HTML), 100)])
	}
}
