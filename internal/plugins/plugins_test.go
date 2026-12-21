package plugins

import (
	"context"
	"errors"
	"testing"

	"mail2one/internal/store"
)

func TestManagerListAndToggle(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	m := NewManager(st, Manifest{ID: "files", Name: "Облако", Version: "1.0.0"})
	list, err := m.List(ctx)
	if err != nil || len(list) != 1 || list[0].Enabled {
		t.Fatalf("по умолчанию плагин должен быть выключен: %+v err=%v", list, err)
	}
	if err := m.SetEnabled(ctx, "files", true); err != nil {
		t.Fatal(err)
	}
	if enabled, err := m.Enabled(ctx, "files"); err != nil || !enabled {
		t.Fatalf("включение: %v %v", enabled, err)
	}
	// Состояние переживает новый менеджер (читается из meta).
	m2 := NewManager(st, Manifest{ID: "files", Name: "Облако", Version: "1.0.0"})
	if enabled, err := m2.Enabled(ctx, "files"); err != nil || !enabled {
		t.Fatalf("состояние не сохранилось: %v %v", enabled, err)
	}
	if err := m.SetEnabled(ctx, "nope", true); !errors.Is(err, ErrUnknownPlugin) {
		t.Fatalf("неизвестный плагин: %v", err)
	}
	if err := m.SetEnabled(ctx, "files", false); err != nil {
		t.Fatal(err)
	}
	if enabled, _ := m.Enabled(ctx, "files"); enabled {
		t.Fatal("плагин не выключился")
	}
}
