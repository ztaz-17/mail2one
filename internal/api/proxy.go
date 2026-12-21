package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"mail2one/internal/platform/imageproxy"
)

// imageFetcher интерфейс загрузчика картинок для тестов.
type imageFetcher interface {
	Fetch(ctx context.Context, rawURL string) ([]byte, string, error)
}

// handleProxyImage отдаёт внешнюю картинку через локальный прокси: проверяет
// HMAC-подпись ссылки, качает только публичные растровые изображения и
// возвращает их с безопасными заголовками. Cookie пользователя наружу не
// уходят.
func (s *Server) handleProxyImage(w http.ResponseWriter, r *http.Request) error {
	query := r.URL.Query()
	raw := strings.TrimSpace(query.Get("url"))
	signature := query.Get("sig")
	key, err := s.core.ImageProxyKey(r.Context())
	if err != nil {
		return err
	}
	if !imageproxy.Verify(key, raw, signature) {
		writeError(w, http.StatusForbidden, "proxy.invalid_signature", "неверная ссылка картинки")
		return nil
	}
	normalized, err := imageproxy.NormalizeURL(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "proxy.blocked", "адрес картинки не подходит")
		return nil
	}
	fetcher := s.images
	if fetcher == nil {
		fetcher = imageproxy.NewFetcher()
	}
	body, contentType, err := fetcher.Fetch(r.Context(), normalized)
	if err != nil {
		s.logger.Warn("прокси картинок", "error", err)
		status := http.StatusBadGateway
		code := "proxy.fetch_failed"
		message := "не удалось загрузить картинку"
		switch {
		case errors.Is(err, imageproxy.ErrURLBlocked):
			status, code, message = http.StatusBadRequest, "proxy.blocked", "адрес картинки запрещён"
		case errors.Is(err, imageproxy.ErrTooLarge):
			status, code, message = http.StatusRequestEntityTooLarge, "proxy.too_large", "картинка слишком большая"
		case errors.Is(err, imageproxy.ErrNotImage):
			status, code, message = http.StatusBadGateway, "proxy.not_image", "ответ не является картинкой"
		}
		writeError(w, status, code, message)
		return nil
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.Header().Set("Cache-Control", "private, max-age=1800")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
	return nil
}
