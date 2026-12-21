// Command mail2one запускает ядро почтового хаба в одном из режимов.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"mail2one/internal/api"
	"mail2one/internal/contracts"
	"mail2one/internal/core"
	"mail2one/internal/platform/config"
	"mail2one/internal/platform/logging"
	"mail2one/internal/store"
	syncactions "mail2one/internal/sync/actions"
	imap "mail2one/internal/sync/imap"
	syncrunner "mail2one/internal/sync/runner"
	smtp "mail2one/internal/sync/smtp"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "mail2one:", err)
		os.Exit(1)
	}
}

func run() error {
	mode := flag.String("mode", "", "режим запуска: all, api, core, sync, worker, setup, web")
	addr := flag.String("addr", "", "адрес HTTP, по умолчанию 127.0.0.1:8090")
	data := flag.String("data", "", "каталог с данными, по умолчанию ./data")
	setupFile := flag.String("setup", "", "JSON с первым ящиком для режима setup")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	// Флаги сильнее окружения.
	if *mode != "" {
		cfg.Mode = config.Mode(*mode)
	}
	if *addr != "" {
		cfg.Addr = *addr
	}
	if *data != "" {
		cfg.DataDir = *data
	}
	if *setupFile != "" {
		cfg.SetupFile = *setupFile
	}
	if err := cfg.Validate(); err != nil {
		return err
	}

	logger, err := logging.New(cfg.LogLevel, os.Stderr)
	if err != nil {
		return err
	}
	logger.Info("запуск mail2one", "mode", string(cfg.Mode), "data", cfg.DataDir)
	if cfg.Mode == config.ModeAll {
		logger.Warn("режим all только для локальной разработки; в бою запускайте core, sync и web отдельно")
	}

	// Web-процесс открывает базу только на чтение и не поднимает ни синк,
	// ни воркер; записи уходят командами в core.
	if cfg.Mode == config.ModeWeb {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return runWeb(ctx, cfg, logger)
	}

	// Sync-процесс не открывает SQLite: только IMAP/SMTP, IDLE и очередь
	// действий через внутренний API core.
	if cfg.Mode == config.ModeSync {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		runner, err := syncrunner.New(syncrunner.Options{
			CoreURL: cfg.CoreURL, SyncAddr: cfg.SyncAddr, Log: logger,
		})
		if err != nil {
			return err
		}
		return runner.Run(ctx)
	}

	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return fmt.Errorf("каталог данных: %w", err)
	}

	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()

	// В режиме core все IMAP/SMTP-сокеты принадлежат sync-процессу:
	// core ходит к нему только по локальному HTTP.
	var mailDialer core.Dialer = imapDialer{}
	var mailSender core.Sender = smtpSender{}
	if cfg.Mode == config.ModeCore && cfg.SyncURL != "" {
		remote := newRemoteMailClient(cfg.SyncURL, logger)
		mailDialer = &remoteDialer{c: remote}
		mailSender = &remoteSender{c: remote}
	}
	svc := core.New(st, cfg, mailDialer, mailSender, logger)

	if cfg.Mode == config.ModeSetup {
		return runSetup(cfg, svc)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Core-процесс: SQLite, крон и внутренний API. Проходы синка выполняет
	// sync-процесс; core только просит его о проходах.
	if cfg.Mode == config.ModeCore {
		svc.StartCoreBackground(ctx)
		return api.New(cfg, logger, svc).Run(ctx)
	}

	if cfg.Mode.RunsSync() {
		svc.StartBackground(ctx)
		// Sync-воркер действий: IMAP-часть вынесена в отдельный пакет и
		// процесс; ядро только ведёт durable-очередь и локальную базу.
		go syncactions.New(svc, logger).Run(ctx)
	}
	if cfg.Mode.RunsHTTP() {
		return api.New(cfg, logger, svc).Run(ctx)
	}

	logger.Info("фоновый режим запущен", "mode", string(cfg.Mode))
	<-ctx.Done()
	logger.Info("остановка по сигналу")
	return nil
}

// runWeb поднимает web-процесс: публичный API (GET читает SQLite read-only,
// остальное проксирует в core) и статику фронтенда на отдельном порту.
func runWeb(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	st, err := store.OpenReadOnly(cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	svc := core.NewReadOnly(st, cfg, logger)
	apiSrv := api.NewWeb(cfg, logger, svc, cfg.CoreURL)

	staticSrv := &http.Server{
		Addr:              cfg.WebStaticAddr,
		Handler:           api.NewStaticHandler(cfg.BasePath, cfg.WebDist),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       120 * time.Second,
	}
	ln, err := net.Listen("tcp", cfg.WebStaticAddr)
	if err != nil {
		return err
	}
	logger.Info("статика слушает", "addr", ln.Addr().String(), "dist", cfg.WebDist)

	webCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	errCh := make(chan error, 2)
	go func() { errCh <- apiSrv.Run(webCtx) }()
	go func() { errCh <- staticSrv.Serve(ln) }()
	go func() {
		<-webCtx.Done()
		shutdownCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_ = staticSrv.Shutdown(shutdownCtx)
	}()

	err = <-errCh
	cancel()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// imapDialer связывает ядро с модулем IMAP, не импортируя его внутри ядра.
type imapDialer struct{}

func (imapDialer) Open(ctx context.Context, account contracts.AccountConfig) (core.MailSession, error) {
	return imap.Open(ctx, account)
}

// smtpSender связывает ядро с модулем SMTP.
type smtpSender struct{}

func (smtpSender) Send(ctx context.Context, server contracts.ServerConfig, from string, to []string, raw []byte) error {
	return smtp.Send(ctx, server, from, to, raw)
}

// Check проверяет SMTP-соединение для диагностики.
func (smtpSender) Check(ctx context.Context, server contracts.ServerConfig) error {
	return smtp.Check(ctx, server)
}

// setupServer описание сервера в файле настройки.
type setupServer struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"`
	User     string `json:"user"`
	Secret   string `json:"secret"`
}

type setupAccount struct {
	Email string      `json:"email"`
	Name  string      `json:"name"`
	IMAP  setupServer `json:"imap"`
	SMTP  setupServer `json:"smtp"`
}

type setupFile struct {
	MasterPassword string       `json:"master_password"`
	Account        setupAccount `json:"account"`
}

func runSetup(cfg config.Config, svc *core.Service) error {
	if cfg.SetupFile == "" {
		return errors.New("setup: нужен файл с первым ящиком (-setup)")
	}
	raw, err := os.ReadFile(cfg.SetupFile)
	if err != nil {
		return fmt.Errorf("setup: чтение файла: %w", err)
	}
	if len(raw) > 1<<20 {
		return errors.New("setup: файл слишком большой")
	}
	var file setupFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return fmt.Errorf("setup: разбор файла: %w", err)
	}
	if file.Account.Email == "" {
		return errors.New("setup: не указан адрес ящика")
	}
	id, err := svc.SetupAccount(context.Background(), file.MasterPassword, core.AccountInput{
		Email: file.Account.Email,
		Name:  file.Account.Name,
		IMAP: contracts.ServerConfig{
			Host: file.Account.IMAP.Host, Port: file.Account.IMAP.Port,
			Security: file.Account.IMAP.Security, User: file.Account.IMAP.User,
			Secret: file.Account.IMAP.Secret,
		},
		SMTP: contracts.ServerConfig{
			Host: file.Account.SMTP.Host, Port: file.Account.SMTP.Port,
			Security: file.Account.SMTP.Security, User: file.Account.SMTP.User,
			Secret: file.Account.SMTP.Secret,
		},
	})
	if err != nil {
		return err
	}
	passwordStatus := "пароль задан"
	if file.MasterPassword == "" {
		passwordStatus = "без пароля"
	}
	fmt.Printf("setup: ящик %s заведён (id=%d), %s\n", file.Account.Email, id, passwordStatus)
	return nil
}
