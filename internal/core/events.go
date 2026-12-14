package core

import "sync"

// eventHub рассылает живые события подписчикам SSE.
type eventHub struct {
	mu   sync.Mutex
	subs map[chan string]struct{}
}

func newEventHub() *eventHub {
	return &eventHub{subs: make(map[chan string]struct{})}
}

// SubscribeEvents подписывается на события; возвращает канал и отписку.
func (s *Service) SubscribeEvents() (<-chan string, func()) {
	if s.events == nil {
		ch := make(chan string)
		return ch, func() {}
	}
	ch := make(chan string, 8)
	s.events.mu.Lock()
	s.events.subs[ch] = struct{}{}
	s.events.mu.Unlock()
	return ch, func() {
		s.events.mu.Lock()
		delete(s.events.subs, ch)
		s.events.mu.Unlock()
	}
}

// BroadcastEvent отправляет событие всем подписчикам, не блокируясь.
func (s *Service) BroadcastEvent(event string) {
	if s.events == nil {
		return
	}
	s.events.mu.Lock()
	defer s.events.mu.Unlock()
	for ch := range s.events.subs {
		select {
		case ch <- event:
		default:
		}
	}
}
