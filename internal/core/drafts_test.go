package core

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPermanentSendError(t *testing.T) {
	cases := []struct {
		text      string
		permanent bool
	}{
		{`smtp: отправитель: 550 "not local sender over smtp"`, true},
		{`smtp: получатель user@example.org: 553 "5.7.1 Sender address rejected: not owned by us"`, true},
		{`smtp: авторизация: 535 authentication failed`, true},
		{`smtp: отправитель: 550 relaying denied`, true},
		{`smtp: получатель: 451 try again later`, false},
		{`smtp: получатель: 421 service not available`, false},
		{`smtp: диалог: i/o timeout`, false},
		{`smtp: соединение: EOF`, false},
	}
	for _, item := range cases {
		err := errors.New(item.text)
		if got := permanentSendError(err); got != item.permanent {
			t.Errorf("permanentSendError(%q) = %v, want %v", item.text, got, item.permanent)
		}
	}
}

func TestRetryDelays(t *testing.T) {
	if len(retryDelays) != 10 {
		t.Fatalf("ожидалось 10 попыток, получено %d", len(retryDelays))
	}
	if retryDelays[0] != 10*time.Second {
		t.Errorf("первая задержка %v, ожидалось 10s", retryDelays[0])
	}
	if retryDelays[len(retryDelays)-1] != 6*time.Hour {
		t.Errorf("последняя задержка %v, ожидалось 6h", retryDelays[len(retryDelays)-1])
	}
	for i := 1; i < len(retryDelays); i++ {
		if retryDelays[i] <= retryDelays[i-1] {
			t.Errorf("задержки должны расти: %v <= %v", retryDelays[i], retryDelays[i-1])
		}
	}
}

func TestGenerateMessageID(t *testing.T) {
	first := generateMessageID()
	second := generateMessageID()
	if first == second {
		t.Fatalf("message id повторился: %s", first)
	}
	for _, id := range []string{first, second} {
		if !strings.HasSuffix(id, "@mail2one") {
			t.Errorf("id без домена: %s", id)
		}
		if strings.ContainsAny(id, "<>") {
			t.Errorf("id не должен содержать угловые скобки: %s", id)
		}
	}
}

func TestDraftAddresses(t *testing.T) {
	name, addr, recipients, err := draftAddresses(DraftInput{
		FromName: "  Тест  ", FromAddr: " test@example.org ",
		To: "one@example.org, two@example.org",
	})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if name != "Тест" || addr != "test@example.org" {
		t.Errorf("отправитель разобран неверно: %q %q", name, addr)
	}
	if len(recipients) != 2 || recipients[0] != "one@example.org" || recipients[1] != "two@example.org" {
		t.Errorf("получатели разобраны неверно: %v", recipients)
	}
	if _, _, recipients, err := draftAddresses(DraftInput{FromAddr: "test@example.org", To: "  "}); err != nil || len(recipients) != 0 {
		t.Errorf("черновик без получателя должен сохраняться: recipients=%v err=%v", recipients, err)
	}
	if _, _, _, err := draftAddresses(DraftInput{FromAddr: ""}); !errors.Is(err, ErrInvalidFrom) {
		t.Errorf("пустой отправитель должен давать ErrInvalidFrom, получено %v", err)
	}
	if _, _, _, err := draftAddresses(DraftInput{FromAddr: "bad", To: "one@example.org"}); !errors.Is(err, ErrInvalidFrom) {
		t.Errorf("кривой отправитель должен давать ErrInvalidFrom, получено %v", err)
	}
}
