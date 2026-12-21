package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"mail2one/internal/core"
	"mail2one/internal/platform/config"
	"mail2one/internal/platform/imageproxy"
	"mail2one/internal/store"
)

type fakeImages struct {
	body        []byte
	contentType string
	err         error
	gotURL      string
}

func (f *fakeImages) Fetch(_ context.Context, rawURL string) ([]byte, string, error) {
	f.gotURL = rawURL
	return f.body, f.contentType, f.err
}

func TestProxyImageHandler(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "proxy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	log := quietLogger()
	svc := core.New(st, config.Config{DataDir: dir, BasePath: "/mail2one"}, nil, nil, log)
	key, err := st.GetImageProxyKey(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeImages{body: []byte("png-bytes"), contentType: "image/png"}
	srv := &Server{core: svc, logger: log, images: fake}
	signed, err := imageproxy.Sign("/mail2one", key, "https://images.example/a.png")
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := url.Parse(signed)
	req := httptest.NewRequest(http.MethodGet, parsed.String(), nil)
	rec := httptest.NewRecorder()
	if err := srv.handleProxyImage(rec, req); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || rec.Body.String() != "png-bytes" {
		t.Fatalf("ответ: %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("заголовки: %v", rec.Header())
	}
	if fake.gotURL != "https://images.example/a.png" {
		t.Fatalf("загруженный URL: %q", fake.gotURL)
	}

	// Без подписи/с чужой подписью прокси не работает.
	bad := httptest.NewRequest(http.MethodGet, "/api/v1/proxy/image?url=https%3A%2F%2Fimages.example%2Fa.png&sig=bad", nil)
	rec = httptest.NewRecorder()
	if err := srv.handleProxyImage(rec, bad); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("без подписи: %d", rec.Code)
	}

	fake.err = imageproxy.ErrURLBlocked
	rec = httptest.NewRecorder()
	if err := srv.handleProxyImage(rec, req); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("заблокированный URL: %d", rec.Code)
	}
	fake.err = errors.New("boom")
	fake.body = nil
	rec = httptest.NewRecorder()
	if err := srv.handleProxyImage(rec, req); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("ошибка загрузки: %d", rec.Code)
	}
	_ = io.Discard
}

func TestImageProxyKeyPersistsForReadOnlyWeb(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	key, err := st.GetImageProxyKey(context.Background())
	if err != nil || len(key) != 32 {
		t.Fatalf("ключ: len=%d err=%v", len(key), err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	ro, err := store.OpenReadOnly(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	again, err := ro.GetImageProxyKey(context.Background())
	if err != nil || string(again) != string(key) {
		t.Fatalf("read-only не увидел ключ: %v", err)
	}
}
