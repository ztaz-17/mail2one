package core

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/platform/config"
)

// remoteSync сообщает, что синхронизацией управляет отдельный sync-процесс.
func (s *Service) remoteSync() bool {
	return s.cfg.Mode == config.ModeCore && s.cfg.SyncURL != ""
}

// requestRemoteSync просит sync-процесс запустить проход. Ошибка не ломает
// пользовательское действие: sync сам догонит по таймеру/IDLE.
func (s *Service) requestRemoteSync(accountID int64, folder string) {
	if s.cfg.SyncURL == "" {
		return
	}
	body, err := json.Marshal(contracts.SyncTrigger{AccountID: accountID, Folder: folder})
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.SyncURL+"/trigger", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.log.Warn("sync: не удалось попросить проход", "error", err)
		return
	}
	_ = resp.Body.Close()
}

// StartCoreBackground запускает в core только локальные задачи и крон,
// который просит sync-процесс о проходах. Сетевой синк здесь не выполняется.
func (s *Service) StartCoreBackground(ctx context.Context) {
	s.StartOutboxWorker(ctx)
	go func() {
		s.backfillEncodedHeaders(ctx)
		s.backfillSearch(ctx)
	}()
	go func() {
		// sync-процесс мог ещё не подняться: первый запрос не страшен,
		// он сам делает начальный проход, а крон повторит позже.
		s.TriggerSync()
		ticker := time.NewTicker(s.cfg.SyncEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.TriggerSync()
			}
		}
	}()
}
