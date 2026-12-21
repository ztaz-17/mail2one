package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
		// Автоудаление файлов вложений по сроку хранения: при старте и раз
		// в час. Ссылки на удалённые файлы уходят каскадом.
		s.runCloudCleanup(ctx)
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runCloudCleanup(ctx)
			}
		}
	}()
	go func() {
		// Брошенные загрузки облака: при штатной отмене временный файл
		// удаляет обработчик, при падении процесса - старт core. Здесь
		// подчищаем то, что могло зависнуть насовсем (старше 2 часов).
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if removed, err := s.files.CleanTemp(2 * time.Hour); err != nil {
					s.log.Warn("облако: очистка временных файлов", "error", err)
				} else if removed > 0 {
					s.log.Info("облако: удалены зависшие временные файлы", "count", removed)
				}
			}
		}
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

// syncMailOp вызывает синхронную почтовую операцию sync-процесса (detect,
// отправка, черновики, папки). В режиме all эти операции идут локально.
func (s *Service) syncMailOp(ctx context.Context, op contracts.MailOpRequest) (contracts.MailOpResponse, error) {
	if s.cfg.SyncURL == "" {
		return contracts.MailOpResponse{}, errors.New("core: адрес sync не задан")
	}
	data, err := json.Marshal(op)
	if err != nil {
		return contracts.MailOpResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.SyncURL+"/mail/op", bytes.NewReader(data))
	if err != nil {
		return contracts.MailOpResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return contracts.MailOpResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var opErr struct {
			Error string `json:"error"`
			Kind  string `json:"kind"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&opErr)
		msg := opErr.Error
		if msg == "" {
			msg = fmt.Sprintf("sync: HTTP %d", resp.StatusCode)
		}
		switch opErr.Kind {
		case "conflict":
			return contracts.MailOpResponse{}, fmt.Errorf("%w: %s", contracts.ErrConflict, msg)
		case "keywords_unsupported":
			return contracts.MailOpResponse{}, fmt.Errorf("%w: %s", contracts.ErrKeywordsUnsupported, msg)
		default:
			return contracts.MailOpResponse{}, errors.New(msg)
		}
	}
	var out contracts.MailOpResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return contracts.MailOpResponse{}, err
	}
	return out, nil
}

// runCloudCleanup удаляет файлы вложений, у которых вышел срок хранения.
func (s *Service) runCloudCleanup(ctx context.Context) {
	moved, purged, err := s.CleanupExpiredAttachments(ctx)
	if err != nil {
		s.log.Warn("облако: автоудаление файлов", "error", err)
		return
	}
	if moved > 0 {
		s.log.Info("облако: файлы перемещены в корзину", "count", moved)
	}
	if purged > 0 {
		s.log.Info("облако: удалены файлы из корзины", "count", purged)
	}
}
