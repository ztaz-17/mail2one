// Package core ядро хаба и единственный писатель состояния.
//
// Ядро принимает команды из api и sync, проверяет их, пишет изменения
// в store и складывает записи в журнал. Сеть ядро само не трогает:
// IMAP и SMTP подставляются интерфейсами из композиционного корня.
package core

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/files"
	"mail2one/internal/platform/config"
	"mail2one/internal/platform/secrets"
	"mail2one/internal/plugins"
	"mail2one/internal/store"
)

// Ошибки ядра.
var (
	ErrLocked        = errors.New("core: хаб заблокирован, нужен пароль")
	ErrWrongPassword = errors.New("core: неверный логин или пароль")
	ErrNoPassword    = errors.New("core: пароль не задан")
	ErrHasPassword   = errors.New("core: пароль уже задан")
	ErrInvalidLogin  = errors.New("core: неверный логин")
	ErrNotFound      = errors.New("core: не найдено")
	ErrNotReady      = errors.New("core: ещё не готово")
)

// MailSession сессия почтового сервера, которую подставляет композиция.
type MailSession interface {
	ListFolders(ctx context.Context) ([]contracts.FolderInfo, error)
	// FetchEnvelopes открывает папку и отдаёт её состояние вместе с заголовками писем.
	FetchEnvelopes(ctx context.Context, folder string) (contracts.FolderInfo, []contracts.Envelope, error)
	// FetchNewEnvelopes отдаёт только письма с UID больше sinceUID (для IDLE).
	FetchNewEnvelopes(ctx context.Context, folder string, sinceUID uint32) (contracts.FolderInfo, []contracts.Envelope, error)
	FetchRaw(ctx context.Context, folder string, uids []uint32) ([]contracts.RawMessage, error)
	// SetFlags добавляет и снимает пометки или keywords у одного письма.
	SetFlags(ctx context.Context, folder string, uid uint32, add, remove []string) error
	// MoveMessage переносит письмо в другую папку.
	MoveMessage(ctx context.Context, folder, target string, uid uint32, messageID string) error
	// DeleteMessage удаляет письмо навсегда.
	DeleteMessage(ctx context.Context, folder string, uid uint32) error
	// CreateFolder создаёт папку на сервере.
	CreateFolder(ctx context.Context, name string) error
	// RenameFolder переименовывает папку на сервере.
	RenameFolder(ctx context.Context, oldName, newName string) error
	// DeleteFolder удаляет папку на сервере.
	DeleteFolder(ctx context.Context, name string) error
	// Append кладёт готовое письмо в папку.
	Append(ctx context.Context, folder string, raw []byte, flags []string) error
	// DeleteByMessageID удаляет письмо из папки по Message-ID.
	DeleteByMessageID(ctx context.Context, folder, messageID string) error
	// SetKeywordsByMessageID меняет keywords у письма по Message-ID.
	SetKeywordsByMessageID(ctx context.Context, folder, messageID string, add, remove []string) error
	// Watch ждёт изменения папки через IMAP IDLE и возвращает nil при обновлении.
	Watch(ctx context.Context, folder string) error
	Close() error
}

// Dialer открывает сессию IMAP.
type Dialer interface {
	Open(ctx context.Context, account contracts.AccountConfig) (MailSession, error)
}

// Sender отправляет готовое письмо через SMTP.
type Sender interface {
	Send(ctx context.Context, server contracts.ServerConfig, from string, to []string, raw []byte) error
}

// SessionInfo выданная сессия веб-интерфейса.
type SessionInfo struct {
	Token     string
	CSRF      string
	ExpiresAt time.Time
}

// SyncStatus состояние фоновой синхронизации.
type SyncStatus struct {
	Running   bool      `json:"running"`
	LastAt    time.Time `json:"last_at"`
	LastError string    `json:"last_error"`
	Progress  string    `json:"progress"`
}

// Service ядро хаба.
type Service struct {
	st     *store.Store
	cfg    config.Config
	log    *slog.Logger
	dialer Dialer
	sender Sender

	keyMu sync.RWMutex
	key   []byte // nil значит хаб заблокирован паролем

	syncMu    sync.Mutex
	syncState SyncStatus

	// actionWake будит sync-воркер, когда в action_queue появилось задание.
	actionWake chan struct{}

	// oauthMu сериализует обновление OAuth-токенов, чтобы параллельные
	// запросы не меняли refresh_token одновременно.
	oauthMu sync.Mutex

	// plugins и files: встроенный плагин «Облако» и файловый сервер.
	plugins *plugins.Manager
	files   *files.Service

	// readOnly - сервис web-процесса: читает базу, но не пишет и не ходит в сеть.
	readOnly bool

	// bgWG ждёт фоновые проходы, запущенные TriggerSync/TriggerFolderSync;
	// нужен тестам и аккуратному закрытию базы.
	bgWG sync.WaitGroup

	outboxMu sync.Mutex
}

// New собирает ядро. Если пароль не задан, хаб стартует без запроса пароля.
func New(st *store.Store, cfg config.Config, dialer Dialer, sender Sender, log *slog.Logger) *Service {
	s := &Service{st: st, cfg: cfg, log: log, dialer: dialer, sender: sender, actionWake: make(chan struct{}, 1)}
	s.plugins = plugins.NewManager(st, files.Manifest())
	s.files = files.New(st, cfg.DataDir, files.Limits{Quota: cfg.FilesQuota, MaxFile: cfg.FilesMaxFile})
	if removed, err := s.files.CleanTemp(0); err != nil {
		log.Warn("облако: очистка временных файлов", "error", err)
	} else if removed > 0 {
		log.Info("облако: удалены брошенные временные файлы", "count", removed)
	}
	ctx := context.Background()
	// Старые файлы с «как в облаке» получают текущий общий срок: настройка
	// теперь действует только на будущие загрузки.
	if days, derr := s.FilesRetentionDays(ctx); derr == nil {
		if n, merr := s.files.MigrateInheritedRetention(ctx, days); merr != nil {
			log.Warn("облако: назначение срока старым файлам", "error", merr)
		} else if n > 0 {
			log.Info("облако: старым файлам назначен срок", "count", n, "days", days)
		}
	}
	_ = st.RenameSystemLabelKeyword(ctx, "pending", "$pending", "pending")
	_ = st.RenameSystemLabelKeyword(ctx, "error", "$error", "error")
	if err := st.EnsureSystemLabel(ctx, "pending", "", "teal", "pending"); err != nil {
		log.Warn("системная метка pending", "error", err)
	}
	if err := st.EnsureSystemLabel(ctx, "error", "", "red", "error"); err != nil {
		log.Warn("системная метка error", "error", err)
	}
	_, hasPassword, err := st.GetMeta(ctx, metaAuthCheck)
	if err != nil {
		log.Error("чтение настройки пароля", "error", err)
		return s
	}
	if !hasPassword {
		// Без пароля ключ выводится из пустой строки: "mail2one_".
		s.key = secrets.DeriveKey("")
	}
	return s
}

// NewReadOnly собирает сервис для web-процесса: только чтение локальной базы,
// без миграций, сети и фоновых задач. Мутации web отправляет в core по IPC.
func NewReadOnly(st *store.Store, cfg config.Config, log *slog.Logger) *Service {
	s := &Service{st: st, cfg: cfg, log: log, actionWake: make(chan struct{}, 1), readOnly: true}
	s.plugins = plugins.NewManager(st, files.Manifest())
	s.files = files.New(st, cfg.DataDir, files.Limits{Quota: cfg.FilesQuota, MaxFile: cfg.FilesMaxFile})
	return s
}

// Box возвращает шифр текущего ключа.
func (s *Service) Box() (*secrets.Box, error) {
	s.keyMu.RLock()
	key := append([]byte(nil), s.key...)
	s.keyMu.RUnlock()
	if len(key) == 0 {
		return nil, ErrLocked
	}
	return secrets.NewBox(key)
}

// Locked сообщает, нужен ли пароль для доступа.
func (s *Service) Locked() bool {
	// Read-only web не держит мастер-ключ: сессия уже проверена в core, а
	// читать зашифрованные секреты ящиков web не умеет и не должен.
	if s.readOnly {
		return false
	}
	s.keyMu.RLock()
	defer s.keyMu.RUnlock()
	return len(s.key) == 0
}

// HasPassword сообщает, задан ли мастер-пароль.
func (s *Service) HasPassword(ctx context.Context) (bool, error) {
	_, ok, err := s.st.GetMeta(ctx, metaAuthCheck)
	return ok, err
}
