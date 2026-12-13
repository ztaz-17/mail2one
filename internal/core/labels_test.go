package core

import "testing"

func TestLabelKeyword(t *testing.T) {
	cases := map[string]string{
		"Работа":        "rabota",
		"Счета 2026":    "scheta-2026",
		"  Важное!!!  ": "vazhnoe",
		"m2o/тест":      "m2o-test",
		"":              "label",
		"уже латиница":  "uzhe-latinitsa",
		"Длинное-имя-метки-для-проверки-обрезки-хвоста": "dlinnoe-imya-metki-dlya-proverki-obrezki",
	}
	for name, want := range cases {
		if got := labelKeyword(name); got != want {
			t.Errorf("labelKeyword(%q) = %q, ожидали %q", name, got, want)
		}
	}
}

func TestKeywordIsLabel(t *testing.T) {
	for _, flag := range []string{"\\Seen", "\\Flagged", "$Junk", "$Label1", ""} {
		if keywordIsLabel(flag) {
			t.Errorf("%q не должен считаться меткой", flag)
		}
	}
	for _, flag := range []string{"rabota", "work", "Important"} {
		if !keywordIsLabel(flag) {
			t.Errorf("%q должен считаться меткой", flag)
		}
	}
}

func TestImportedColor(t *testing.T) {
	if !validLabelColor(importedColor("work")) {
		t.Fatal("цвет импортированной метки должен быть из палитры")
	}
}
