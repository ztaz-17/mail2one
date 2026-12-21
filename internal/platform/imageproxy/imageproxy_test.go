package imageproxy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// 1x1 PNG.
var tinyPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

func TestSignVerifyAndNormalize(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	signed, err := Sign("/mail2one", key, "//images.example/a.png?x=1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(signed, "/mail2one/api/v1/proxy/image?") {
		t.Fatalf("ссылка: %s", signed)
	}
	raw := "https://images.example/a.png?x=1"
	signed2, err := Sign("/mail2one", key, raw)
	if err != nil {
		t.Fatal(err)
	}
	q := strings.SplitN(signed2, "?", 2)[1]
	var gotURL, sig string
	for _, part := range strings.Split(q, "&") {
		k, v, _ := strings.Cut(part, "=")
		switch k {
		case "url":
			gotURL = v
		case "sig":
			sig = v
		}
	}
	if !Verify(key, "https://images.example/a.png?x=1", sig) {
		t.Fatal("подпись не прошла проверку")
	}
	if Verify([]byte("other-key"), raw, sig) {
		t.Fatal("чужая подпись прошла проверку")
	}
	if Verify(key, "https://evil.example/x", sig) {
		t.Fatal("подпись для другого URL прошла проверку")
	}
	if _, err := NormalizeURL("file:///etc/passwd"); err == nil {
		t.Fatal("file:// должен быть запрещён")
	}
	if _, err := NormalizeURL("http://user:pass@example.org/a.png"); err == nil {
		t.Fatal("URL с логином/паролем должен быть запрещён")
	}
	_ = gotURL
}

func TestIsPublicIP(t *testing.T) {
	blocked := []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.1.1", "100.64.0.1", "0.0.0.0", "::1", "fc00::1", "fe80::1", "2001:db8::1"}
	for _, raw := range blocked {
		if IsPublicIP(net.ParseIP(raw)) {
			t.Errorf("%s не должен считаться публичным", raw)
		}
	}
	for _, raw := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"} {
		if !IsPublicIP(net.ParseIP(raw)) {
			t.Errorf("%s должен считаться публичным", raw)
		}
	}
}

func TestFetchSuccessCacheAndValidation(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/img.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(tinyPNG)
		case "/redirect":
			http.Redirect(w, r, "/img.png", http.StatusFound)
		case "/page":
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
		case "/html":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>not image</html>"))
		case "/fake-png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("<html><script>alert(1)</script></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Обычный прокси не ходит на loopback (SSRF).
	if _, _, err := NewFetcher().Fetch(context.Background(), srv.URL+"/img.png"); err == nil {
		t.Fatal("прокси не должен ходить на loopback")
	}

	f := newFetcher(true)
	body, contentType, err := f.Fetch(context.Background(), srv.URL+"/redirect")
	if err != nil {
		t.Fatalf("редирект: %v", err)
	}
	if contentType != "image/png" || len(body) != len(tinyPNG) {
		t.Fatalf("тип=%s размер=%d", contentType, len(body))
	}
	before := hits.Load()
	if _, _, err := f.Fetch(context.Background(), srv.URL+"/redirect"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != before {
		t.Fatal("повторная загрузка не попала в кэш")
	}
	if _, _, err := f.Fetch(context.Background(), srv.URL+"/page"); !errors.Is(err, ErrNotImage) {
		t.Fatalf("SVG должен отклоняться: %v", err)
	}
	if _, _, err := f.Fetch(context.Background(), srv.URL+"/html"); !errors.Is(err, ErrNotImage) {
		t.Fatalf("HTML должен отклоняться: %v", err)
	}
	if _, _, err := f.Fetch(context.Background(), srv.URL+"/fake-png"); !errors.Is(err, ErrNotImage) {
		t.Fatalf("HTML под видом image/png должен отклоняться: %v", err)
	}
}
