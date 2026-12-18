package core

import (
	"context"
	"time"

	"mail2one/internal/contracts"
)

// BroadcastEvent пишет событие в SQLite-Outbox. Web читает его из базы и
// отдаёт SSE; память процесса core больше не является транспортом событий.
// Read-only сервис web события не пишет.
func (s *Service) BroadcastEvent(event string) {
	s.BroadcastEventWithPayload(event, "")
}

// BroadcastEventWithPayload пишет событие с JSON-данными для клиента.
// Используется, например, для ошибки асинхронного действия.
func (s *Service) BroadcastEventWithPayload(event, payload string) {
	if s.readOnly || s.st == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := s.st.AddEvent(ctx, event, payload, time.Now()); err != nil {
		s.log.Warn("событие не записано", "type", event, "error", err)
	}
}

// MaxEventSeq начальная точка SSE: старые события при подключении не шлём.
func (s *Service) MaxEventSeq(ctx context.Context) (int64, error) {
	return s.st.MaxEventSeq(ctx)
}

// EventsAfter читает новые события из outbox для SSE.
func (s *Service) EventsAfter(ctx context.Context, afterSeq int64, limit int) ([]contracts.Event, error) {
	return s.st.EventsAfter(ctx, afterSeq, limit)
}
