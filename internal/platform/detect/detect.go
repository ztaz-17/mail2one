// Package detect подбирает IMAP/SMTP-серверы по домену адреса. Сетевые
// проверки выполняются в sync-процессе; core в режиме core зовёт его по IPC.
package detect

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	netmail "net/mail"
	"sort"
	"strconv"
	"strings"
	"time"

	"mail2one/internal/contracts"
)

// ErrInvalid неверный адрес.
var ErrInvalid = errors.New("detect: неверный адрес")

// ErrFailed не удалось подобрать серверы.
var ErrFailed = errors.New("detect: серверы не найдены")

type hostCandidate struct {
	host string
	port int
	sec  string
}

// DetectAccount подбирает IMAP и SMTP по домену адреса: сначала пробует
// imap./smtp. и mail., затем MX-хосты и сам домен. Проверяется доступность
// порта (TLS для ssl), без входа в ящик.
func DetectAccount(ctx context.Context, email string) (contracts.DetectedAccount, error) {
	parsed, err := netmail.ParseAddress(strings.TrimSpace(email))
	if err != nil || parsed.Address == "" {
		return contracts.DetectedAccount{}, fmt.Errorf("%w: неверный адрес", ErrInvalid)
	}
	at := strings.LastIndexByte(parsed.Address, '@')
	if at < 0 || at == len(parsed.Address)-1 {
		return contracts.DetectedAccount{}, fmt.Errorf("%w: неверный адрес", ErrInvalid)
	}
	domain := strings.ToLower(parsed.Address[at+1:])
	mxHosts := lookupMXHosts(domain)
	imapCandidates := buildCandidates(domain, mxHosts, "imap", []int{993, 143}, []string{"ssl", "starttls"})
	smtpCandidates := buildCandidates(domain, mxHosts, "smtp", []int{465, 587}, []string{"ssl", "starttls"})
	imap, ok := probeFirst(ctx, imapCandidates)
	if !ok {
		return contracts.DetectedAccount{}, fmt.Errorf("%w: IMAP-сервер не найден", ErrFailed)
	}
	smtp, ok := probeFirst(ctx, smtpCandidates)
	if !ok {
		return contracts.DetectedAccount{}, fmt.Errorf("%w: SMTP-сервер не найден", ErrFailed)
	}
	return contracts.DetectedAccount{
		IMAP: contracts.DetectedServer{Host: imap.host, Port: imap.port, Security: imap.sec, User: parsed.Address},
		SMTP: contracts.DetectedServer{Host: smtp.host, Port: smtp.port, Security: smtp.sec, User: parsed.Address},
	}, nil
}

func lookupMXHosts(domain string) []string {
	records, err := net.LookupMX(domain)
	if err != nil || len(records) == 0 {
		return nil
	}
	sort.SliceStable(records, func(i, j int) bool { return records[i].Pref < records[j].Pref })
	out := make([]string, 0, len(records))
	for _, record := range records {
		host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(record.Host), "."))
		if host != "" {
			out = append(out, host)
		}
	}
	return out
}

func buildCandidates(domain string, mxHosts []string, role string, ports []int, securities []string) []hostCandidate {
	hosts := make([]string, 0, len(mxHosts)+4)
	seen := make(map[string]bool)
	addHost := func(host string) {
		host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
		if host == "" || seen[host] {
			return
		}
		seen[host] = true
		hosts = append(hosts, host)
	}
	addHost(role + "." + domain)
	addHost("mail." + domain)
	for _, host := range mxHosts {
		addHost(host)
	}
	addHost(domain)
	out := make([]hostCandidate, 0, len(hosts)*len(ports))
	for _, host := range hosts {
		for index, port := range ports {
			sec := "ssl"
			if index < len(securities) {
				sec = securities[index]
			}
			out = append(out, hostCandidate{host: host, port: port, sec: sec})
		}
	}
	return out
}

func probeFirst(ctx context.Context, candidates []hostCandidate) (hostCandidate, bool) {
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			return hostCandidate{}, false
		}
		if probeServer(ctx, candidate) {
			return candidate, true
		}
	}
	return hostCandidate{}, false
}

func probeServer(ctx context.Context, candidate hostCandidate) bool {
	address := net.JoinHostPort(candidate.host, strconv.Itoa(candidate.port))
	timeout := 4 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		if left := time.Until(deadline); left < timeout {
			timeout = left
		}
	}
	if timeout <= 0 {
		return false
	}
	if candidate.sec == "ssl" {
		dialer := &net.Dialer{Timeout: timeout}
		conn, err := tls.DialWithDialer(dialer, "tcp", address, &tls.Config{
			ServerName: candidate.host, MinVersion: tls.VersionTLS12,
		})
		if err != nil {
			return false
		}
		_ = conn.Close()
		return true
	}
	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", address)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
