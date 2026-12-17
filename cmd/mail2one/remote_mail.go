package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/core"
)

// remoteMailClient вызывает почтовые операции sync-процесса по loopback.
// В режиме core только sync открывает IMAP/SMTP; сам core держит лишь
// локальный HTTP-клиент и SQLite.
type remoteMailClient struct {
	base string
	http *http.Client
	log  *slog.Logger
}

func newRemoteMailClient(syncURL string, log *slog.Logger) *remoteMailClient {
	return &remoteMailClient{
		base: strings.TrimRight(syncURL, "/"),
		http: &http.Client{Timeout: 10 * time.Minute},
		log:  log,
	}
}

func (c *remoteMailClient) call(ctx context.Context, op contracts.MailOpRequest) (contracts.MailOpResponse, error) {
	data, err := json.Marshal(op)
	if err != nil {
		return contracts.MailOpResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/mail/op", bytes.NewReader(data))
	if err != nil {
		return contracts.MailOpResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return contracts.MailOpResponse{}, fmt.Errorf("sync недоступен: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var opErr struct {
			Error string `json:"error"`
			Kind  string `json:"kind"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&opErr)
		msg := opErr.Error
		if msg == "" {
			msg = fmt.Sprintf("sync: HTTP %d", resp.StatusCode)
		}
		switch opErr.Kind {
		case "conflict":
			return contracts.MailOpResponse{}, fmt.Errorf("%w: %s", contracts.ErrConflict, msg)
		case "keywords_unsupported":
			return contracts.MailOpResponse{}, fmt.Errorf("%w: %s", contracts.ErrKeywordsUnsupported, msg)
		default:
			return contracts.MailOpResponse{}, errors.New(msg)
		}
	}
	var out contracts.MailOpResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 128<<20)).Decode(&out); err != nil {
		return contracts.MailOpResponse{}, err
	}
	return out, nil
}

type remoteDialer struct{ c *remoteMailClient }

func (d *remoteDialer) Open(_ context.Context, cfg contracts.AccountConfig) (core.MailSession, error) {
	return &remoteSession{c: d.c, cfg: cfg}, nil
}

// Check проверяет IMAP-вход в sync-процессе (новый ящик ещё не в БД).
func (d *remoteDialer) Check(ctx context.Context, cfg contracts.AccountConfig) error {
	_, err := d.c.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpOpen, Account: cfg})
	return err
}

type remoteSender struct{ c *remoteMailClient }

func (s *remoteSender) Send(ctx context.Context, server contracts.ServerConfig, from string, to []string, raw []byte) error {
	_, err := s.c.call(ctx, contracts.MailOpRequest{
		Op: contracts.MailOpSMTPSend, SMTP: server, From: from, To: to, Raw: raw,
	})
	return err
}

func (s *remoteSender) Check(ctx context.Context, server contracts.ServerConfig) error {
	_, err := s.c.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpSMTPCheck, SMTP: server})
	return err
}

type remoteSession struct {
	c   *remoteMailClient
	cfg contracts.AccountConfig
}

func (s *remoteSession) call(ctx context.Context, op contracts.MailOpRequest) (contracts.MailOpResponse, error) {
	op.Account = s.cfg
	return s.c.call(ctx, op)
}

func (s *remoteSession) ListFolders(ctx context.Context) ([]contracts.FolderInfo, error) {
	resp, err := s.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpListFolders})
	return resp.Folders, err
}

func (s *remoteSession) FetchEnvelopes(ctx context.Context, folder string) (contracts.FolderInfo, []contracts.Envelope, error) {
	resp, err := s.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpFetchEnvelopes, Folder: folder})
	return resp.Info, resp.Envelopes, err
}

func (s *remoteSession) FetchNewEnvelopes(ctx context.Context, folder string, sinceUID uint32) (contracts.FolderInfo, []contracts.Envelope, error) {
	resp, err := s.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpFetchNewEnvelopes, Folder: folder, SinceUID: sinceUID})
	return resp.Info, resp.Envelopes, err
}

func (s *remoteSession) FetchRaw(ctx context.Context, folder string, uids []uint32) ([]contracts.RawMessage, error) {
	resp, err := s.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpFetchRaw, Folder: folder, UIDs: uids})
	return resp.Raws, err
}

func (s *remoteSession) SetFlags(ctx context.Context, folder string, uid uint32, add, remove []string) error {
	_, err := s.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpSetFlags, Folder: folder, UID: uid, Add: add, Remove: remove})
	return err
}

func (s *remoteSession) MoveMessage(ctx context.Context, folder, target string, uid uint32, messageID string) error {
	_, err := s.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpMove, Folder: folder, Folder2: target, UID: uid, MessageID: messageID})
	return err
}

func (s *remoteSession) DeleteMessage(ctx context.Context, folder string, uid uint32) error {
	_, err := s.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpDelete, Folder: folder, UID: uid})
	return err
}

func (s *remoteSession) CreateFolder(ctx context.Context, name string) error {
	_, err := s.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpCreateFolder, Name: name})
	return err
}

func (s *remoteSession) RenameFolder(ctx context.Context, oldName, newName string) error {
	_, err := s.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpRenameFolder, OldName: oldName, NewName: newName})
	return err
}

func (s *remoteSession) DeleteFolder(ctx context.Context, name string) error {
	_, err := s.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpDeleteFolder, Name: name})
	return err
}

func (s *remoteSession) Append(ctx context.Context, folder string, raw []byte, flags []string) error {
	_, err := s.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpAppend, Folder: folder, Raw: raw, Flags: flags})
	return err
}

func (s *remoteSession) DeleteByMessageID(ctx context.Context, folder, messageID string) error {
	_, err := s.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpDeleteByMessageID, Folder: folder, MessageID: messageID})
	return err
}

func (s *remoteSession) SetKeywordsByMessageID(ctx context.Context, folder, messageID string, add, remove []string) error {
	_, err := s.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpSetKeywordsByMessageID, Folder: folder, MessageID: messageID, Add: add, Remove: remove})
	return err
}

func (s *remoteSession) Watch(ctx context.Context, folder string) error {
	_, err := s.call(ctx, contracts.MailOpRequest{Op: contracts.MailOpWatch, Folder: folder})
	return err
}

func (s *remoteSession) Close() error { return nil }

var _ core.Dialer = (*remoteDialer)(nil)
var _ core.Sender = (*remoteSender)(nil)
