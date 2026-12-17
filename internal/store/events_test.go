package store

import (
	"context"
	"testing"
	"time"
)

func TestEventsOutboxOrderAndCursor(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if seq, err := st.MaxEventSeq(ctx); err != nil || seq != 0 {
		t.Fatalf("пустой outbox: seq=%d err=%v", seq, err)
	}
	for i, kind := range []string{"mail", "sync", "mail"} {
		seq, err := st.AddEvent(ctx, kind, "", time.Now().Add(time.Duration(i)*time.Second))
		if err != nil || seq == 0 {
			t.Fatalf("AddEvent: seq=%d err=%v", seq, err)
		}
	}
	max, err := st.MaxEventSeq(ctx)
	if err != nil || max != 3 {
		t.Fatalf("MaxEventSeq: %d, %v", max, err)
	}
	events, err := st.EventsAfter(ctx, 1, 10)
	if err != nil || len(events) != 2 || events[0].Seq != 2 || events[0].Type != "sync" || events[1].Type != "mail" {
		t.Fatalf("EventsAfter: %+v, %v", events, err)
	}
	if events, err := st.EventsAfter(ctx, max, 10); err != nil || len(events) != 0 {
		t.Fatalf("после курсора событий быть не должно: %+v, %v", events, err)
	}
}
