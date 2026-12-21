package core

import (
	"context"
	"encoding/json"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/store"
)

const (
	actionMaxAttempts = 5
	actionBaseBackoff = 5 * time.Second
	actionMaxBackoff  = 10 * time.Minute
)

// actionAttemptsLimit: у папок меньше повторов, чтобы временная ошибка не
// висела минутами; отказ сервера sync всё равно помечает постоянным.
func actionAttemptsLimit(kind contracts.ActionKind) int {
	switch kind {
	case contracts.ActionFolderCreate, contracts.ActionFolderRename, contracts.ActionFolderDelete:
		return 3
	default:
		return actionMaxAttempts
	}
}

// enqueueAction кладёт отложенное действие в durable-очередь и будит
// sync-воркер. Сеть в этом вызове не участвует.
func (s *Service) enqueueAction(ctx context.Context, accountID int64, job contracts.ActionJob) error {
	payload, err := json.Marshal(job)
	if err != nil {
		return err
	}
	if _, err := s.st.EnqueueAction(ctx, accountID, string(job.Kind), string(payload), time.Now()); err != nil {
		return err
	}
	s.wakeActionWorker()
	return nil
}

func (s *Service) wakeActionWorker() {
	select {
	case s.actionWake <- struct{}{}:
	default:
	}
}

// ActionsWake канал для sync-воркера: появилось новое действие.
func (s *Service) ActionsWake() <-chan struct{} {
	return s.actionWake
}

// PendingActionsCount количество действий, ожидающих синка.
func (s *Service) PendingActionsCount(ctx context.Context) int {
	count, err := s.st.ActionCount(ctx)
	if err != nil {
		return 0
	}
	return count
}

// actionsPending сообщает синхронизации, что локальные изменения ещё не
// применены на сервере: полный проход сейчас затрёт их устаревшими данными.
func (s *Service) actionsPending(ctx context.Context) bool {
	return s.PendingActionsCount(ctx) > 0
}

// NextActions выдаёт sync-воркеру порцию действий, время которых пришло.
func (s *Service) NextActions(ctx context.Context, limit int) ([]contracts.ActionJob, error) {
	rows, err := s.st.ListDueActions(ctx, time.Now(), limit)
	if err != nil {
		return nil, err
	}
	jobs := make([]contracts.ActionJob, 0, len(rows))
	for _, row := range rows {
		var job contracts.ActionJob
		if err := json.Unmarshal([]byte(row.Payload), &job); err != nil {
			s.log.Warn("очередь действий: битый payload", "id", row.ID, "error", err)
			_ = s.st.CompleteAction(ctx, row.ID)
			continue
		}
		job.ID = row.ID
		job.AccountID = row.AccountID
		job.Attempts = row.Attempts
		jobs = append(jobs, job)
	}
	return jobs, nil
}

// CompleteAction убирает выполненное действие из очереди.
func (s *Service) CompleteAction(ctx context.Context, job contracts.ActionJob) error {
	return s.st.CompleteAction(ctx, job.ID)
}

// FailAction решает судьбу невыполненного действия: временная ошибка -
// повтор с backoff, постоянная или исчерпание попыток - запись в журнал и
// сверка локальной базы с сервером через синхронизацию.
func (s *Service) FailAction(ctx context.Context, job contracts.ActionJob, cause error, permanent bool) error {
	attempts := job.Attempts + 1
	if permanent || attempts >= actionAttemptsLimit(job.Kind) {
		detail := "действие " + string(job.Kind) + " не выполнено"
		if cause != nil {
			detail += ": " + cause.Error()
		}
		err := s.st.WithTx(ctx, func(tx context.Context) error {
			if err := s.st.CompleteAction(tx, job.ID); err != nil {
				return err
			}
			if err := s.addJournal(tx, "action", job.AccountID, "Ошибка действия с письмом", detail); err != nil {
				return err
			}
			// Локальные оптимистичные сущности, которых нет на сервере,
			// убираем; остальное вернёт сверка синком.
			message := s.cleanupFailedAction(tx, job)
			if message != "" {
				payload, _ := json.Marshal(map[string]string{"message": message})
				s.BroadcastEventWithPayloadCtx(tx, "action_error", string(payload))
			}
			s.BroadcastEventCtx(tx, "mail")
			return nil
		})
		if err != nil {
			return err
		}
		s.log.Warn("действие не выполнено", "kind", job.Kind, "id", job.ID, "error", cause)
		// После постоянной ошибки локальная копия могла разойтись с сервером.
		s.TriggerSync()
		return nil
	}
	backoff := actionBaseBackoff << (attempts - 1)
	if backoff > actionMaxBackoff {
		backoff = actionMaxBackoff
	}
	return s.st.FailAction(ctx, job.ID, attempts, time.Now().Add(backoff))
}

// ActionsProcessed вызывается sync-воркером после пачки действий. Структурные
// изменения (перенос/удаление) требуют догнать папки; флаги и метки уже
// применены на сервере и локально.
func (s *Service) ActionsProcessed(ctx context.Context, accountID int64, structural bool) {
	if structural {
		s.TriggerSync()
	}
}

// MarkLabelsLocalOnly фиксирует, что сервер не принимает keywords: метки
// этого ящика живут только в локальной базе.
func (s *Service) MarkLabelsLocalOnly(ctx context.Context, accountID int64) {
	s.markLabelsLocalOnly(ctx, accountID)
}

// cleanupFailedAction убирает оптимистичную локальную сущность после
// окончательной ошибки. Возвращает текст для всплывающей ошибки, если он нужен.
func (s *Service) cleanupFailedAction(ctx context.Context, job contracts.ActionJob) string {
	switch job.Kind {
	case contracts.ActionFolderCreate:
		folder, err := s.folderByName(ctx, job.AccountID, job.Folder)
		if err == nil {
			if derr := s.st.DeleteFolderLocal(ctx, folder.ID); derr != nil {
				s.log.Warn("удаление несостоявшейся папки", "folder", job.Folder, "error", derr)
			}
		}
		return "Не удалось создать папку «" + job.Folder + "»"
	case contracts.ActionFolderRename:
		folder, err := s.folderByName(ctx, job.AccountID, job.Target)
		if err == nil {
			if uerr := s.st.UpdateFolderName(ctx, folder.ID, job.Folder); uerr != nil {
				s.log.Warn("возврат имени папки", "folder", job.Target, "error", uerr)
			}
		}
		return "Не удалось переименовать папку «" + job.Folder + "»"
	case contracts.ActionDraftSave:
		return "Черновик сохранён локально, но не на сервере"
	default:
		return ""
	}
}

func (s *Service) folderByName(ctx context.Context, accountID int64, name string) (store.Folder, error) {
	folders, err := s.st.ListFolders(ctx, accountID)
	if err != nil {
		return store.Folder{}, err
	}
	for _, folder := range folders {
		if folder.Name == name {
			return folder, nil
		}
	}
	return store.Folder{}, store.ErrNotFound
}
