package core

import "testing"

func TestColorPresets(t *testing.T) {
	if len(colorPresets) != 8 {
		t.Fatalf("ожидали 8 пресетов, получили %d", len(colorPresets))
	}
	if len(labelPalette) != 8 || len(accountPalette) != 8 {
		t.Fatalf("палитры должны быть по 8 цветов: %d / %d", len(labelPalette), len(accountPalette))
	}
	for i, item := range colorPresets {
		if labelPalette[i] != item.Key || accountPalette[i] != item.Hex {
			t.Fatalf("пресет %d не совпал: %q / %q", i, labelPalette[i], accountPalette[i])
		}
	}
}

func TestLabelColorAcceptsPresetAndCustom(t *testing.T) {
	for _, good := range []string{"blue", "#1a73e8", "#AABBCC", "#00ff00"} {
		if !validLabelColor(good) {
			t.Errorf("цвет %q должен приниматься", good)
		}
	}
	for _, bad := range []string{"", "yellowish", "#12345", "#12345g", "rgb(1,2,3)"} {
		if validLabelColor(bad) {
			t.Errorf("цвет %q должен отклоняться", bad)
		}
	}
	if got := normalizeHexColor("#AABBCC"); got != "#aabbcc" {
		t.Errorf("hex не нормализован: %q", got)
	}
}
