package runner

import (
	"context"
	"time"
)

// watchAccounts держит IDLE-наблюдателей по всем включённым ящикам.
func (r *Runner) watchAccounts(ctx context.Context) {
	type watcher struct {
		cancel context.CancelFunc
	}
	watchers := make(map[int64]watcher)
	reconcile := func() {
		plan, err := r.client.Plan(ctx)
		if err != nil {
			return
		}
		wanted := make(map[int64]bool, len(plan.Accounts))
		for _, account := range plan.Accounts {
			wanted[account.ID] = true
		}
		for id, w := range watchers {
			if !wanted[id] {
				w.cancel()
				delete(watchers, id)
			}
		}
		for id := range wanted {
			if _, ok := watchers[id]; ok {
				continue
			}
			accountCtx, cancel := context.WithCancel(ctx)
			watchers[id] = watcher{cancel: cancel}
			go r.watchAccount(accountCtx, id)
		}
	}
	reconcile()
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			for _, w := range watchers {
				w.cancel()
			}
			return
		case <-ticker.C:
			reconcile()
		}
	}
}

// watchAccount запускает наблюдателей за папками ящика и раз в 5 минут
// обновляет их список. Настройки ящика каждый раз спрашивает у core.
func (r *Runner) watchAccount(ctx context.Context, accountID int64) {
	started := make(map[string]bool)
	startFolder := func(name string) {
		if name == "" {
			return
		}
		if started[name] {
			return
		}
		started[name] = true
		go r.watchFolder(ctx, accountID, name)
	}
	backoff := 5 * time.Second
	for ctx.Err() == nil {
		cfg, err := r.client.AccountConfig(ctx, accountID)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
				continue
			}
		}
		session, err := r.open(ctx, cfg)
		if err != nil {
			r.log.Warn("IDLE: список папок", "account_id", accountID, "error", err)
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

// watchFolder держит IDLE на папке; при изменении просит инкрементальный
// проход этой папки. При обрыве переподключается с backoff.
func (r *Runner) watchFolder(ctx context.Context, accountID int64, folder string) {
	backoff := 5 * time.Second
	for ctx.Err() == nil {
		cfg, err := r.client.AccountConfig(ctx, accountID)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
				continue
			}
		}
		session, err := r.open(ctx, cfg)
		if err != nil {
			r.log.Warn("IDLE: соединение", "account_id", accountID, "folder", folder, "error", err)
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
			r.log.Warn("IDLE: ожидание", "account_id", accountID, "folder", folder, "error", watchErr)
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
		r.log.Info("IDLE: изменение папки", "account_id", accountID, "folder", folder)
		r.enqueue(ctx, syncRequest{AccountID: accountID, Folder: folder})
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}
