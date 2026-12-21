// Package api отдаёт HTTP API для веб-интерфейса.
// Модуль не пишет в базу: он проверяет вход и отправляет команды ядру.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"mail2one/internal/core"
	"mail2one/internal/files"
	"mail2one/internal/platform/config"
	"mail2one/internal/platform/imageproxy"
	"mail2one/internal/themes"
)

// Server HTTP-обвязка ядра.
type Server struct {
	cfg    config.Config
	logger *slog.Logger
	core   *core.Service
	themes *themes.Manager
	proxy  *httputil.ReverseProxy
	http   *http.Server
	// images загрузчик внешних картинок для локального прокси.
	images imageFetcher
}

// New собирает сервер и маршруты.
func New(cfg config.Config, logger *slog.Logger, svc *core.Service) *Server {
	themeManager, err := themes.New(cfg.DataDir)
	if err != nil {
		logger.Error("темы: инициализация", "error", err)
	}
	s := &Server{cfg: cfg, logger: logger, core: svc, themes: themeManager, images: imageproxy.NewFetcher()}
	mux := http.NewServeMux()
	s.routes(mux)
	s.http = &http.Server{
		Addr:              cfg.Addr,
		Handler:           s.securityHeaders(mux),
		ReadHeaderTimeout: 10 * time.Second,
		// Загрузка файла до 1 ГиБ по медленному каналу не должна обрываться
		// общим лимитом: WriteTimeout в net/http покрывает и чтение тела, и
		// отправку ответа, поэтому оба таймаута с запасом.
		ReadTimeout:  2 * time.Hour,
		WriteTimeout: 2 * time.Hour,
		IdleTimeout:  120 * time.Second,
	}
	return s
}

// NewWeb собирает публичный web-процесс: GET читает SQLite read-only, а все
// мутации, сессии, SSE и темы уходят в core по локальному HTTP.
func NewWeb(cfg config.Config, logger *slog.Logger, svc *core.Service, coreURL string) *Server {
	s := &Server{cfg: cfg, logger: logger, core: svc, images: imageproxy.NewFetcher()}
	target, err := url.Parse(coreURL)
	if err != nil || target.Scheme == "" || target.Host == "" {
		logger.Error("web: неверный адрес core", "core_url", coreURL, "error", err)
	} else {
		proxy := httputil.NewSingleHostReverseProxy(target)
		proxy.FlushInterval = -1 // SSE и большие ответы без буферизации
		original := proxy.Director
		proxy.Director = func(req *http.Request) {
			publicHost := req.Host
			if forwarded := req.Header.Get("X-Forwarded-Host"); forwarded != "" {
				publicHost = forwarded
			}
			publicProto := req.Header.Get("X-Forwarded-Proto")
			if publicProto == "" {
				publicProto = "http"
				if req.TLS != nil {
					publicProto = "https"
				}
			}
			original(req)
			req.Host = target.Host
			if req.Header.Get("X-Forwarded-Host") == "" {
				req.Header.Set("X-Forwarded-Host", publicHost)
			}
			req.Header.Set("X-Forwarded-Proto", publicProto)
		}
		proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, perr error) {
			logger.Warn("web: core недоступен", "error", perr)
			writeError(w, http.StatusBadGateway, "core.unavailable", "ядро недоступно")
		}
		s.proxy = proxy
	}
	mux := http.NewServeMux()
	s.routes(mux)
	handler := s.securityHeaders(s.webMiddleware(mux))
	s.http = &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		// Загрузка файлов до 1 ГиБ идёт потоком через web в core; общий
		// двухминутный лимит чтения обрывал бы её на медленном канале.
		ReadTimeout: 2 * time.Hour,
		// SSE живёт долго: общий WriteTimeout обрывал бы поток.
		WriteTimeout: 0,
		IdleTimeout:  120 * time.Second,
	}
	return s
}

// proxyRequest решает, что web отдаёт сам, а что пересылает в core.
func (s *Server) proxyRequest(r *http.Request) bool {
	if s.proxy == nil {
		return false
	}
	path := r.URL.Path
	switch {
	case strings.HasPrefix(path, "/api/v1/themes"):
		// Темы - файлы в data/themes; их читает и меняет core.
		return true
	case strings.HasPrefix(path, "/api/v1/oauth/"):
		// OAuth: старт, callback и список провайдеров живут в core.
		return true
	case strings.HasPrefix(path, "/api/v1/public/"):
		// Публичные ссылки на файлы: скачивание, проверка срока и счётчики в core.
		return true
	case path == "/api/v1/sync/status", path == "/api/v1/session":
		// Состояние синка и создание сессии - зона core; SSE web читает
		// из SQLite-Outbox сам.
		return true
	}
	// Чтение локальной базы web делает сам; всё изменяющее - команда в core.
	return r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
}

func (s *Server) webMiddleware(next http.Handler) http.Handler {
	if s.proxy == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.proxyRequest(r) {
			s.proxy.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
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
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s.logger.Info("останавливаю HTTP")
		return s.http.Shutdown(shutdownCtx)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// apiErrorResponse формат ошибки: код для перевода и текст для логов.
type apiErrorResponse struct {
	Error  string `json:"error"`
	Detail string `json:"detail,omitempty"`
}

func writeError(w http.ResponseWriter, status int, code, detail string) {
	writeJSON(w, status, apiErrorResponse{Error: code, Detail: detail})
}

// handlerFunc обработчик, умеющий возвращать ошибку.
type handlerFunc func(w http.ResponseWriter, r *http.Request) error

// wrap превращает ошибку обработчика в HTTP-ответ.
func (s *Server) wrap(fn handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := fn(w, r); err != nil {
			s.fail(w, err)
		}
	}
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	// Клиент закрыл вкладку или отменил запрос: это не ошибка сервера.
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return
	}
	switch {
	case errors.Is(err, core.ErrLocked):
		writeError(w, http.StatusUnauthorized, "auth.locked", err.Error())
	case errors.Is(err, core.ErrWrongPassword):
		writeError(w, http.StatusUnauthorized, "auth.invalid", "неверный логин или пароль")
	case errors.Is(err, core.ErrInvalidLogin):
		writeError(w, http.StatusBadRequest, "auth.invalid_login", "логин: латиница, цифры, точка, дефис, подчёркивание, до 32 символов")
	case errors.Is(err, core.ErrNoPassword):
		writeError(w, http.StatusBadRequest, "auth.no_password", "пароль не задан")
	case errors.Is(err, core.ErrHasPassword):
		writeError(w, http.StatusConflict, "auth.has_password", "пароль уже задан")
	case errors.Is(err, core.ErrNotFound):
		writeError(w, http.StatusNotFound, "common.not_found", "не найдено")
	case errors.Is(err, core.ErrInvalidBulkAction):
		writeError(w, http.StatusBadRequest, "bulk.invalid", err.Error())
	case errors.Is(err, core.ErrOAuthConfig):
		writeError(w, http.StatusBadRequest, "oauth.invalid", err.Error())
	case errors.Is(err, core.ErrCloudAttachment):
		writeError(w, http.StatusConflict, "files.cloud_unavailable", err.Error())
	case errors.Is(err, core.ErrInvalidFilesRetention):
		writeError(w, http.StatusBadRequest, "files.retention_invalid", err.Error())
	case errors.Is(err, errFilesDisabled):
		writeError(w, http.StatusForbidden, "files.disabled", "плагин «Облако» выключен")
	case errors.Is(err, files.ErrNotFound):
		writeError(w, http.StatusNotFound, "files.not_found", "файл или папка не найдены")
	case errors.Is(err, files.ErrExists):
		writeError(w, http.StatusConflict, "files.exists", "файл или папка с таким именем уже есть")
	case errors.Is(err, files.ErrFolderNotEmpty):
		writeError(w, http.StatusConflict, "files.folder_not_empty", "папка не пуста")
	case errors.Is(err, files.ErrInvalidName):
		writeError(w, http.StatusBadRequest, "files.invalid_name", "недопустимое имя")
	case errors.Is(err, files.ErrInvalidRetention):
		writeError(w, http.StatusBadRequest, "files.invalid_retention", "недопустимый срок хранения")
	case errors.Is(err, files.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "files.too_large", "файл больше допустимого размера")
	case errors.Is(err, files.ErrQuota):
		writeError(w, http.StatusInsufficientStorage, "files.quota", "закончилось место в облаке")
	case errors.Is(err, themes.ErrNotFound):
		writeError(w, http.StatusNotFound, "theme.not_found", "тема не найдена")
	case errors.Is(err, themes.ErrDefaultTheme):
		writeError(w, http.StatusBadRequest, "theme.invalid", "стандартную тему менять нельзя")
	case errors.Is(err, themes.ErrInvalidTheme):
		writeError(w, http.StatusBadRequest, "theme.invalid", err.Error())
	case errors.Is(err, core.ErrSyncRunning):
		writeError(w, http.StatusConflict, "sync.running", "синхронизация уже идёт")
	case errors.Is(err, core.ErrFolderNotEmpty):
		writeError(w, http.StatusConflict, "folder.not_empty", "в папке есть письма")
	case errors.Is(err, core.ErrFolderExists):
		writeError(w, http.StatusConflict, "folder.exists", "папка уже есть")
	case errors.Is(err, core.ErrInvalidFolder):
		writeError(w, http.StatusBadRequest, "folder.invalid", err.Error())
	case errors.Is(err, core.ErrDraftNotFound):
		writeError(w, http.StatusNotFound, "draft.not_found", "черновик не найден")
	case errors.Is(err, core.ErrSystemLabel):
		writeError(w, http.StatusBadRequest, "label.system", "системную метку удалить нельзя")
	case errors.Is(err, core.ErrInvalidLabel):
		writeError(w, http.StatusBadRequest, "label.invalid", err.Error())
	case errors.Is(err, core.ErrInvalidSignature):
		writeError(w, http.StatusBadRequest, "signature.invalid", err.Error())
	case errors.Is(err, core.ErrInvalidTemplate):
		writeError(w, http.StatusBadRequest, "template.invalid", err.Error())
	case errors.Is(err, core.ErrUnsubscribeInvalid):
		writeError(w, http.StatusBadRequest, "unsubscribe.invalid", err.Error())
	case errors.Is(err, core.ErrUnsubscribeUnsupported):
		writeError(w, http.StatusBadRequest, "unsubscribe.unsupported", err.Error())
	case errors.Is(err, core.ErrUnsubscribeFailed):
		writeError(w, http.StatusBadGateway, "unsubscribe.failed", err.Error())
	case errors.Is(err, core.ErrInvalidReminder):
		writeError(w, http.StatusBadRequest, "reminder.invalid", err.Error())
	case errors.Is(err, core.ErrInvalidSenderList):
		writeError(w, http.StatusBadRequest, "lists.invalid", err.Error())
	case errors.Is(err, core.ErrInvalidAutoresponder):
		writeError(w, http.StatusBadRequest, "autoresponder.invalid", err.Error())
	case errors.Is(err, core.ErrAttachmentBlocked):
		writeError(w, http.StatusForbidden, "attachment.blocked", "опасный тип вложения заблокирован")
	case errors.Is(err, core.ErrInvalidSnooze):
		writeError(w, http.StatusBadRequest, "snooze.invalid", err.Error())
	case errors.Is(err, core.ErrInvalidFrom):
		writeError(w, http.StatusBadRequest, "send.invalid_from", err.Error())
	case errors.Is(err, core.ErrAccountExists):
		writeError(w, http.StatusConflict, "account.exists", "ящик уже подключён")
	case errors.Is(err, core.ErrInvalidBranding):
		writeError(w, http.StatusBadRequest, "branding.invalid", err.Error())
	case errors.Is(err, core.ErrDetectFailed):
		writeError(w, http.StatusBadRequest, "account.detect_failed", err.Error())
	case errors.Is(err, core.ErrAccountInvalid):
		writeError(w, http.StatusBadRequest, "account.invalid", "не удалось подключиться к ящику")
	case errors.Is(err, core.ErrInvalidRule):
		writeError(w, http.StatusBadRequest, "rule.invalid", err.Error())
	case errors.Is(err, core.ErrInvalidQuery):
		writeError(w, http.StatusBadRequest, "virtual.invalid", err.Error())
	case errors.Is(err, core.ErrBuiltinQuery):
		writeError(w, http.StatusBadRequest, "virtual.builtin", err.Error())
	case errors.Is(err, core.ErrConflict):
		writeError(w, http.StatusConflict, "common.conflict",
			"на сервере есть помеченные на удаление письма, операцию отменили")
	case errors.Is(err, core.ErrSameFolder):
		writeError(w, http.StatusBadRequest, "move.same_folder", "письмо уже в этой папке")
	case errors.Is(err, core.ErrLabelExists):
		writeError(w, http.StatusConflict, "label.exists", "метка уже есть")
	default:
		var invalid *invalidRequest
		if errors.As(err, &invalid) {
			writeError(w, http.StatusBadRequest, "request.invalid", invalid.Error())
			return
		}
		s.logger.Error("API", "error", err)
		writeError(w, http.StatusInternalServerError, "common.internal", "внутренняя ошибка")
	}
}

// invalidRequest ошибка разбора входных данных.
type invalidRequest struct{ msg string }

func (e *invalidRequest) Error() string { return e.msg }

func badRequest(msg string) error { return &invalidRequest{msg: msg} }

// securityHeaders выставляет базовые заголовки безопасности для API.
func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'")
		next.ServeHTTP(w, r)
	})
}
