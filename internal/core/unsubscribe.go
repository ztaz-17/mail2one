package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/messages"
	"mail2one/internal/store"
)

// ErrUnsubscribeInvalid ссылка отписки не из письма или небезопасна.
var ErrUnsubscribeInvalid = errors.New("core: неверная ссылка отписки")

// ErrUnsubscribeUnsupported письмо не поддерживает отписку в один клик.
var ErrUnsubscribeUnsupported = errors.New("core: отписка в один клик не поддерживается")

// ErrUnsubscribeFailed сервер отписки не принял запрос.
var ErrUnsubscribeFailed = errors.New("core: сервер отписки не принял запрос")

// UnsubscribeOneClick отправляет POST List-Unsubscribe=One-Click по ссылке
// из заголовков письма (RFC 8058).
func (s *Service) UnsubscribeOneClick(ctx context.Context, messageID int64, target string) error {
	raw, err := s.st.GetBody(ctx, messageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	parsed, err := messages.Parse(raw)
	if err != nil {
		return err
	}
	listHeader, postHeader := "", ""
	for _, header := range parsed.Headers {
		switch strings.ToLower(header.Name) {
		case "list-unsubscribe":
			listHeader = header.Value
		case "list-unsubscribe-post":
			postHeader = header.Value
		}
	}
	if !strings.Contains(strings.ToLower(postHeader), "list-unsubscribe=one-click") {
		return ErrUnsubscribeUnsupported
	}
	allowed := unsubscribeURLs(listHeader)
	matched := false
	for _, candidate := range allowed {
		if candidate == strings.TrimSpace(target) {
			matched = true
			break
		}
	}
	if !matched {
		return fmt.Errorf("%w: ссылка не совпадает с заголовком письма", ErrUnsubscribeInvalid)
	}
	if s.remoteSync() {
		// В режиме core внешний HTTP-запрос делает sync-процесс.
		if _, err := s.syncMailOp(ctx, contracts.MailOpRequest{Op: contracts.MailOpUnsubscribe, Target: target}); err != nil {
			return fmt.Errorf("%w: %v", ErrUnsubscribeFailed, err)
		}
		host := ""
		if parsedURL, perr := url.Parse(target); perr == nil {
			host = parsedURL.Host
		}
		_ = s.addJournal(ctx, "action", 0, "Отписка в один клик", host)
		return nil
	}
	if err := validatePublicURL(target); err != nil {
		return fmt.Errorf("%w: %v", ErrUnsubscribeInvalid, err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader("List-Unsubscribe=One-Click"))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnsubscribeInvalid, err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("User-Agent", "mail2one")
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("слишком много перенаправлений")
			}
			return validatePublicURL(req.URL.String())
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnsubscribeFailed, err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64*1024))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("%w: код %d", ErrUnsubscribeFailed, response.StatusCode)
	}
	host := ""
	if parsedURL, perr := url.Parse(target); perr == nil {
		host = parsedURL.Host
	}
	_ = s.addJournal(ctx, "action", 0, "Отписка в один клик", host)
	return nil
}

// unsubscribeURLs достаёт http(s)-ссылки из заголовка List-Unsubscribe.
func unsubscribeURLs(header string) []string {
	var out []string
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if !strings.HasPrefix(part, "<") || !strings.HasSuffix(part, ">") {
			continue
		}
		link := strings.TrimSpace(part[1 : len(part)-1])
		lower := strings.ToLower(link)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			out = append(out, link)
		}
	}
	return out
}

// validatePublicURL пропускает только http(s) на публичные адреса и порты 80/443.
func validatePublicURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return errors.New("не разобрать ссылку")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("нужен http или https")
	}
	host := parsed.Hostname()
	if host == "" {
		return errors.New("нет хоста")
	}
	if port := parsed.Port(); port != "" && port != "80" && port != "443" {
		return errors.New("недопустимый порт")
	}
	if strings.EqualFold(host, "localhost") {
		return errors.New("локальный адрес запрещён")
	}
	addresses, err := net.DefaultResolver.LookupIPAddr(context.Background(), host)
	if err != nil || len(addresses) == 0 {
		return errors.New("хост не найден")
	}
	for _, address := range addresses {
		ip := address.IP
		if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
			return errors.New("внутренний адрес запрещён")
		}
	}
	return nil
}
