package store

import (
	"context"
	"testing"
)

func TestClearJournal(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	if err := st.AddJournal(ctx, "auth", 0, "Вход", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := st.AddJournal(ctx, "sync", 1, "Синхронизация", ""); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListJournal(ctx, "", 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("ожидали 2 записи, получили %d (%v)", len(list), err)
	}
	removed, err := st.ClearJournal(ctx)
	if err != nil || removed != 2 {
		t.Fatalf("очистка: removed=%d err=%v", removed, err)
	}
	list, err = st.ListJournal(ctx, "", 10)
	if err != nil || len(list) != 0 {
		t.Fatalf("журнал должен быть пуст, осталось %d (%v)", len(list), err)
	}
}
