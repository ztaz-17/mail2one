// Package imageproxy локальный прокси внешних картинок из писем.
//
// Ссылки в HTML письма подписываются HMAC-ключом из БД и ведут на
// /api/v1/proxy/image. Прокси проверяет подпись, запрещает SSRF (loopback,
// приватные и служебные адреса, включая редиректы), скачивает только
// растровые картинки ограниченного размера и отдаёт их с того же origin.
package imageproxy

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	// MaxImageBytes максимальный размер картинки.
	MaxImageBytes = 10 << 20
	// FetchTimeout общий таймаут загрузки.
	FetchTimeout = 15 * time.Second
	// cacheTTL сколько держим картинку в памяти.
	cacheTTL = 30 * time.Minute
	// maxCacheBytes предел памяти кэша.
	maxCacheBytes = 32 << 20
)

var (
	ErrURLBlocked = errors.New("imageproxy: адрес картинки запрещён")
	ErrNotImage   = errors.New("imageproxy: ответ не является растровой картинкой")
	ErrTooLarge   = errors.New("imageproxy: картинка слишком большая")
	ErrBadSign    = errors.New("imageproxy: неверная подпись ссылки")
)

// NormalizeURL проверяет и нормализует внешний URL картинки.
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", ErrURLBlocked
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", ErrURLBlocked
	}
	if u.Host == "" || u.User != nil {
		return "", ErrURLBlocked
	}
	u.Fragment = ""
	u.Scheme = scheme
	return u.String(), nil
}

// Sign строит подписанную ссылку локального прокси для внешнего URL.
func Sign(basePath string, key []byte, raw string) (string, error) {
	normalized, err := NormalizeURL(raw)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(normalized))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	q := url.Values{}
	q.Set("url", normalized)
	q.Set("sig", sig)
	return strings.TrimRight(basePath, "/") + "/api/v1/proxy/image?" + q.Encode(), nil
}

// Verify проверяет подпись ссылки прокси. raw и sig берутся из query.
func Verify(key []byte, raw, sig string) bool {
	normalized, err := NormalizeURL(raw)
	if err != nil || sig == "" {
		return false
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(normalized))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(sig))
}

// Fetcher скачивает внешние картинки с защитой от SSRF и кэшем в памяти.
type Fetcher struct {
	client       *http.Client
	allowPrivate bool
	mu           sync.Mutex
	cache        map[string]cacheEntry
	cacheBytes   int
}

type cacheEntry struct {
	body        []byte
	contentType string
	expires     time.Time
}

// NewFetcher создаёт прокси с безопасным транспортом.
func NewFetcher() *Fetcher { return newFetcher(false) }

func newFetcher(allowPrivate bool) *Fetcher {
	f := &Fetcher{allowPrivate: allowPrivate, cache: make(map[string]cacheEntry)}
	f.client = &http.Client{Timeout: FetchTimeout, Transport: f.transport(), CheckRedirect: checkRedirect}
	return f
}

func (f *Fetcher) transport() *http.Transport {
	dialer := &net.Dialer{Timeout: 8 * time.Second, KeepAlive: 15 * time.Second}
	dial := dialer.DialContext
	if !f.allowPrivate {
		dial = safeDialContext
	}
	return &http.Transport{
		Proxy:                 nil, // не доверяем переменным окружения: только прямой выход
		DialContext:           dial,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConns:          8,
	}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("imageproxy: слишком много редиректов")
	}
	if _, err := NormalizeURL(req.URL.String()); err != nil {
		return err
	}
	return nil
}

// safeDialContext резолвит хост и подключается только к публичным IP.
func safeDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, ErrURLBlocked
	}
	var ips []net.IP
	if ip := net.ParseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		resolved, rerr := net.DefaultResolver.LookupIPAddr(ctx, host)
		if rerr != nil {
			return nil, fmt.Errorf("imageproxy: DNS %s: %w", host, rerr)
		}
		for _, item := range resolved {
			ips = append(ips, item.IP)
		}
	}
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	for _, ip := range ips {
		if !IsPublicIP(ip) {
			continue
		}
		conn, derr := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
		if derr == nil {
			return conn, nil
		}
		err = derr
	}
	if err != nil {
		return nil, err
	}
	return nil, ErrURLBlocked
}

// IsPublicIP сообщает, можно ли обращаться к этому адресу из прокси.
func IsPublicIP(ip net.IP) bool {
	if ip == nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() ||
		ip.IsInterfaceLocalMulticast() || !ip.IsGlobalUnicast() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		// CGNAT, документационные, benchmark и зарезервированные сети.
		blocked := []struct {
			net  uint32
			bits uint
		}{
			{0x64400000, 10}, // 100.64.0.0/10
			{0xc0000000, 24}, // 192.0.0.0/24
			{0xc0000200, 24}, // 192.0.2.0/24
			{0xc6120000, 15}, // 198.18.0.0/15
			{0xc6336400, 24}, // 198.51.100.0/24
			{0xcb007100, 24}, // 203.0.113.0/24
			{0xf0000000, 4},  // 240.0.0.0/4
		}
		value := uint32(v4[0])<<24 | uint32(v4[1])<<16 | uint32(v4[2])<<8 | uint32(v4[3])
		for _, block := range blocked {
			mask := ^uint32(0) << (32 - block.bits)
			if value&mask == block.net {
				return false
			}
		}
		return true
	}
	// IPv6: документационная 2001:db8::/32.
	if len(ip) == net.IPv6len && ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x0d && ip[3] == 0xb8 {
		return false
	}
	return true
}

// Fetch скачивает картинку. Результат кэшируется в памяти процесса.
func (f *Fetcher) Fetch(ctx context.Context, rawURL string) ([]byte, string, error) {
	normalized, err := NormalizeURL(rawURL)
	if err != nil {
		return nil, "", err
	}
	if body, contentType, ok := f.cached(normalized); ok {
		return body, contentType, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, normalized, nil)
	if err != nil {
		return nil, "", ErrURLBlocked
	}
	req.Header.Set("User-Agent", "mail2one-image-proxy/1.0")
	req.Header.Set("Accept", "image/avif,image/webp,image/png,image/jpeg,image/gif,image/*;q=0.8")
	req.Header.Set("Accept-Language", "ru,en;q=0.7")
	// Никаких cookies, Referer и авторизации: удалённый сервер не должен
	// связывать запрос с пользователем.
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("imageproxy: HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > MaxImageBytes {
		return nil, "", ErrTooLarge
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxImageBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(body) > MaxImageBytes {
		return nil, "", ErrTooLarge
	}
	contentType, err := detectImage(body, resp.Header.Get("Content-Type"))
	if err != nil {
		return nil, "", err
	}
	f.store(normalized, body, contentType)
	return body, contentType, nil
}

func (f *Fetcher) cached(key string) ([]byte, string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.cache[key]
	if !ok || time.Now().After(entry.expires) {
		if ok {
			delete(f.cache, key)
			f.cacheBytes -= len(entry.body)
		}
		return nil, "", false
	}
	return entry.body, entry.contentType, true
}

func (f *Fetcher) store(key string, body []byte, contentType string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if old, ok := f.cache[key]; ok {
		f.cacheBytes -= len(old.body)
	}
	for len(f.cache) > 0 && f.cacheBytes+len(body) > maxCacheBytes {
		// Вытесняем самую старую запись (кэш маленький, полного LRU не надо).
		var oldestKey string
		var oldest time.Time
		for k, v := range f.cache {
			if oldestKey == "" || v.expires.Before(oldest) {
				oldestKey, oldest = k, v.expires
			}
		}
		if oldestKey == "" {
			break
		}
		f.cacheBytes -= len(f.cache[oldestKey].body)
		delete(f.cache, oldestKey)
	}
	if len(body) <= maxCacheBytes {
		f.cache[key] = cacheEntry{body: body, contentType: contentType, expires: time.Now().Add(cacheTTL)}
		f.cacheBytes += len(body)
	}
}

// detectImage определяет тип по содержимому; SVG и прочий не-растр не пускаем.
// Заголовку Content-Type не доверяем: сервер может прислать HTML под видом
// image/png, поэтому тип берём из сигнатуры файла.
func detectImage(body []byte, _ string) (string, error) {
	if len(body) == 0 {
		return "", ErrNotImage
	}
	sniff := strings.ToLower(strings.Split(http.DetectContentType(body), ";")[0])
	if isRasterType(sniff) {
		return sniff, nil
	}
	// WebP и AVIF не всегда распознаются DetectContentType.
	if len(body) >= 12 && string(body[0:4]) == "RIFF" && string(body[8:12]) == "WEBP" {
		return "image/webp", nil
	}
	if len(body) >= 12 && string(body[4:8]) == "ftyp" && (string(body[8:12]) == "avif" || string(body[8:12]) == "avis") {
		return "image/avif", nil
	}
	return "", ErrNotImage
}

func isRasterType(contentType string) bool {
	switch contentType {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif":
		return true
	default:
		return false
	}
}
