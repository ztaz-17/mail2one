package core

import (
	"context"
	"sync"
	"time"

	"mail2one/internal/store"
)

// idleManager держит по одному IDLE-наблюдателю на включённый ящик.
type idleManager struct {
	mu       sync.Mutex
	watchers map[int64]context.CancelFunc
}

// startIdleLoop запускает IDLE-наблюдатели и следит за составом ящиков.
func (s *Service) startIdleLoop(ctx context.Context) {
	manager := &idleManager{watchers: make(map[int64]context.CancelFunc)}
	reconcile := func() {
		if s.Locked() || s.dialer == nil {
			return
		}
		accounts, err := s.st.ListAccounts(ctx)
		if err != nil {
			return
		}
		wanted := make(map[int64]store.Account)
		for _, account := range accounts {
			if account.Enabled {
				wanted[account.ID] = account
			}
		}
		manager.mu.Lock()
		defer manager.mu.Unlock()
		for id, cancel := range manager.watchers {
			if _, ok := wanted[id]; !ok {
				cancel()
				delete(manager.watchers, id)
			}
		}
		for id, account := range wanted {
			if _, ok := manager.watchers[id]; ok {
				continue
			}
			accountCtx, cancel := context.WithCancel(ctx)
			manager.watchers[id] = cancel
			go s.watchAccountIdle(accountCtx, account)
		}
	}
	go func() {
		reconcile()
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				manager.mu.Lock()
				for _, cancel := range manager.watchers {
					cancel()
				}
				manager.watchers = make(map[int64]context.CancelFunc)
				manager.mu.Unlock()
				return
			case <-ticker.C:
				reconcile()
			}
		}
	}()
}

// watchAccountIdle держит IDLE-соединение и при новом письме запускает sync.
func (s *Service) watchAccountIdle(ctx context.Context, account store.Account) {
	backoff := 5 * time.Second
	for ctx.Err() == nil {
		if s.Locked() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
				continue
			}
		}
		cfg, err := s.accountConfig(ctx, account)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
				continue
			}
		}
		session, err := s.dialer.Open(ctx, cfg)
		if err != nil {
			s.log.Debug("IDLE: соединение", "account", account.Email, "error", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < 60*time.Second {
				backoff *= 2
			}
			continue
		}
		folders, err := session.ListFolders(ctx)
		inbox := ""
		if err == nil {
			for _, folder := range folders {
				if folder.Role == "inbox" {
					inbox = folder.Name
					break
				}
			}
		}
		if inbox == "" {
			_ = session.Close()
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			continue
		}
		backoff = 5 * time.Second
		err = session.Watch(ctx, inbox)
		_ = session.Close()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.log.Debug("IDLE: ожидание", "account", account.Email, "error", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < 60*time.Second {
				backoff *= 2
			}
			continue
		}
		// Сервер сообщил об изменении в INBOX: синхронизируем только этот ящик.
		s.TriggerAccountSync(account.ID)
		s.BroadcastEvent("mail")
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}
