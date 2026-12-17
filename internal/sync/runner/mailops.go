package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mail2one/internal/contracts"
	"mail2one/internal/platform/detect"
	syncsmtp "mail2one/internal/sync/smtp"
)

// mailOpsSession методы IMAP, нужные синхронным командам core (отправка,
// черновики, папки, проверки). Проходы синка используют более узкий syncSession.
type mailOpsSession interface {
	syncSession
	SetFlags(ctx context.Context, folder string, uid uint32, add, remove []string) error
	MoveMessage(ctx context.Context, folder, target string, uid uint32, messageID string) error
	DeleteMessage(ctx context.Context, folder string, uid uint32) error
	CreateFolder(ctx context.Context, name string) error
	RenameFolder(ctx context.Context, oldName, newName string) error
	DeleteFolder(ctx context.Context, name string) error
	Append(ctx context.Context, folder string, raw []byte, flags []string) error
	DeleteByMessageID(ctx context.Context, folder, messageID string) error
	SetKeywordsByMessageID(ctx context.Context, folder, messageID string, add, remove []string) error
}

type mailOpError struct {
	Error string `json:"error"`
	Kind  string `json:"kind,omitempty"`
}

func (r *Runner) handleMailOp(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	var op contracts.MailOpRequest
	if err := json.NewDecoder(req.Body).Decode(&op); err != nil {
		writeSyncJSON(w, http.StatusBadRequest, mailOpError{Error: "не разобрал запрос: " + err.Error()})
		return
	}
	resp, err := r.runMailOp(ctx, op)
	if err != nil {
		status := http.StatusBadGateway
		kind := ""
		switch {
		case errors.Is(err, detect.ErrInvalid):
			status, kind = http.StatusBadRequest, "invalid"
		case errors.Is(err, contracts.ErrConflict):
			status, kind = http.StatusConflict, "conflict"
		case errors.Is(err, contracts.ErrKeywordsUnsupported):
			status, kind = http.StatusConflict, "keywords_unsupported"
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			status, kind = http.StatusRequestTimeout, "canceled"
		}
		writeSyncJSON(w, status, mailOpError{Error: err.Error(), Kind: kind})
		return
	}
	writeSyncJSON(w, http.StatusOK, resp)
}

func (r *Runner) runMailOp(ctx context.Context, op contracts.MailOpRequest) (contracts.MailOpResponse, error) {
	var resp contracts.MailOpResponse
	switch op.Op {
	case contracts.MailOpSMTPSend:
		return resp, syncsmtp.Send(ctx, op.SMTP, op.From, op.To, op.Raw)
	case contracts.MailOpSMTPCheck:
		return resp, syncsmtp.Check(ctx, op.SMTP)
	case contracts.MailOpDetect:
		found, err := detect.DetectAccount(ctx, op.Email)
		if err != nil {
			return resp, err
		}
		resp.Detected = &found
		return resp, nil
	case contracts.MailOpUnsubscribe:
		return resp, postUnsubscribe(ctx, op.Target)
	}
	session, err := r.openMail(ctx, op.Account)
	if err != nil {
		return resp, err
	}
	defer session.Close()
	switch op.Op {
	case contracts.MailOpOpen:
		return resp, nil
	case contracts.MailOpListFolders:
		resp.Folders, err = session.ListFolders(ctx)
	case contracts.MailOpFetchEnvelopes:
		resp.Info, resp.Envelopes, err = session.FetchEnvelopes(ctx, op.Folder)
	case contracts.MailOpFetchNewEnvelopes:
		resp.Info, resp.Envelopes, err = session.FetchNewEnvelopes(ctx, op.Folder, op.SinceUID)
	case contracts.MailOpFetchRaw:
		uids := op.UIDs
		if len(uids) == 0 && op.UID != 0 {
			uids = []uint32{op.UID}
		}
		resp.Raws, err = session.FetchRaw(ctx, op.Folder, uids)
	case contracts.MailOpSetFlags:
		err = session.SetFlags(ctx, op.Folder, op.UID, op.Add, op.Remove)
	case contracts.MailOpMove:
		err = session.MoveMessage(ctx, op.Folder, op.Folder2, op.UID, op.MessageID)
	case contracts.MailOpDelete:
		err = session.DeleteMessage(ctx, op.Folder, op.UID)
	case contracts.MailOpCreateFolder:
		err = session.CreateFolder(ctx, op.Name)
	case contracts.MailOpRenameFolder:
		err = session.RenameFolder(ctx, op.OldName, op.NewName)
	case contracts.MailOpDeleteFolder:
		err = session.DeleteFolder(ctx, op.Name)
	case contracts.MailOpAppend:
		err = session.Append(ctx, op.Folder, op.Raw, op.Flags)
	case contracts.MailOpDeleteByMessageID:
		err = session.DeleteByMessageID(ctx, op.Folder, op.MessageID)
	case contracts.MailOpSetKeywordsByMessageID:
		err = session.SetKeywordsByMessageID(ctx, op.Folder, op.MessageID, op.Add, op.Remove)
	case contracts.MailOpWatch:
		err = session.Watch(ctx, op.Folder)
	default:
		err = errors.New("sync: неизвестная почтовая операция " + string(op.Op))
	}
	return resp, err
}

// postUnsubscribe отправляет RFC 8058 One-Click POST. Проверка публичности
// ссылки и редиректов повторяется здесь, чтобы core не делал внешних запросов.
func postUnsubscribe(ctx context.Context, target string) error {
	if err := validatePublicURL(target); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader("List-Unsubscribe=One-Click"))
	if err != nil {
		return err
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
		return err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64*1024))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("сервер отписки вернул %d", response.StatusCode)
	}
	return nil
}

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
