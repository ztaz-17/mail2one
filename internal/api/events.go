package api

import (
	"fmt"
	"net/http"
	"time"
)

// handleEvents отдаёт поток живых событий SSE из SQLite-Outbox. Web читает
// свою read-only базу и не зависит от памяти core; core пишет события в events.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) error {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return fmt.Errorf("api: SSE не поддерживается")
	}
	last, err := s.core.MaxEventSeq(r.Context())
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()
	poll := time.NewTicker(500 * time.Millisecond)
	defer poll.Stop()
	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case <-poll.C:
			events, err := s.core.EventsAfter(r.Context(), last, 100)
			if err != nil {
				if r.Context().Err() != nil {
					return nil
				}
				return err
			}
			for _, ev := range events {
				data := "{}"
				if len(ev.Payload) > 0 {
					data = string(ev.Payload)
				}
				_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, data)
				last = ev.Seq
			}
			if len(events) > 0 {
				flusher.Flush()
			}
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}
