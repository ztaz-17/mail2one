package core

import "testing"

func TestValidLabelKeyword(t *testing.T) {
	for _, good := range []string{"work", "work-2026", "m2o_test", "a1"} {
		if !validLabelKeyword(good) {
			t.Errorf("ключ %q должен приниматься", good)
		}
	}
	for _, bad := range []string{"", "Работа", "work 2026", "-work", "_work", "work!", "work/2026"} {
		if validLabelKeyword(bad) {
			t.Errorf("ключ %q должен отклоняться", bad)
		}
	}
	if got := normalizeLabelKeyword("  Work-2026 "); got != "work-2026" {
		t.Errorf("ключ не нормализован: %q", got)
	}
}

func TestKeywordIsLabel(t *testing.T) {
	for _, flag := range []string{"\\Seen", "\\Flagged", "$Junk", "$Label1", "", "encrypted", "Encrypted", "system_hamon", "system_ham", "SYSTEM_SPAM"} {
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
