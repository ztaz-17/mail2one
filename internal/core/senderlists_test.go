package core

import (
	"errors"
	"testing"
)

func TestSenderListMatches(t *testing.T) {
	cases := []struct {
		patterns []string
		addr     string
		want     bool
	}{
		{[]string{"user@example.org"}, "user@example.org", true},
		{[]string{"user@example.org"}, "other@example.org", false},
		{[]string{"example.org"}, "user@example.org", true},
		{[]string{"example.org"}, "user@sub.example.org", true},
		{[]string{"example.org"}, "user@notexample.org", false},
		{[]string{"@example.org"}, "user@example.org", true},
		{[]string{"*@example.org"}, "user@sub.example.org", true},
		{[]string{"example.org"}, "bad-address", false},
	}
	for _, item := range cases {
		if got := senderListMatches(item.patterns, item.addr); got != item.want {
			t.Errorf("match(%v, %q) = %v, want %v", item.patterns, item.addr, got, item.want)
		}
	}
}

func TestNormalizeSenderEntries(t *testing.T) {
	got, err := normalizeSenderEntries([]string{" User@Example.org ", "@example.org", "*@other.org", "user@example.org", "", "example.org."})
	if err != nil {
		t.Fatalf("нормализация: %v", err)
	}
	want := []string{"user@example.org", "example.org", "other.org"}
	if len(got) != len(want) {
		t.Fatalf("получено %v, ждали %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("получено %v, ждали %v", got, want)
		}
	}
	if _, err := normalizeSenderEntries([]string{"bad address"}); !errors.Is(err, ErrInvalidSenderList) {
		t.Fatalf("ожидали ошибку для пробела, получили %v", err)
	}
	if _, err := normalizeSenderEntries([]string{"a@b@c"}); !errors.Is(err, ErrInvalidSenderList) {
		t.Fatalf("ожидали ошибку для двух @, получили %v", err)
	}
}
