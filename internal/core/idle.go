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

// watchAccountIdle запускает наблюдателей за всеми папками ящика, кроме
// отправленных, черновиков и корзины, и раз в 5 минут обновляет их список.
func (s *Service) watchAccountIdle(ctx context.Context, account store.Account) {
	folderCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	started := make(map[string]bool)
	startFolder := func(name string) {
		if name == "" {
			return
		}
		mu.Lock()
		if started[name] {
			mu.Unlock()
			return
		}
		started[name] = true
		mu.Unlock()
		go s.watchFolderIdle(folderCtx, account, name)
	}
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
			s.log.Warn("IDLE: список папок", "account", account.Email, "error", err)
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
		folders, listErr := session.ListFolders(ctx)
		_ = session.Close()
		if listErr != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			continue
		}
		backoff = 5 * time.Second
		watched := 0
		for _, folder := range folders {
			switch folder.Role {
			case "sent", "drafts", "trash":
				continue
			}
			startFolder(folder.Name)
			watched++
		}
		if watched == 0 {
			startFolder("INBOX")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Minute):
		}
	}
}

// watchFolderIdle держит IDLE на одной папке и при изменении синхронизирует
// ящик. При обрыве переподключается с нарастающей паузой.
func (s *Service) watchFolderIdle(ctx context.Context, account store.Account, folder string) {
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
			s.log.Warn("IDLE: соединение", "account", account.Email, "folder", folder, "error", err)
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
		watchErr := session.Watch(ctx, folder)
		_ = session.Close()
		if watchErr != nil {
			if ctx.Err() != nil {
				return
			}
			s.log.Warn("IDLE: ожидание", "account", account.Email, "folder", folder, "error", watchErr)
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
		backoff = 5 * time.Second
		// Сервер сообщил об изменении папки: синхронизируем только этот ящик.
		s.log.Info("IDLE: изменение папки", "account", account.Email, "folder", folder)
		s.TriggerFolderSync(account.ID, folder)
		s.BroadcastEvent("mail")
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}
