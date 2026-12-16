package core

import "testing"

func TestDecodeHeaderWords(t *testing.T) {
	raw := "=?koi8-r?B?9NLFws/Xwc7JxSDPwiDP0MzB1MUg2sHEz8zWxc7Oz9PUySDawSDV0w==?= =?koi8-r?B?zNXHySDv7+8gIvXrICLwwdLLz9fB0SI=?="
	want := `Требование об оплате задолженности за услуги ООО "УК "Парковая"`
	if got := decodeHeaderWords(raw); got != want {
		t.Fatalf("тема %q, ожидали %q", got, want)
	}
	if got := decodeHeaderWords("Обычная тема"); got != "Обычная тема" {
		t.Fatalf("обычная тема изменилась: %q", got)
	}
}

func TestUnescapeDisplayName(t *testing.T) {
	cases := map[string]string{
		`АО \"Петербургская сбытовая компания\"`: `АО "Петербургская сбытовая компания"`,
		`ООО \"Ромашка\"`: `ООО "Ромашка"`,
		`Путь C:\\папка`:  `Путь C:\папка`,
		`Обычное имя`:     `Обычное имя`,
		`без кавычек`:     `без кавычек`,
	}
	for in, want := range cases {
		if got := unescapeDisplayName(in); got != want {
			t.Errorf("unescapeDisplayName(%q) = %q, ожидали %q", in, got, want)
		}
	}
}
