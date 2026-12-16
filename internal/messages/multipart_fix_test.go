package messages

import (
	"bytes"
	"strings"
	"testing"
)

func TestRepairLeavesNormalMultipartUntouched(t *testing.T) {
	raw := []byte("From: a@example.test\r\n" +
		"To: b@example.test\r\n" +
		"Subject: normal\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/alternative; boundary=\"outer\"\r\n" +
		"\r\n" +
		"--outer\r\n" +
		"Content-Type: multipart/related; boundary=\"inner\"\r\n" +
		"\r\n" +
		"--inner\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"\r\n" +
		"<p>hello</p>\r\n" +
		"--inner--\r\n" +
		"--outer--\r\n" +
		"epilogue text\r\n")
	if got := repairMultipartBoundaries(raw); !bytes.Equal(got, raw) {
		t.Fatalf("normal multipart was changed:\n%s", got)
	}
}

func TestRepairIgnoresNonMultipartBodyWithBoundaryWord(t *testing.T) {
	raw := []byte("From: a@example.test\r\n" +
		"To: b@example.test\r\n" +
		"Subject: text\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"\r\n" +
		"Here is some text with boundary=example in the body.\r\n")
	if got := repairMultipartBoundaries(raw); !bytes.Equal(got, raw) {
		t.Fatalf("non-multipart was changed:\n%s", got)
	}
}

func TestParseMultipartWithJunkAfterClosingBoundary(t *testing.T) {
	raw := "From: spam@example.test\r\n" +
		"To: user@example.test\r\n" +
		"Subject: junk closing\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/digest; boundary=\"----=_Part_1\"\r\n" +
		"\r\n" +
		"--" + "----=_Part_1\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\n" +
		"\r\n" +
		"<p>junk html</p>\r\n" +
		"--" + "----=_Part_1--JUNK\r\n"
	parsed, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !strings.Contains(parsed.HTML, "junk html") {
		t.Fatalf("HTML = %q", parsed.HTML)
	}
}

func TestParseMultipartTruncatedAtOpeningBoundary(t *testing.T) {
	raw := "From: spam@example.test\r\n" +
		"To: user@example.test\r\n" +
		"Subject: truncated\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/digest; boundary=\"----=_Part_2\"\r\n" +
		"\r\n" +
		"--" + "----=_Part_2\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\n" +
		"\r\n" +
		"<p>first html</p>\r\n" +
		"--" + "----=_Part_2\r\n"
	parsed, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !strings.Contains(parsed.HTML, "first html") {
		t.Fatalf("HTML = %q", parsed.HTML)
	}
}

func TestParseMultipartTruncatedBody(t *testing.T) {
	raw := "From: spam@example.test\r\n" +
		"To: user@example.test\r\n" +
		"Subject: cut\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/digest; boundary=\"bnd\"\r\n" +
		"\r\n" +
		"--bnd\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\n" +
		"\r\n" +
		"<p>cut body</p>\r\n"
	parsed, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !strings.Contains(parsed.HTML, "cut body") {
		t.Fatalf("HTML = %q", parsed.HTML)
	}
}
