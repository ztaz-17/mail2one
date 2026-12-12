// Package api отдаёт HTTP API для веб-интерфейса.
// Модуль не пишет в базу: он проверяет вход и отправляет команды ядру.
package api

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"mail2one/internal/platform/config"
)

// Server HTTP-обвязка ядра.
type Server struct {
	cfg    config.Config
	logger *slog.Logger
	http   *http.Server
}

// New собирает сервер и маршруты.
func New(cfg config.Config, logger *slog.Logger) *Server {
	s := &Server{cfg: cfg, logger: logger}
	mux := http.NewServeMux()
	s.routes(mux)
	s.http = &http.Server{
		Addr:              cfg.Addr,
		Handler:           apiHeaders(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return s
}

// Handler отдаёт маршруты без запуска слушателя. Нужен тестам.
func (s *Server) Handler() http.Handler {
	return s.http.Handler
}

// Run слушает адрес и корректно останавливается по отмене контекста.
func (s *Server) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return err
	}
	s.logger.Info("HTTP слушает", "addr", ln.Addr().String(), "mode", string(s.cfg.Mode))

	errCh := make(chan error, 1)
	go func() { errCh <- s.http.Serve(ln) }()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		// Даём текущим запросам договорить.
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s.logger.Info("останавливаю HTTP")
		return s.http.Shutdown(shutdownCtx)
	}
}
