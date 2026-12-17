package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"mail2one/internal/contracts"
)

// AddEvent пишет событие для SSE и хуков интерфейса. События живут в SQLite,
// чтобы web-процесс читал их без доступа к памяти core.
func (s *Store) AddEvent(ctx context.Context, eventType, payload string, now time.Time) (int64, error) {
	var seq int64
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
INSERT INTO events(type, payload, created_at) VALUES(?, ?, ?)`, eventType, payload, now.Unix())
		if err != nil {
			return fmt.Errorf("store: событие: %w", err)
		}
		seq, err = res.LastInsertId()
		if err != nil {
			return err
		}
		// Держим журнал событий коротким: клиентам нужно только свежее.
		if seq%100 == 0 {
			_, _ = tx.ExecContext(ctx, "DELETE FROM events WHERE seq < ?", seq-1000)
		}
		return nil
	})
	return seq, err
}

// EventsAfter отдаёт события после указанного seq в порядке возрастания.
func (s *Store) EventsAfter(ctx context.Context, afterSeq int64, limit int) ([]contracts.Event, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.read.QueryContext(ctx, `
SELECT seq, type, payload, created_at FROM events WHERE seq > ? ORDER BY seq LIMIT ?`, afterSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("store: события: %w", err)
	}
	defer rows.Close()
	var out []contracts.Event
	for rows.Next() {
		var ev contracts.Event
		var typ, payload string
		var created int64
		if err := rows.Scan(&ev.Seq, &typ, &payload, &created); err != nil {
			return nil, fmt.Errorf("store: чтение события: %w", err)
		}
		ev.Type = contracts.EventType(typ)
		ev.At = time.Unix(created, 0)
		if payload != "" {
			ev.Payload = []byte(payload)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// MaxEventSeq последний номер события; SSE начинает с него, чтобы не
// проигрывать старые события при подключении.
func (s *Store) MaxEventSeq(ctx context.Context) (int64, error) {
	var seq int64
	if err := s.read.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq), 0) FROM events").Scan(&seq); err != nil {
		return 0, fmt.Errorf("store: события: %w", err)
	}
	return seq, nil
}
