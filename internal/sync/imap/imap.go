// Package imap клиент IMAP: соединение, папки, флаги, заголовки, тела писем.
//
// Письма читаются через BODY.PEEK[], поэтому отметка «прочитано» на сервере
// не ставится даже при чтении. Изменяющих команд модуль не посылает.
package imap

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	libimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"mail2one/internal/contracts"
)

const (
	dialTimeout = 20 * time.Second
	readTimeout = 60 * time.Second
	batchSize   = 100
)

// Session открытое соединение с одним ящиком.
type Session struct {
	client     *imapclient.Client
	selected   string
	selectedRW bool
}

// Open подключается и проходит аутентификацию.
func Open(ctx context.Context, account contracts.AccountConfig) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(account.IMAP.Host, strconv.Itoa(account.IMAP.Port))
	tlsConfig := &tls.Config{ServerName: account.IMAP.Host, MinVersion: tls.VersionTLS12}
	options := &imapclient.Options{
		TLSConfig: tlsConfig,
		Dialer:    &net.Dialer{Timeout: dialTimeout},
	}
	var (
		client *imapclient.Client
		err    error
	)
	switch strings.ToLower(account.IMAP.Security) {
	case "", "ssl", "tls":
		client, err = imapclient.DialTLS(addr, options)
	case "starttls":
		client, err = imapclient.DialStartTLS(addr, options)
	default:
		return nil, fmt.Errorf("imap: неизвестный тип защиты %q", account.IMAP.Security)
	}
	if err != nil {
		return nil, fmt.Errorf("imap: соединение с %s: %w", addr, err)
	}
	if err := client.Login(account.IMAP.User, account.IMAP.Secret).Wait(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("imap: вход %s: %w", account.IMAP.User, err)
	}
	return &Session{client: client}, nil
}

// ListFolders отдаёт папки ящика с ролями.
func (s *Session) ListFolders(ctx context.Context) ([]contracts.FolderInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Сначала пробуем запросить SPECIAL-USE, на старых серверах откатываемся.
	data, err := s.client.List("", "*", &libimap.ListOptions{ReturnSpecialUse: true}).Collect()
	if err != nil {
		data, err = s.client.List("", "*", nil).Collect()
		if err != nil {
			return nil, fmt.Errorf("imap: список папок: %w", err)
		}
	}
	out := make([]contracts.FolderInfo, 0, len(data))
	for _, d := range data {
		info := contracts.FolderInfo{
			Name:      d.Mailbox,
			Delimiter: d.Delim,
			Role:      roleOf(d.Attrs, d.Mailbox),
		}
		if hasAttr(d.Attrs, libimap.MailboxAttrNoSelect) || hasAttr(d.Attrs, libimap.MailboxAttrNonExistent) {
			continue
		}
		out = append(out, info)
	}
	return out, nil
}

// FetchEnvelopes открывает папку только для чтения и отдаёт все заголовки.
func (s *Session) FetchEnvelopes(ctx context.Context, folder string) (contracts.FolderInfo, []contracts.Envelope, error) {
	if err := ctx.Err(); err != nil {
		return contracts.FolderInfo{}, nil, err
	}
	selectData, err := s.client.Select(folder, &libimap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return contracts.FolderInfo{}, nil, fmt.Errorf("imap: открытие папки %s: %w", folder, err)
	}
	s.selected = folder
	s.selectedRW = false
	info := contracts.FolderInfo{
		Name:        folder,
		UIDValidity: selectData.UIDValidity,
		NumMessages: selectData.NumMessages,
		ReadOnly:    true,
	}

	uids, err := s.allUIDs(ctx)
	if err != nil {
		return contracts.FolderInfo{}, nil, err
	}
	out := make([]contracts.Envelope, 0, len(uids))
	for start := 0; start < len(uids); start += batchSize {
		end := start + batchSize
		if end > len(uids) {
			end = len(uids)
		}
		envs, err := s.fetchEnvelopes(ctx, uids[start:end])
		if err != nil {
			return contracts.FolderInfo{}, nil, err
		}
		out = append(out, envs...)
	}
	return info, out, nil
}

func (s *Session) allUIDs(ctx context.Context) ([]libimap.UID, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	search, err := s.client.UIDSearch(&libimap.SearchCriteria{}, &libimap.SearchOptions{ReturnAll: true}).Wait()
	if err != nil {
		return nil, fmt.Errorf("imap: поиск писем: %w", err)
	}
	uids, ok := search.All.(libimap.UIDSet)
	if !ok {
		return nil, nil
	}
	nums, ok := uids.Nums()
	if !ok {
		return nil, nil
	}
	return nums, nil
}

func (s *Session) fetchEnvelopes(ctx context.Context, uids []libimap.UID) ([]contracts.Envelope, error) {
	if len(uids) == 0 {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	opts := &libimap.FetchOptions{
		UID:          true,
		Envelope:     true,
		Flags:        true,
		InternalDate: true,
		RFC822Size:   true,
	}
	buffers, err := s.client.Fetch(libimap.UIDSetNum(uids...), opts).Collect()
	if err != nil {
		return nil, fmt.Errorf("imap: заголовки писем: %w", err)
	}
	out := make([]contracts.Envelope, 0, len(buffers))
	for _, buf := range buffers {
		e := contracts.Envelope{
			UID:        uint32(buf.UID),
			Size:       buf.RFC822Size,
			InternalAt: buf.InternalDate,
		}
		for _, f := range buf.Flags {
			e.Flags = append(e.Flags, string(f))
		}
		if env := buf.Envelope; env != nil {
			e.MessageID = env.MessageID
			e.Subject = env.Subject
			e.Date = env.Date
			if len(env.From) > 0 {
				e.FromName = env.From[0].Name
				e.FromAddr = env.From[0].Addr()
			}
			for _, a := range env.To {
				if addr := a.Addr(); addr != "" {
					e.To = append(e.To, addr)
				}
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// FetchRaw забирает письма целиком с BODY.PEEK[], не меняя флаги.
func (s *Session) FetchRaw(ctx context.Context, folder string, uids []uint32) ([]contracts.RawMessage, error) {
	if len(uids) == 0 {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.selected != folder {
		if _, err := s.client.Select(folder, &libimap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
			return nil, fmt.Errorf("imap: открытие папки %s: %w", folder, err)
		}
		s.selected = folder
		s.selectedRW = false
	}
	section := &libimap.FetchItemBodySection{Peek: true}
	opts := &libimap.FetchOptions{
		UID:         true,
		BodySection: []*libimap.FetchItemBodySection{section},
	}
	set := make(libimap.UIDSet, 0, len(uids))
	for _, uid := range uids {
		set.AddNum(libimap.UID(uid))
	}
	buffers, err := s.client.Fetch(set, opts).Collect()
	if err != nil {
		return nil, fmt.Errorf("imap: тела писем: %w", err)
	}
	out := make([]contracts.RawMessage, 0, len(buffers))
	for _, buf := range buffers {
		raw := buf.FindBodySection(section)
		if len(raw) == 0 {
			continue
		}
		out = append(out, contracts.RawMessage{UID: uint32(buf.UID), Raw: raw})
	}
	return out, nil
}

// SetFlags добавляет и снимает пометки или keywords у письма.
// Папка открывается только на время записи; тела и флаги остальных писем не трогаем.
func (s *Session) SetFlags(ctx context.Context, folder string, uid uint32, add, remove []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.selected != folder || !s.selectedRW {
		if _, err := s.client.Select(folder, nil).Wait(); err != nil {
			return fmt.Errorf("imap: открытие папки %s для записи: %w", folder, err)
		}
		s.selected = folder
		s.selectedRW = true
	}
	set := libimap.UIDSetNum(libimap.UID(uid))
	if len(add) > 0 {
		store := &libimap.StoreFlags{
			Op:     libimap.StoreFlagsAdd,
			Flags:  toFlags(add),
			Silent: true,
		}
		if err := s.client.Store(set, store, nil).Close(); err != nil {
			return fmt.Errorf("imap: добавление пометок: %w", err)
		}
	}
	if len(remove) > 0 {
		store := &libimap.StoreFlags{
			Op:     libimap.StoreFlagsDel,
			Flags:  toFlags(remove),
			Silent: true,
		}
		if err := s.client.Store(set, store, nil).Close(); err != nil {
			return fmt.Errorf("imap: снятие пометок: %w", err)
		}
	}
	return nil
}

func toFlags(values []string) []libimap.Flag {
	out := make([]libimap.Flag, 0, len(values))
	for _, value := range values {
		out = append(out, libimap.Flag(value))
	}
	return out
}

// Close вежливо закрывает соединение.
func (s *Session) Close() error {
	if s.client == nil {
		return nil
	}
	_ = s.client.Logout().Wait()
	return s.client.Close()
}

func roleOf(attrs []libimap.MailboxAttr, name string) string {
	for _, a := range attrs {
		switch a {
		case libimap.MailboxAttrSent:
			return "sent"
		case libimap.MailboxAttrDrafts:
			return "drafts"
		case libimap.MailboxAttrTrash:
			return "trash"
		case libimap.MailboxAttrJunk:
			return "junk"
		case libimap.MailboxAttrArchive:
			return "archive"
		}
	}
	return roleByName(name)
}

func roleByName(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch {
	case lower == "inbox" || lower == "входящие":
		return "inbox"
	case strings.Contains(lower, "sent") || strings.Contains(lower, "отправлен"):
		return "sent"
	case strings.Contains(lower, "draft") || strings.Contains(lower, "черновик"):
		return "drafts"
	case strings.Contains(lower, "trash") || strings.Contains(lower, "корзин"):
		return "trash"
	case strings.Contains(lower, "junk") || strings.Contains(lower, "spam") || strings.Contains(lower, "спам"):
		return "junk"
	case strings.Contains(lower, "archive") || strings.Contains(lower, "архив"):
		return "archive"
	default:
		return ""
	}
}

func hasAttr(attrs []libimap.MailboxAttr, want libimap.MailboxAttr) bool {
	for _, a := range attrs {
		if a == want {
			return true
		}
	}
	return false
}
