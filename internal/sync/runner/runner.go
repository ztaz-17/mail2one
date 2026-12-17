package runner

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/sync/actions"
)

// Options настройки sync-процесса.
type Options struct {
	CoreURL  string
	SyncAddr string
	Log      *slog.Logger
}

// Runner ведёт синхронизацию и очередь действий, общаясь с core по HTTP.
type Runner struct {
	log      *slog.Logger
	client   *Client
	syncAddr string
	requests chan syncRequest
	open     openSyncFunc
	openMail func(ctx context.Context, cfg contracts.AccountConfig) (mailOpsSession, error)
}

type syncRequest struct {
	AccountID int64
	Folder    string
}

func New(opts Options) (*Runner, error) {
	client, err := NewClient(opts.CoreURL, opts.Log)
	if err != nil {
		return nil, err
	}
	addr := opts.SyncAddr
	if addr == "" {
		addr = "127.0.0.1:8093"
	}
	return &Runner{
		log:      opts.Log,
		client:   client,
		syncAddr: addr,
		requests: make(chan syncRequest, 32),
		open:     openIMAP,
		openMail: openMailIMAP,
	}, nil
}

// Run поднимает управление, воркер действий, IDLE и очередь проходов.
func (r *Runner) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", r.syncAddr)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeSyncJSON(w, http.StatusOK, map[string]string{"status": "ok", "role": "sync"})
	})
	mux.HandleFunc("POST /trigger", r.handleTrigger)
	mux.HandleFunc("POST /mail/op", r.handleMailOp)
	// Синхронные почтовые операции могут быть длинными (SMTP, большие письма),
	// поэтому общих таймаутов на чтение/запись у управляющего сервера нет.
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	r.log.Info("sync слушает управление", "addr", ln.Addr().String())

	host := &remoteHost{client: r.client, trigger: func() { r.enqueue(ctx, syncRequest{}) }}
	go actions.New(host, r.log).Run(ctx)
	go r.watchAccounts(ctx)
	go r.syncWorker(ctx)
	r.enqueue(ctx, syncRequest{}) // начальный проход после старта

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func (r *Runner) handleTrigger(w http.ResponseWriter, req *http.Request) {
	var trigger contracts.SyncTrigger
	if err := json.NewDecoder(req.Body).Decode(&trigger); err != nil {
		writeSyncJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_json"})
		return
	}
	r.enqueue(req.Context(), syncRequest{AccountID: trigger.AccountID, Folder: trigger.Folder})
	writeSyncJSON(w, http.StatusAccepted, map[string]bool{"started": true})
}

func (r *Runner) enqueue(ctx context.Context, req syncRequest) {
	select {
	case r.requests <- req:
	case <-ctx.Done():
	default:
		r.log.Warn("sync: очередь проходов переполнена, запрос отброшен")
	}
}

func (r *Runner) syncWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case req := <-r.requests:
			r.handleRequest(ctx, req)
		}
	}
}

func (r *Runner) reportState(ctx context.Context, running bool, progress, lastErr string, at time.Time) {
	if at.IsZero() {
		at = time.Now()
	}
	if err := r.client.SetState(ctx, contracts.SyncState{
		Running: running, Progress: progress, LastError: lastErr, LastAt: at,
	}); err != nil && ctx.Err() == nil {
		r.log.Warn("sync: состояние не отправлено", "error", err)
	}
}

func writeSyncJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
