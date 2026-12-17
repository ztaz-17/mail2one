package store

import (
	"context"
	"testing"
	"time"
)

func TestOpenReadOnlySeesNewCommits(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ro, err := OpenReadOnly(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	ctx := context.Background()
	if _, _, ok, err := ro.GetSession(ctx, "absent"); err != nil || ok {
		t.Fatalf("до записи: ok=%v err=%v", ok, err)
	}
	if err := st.CreateSession(ctx, "hash", "csrf", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	csrf, _, ok, err := ro.GetSession(ctx, "hash")
	if err != nil || !ok || csrf != "csrf" {
		t.Fatalf("read-only не увидел новый коммит: ok=%v csrf=%q err=%v", ok, csrf, err)
	}
	// Запись через read-only Store должна падать на уровне SQLite.
	if err := ro.CreateSession(ctx, "x", "y", time.Now()); err == nil {
		t.Fatal("read-only Store не должен писать")
	}
}
