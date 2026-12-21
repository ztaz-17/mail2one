package core

import (
	"context"
	"time"

	"mail2one/internal/contracts"
)

// BroadcastEvent пишет событие в SQLite-Outbox отдельной транзакцией.
// Read-only сервис web события не пишет.
func (s *Service) BroadcastEvent(event string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	s.broadcastEvent(ctx, event, "")
}

// BroadcastEventCtx пишет событие в переданном контексте. Если ctx пришёл из
// store.WithTx, событие коммитится в одной транзакции с локальным изменением.
func (s *Service) BroadcastEventCtx(ctx context.Context, event string) {
	s.broadcastEvent(ctx, event, "")
}

// BroadcastEventWithPayload пишет событие с JSON-данными для клиента.
func (s *Service) BroadcastEventWithPayload(event, payload string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	s.broadcastEvent(ctx, event, payload)
}

// BroadcastEventWithPayloadCtx как BroadcastEventWithPayload, но в транзакции.
func (s *Service) BroadcastEventWithPayloadCtx(ctx context.Context, event, payload string) {
	s.broadcastEvent(ctx, event, payload)
}

func (s *Service) broadcastEvent(ctx context.Context, event, payload string) {
	if s.readOnly || s.st == nil {
		return
	}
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
