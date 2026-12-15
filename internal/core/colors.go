package core

import "strings"

// colorPresets единый набор из 8 цветов для меток и ящиков; девятый цвет
// пользователь выбирает сам (произвольный #RRGGBB).
var colorPresets = []struct {
	Key string
	Hex string
}{
	{"blue", "#1a73e8"},
	{"green", "#188038"},
	{"orange", "#d97706"},
	{"red", "#d93025"},
	{"purple", "#7b61ff"},
	{"teal", "#0d9488"},
	{"yellow", "#a35500"},
	{"pink", "#db2777"},
}

func presetKeys() []string {
	out := make([]string, 0, len(colorPresets))
	for _, item := range colorPresets {
		out = append(out, item.Key)
	}
	return out
}

func presetHexes() []string {
	out := make([]string, 0, len(colorPresets))
	for _, item := range colorPresets {
		out = append(out, item.Hex)
	}
	return out
}

// isHexColor проверяет цвет вида #RRGGBB.
func isHexColor(color string) bool {
	if len(color) != 7 || color[0] != '#' {
		return false
	}
	for _, char := range color[1:] {
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f') || (char >= 'A' && char <= 'F')) {
			return false
		}
	}
	return true
}

func normalizeHexColor(color string) string {
	color = strings.TrimSpace(color)
	if isHexColor(color) {
		return strings.ToLower(color)
	}
	return color
}
