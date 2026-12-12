package i18n

import "testing"

func TestNewLoadsBundledLocales(t *testing.T) {
	b, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got, want := b.T("ru", "mail.inbox"), "Входящие"; got != want {
		t.Fatalf("T(ru, mail.inbox) = %q, want %q", got, want)
	}
}

func TestTranslateFallsBackToEnglish(t *testing.T) {
	b, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	en := b.T("en", "mail.trash")
	if en == "" || en == "mail.trash" {
		t.Fatalf("английский ключ не найден: %q", en)
	}
	if got := b.T("de", "mail.trash"); got != en {
		t.Fatalf("фолбэк на en не сработал: %q, want %q", got, en)
	}
	if got := b.T("ru", "no.such.key"); got != "no.such.key" {
		t.Fatalf("неизвестный ключ должен вернуться как есть, got %q", got)
	}
}

func TestRussianCoversEnglishKeys(t *testing.T) {
	b, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for key := range b.fallback {
		if !b.Has("ru", key) {
			t.Errorf("в ru.json нет ключа %q", key)
		}
	}
}
