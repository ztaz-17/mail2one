package imap

import (
	"errors"
	"strings"
	"testing"
)

func TestXOAuth2Start(t *testing.T) {
	auth := &xoauth2{username: "user@example.org", token: "token-1"}
	mech, ir, err := auth.Start()
	if err != nil {
		t.Fatal(err)
	}
	if mech != "XOAUTH2" || string(ir) != "user=user@example.org\x01auth=Bearer token-1\x01\x01" {
		t.Fatalf("mech=%q ir=%q", mech, ir)
	}
	resp, err := auth.Next([]byte("error"))
	if err != nil || len(resp) != 0 {
		t.Fatalf("Next: %q %v", resp, err)
	}
}

func TestXOAUTH2AuthHint(t *testing.T) {
	if got := xoauth2AuthHint("imap.yandex.ru", errors.New("NO [AUTHENTICATIONFAILED] invalid credentials or IMAP is disabled")); !strings.Contains(got, "Яндекс Почте") || !strings.Contains(got, "mail:imap_full") {
		t.Fatalf("подсказка Яндекса: %q", got)
	}
	if got := xoauth2AuthHint("imap.gmail.com", errors.New("invalid credentials")); got == "" || strings.Contains(got, "Яндекс") {
		t.Fatalf("общая подсказка: %q", got)
	}
	if got := xoauth2AuthHint("imap.yandex.ru", errors.New("dial tcp: i/o timeout")); got != "" {
		t.Fatalf("подсказка не нужна при сетевой ошибке: %q", got)
	}
}
