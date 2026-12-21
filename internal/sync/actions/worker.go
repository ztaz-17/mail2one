// Package actions выполняет отложенные действия над письмами на почтовом
// сервере. Это часть sync-процесса: доступа к SQLite здесь нет, только
// contracts и IMAP; результаты возвращаются в core командами.
package actions

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/sync/imap"
)

// Host интерфейс ядра для sync-воркера. Реализуется core.Service; сам воркер
// не импортирует core и store.
type Host interface {
	NextActions(ctx context.Context, limit int) ([]contracts.ActionJob, error)
	CompleteAction(ctx context.Context, job contracts.ActionJob) error
	FailAction(ctx context.Context, job contracts.ActionJob, cause error, permanent bool) error
	AccountConfig(ctx context.Context, accountID int64) (contracts.AccountConfig, error)
	MarkLabelsLocalOnly(ctx context.Context, accountID int64)
	ActionsProcessed(ctx context.Context, accountID int64, structural bool)
	ActionsWake() <-chan struct{}
}

// Session узкий интерфейс IMAP-сессии, нужный действиям.
type Session interface {
	SetFlags(ctx context.Context, folder string, uid uint32, add, remove []string) error
	MoveMessage(ctx context.Context, folder, target string, uid uint32, messageID string) error
	DeleteMessage(ctx context.Context, folder string, uid uint32) error
	CreateFolder(ctx context.Context, name string) error
	RenameFolder(ctx context.Context, oldName, newName string) error
	DeleteFolder(ctx context.Context, name string) error
	Append(ctx context.Context, folder string, raw []byte, flags []string) error
	DeleteByMessageID(ctx context.Context, folder, messageID string) error
	SetKeywordsByMessageID(ctx context.Context, folder, messageID string, add, remove []string) error
	Close() error
}

// structuralKind: после такого действия нужно догнать папки синком.
func structuralKind(kind contracts.ActionKind) bool {
	switch kind {
	case contracts.ActionMove, contracts.ActionDelete,
		contracts.ActionDraftSave, contracts.ActionDraftDelete,
		contracts.ActionFolderCreate, contracts.ActionFolderRename, contracts.ActionFolderDelete:
		return true
	default:
		return false
	}
}

type openFunc func(ctx context.Context, cfg contracts.AccountConfig) (Session, error)

// Worker разбирает action_queue и применяет действия на IMAP.
type Worker struct {
	host Host
	log  *slog.Logger
	open openFunc
}

func New(host Host, log *slog.Logger) *Worker {
	return &Worker{host: host, log: log, open: func(ctx context.Context, cfg contracts.AccountConfig) (Session, error) {
		return imap.Open(ctx, cfg)
	}}
}

// NewWithOpener нужен тестам: подменяет IMAP-сессию.
func NewWithOpener(host Host, log *slog.Logger, open func(ctx context.Context, cfg contracts.AccountConfig) (Session, error)) *Worker {
	return &Worker{host: host, log: log, open: open}
}

// Run крутится в sync-процессе: просыпается по сигналу core или по таймеру
// (например, после backoff или рестарта).
func (w *Worker) Run(ctx context.Context) {
	w.process(ctx)
	timer := time.NewTicker(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.host.ActionsWake():
			w.process(ctx)
		case <-timer.C:
			w.process(ctx)
		}
	}
}

func (w *Worker) process(ctx context.Context) {
	for ctx.Err() == nil {
		jobs, err := w.host.NextActions(ctx, 50)
		if err != nil {
			w.log.Warn("очередь действий: чтение", "error", err)
			return
		}
		if len(jobs) == 0 {
			return
		}
		// Порядок важен: действия одного ящика выполняем по очереди и в
		// пределах одного IMAP-соединения.
		for start := 0; start < len(jobs); {
			accountID := jobs[start].AccountID
			end := start
			for end < len(jobs) && jobs[end].AccountID == accountID {
				end++
			}
			if !w.processAccount(ctx, accountID, jobs[start:end]) {
				return
			}
			start = end
		}
	}
}

// processAccount возвращает false, если core недоступен и надо подождать.
func (w *Worker) processAccount(ctx context.Context, accountID int64, jobs []contracts.ActionJob) bool {
	cfg, err := w.host.AccountConfig(ctx, accountID)
	if err != nil {
		// Хаб может быть заблокирован паролем или ящик временно недоступен.
		// Не крутим очередь в tight loop: задания останутся до следующего тика.
		w.log.Warn("очередь действий: конфиг ящика", "account_id", accountID, "error", err)
		return false
	}
	session, err := w.open(ctx, cfg)
	if err != nil {
		for _, job := range jobs {
			if ferr := w.host.FailAction(ctx, job, err, false); ferr != nil {
				w.log.Warn("очередь действий: перенос ошибки", "error", ferr)
				return false
			}
		}
		return true
	}
	defer session.Close()

	structural := false
	for _, job := range jobs {
		if err := w.execute(ctx, session, job); err != nil {
			if job.Kind == contracts.ActionKeywords && errors.Is(err, contracts.ErrKeywordsUnsupported) {
				w.host.MarkLabelsLocalOnly(ctx, accountID)
				if cerr := w.host.CompleteAction(ctx, job); cerr != nil {
					w.log.Warn("очередь действий: завершение", "error", cerr)
					return false
				}
				continue
			}
			permanent := permanentActionError(job.Kind, err)
			w.log.Warn("действие не выполнено", "kind", job.Kind, "id", job.ID, "error", err)
			if ferr := w.host.FailAction(ctx, job, err, permanent); ferr != nil {
				w.log.Warn("очередь действий: перенос ошибки", "error", ferr)
				return false
			}
			// После постоянной ошибки локальная база могла разойтись с
			// сервером: нужен проход синка для сверки.
			if permanent || structuralKind(job.Kind) {
				structural = true
			}
			continue
		}
		if cerr := w.host.CompleteAction(ctx, job); cerr != nil {
			w.log.Warn("очередь действий: завершение", "error", cerr)
			return false
		}
		if structuralKind(job.Kind) {
			structural = true
		}
	}
	w.host.ActionsProcessed(ctx, accountID, structural)
	return true
}

func (w *Worker) execute(ctx context.Context, session Session, job contracts.ActionJob) error {
	switch job.Kind {
	case contracts.ActionFlags:
		uids := job.UIDs
		if len(uids) == 0 {
			uids = []uint32{job.UID}
		}
		for _, uid := range uids {
			if err := session.SetFlags(ctx, job.Folder, uid, job.Add, job.Remove); err != nil {
				return err
			}
		}
		return nil
	case contracts.ActionKeywords:
		uids := job.UIDs
		if len(uids) == 0 {
			uids = []uint32{job.UID}
		}
		for _, uid := range uids {
			if err := session.SetFlags(ctx, job.Folder, uid, job.Add, job.Remove); err != nil {
				return err
			}
		}
		return nil
	case contracts.ActionMove:
		return session.MoveMessage(ctx, job.Folder, job.Target, job.UID, job.MessageID)
	case contracts.ActionDelete:
		return session.DeleteMessage(ctx, job.Folder, job.UID)
	case contracts.ActionFolderCreate:
		return session.CreateFolder(ctx, job.Folder)
	case contracts.ActionFolderRename:
		return session.RenameFolder(ctx, job.Folder, job.Target)
	case contracts.ActionFolderDelete:
		return session.DeleteFolder(ctx, job.Folder)
	case contracts.ActionDraftSave:
		// Старая серверная копия черновика не должна мешать новой.
		_ = session.DeleteByMessageID(ctx, job.Folder, job.MessageID)
		return session.Append(ctx, job.Folder, job.Raw, []string{"\\Draft", "\\Seen"})
	case contracts.ActionDraftDelete:
		return session.DeleteByMessageID(ctx, job.Folder, job.MessageID)
	case contracts.ActionDraftKeywords:
		return session.SetKeywordsByMessageID(ctx, job.Folder, job.MessageID, job.Add, job.Remove)
	default:
		return errors.New("неизвестное действие: " + string(job.Kind))
	}
}

func isMissingError(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "not found") || strings.Contains(text, "no such") ||
		strings.Contains(text, "doesn't exist") || strings.Contains(text, "does not exist")
}

func folderKind(kind contracts.ActionKind) bool {
	return kind == contracts.ActionFolderCreate || kind == contracts.ActionFolderRename || kind == contracts.ActionFolderDelete
}

// permanentActionError: отказ сервера на папку (уже есть, нет прав, неверное
// имя) не лечится повтором, поэтому показываем ошибку сразу, а не через
// несколько минут backoff. Сетевые и временные сбои по-прежнему повторяются.
func permanentActionError(kind contracts.ActionKind, err error) bool {
	if errors.Is(err, contracts.ErrConflict) || isMissingError(err) {
		return true
	}
	if !folderKind(kind) || err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return false
	}
	text := strings.ToLower(err.Error())
	for _, marker := range []string{
		"connection", "connect:", "timeout", "timed out", "temporary", "try again",
		"unavailable", "eof", "broken pipe", "reset by peer", "network", "closed",
		"too many", "overload", "busy", "421", "4.3.", "4.4.",
	} {
		if strings.Contains(text, marker) {
			return false
		}
	}
	return true
}
