package core

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"mail2one/internal/messages"
	"mail2one/internal/platform/imageproxy"
	"mail2one/internal/security"
	"mail2one/internal/store"
)

// FolderView папка для дерева интерфейса.
type FolderView struct {
	ID           int64  `json:"id"`
	AccountID    int64  `json:"account_id"`
	AccountEmail string `json:"account_email"`
	Name         string `json:"name"`
	Role         string `json:"role"`
	Total        int    `json:"total"`
	Unread       int    `json:"unread"`
}

// MessageView письмо для списка.
type MessageView struct {
	ID         int64       `json:"id"`
	MessageID  string      `json:"message_id"`
	AccountID  int64       `json:"account_id"`
	FolderID   int64       `json:"folder_id"`
	UID        uint32      `json:"uid"`
	Subject    string      `json:"subject"`
	FromName   string      `json:"from_name"`
	FromAddr   string      `json:"from_addr"`
	To         string      `json:"to"`
	Date       time.Time   `json:"date"`
	Seen       bool        `json:"seen"`
	Flagged    bool        `json:"flagged"`
	HasAttach  bool        `json:"has_attach"`
	Snippet    string      `json:"snippet"`
	FolderName string      `json:"folder_name,omitempty"`
	FolderRole string      `json:"folder_role,omitempty"`
	Labels     []LabelView `json:"labels"`
}

// HeaderView заголовок письма.
type HeaderView struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// AttachmentView вложение для интерфейса.
type AttachmentView struct {
	Index       int    `json:"index"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	Inline      bool   `json:"inline"`
	Blocked     bool   `json:"blocked"`
	URL         string `json:"url"`
}

// remoteImageRe ищет внешние картинки: img src и background. По нему
// показывается кнопка «Показать картинки», если внешние картинки выключены.
var remoteImageRe = regexp.MustCompile(`(?i)(<img[^>]+src\s*=\s*["']?(?:https?:)?//|background\s*=\s*["']?(?:https?:)?//)`)

// MessageFull письмо целиком для панели чтения.
type MessageFull struct {
	MessageView
	Text          string           `json:"text"`
	HTML          string           `json:"html"`
	Headers       []HeaderView     `json:"headers"`
	Attachments   []AttachmentView `json:"attachments"`
	ImagesAllowed bool             `json:"images_allowed"`
	// HasRemote: в письме есть картинки (внешние или встроенные). Имя поля
	// оставлено для совместимости с фронтом; при выключенных картинках по
	// нему показывается кнопка «Показать картинки».
	HasRemote  bool   `json:"has_remote_images"`
	FolderRole string `json:"folder_role"`
}

// Folders отдаёт все папки всех ящиков.
func (s *Service) Folders(ctx context.Context) ([]FolderView, error) {
	accounts, err := s.st.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := []FolderView{}
	for _, a := range accounts {
		folders, err := s.st.ListFolders(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		for _, f := range folders {
			out = append(out, FolderView{
				ID: f.ID, AccountID: f.AccountID, AccountEmail: a.Email, Name: f.Name,
				Role: f.Role, Total: f.Total, Unread: f.Unread,
			})
		}
	}
	return out, nil
}

// Messages отдаёт страницу писем папки.
func (s *Service) Messages(ctx context.Context, folderID, beforeDate, beforeID int64, limit int) ([]MessageView, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if _, err := s.st.GetFolder(ctx, folderID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	list, err := s.st.ListMessages(ctx, folderID, beforeDate, beforeID, limit)
	if err != nil {
		return nil, err
	}
	return s.attachLabels(ctx, list)
}

// LabelMessages отдаёт письма с меткой из всех папок.
func (s *Service) LabelMessages(ctx context.Context, labelID, beforeDate, beforeID int64, limit int) ([]MessageView, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if _, err := s.st.GetLabel(ctx, labelID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	list, err := s.st.ListMessagesByLabel(ctx, labelID, beforeDate, beforeID, limit)
	if err != nil {
		return nil, err
	}
	return s.attachLabels(ctx, list)
}

// attachLabels превращает строки store в модели с метками.
func (s *Service) attachLabels(ctx context.Context, list []store.Message) ([]MessageView, error) {
	ids := make([]int64, 0, len(list))
	for _, m := range list {
		ids = append(ids, m.ID)
	}
	labels, err := s.st.LabelsForMessages(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]MessageView, 0, len(list))
	for _, m := range list {
		view := toMessageView(m)
		view.FolderName = m.FolderName
		for _, l := range labels[m.ID] {
			view.Labels = append(view.Labels, toLabelView(l))
		}
		if view.Labels == nil {
			view.Labels = []LabelView{}
		}
		out = append(out, view)
	}
	return out, nil
}

func toMessageView(m store.Message) MessageView {
	return MessageView{
		ID: m.ID, MessageID: m.MessageID, AccountID: m.AccountID, FolderID: m.FolderID, UID: m.UID,
		Subject: m.Subject, FromName: m.FromName, FromAddr: m.FromAddr, To: m.ToAddrs,
		Date: m.Date, Seen: m.Seen, Flagged: m.Flagged, HasAttach: m.HasAttach, Snippet: m.Snippet,
		FolderRole: m.FolderRole,
	}
}

// Message отдаёт письмо целиком с очищенным HTML.
func (s *Service) Message(ctx context.Context, id int64) (MessageFull, error) {
	return s.messageWithOptions(ctx, id, false, "")
}

// MessageWithImages отдаёт письмо с разрешёнными внешними картинками:
// ручная загрузка для Корзины и Спама (ADR-009).
func (s *Service) MessageWithImages(ctx context.Context, id int64) (MessageFull, error) {
	return s.messageWithOptions(ctx, id, true, "")
}

// ImageProxyKey ключ подписи ссылок локального прокси картинок.
func (s *Service) ImageProxyKey(ctx context.Context) ([]byte, error) {
	return s.st.GetImageProxyKey(ctx)
}

// MessageInContext отдаёт письмо с учётом общей папки, из которой его открыли:
// её настройка картинок может требовать загрузку по кнопке или разрешать
// сразу. Корзина и Спам всегда остаются ручными.
func (s *Service) MessageInContext(ctx context.Context, id int64, allowImages bool, virtualID string) (MessageFull, error) {
	return s.messageWithOptions(ctx, id, allowImages, virtualID)
}

func (s *Service) messageWithOptions(ctx context.Context, id int64, allowImages bool, virtualID string) (MessageFull, error) {
	m, err := s.st.GetMessage(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return MessageFull{}, ErrNotFound
		}
		return MessageFull{}, err
	}
	folder, err := s.st.GetFolder(ctx, m.FolderID)
	if err != nil {
		return MessageFull{}, err
	}
	raw, err := s.loadBody(ctx, id)
	if err != nil {
		return MessageFull{}, fmt.Errorf("core: тело письма %d: %w", id, err)
	}
	parsed, err := messages.Parse(raw)
	if err != nil {
		return MessageFull{}, err
	}
	// Внешние картинки: в общей папке решает её настройка, в обычной -
	// настройка ящика; ручная загрузка кнопкой работает всегда. Все внешние
	// картинки идут только через локальный подписанный прокси. Встроенные
	// cid:/data: картинки показываются всегда, потому что они уже в письме.
	account, err := s.st.GetAccount(ctx, m.AccountID)
	if err != nil {
		return MessageFull{}, err
	}
	// Две независимые настройки: у ящика (обычные папки) и у общей папки.
	// В общих папках действует их переключатель, включая Спам и Корзину;
	// ручная загрузка кнопкой разрешена всегда.
	imagesAllowed := allowImages
	if virtualID != "" {
		if rules, rerr := s.virtualRules(ctx, virtualID); rerr == nil {
			imagesAllowed = allowImages || rules.Images != "on_demand"
		} else {
			imagesAllowed = allowImages || account.AllowExternalImages
		}
	} else {
		imagesAllowed = allowImages || account.AllowExternalImages
	}

	// Внешние картинки идут только через локальный подписанный прокси.
	proxyKey, keyErr := s.st.GetImageProxyKey(ctx)
	if keyErr != nil {
		s.log.Error("ключ прокси картинок", "error", keyErr)
		imagesAllowed = false
	}
	rewriteImage := func(raw string) string {
		if len(proxyKey) == 0 {
			return ""
		}
		signed, serr := imageproxy.Sign(s.cfg.BasePath, proxyKey, raw)
		if serr != nil {
			s.log.Warn("ссылка прокси картинки", "error", serr)
			return ""
		}
		return signed
	}

	hasRemote := remoteImageRe.MatchString(parsed.HTML)
	htmlBody := ""
	if parsed.HTML != "" {
		htmlBody, err = security.SanitizeHTML(parsed.HTML, security.SanitizeOptions{
			AllowRemoteImages: imagesAllowed,
			RewriteImage:      rewriteImage,
			RewriteCID: func(cid string) string {
				return fmt.Sprintf("%s/api/v1/messages/%d/cid/%s", s.cfg.BasePrefix(), id, url.PathEscape(cid))
			},
		})
		if err != nil {
			s.log.Error("санитайзер письма", "message_id", id, "error", err)
			htmlBody = ""
		}
	}

	headers := make([]HeaderView, 0, len(parsed.Headers))
	for _, h := range parsed.Headers {
		headers = append(headers, HeaderView{Name: h.Name, Value: h.Value})
	}
	attachments := make([]AttachmentView, 0, len(parsed.Attachments))
	for _, a := range parsed.Attachments {
		attachments = append(attachments, AttachmentView{
			Index: a.Index, Filename: a.Filename, ContentType: a.ContentType, Size: a.Size,
			Inline: a.Inline, Blocked: DangerousAttachment(a.Filename),
			URL: fmt.Sprintf("%s/api/v1/messages/%d/attachments/%d", s.cfg.BasePrefix(), id, a.Index),
		})
	}

	messageLabels, err := s.st.MessageLabels(ctx, id)
	if err != nil {
		return MessageFull{}, err
	}
	labels := make([]LabelView, 0, len(messageLabels))
	for _, l := range messageLabels {
		labels = append(labels, toLabelView(l))
	}
	full := MessageFull{
		MessageView:   toMessageView(m),
		Text:          parsed.BodyForText(),
		HTML:          htmlBody,
		Headers:       headers,
		Attachments:   attachments,
		ImagesAllowed: imagesAllowed,
		HasRemote:     hasRemote,
		FolderRole:    folder.Role,
	}
	full.Labels = labels
	full.FolderName = folder.Name
	return full, nil
}

// ErrAttachmentBlocked опасный тип вложения заблокирован.
var ErrAttachmentBlocked = errors.New("core: опасный тип вложения заблокирован")

var dangerousAttachmentExt = map[string]bool{
	".exe": true, ".bat": true, ".cmd": true, ".com": true, ".scr": true,
	".pif": true, ".vbs": true, ".vbe": true, ".js": true, ".jse": true,
	".wsf": true, ".wsh": true, ".hta": true, ".ps1": true, ".psm1": true,
	".msi": true, ".msp": true, ".dll": true, ".jar": true, ".sh": true,
	".bash": true, ".cpl": true, ".lnk": true, ".reg": true, ".docm": true,
	".xlsm": true, ".pptm": true, ".dotm": true, ".xltm": true, ".potm": true,
}

// DangerousAttachment проверяет расширение вложения по списку опасных.
func DangerousAttachment(filename string) bool {
	ext := strings.ToLower(path.Ext(strings.TrimSpace(filename)))
	return dangerousAttachmentExt[ext]
}

// Attachment отдаёт вложение письма по индексу.
func (s *Service) Attachment(ctx context.Context, messageID int64, index int) (messages.Attachment, error) {
	raw, err := s.loadBody(ctx, messageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return messages.Attachment{}, ErrNotFound
		}
		return messages.Attachment{}, err
	}
	parsed, err := messages.Parse(raw)
	if err != nil {
		return messages.Attachment{}, err
	}
	for _, a := range parsed.Attachments {
		if a.Index == index {
			if DangerousAttachment(a.Filename) {
				return messages.Attachment{}, ErrAttachmentBlocked
			}
			return a, nil
		}
	}
	return messages.Attachment{}, ErrNotFound
}

// CIDAttachment отдаёт встроенную картинку по Content-ID.
func (s *Service) CIDAttachment(ctx context.Context, messageID int64, cid string) (messages.Attachment, error) {
	raw, err := s.loadBody(ctx, messageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return messages.Attachment{}, ErrNotFound
		}
		return messages.Attachment{}, err
	}
	parsed, err := messages.Parse(raw)
	if err != nil {
		return messages.Attachment{}, err
	}
	name := strings.Trim(cid, "<>")
	if idx, ok := parsed.CID[name]; ok {
		for _, a := range parsed.Attachments {
			if a.Index == idx {
				return a, nil
			}
		}
	}
	// Некоторые рассылки пишут cid:имя_файла, не задавая Content-ID. Если
	// вложение с таким именем есть, отдаём его: иначе картинка в письме 404.
	for _, a := range parsed.Attachments {
		if strings.EqualFold(strings.TrimSpace(a.Filename), name) {
			return a, nil
		}
	}
	return messages.Attachment{}, ErrNotFound
}

// MessageRaw отдаёт исходное письмо целиком для .eml.
func (s *Service) MessageRaw(ctx context.Context, id int64) ([]byte, error) {
	raw, err := s.loadBody(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return raw, nil
}

// MessageAttachmentsZip упаковывает все вложения письма в ZIP.
func (s *Service) MessageAttachmentsZip(ctx context.Context, id int64) ([]byte, error) {
	raw, err := s.MessageRaw(ctx, id)
	if err != nil {
		return nil, err
	}
	parsed, err := messages.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("core: разбор вложения: %w", err)
	}
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	used := make(map[string]bool)
	for index, attachment := range parsed.Attachments {
		if DangerousAttachment(attachment.Filename) {
			continue
		}
		name := strings.TrimSpace(path.Base(strings.ReplaceAll(attachment.Filename, "\\", "/")))
		if name == "" || name == "." || name == "/" {
			name = fmt.Sprintf("attachment-%d", index+1)
		}
		base := name
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		used[name] = true
		entry, err := writer.Create(name)
		if err != nil {
			return nil, fmt.Errorf("core: архив вложений: %w", err)
		}
		if _, err := entry.Write(attachment.Data); err != nil {
			return nil, fmt.Errorf("core: архив вложений: %w", err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("core: архив вложений: %w", err)
	}
	return buf.Bytes(), nil
}
