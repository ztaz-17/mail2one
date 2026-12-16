package core

import (
	"context"
	"errors"
	"testing"
)

func TestPreferencesDefaultsAndSave(t *testing.T) {
	ctx := context.Background()
	svc := newBrandingService(t)

	prefs, err := svc.Preferences(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(prefs) != 0 {
		t.Fatalf("по умолчанию настроек быть не должно: %+v", prefs)
	}

	if _, err := svc.SavePreferences(ctx, map[string]any{
		"page_size":         100,
		"send_delay":        10,
		"idle_lock_minutes": 0,
		"sidebar_collapsed": true,
		"send_shortcut":     "enter",
		"theme_mode":        "dark",
		"locale":            "en",
		"reading_action":    "list",
	}); err != nil {
		t.Fatal(err)
	}
	// Частичное обновление не должно терять остальные поля.
	prefs, err = svc.SavePreferences(ctx, map[string]any{"page_size": 25})
	if err != nil {
		t.Fatal(err)
	}
	pageSize, _ := intPreference(prefs["page_size"])
	sendDelay, _ := intPreference(prefs["send_delay"])
	if pageSize != 25 || sendDelay != 10 || prefs["sidebar_collapsed"] != true ||
		prefs["send_shortcut"] != "enter" || prefs["theme_mode"] != "dark" || prefs["locale"] != "en" ||
		prefs["reading_action"] != "list" {
		t.Fatalf("после частичного обновления: %+v", prefs)
	}
	if _, err := svc.SavePreferences(ctx, map[string]any{"idle_lock_minutes": 15}); err != nil {
		t.Fatal(err)
	}
	stored, err := svc.Preferences(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stored["page_size"] != float64(25) && stored["page_size"] != 25 {
		t.Fatalf("page_size не сохранился: %+v", stored)
	}

	for _, patch := range []map[string]any{
		{"page_size": 30},
		{"send_delay": -1},
		{"idle_lock_minutes": -5},
		{"sidebar_collapsed": "yes"},
		{"send_shortcut": "tab"},
		{"theme_mode": "sepia"},
		{"locale": "de"},
		{"reading_action": "back"},
		{"unknown": true},
	} {
		if _, err := svc.SavePreferences(ctx, patch); !errors.Is(err, ErrInvalidPreference) {
			t.Fatalf("ожидали ErrInvalidPreference для %+v, получили %v", patch, err)
		}
	}
}
