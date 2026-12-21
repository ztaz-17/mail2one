// Package imap клиент IMAP: соединение, папки, флаги, заголовки, тела писем.
//
// Письма читаются через BODY.PEEK[], поэтому отметка «прочитано» на сервере
// не ставится даже при чтении. Изменяющих команд модуль не посылает.
package imap

import (
	"context"
	"crypto/tls"
	"fmt"
	"mime"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	libimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"

	"mail2one/internal/contracts"
)

// headerWordDecoder раскрывает encoded-word в ENVELOPE (KOI8-R, windows-1251,
// iso-8859-5 и др.). Без него go-imap умеет только UTF-8/ASCII и оставляет
// тему как есть.
var headerWordDecoder = &mime.WordDecoder{CharsetReader: charset.Reader}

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

	watchMu sync.Mutex
	watchCh chan struct{}
}

// Open подключается и проходит аутентификацию.
func Open(ctx context.Context, account contracts.AccountConfig) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(account.IMAP.Host, strconv.Itoa(account.IMAP.Port))
	tlsConfig := &tls.Config{ServerName: account.IMAP.Host, MinVersion: tls.VersionTLS12}
	sess := &Session{}
	options := &imapclient.Options{
		TLSConfig:   tlsConfig,
		Dialer:      &net.Dialer{Timeout: dialTimeout},
		WordDecoder: headerWordDecoder,
		UnilateralDataHandler: &imapclient.UnilateralDataHandler{
			Mailbox: func(data *imapclient.UnilateralDataMailbox) {
				if data == nil || data.NumMessages == nil {
					return
				}
				sess.watchMu.Lock()
				ch := sess.watchCh
				sess.watchMu.Unlock()
				if ch != nil {
					select {
					case ch <- struct{}{}:
					default:
					}
				}
			},
		},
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
	if strings.EqualFold(account.IMAP.Auth, "xoauth2") {
		if err := client.Authenticate(&xoauth2{username: account.IMAP.User, token: account.IMAP.Secret}); err != nil {
			_ = client.Close()
			authErr := fmt.Errorf("imap: вход %s (XOAUTH2): %w", account.IMAP.User, err)
			if hint := xoauth2AuthHint(account.IMAP.Host, err); hint != "" {
				return nil, fmt.Errorf("%w; %s", authErr, hint)
			}
			return nil, authErr
		}
	} else if err := client.Login(account.IMAP.User, account.IMAP.Secret).Wait(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("imap: вход %s: %w", account.IMAP.User, err)
	}
	sess.client = client
	return sess, nil
}

// CreateFolder создаёт папку на сервере.
func (s *Session) CreateFolder(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.client.Create(name, nil).Wait(); err != nil {
		return fmt.Errorf("imap: создание папки %s: %w", name, err)
	}
	return nil
}

// RenameFolder переименовывает папку на сервере.
func (s *Session) RenameFolder(ctx context.Context, oldName, newName string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.client.Rename(oldName, newName, nil).Wait(); err != nil {
		return fmt.Errorf("imap: переименование папки %s: %w", oldName, err)
	}
	return nil
}

// DeleteFolder удаляет папку на сервере вместе с письмами внутри.
func (s *Session) DeleteFolder(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.client.Delete(name).Wait(); err != nil {
		return fmt.Errorf("imap: удаление папки %s: %w", name, err)
	}
	return nil
}

// Append кладёт готовое письмо в папку.
func (s *Session) Append(ctx context.Context, folder string, raw []byte, flags []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	options := &libimap.AppendOptions{}
	for _, flag := range flags {
		options.Flags = append(options.Flags, libimap.Flag(flag))
	}
	cmd := s.client.Append(folder, int64(len(raw)), options)
	if _, err := cmd.Write(raw); err != nil {
		return fmt.Errorf("imap: запись письма в %s: %w", folder, err)
	}
	if err := cmd.Close(); err != nil {
		return fmt.Errorf("imap: конец письма в %s: %w", folder, err)
	}
	if _, err := cmd.Wait(); err != nil {
		return fmt.Errorf("imap: добавление в %s: %w", folder, err)
	}
	return nil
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
	info, err := s.selectReadOnly(ctx, folder)
	if err != nil {
		return contracts.FolderInfo{}, nil, err
	}
	uids, err := s.searchUIDs(ctx, &libimap.SearchCriteria{})
	if err != nil {
		return contracts.FolderInfo{}, nil, err
	}
	envs, err := s.fetchEnvelopesByUIDs(ctx, uids)
	if err != nil {
		return contracts.FolderInfo{}, nil, err
	}
	return info, envs, nil
}

// FetchNewEnvelopes отдаёт только письма с UID больше sinceUID. Нужен IDLE:
// пришло одно письмо — не перечитываем все заголовки папки.
func (s *Session) FetchNewEnvelopes(ctx context.Context, folder string, sinceUID uint32) (contracts.FolderInfo, []contracts.Envelope, error) {
	info, err := s.selectReadOnly(ctx, folder)
	if err != nil {
		return contracts.FolderInfo{}, nil, err
	}
	criteria := &libimap.SearchCriteria{}
	if sinceUID > 0 {
		var set libimap.UIDSet
		set.AddRange(libimap.UID(sinceUID+1), 0)
		criteria.UID = []libimap.UIDSet{set}
	}
	uids, err := s.searchUIDs(ctx, criteria)
	if err != nil {
		return contracts.FolderInfo{}, nil, err
	}
	envs, err := s.fetchEnvelopesByUIDs(ctx, uids)
	if err != nil {
		return contracts.FolderInfo{}, nil, err
	}
	return info, envs, nil
}

func (s *Session) selectReadOnly(ctx context.Context, folder string) (contracts.FolderInfo, error) {
	if err := ctx.Err(); err != nil {
		return contracts.FolderInfo{}, err
	}
	selectData, err := s.client.Select(folder, &libimap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return contracts.FolderInfo{}, fmt.Errorf("imap: открытие папки %s: %w", folder, err)
	}
	s.selected = folder
	s.selectedRW = false
	return contracts.FolderInfo{
		Name:        folder,
		UIDValidity: selectData.UIDValidity,
		NumMessages: selectData.NumMessages,
		ReadOnly:    true,
	}, nil
}

func (s *Session) searchUIDs(ctx context.Context, criteria *libimap.SearchCriteria) ([]libimap.UID, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	search, err := s.client.UIDSearch(criteria, &libimap.SearchOptions{ReturnAll: true}).Wait()
	if err != nil {
		// Не все серверы поддерживают ESEARCH RETURN, пробуем обычный SEARCH.
		search, err = s.client.UIDSearch(criteria, nil).Wait()
		if err != nil {
			return nil, fmt.Errorf("imap: поиск писем: %w", err)
		}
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

func (s *Session) fetchEnvelopesByUIDs(ctx context.Context, uids []libimap.UID) ([]contracts.Envelope, error) {
	out := make([]contracts.Envelope, 0, len(uids))
	for start := 0; start < len(uids); start += batchSize {
		end := start + batchSize
		if end > len(uids) {
			end = len(uids)
		}
		envs, err := s.fetchEnvelopes(ctx, uids[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, envs...)
	}
	return out, nil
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
	keywords := hasCustomFlags(add) || hasCustomFlags(remove)
	// Для keywords всегда перечитываем SELECT: нужен PERMANENTFLAGS, чтобы
	// заранее понять, принимает ли сервер пользовательские метки.
	if s.selected != folder || !s.selectedRW || keywords {
		data, err := s.client.Select(folder, nil).Wait()
		if err != nil {
			return fmt.Errorf("imap: открытие папки %s для записи: %w", folder, err)
		}
		s.selected = folder
		s.selectedRW = true
		if keywords && !keywordsSupported(data.PermanentFlags, add, remove) {
			return fmt.Errorf("%w: папка %s", contracts.ErrKeywordsUnsupported, folder)
		}
	}
	set := libimap.UIDSetNum(libimap.UID(uid))
	if len(add) > 0 {
		store := &libimap.StoreFlags{
			Op:     libimap.StoreFlagsAdd,
			Flags:  toFlags(add),
			Silent: true,
		}
		if err := s.client.Store(set, store, nil).Close(); err != nil {
			if keywords && keywordRejected(err) {
				return fmt.Errorf("%w: %v", contracts.ErrKeywordsUnsupported, err)
			}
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
			if keywords && keywordRejected(err) {
				return fmt.Errorf("%w: %v", contracts.ErrKeywordsUnsupported, err)
			}
			return fmt.Errorf("imap: снятие пометок: %w", err)
		}
	}
	return nil
}

// hasCustomFlags сообщает, есть ли среди флагов пользовательские keywords
// (в отличие от системных \Seen, \Flagged и т.п.).
func hasCustomFlags(flags []string) bool {
	for _, flag := range flags {
		if flag == "" || strings.HasPrefix(flag, "\\") {
			continue
		}
		return true
	}
	return false
}

// keywordsSupported проверяет PERMANENTFLAGS: \* разрешает любые keywords,
// иначе конкретный keyword должен уже быть в списке постоянных.
func keywordsSupported(permanent []libimap.Flag, add, remove []string) bool {
	all := make([]string, 0, len(add)+len(remove))
	for _, flag := range add {
		if flag != "" && !strings.HasPrefix(flag, "\\") {
			all = append(all, flag)
		}
	}
	for _, flag := range remove {
		if flag != "" && !strings.HasPrefix(flag, "\\") {
			all = append(all, flag)
		}
	}
	if len(all) == 0 {
		return true
	}
	for _, p := range permanent {
		if string(p) == "\\*" {
			return true
		}
	}
	for _, need := range all {
		found := false
		for _, p := range permanent {
			if strings.EqualFold(string(p), need) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// keywordRejected узнаёт отказ сервера разобрать пользовательский флаг.
func keywordRejected(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	for _, marker := range []string{"unable to parse flag", "invalid flag", "bad flag", "unknown flag", "flags not supported"} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func toFlags(values []string) []libimap.Flag {
	out := make([]libimap.Flag, 0, len(values))
	for _, value := range values {
		out = append(out, libimap.Flag(value))
	}
	return out
}

// MoveMessage переносит письмо в другую папку. Если сервер умеет MOVE,
// используется он; иначе COPY, проверка копии по Message-ID, пометка \Deleted
// и EXPUNGE только после проверки, что в папке нет чужих помеченных писем.
func (s *Session) MoveMessage(ctx context.Context, folder, target string, uid uint32, messageID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.selectWritable(folder); err != nil {
		return err
	}
	set := libimap.UIDSetNum(libimap.UID(uid))
	if s.client.Caps().Has(libimap.CapMove) {
		if _, err := s.client.Move(set, target).Wait(); err != nil {
			return fmt.Errorf("imap: перемещение: %w", err)
		}
		return nil
	}
	if err := s.guardExpunge(folder, uid); err != nil {
		return err
	}
	if _, err := s.client.Copy(set, target).Wait(); err != nil {
		return fmt.Errorf("imap: копирование в %s: %w", target, err)
	}
	if messageID != "" {
		found, err := s.findInFolder(ctx, target, messageID)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("%w: копия письма не найдена в папке %s", contracts.ErrConflict, target)
		}
	}
	if err := s.selectWritable(folder); err != nil {
		return err
	}
	if err := s.deleteByUID(ctx, uid); err != nil {
		return err
	}
	return nil
}

// DeleteMessage удаляет письмо навсегда: \Deleted и EXPUNGE с защитой.
func (s *Session) DeleteMessage(ctx context.Context, folder string, uid uint32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.selectWritable(folder); err != nil {
		return err
	}
	if err := s.guardExpunge(folder, uid); err != nil {
		return err
	}
	return s.deleteByUID(ctx, uid)
}

func (s *Session) selectWritable(folder string) error {
	if s.selected == folder && s.selectedRW {
		return nil
	}
	if _, err := s.client.Select(folder, nil).Wait(); err != nil {
		return fmt.Errorf("imap: открытие папки %s для записи: %w", folder, err)
	}
	s.selected = folder
	s.selectedRW = true
	return nil
}

// guardExpunge запрещает EXPUNGE, если в папке есть чужие письма с \Deleted:
// иначе одна операция удалит то, что пометил другой клиент.
func (s *Session) guardExpunge(folder string, uid uint32) error {
	res, err := s.client.UIDSearch(
		&libimap.SearchCriteria{Flag: []libimap.Flag{libimap.FlagDeleted}},
		&libimap.SearchOptions{ReturnAll: true},
	).Wait()
	if err != nil {
		res, err = s.client.UIDSearch(
			&libimap.SearchCriteria{Flag: []libimap.Flag{libimap.FlagDeleted}},
			nil,
		).Wait()
		if err != nil {
			return fmt.Errorf("imap: поиск помеченных на удаление: %w", err)
		}
	}
	uids, ok := res.All.(libimap.UIDSet)
	if !ok {
		return nil
	}
	nums, ok := uids.Nums()
	if !ok {
		return nil
	}
	for _, item := range nums {
		if uint32(item) != uid {
			return fmt.Errorf("%w: в папке %s есть письма, помеченные на удаление другим клиентом", contracts.ErrConflict, folder)
		}
	}
	return nil
}

func (s *Session) deleteByUID(ctx context.Context, uid uint32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	set := libimap.UIDSetNum(libimap.UID(uid))
	store := &libimap.StoreFlags{
		Op:     libimap.StoreFlagsAdd,
		Flags:  []libimap.Flag{libimap.FlagDeleted},
		Silent: true,
	}
	if err := s.client.Store(set, store, nil).Close(); err != nil {
		return fmt.Errorf("imap: пометка на удаление: %w", err)
	}
	if s.client.Caps().Has(libimap.CapUIDPlus) {
		if err := s.client.UIDExpunge(set).Close(); err != nil {
			return fmt.Errorf("imap: удаление: %w", err)
		}
		return nil
	}
	if err := s.client.Expunge().Close(); err != nil {
		return fmt.Errorf("imap: удаление: %w", err)
	}
	return nil
}

// messageUIDs ищет UID писем по Message-ID в открытой папке.
func (s *Session) messageUIDs(ctx context.Context, messageID string) ([]uint32, error) {
	for _, value := range []string{messageID, "<" + messageID + ">"} {
		search, err := s.client.UIDSearch(
			&libimap.SearchCriteria{Header: []libimap.SearchCriteriaHeaderField{{Key: "Message-Id", Value: value}}},
			&libimap.SearchOptions{ReturnAll: true},
		).Wait()
		if err != nil {
			search, err = s.client.UIDSearch(
				&libimap.SearchCriteria{Header: []libimap.SearchCriteriaHeaderField{{Key: "Message-Id", Value: value}}},
				nil,
			).Wait()
			if err != nil {
				return nil, fmt.Errorf("imap: поиск письма по Message-ID: %w", err)
			}
		}
		uids, ok := search.All.(libimap.UIDSet)
		if !ok {
			continue
		}
		nums, ok := uids.Nums()
		if !ok || len(nums) == 0 {
			continue
		}
		out := make([]uint32, 0, len(nums))
		for _, num := range nums {
			out = append(out, uint32(num))
		}
		return out, nil
	}
	// Сервер не нашёл по HEADER SEARCH: читаем заголовки папки и сверяем сами.
	all, err := s.searchUIDs(ctx, &libimap.SearchCriteria{})
	if err != nil || len(all) == 0 {
		return nil, nil
	}
	set := make(libimap.UIDSet, 0, len(all))
	for _, uid := range all {
		set.AddNum(uid)
	}
	buffers, err := s.client.Fetch(set, &libimap.FetchOptions{UID: true, Envelope: true}).Collect()
	if err != nil {
		return nil, fmt.Errorf("imap: заголовки для поиска по Message-ID: %w", err)
	}
	want := strings.Trim(messageID, "<>")
	for _, buf := range buffers {
		if buf.Envelope == nil {
			continue
		}
		if strings.Trim(buf.Envelope.MessageID, "<>") == want {
			return []uint32{uint32(buf.UID)}, nil
		}
	}
	return nil, nil
}

// SetKeywordsByMessageID меняет keywords у письма, найденного по Message-ID.
func (s *Session) SetKeywordsByMessageID(ctx context.Context, folder, messageID string, add, remove []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.client.Select(folder, nil).Wait(); err != nil {
		return fmt.Errorf("imap: открытие папки %s для записи: %w", folder, err)
	}
	s.selected = folder
	s.selectedRW = true
	uids, err := s.messageUIDs(ctx, messageID)
	if err != nil {
		return err
	}
	for _, uid := range uids {
		if err := s.SetFlags(ctx, folder, uid, add, remove); err != nil {
			return err
		}
	}
	return nil
}

// DeleteByMessageID удаляет найденное по Message-ID письмо из папки.
func (s *Session) DeleteByMessageID(ctx context.Context, folder, messageID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.client.Select(folder, nil).Wait(); err != nil {
		return fmt.Errorf("imap: открытие папки %s для записи: %w", folder, err)
	}
	s.selected = folder
	s.selectedRW = true
	uids, err := s.messageUIDs(ctx, messageID)
	if err != nil {
		return err
	}
	for _, uid := range uids {
		if err := s.guardExpunge(folder, uid); err != nil {
			return err
		}
		if err := s.deleteByUID(ctx, uid); err != nil {
			return err
		}
	}
	return nil
}

// findInFolder проверяет, что письмо с таким Message-ID есть в папке.
func (s *Session) findInFolder(ctx context.Context, folder, messageID string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if _, err := s.client.Select(folder, &libimap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return false, fmt.Errorf("imap: открытие папки %s: %w", folder, err)
	}
	s.selected = folder
	s.selectedRW = false
	for _, value := range []string{messageID, "<" + messageID + ">"} {
		res, err := s.client.UIDSearch(
			&libimap.SearchCriteria{Header: []libimap.SearchCriteriaHeaderField{{Key: "Message-Id", Value: value}}},
			&libimap.SearchOptions{ReturnAll: true},
		).Wait()
		if err != nil {
			return false, fmt.Errorf("imap: поиск копии: %w", err)
		}
		uids, ok := res.All.(libimap.UIDSet)
		if !ok {
			continue
		}
		if nums, ok := uids.Nums(); ok && len(nums) > 0 {
			return true, nil
		}
	}
	return false, nil
}

// Watch открывает папку и ждёт через IDLE нового письма или изменения.
// Возвращает nil, когда сервер сообщил об обновлении.
func (s *Session) Watch(ctx context.Context, folder string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// SELECT без ReadOnly: часть серверов (например, mail.ru) не присылает
	// EXISTS в IDLE для выбранной только для чтения папки.
	if _, err := s.client.Select(folder, &libimap.SelectOptions{ReadOnly: false}).Wait(); err != nil {
		return fmt.Errorf("imap: наблюдение за %s: %w", folder, err)
	}
	s.selected = folder
	s.selectedRW = true
	updates := make(chan struct{}, 1)
	s.watchMu.Lock()
	s.watchCh = updates
	s.watchMu.Unlock()
	defer func() {
		s.watchMu.Lock()
		if s.watchCh == updates {
			s.watchCh = nil
		}
		s.watchMu.Unlock()
	}()
	cmd, err := s.client.Idle()
	if err != nil {
		return fmt.Errorf("imap: IDLE: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	closeIdle := func() {
		_ = cmd.Close()
		<-done
	}
	select {
	case <-ctx.Done():
		closeIdle()
		return ctx.Err()
	case <-updates:
		closeIdle()
		return nil
	case err := <-done:
		if err == nil {
			return nil
		}
		return fmt.Errorf("imap: IDLE: %w", err)
	}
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

// xoauth2AuthHint подсказывает, что проверить, если XOAUTH2 отклонён. Чаще
// всего это выключенный IMAP/OAuth в настройках почты или не выданное
// приложению право на почту; сам токен при этом может быть исправен.
func xoauth2AuthHint(host string, err error) string {
	text := strings.ToLower(err.Error())
	if !strings.Contains(text, "authenticationfailed") && !strings.Contains(text, "invalid credentials") && !strings.Contains(text, "auth") {
		return ""
	}
	host = strings.ToLower(host)
	if strings.Contains(host, "yandex") || strings.Contains(host, "ya.ru") {
		return "проверьте, что в Яндекс Почте включены IMAP и «Пароли приложений и OAuth-токены», а в приложении Яндекс ID выбраны права mail:imap_full и mail:smtp; после изменения прав переподключите OAuth"
	}
	return "проверьте, что у провайдера включён IMAP и OAuth-токены, а приложению выданы права на почту"
}

// xoauth2 реализует SASL XOAUTH2 для go-imap: initial response
// "user=<почта>\x01auth=Bearer <токен>\x01\x01". На challenge с ошибкой
// отвечаем пустым ответом, чтобы сервер завершил AUTHENTICATE ошибкой.
type xoauth2 struct {
	username string
	token    string
}

func (a *xoauth2) Start() (string, []byte, error) {
	return "XOAUTH2", []byte("user=" + a.username + "\x01auth=Bearer " + a.token + "\x01\x01"), nil
}

func (a *xoauth2) Next([]byte) ([]byte, error) {
	return []byte{}, nil
}
