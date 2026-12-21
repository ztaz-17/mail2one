package core

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"unicode"

	"mail2one/internal/contracts"
	"mail2one/internal/store"
)

// Палитра цветов меток. Цвет живёт локально: в IMAP keywords цвета нет.
// Восемь пресетов общие с ящиками (colors.go), плюс можно задать свой #RRGGBB.
var labelPalette = presetKeys()

// ErrLabelExists метка с таким ключевым словом уже есть.
var ErrLabelExists = errors.New("core: метка уже есть")

// ErrInvalidLabel неверное отображаемое имя метки.
var ErrInvalidLabel = errors.New("core: неверные данные метки")

// LabelView метка для интерфейса.
type LabelView struct {
	ID        int64  `json:"id"`
	Keyword   string `json:"keyword"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	SystemKey string `json:"system_key,omitempty"`
	Count     int    `json:"count"`
	Unread    int    `json:"unread"`
}

// ErrSystemLabel системную метку удалить нельзя.
var ErrSystemLabel = errors.New("core: системную метку удалить нельзя")

func toLabelView(l store.Label) LabelView {
	return LabelView{ID: l.ID, Keyword: l.Keyword, Name: l.Name, Color: l.Color, SystemKey: l.SystemKey}
}

func validLabelColor(color string) bool {
	if isHexColor(color) {
		return true
	}
	for _, item := range labelPalette {
		if item == color {
			return true
		}
	}
	return false
}

// Labels отдаёт все метки.
func (s *Service) Labels(ctx context.Context) ([]LabelView, error) {
	list, err := s.st.ListLabels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]LabelView, 0, len(list))
	for _, l := range list {
		view := toLabelView(l)
		if total, unread, err := s.st.CountMessagesByLabel(ctx, l.ID); err == nil {
			view.Count = total
			view.Unread = unread
		}
		out = append(out, view)
	}
	return out, nil
}

// CreateLabel создаёт метку. Ключ IMAP задаёт пользователь (латиница), чтобы
// имя и ключ можно было менять независимо.
func (s *Service) CreateLabel(ctx context.Context, name, keyword, color string) (LabelView, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return LabelView{}, fmt.Errorf("%w: пустое имя", ErrInvalidLabel)
	}
	if len([]rune(name)) > 64 {
		return LabelView{}, fmt.Errorf("%w: слишком длинное имя", ErrInvalidLabel)
	}
	keyword = normalizeLabelKeyword(keyword)
	if !validLabelKeyword(keyword) {
		return LabelView{}, fmt.Errorf("%w: ключ IMAP — латиница, цифры, - и _, до 40 символов", ErrInvalidLabel)
	}
	if color == "" {
		color = "blue"
	}
	color = normalizeHexColor(color)
	if !validLabelColor(color) {
		return LabelView{}, fmt.Errorf("%w: неизвестный цвет", ErrInvalidLabel)
	}
	id, err := s.st.CreateLabel(ctx, keyword, name, color)
	if errors.Is(err, store.ErrAlreadyExists) {
		return LabelView{}, ErrLabelExists
	}
	if err != nil {
		return LabelView{}, err
	}
	_ = s.addJournal(ctx, "action", 0, "Создана метка "+name, keyword)
	return LabelView{ID: id, Keyword: keyword, Name: name, Color: color}, nil
}

// DeleteLabel удаляет метку локально и ставит снятие keywords в очередь sync.
// Синхронизация на это время откладывается, чтобы проход не вернул метку
// обратно из keywords на сервере.
func (s *Service) DeleteLabel(ctx context.Context, id int64) error {
	label, err := s.st.GetLabel(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	messages, err := s.st.ListMessagesByLabel(ctx, id, 0, 0, 100000)
	if err != nil {
		return err
	}
	byAccount := make(map[int64]map[string][]uint32)
	folderNames := make(map[int64]string)
	for _, message := range messages {
		name, ok := folderNames[message.FolderID]
		if !ok {
			folder, ferr := s.st.GetFolder(ctx, message.FolderID)
			if ferr != nil {
				return ferr
			}
			name = folder.Name
			folderNames[message.FolderID] = name
		}
		if byAccount[message.AccountID] == nil {
			byAccount[message.AccountID] = make(map[string][]uint32)
		}
		byAccount[message.AccountID][name] = append(byAccount[message.AccountID][name], message.UID)
	}
	return s.st.WithTx(ctx, func(tx context.Context) error {
		for accountID, folders := range byAccount {
			if s.labelsLocalOnly(tx, accountID) {
				continue
			}
			for folderName, uids := range folders {
				if err := s.enqueueAction(tx, accountID, contracts.ActionJob{
					Kind: contracts.ActionKeywords, Folder: folderName, UIDs: uids, Remove: []string{label.Keyword},
				}); err != nil {
					return err
				}
			}
		}
		if err := s.st.DeleteLabel(tx, id); err != nil {
			return err
		}
		if err := s.addJournal(tx, "action", 0, "Удалена метка "+label.Name, label.Keyword); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
}

// UpdateLabelName меняет только отображаемое имя; ключ IMAP (keyword)
// остаётся прежним, поэтому письма и метки на сервере не переписываются.
func (s *Service) UpdateLabelName(ctx context.Context, id int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("%w: пустое имя", ErrInvalidLabel)
	}
	if len([]rune(name)) > 64 {
		return fmt.Errorf("%w: слишком длинное", ErrInvalidLabel)
	}
	if err := s.st.UpdateLabelName(ctx, id, name); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

// UpdateLabelColor меняет цвет метки: пресет или свой #RRGGBB.
func (s *Service) UpdateLabelColor(ctx context.Context, id int64, color string) error {
	color = normalizeHexColor(color)
	if !validLabelColor(color) {
		return fmt.Errorf("core: неизвестный цвет метки")
	}
	return s.st.UpdateLabelColor(ctx, id, color)
}

// normalizeLabelKeyword приводит ключ IMAP к нижнему регистру и убирает
// пробелы по краям. Автогенерации нет: владелец задаёт английский ключ сам.
func normalizeLabelKeyword(keyword string) string {
	return strings.ToLower(strings.TrimSpace(keyword))
}

// validLabelKeyword разрешает латиницу, цифры, дефис и подчёркивание;
// первый символ — буква или цифра, длина до 40.
func validLabelKeyword(keyword string) bool {
	if len(keyword) == 0 || len(keyword) > 40 {
		return false
	}
	for i, r := range keyword {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || (i > 0 && (r == '-' || r == '_'))
		if !ok {
			return false
		}
	}
	return true
}

// isServiceKeyword — внутренние keywords почтового сервиса, которые не
// являются пользовательскими метками. Yandex через IMAP отдаёт, например,
// "encrypted" почти на всех письмах и "system_hamon" (внутренний признак
// ham/не-спам); другие служебные метки идут с префиксом system_. Показывать
// их в списке меток и импортировать в локальную базу не нужно.
func isServiceKeyword(flag string) bool {
	lower := strings.ToLower(strings.TrimSpace(flag))
	if lower == "" {
		return false
	}
	if lower == "encrypted" {
		return true
	}
	return strings.HasPrefix(lower, "system_")
}

// keywordIsLabel отличает пользовательскую метку от системных пометок
// и служебных keywords сервера вроде $Junk, encrypted, system_hamon.
func keywordIsLabel(flag string) bool {
	if flag == "" {
		return false
	}
	if strings.HasPrefix(flag, "\\") || strings.HasPrefix(flag, "$") {
		return false
	}
	if isServiceKeyword(flag) {
		return false
	}
	for _, r := range flag {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// labelKeywords выбирает из флагов письма пользовательские метки.
func labelKeywords(flags []string) []string {
	var out []string
	for _, flag := range flags {
		if keywordIsLabel(flag) {
			out = append(out, flag)
		}
	}
	return out
}

// cleanupServiceLabels удаляет из локальной базы метки, которые раньше
// импортировались из служебных keywords провайдера (encrypted, system_*).
// Сами keywords на сервере не трогаем: это внутренние пометки сервиса.
func (s *Service) cleanupServiceLabels(ctx context.Context) {
	if s.readOnly {
		return
	}
	labels, err := s.st.ListLabels(ctx)
	if err != nil {
		s.log.Warn("служебные метки: список", "error", err)
		return
	}
	for _, label := range labels {
		if !isServiceKeyword(label.Keyword) {
			continue
		}
		if err := s.st.DeleteLabel(ctx, label.ID); err != nil {
			s.log.Warn("служебные метки: удаление", "keyword", label.Keyword, "error", err)
			continue
		}
		s.log.Info("удалена служебная метка", "keyword", label.Keyword)
	}
}

// importedColor подбирает цвет для метки, пришедшей с сервера.
func importedColor(keyword string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(keyword))
	return labelPalette[int(h.Sum32())%len(labelPalette)]
}

// ensureLabels создаёт недостающие метки по keywords и возвращает их id.
// cache переживает один проход синхронизации.
func (s *Service) ensureLabels(ctx context.Context, keywords []string, cache map[string]int64) ([]int64, error) {
	out := make([]int64, 0, len(keywords))
	for _, keyword := range keywords {
		if id, ok := cache[keyword]; ok {
			out = append(out, id)
			continue
		}
		id, err := s.st.UpsertLabelByKeyword(ctx, keyword, keyword, importedColor(keyword))
		if err != nil {
			return nil, err
		}
		cache[keyword] = id
		out = append(out, id)
	}
	return out, nil
}

// openAccountSession открывает IMAP-сессию ящика для одного действия.
func (s *Service) openAccountSession(ctx context.Context, accountID int64) (MailSession, error) {
	cfg, err := s.AccountConfig(ctx, accountID)
	if err != nil {
		return nil, err
	}
	return s.dialer.Open(ctx, cfg)
}

// setMessageFlagsLocal сразу меняет локальную копию и ставит действие в
// очередь sync. Сервер догонит в фоне; HTTP-ответ не ждёт IMAP.
func (s *Service) setMessageFlagsLocal(ctx context.Context, messageID int64, seen, flagged *bool, add, remove []string) error {
	message, err := s.st.GetMessage(ctx, messageID)
	if err != nil {
		return err
	}
	folder, err := s.st.GetFolder(ctx, message.FolderID)
	if err != nil {
		return err
	}
	return s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.enqueueAction(tx, message.AccountID, contracts.ActionJob{
			Kind: contracts.ActionFlags, Folder: folder.Name, UID: message.UID, Add: add, Remove: remove,
		}); err != nil {
			return err
		}
		if seen != nil || flagged != nil {
			if err := s.st.UpdateMessageFlags(tx, messageID, seen, flagged); err != nil {
				return err
			}
			if err := s.st.RecalcFolderCounts(tx, message.FolderID); err != nil {
				return err
			}
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
}

// SetMessageSeen ставит или снимает пометку прочитано.
func (s *Service) SetMessageSeen(ctx context.Context, messageID int64, seen bool) error {
	add, remove := flagOps("\\Seen", seen)
	value := seen
	return s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.setMessageFlagsLocal(tx, messageID, &value, nil, add, remove); err != nil {
			return err
		}
		action := "Снята пометка прочитано"
		if seen {
			action = "Письмо помечено прочитанным"
		}
		return s.addJournal(tx, "action", 0, action, fmt.Sprintf("message_id=%d", messageID))
	})
}

// SetMessageFlagged ставит или снимает звёздочку.
func (s *Service) SetMessageFlagged(ctx context.Context, messageID int64, flagged bool) error {
	add, remove := flagOps("\\Flagged", flagged)
	value := flagged
	return s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.setMessageFlagsLocal(tx, messageID, nil, &value, add, remove); err != nil {
			return err
		}
		action := "Снята звёздочка"
		if flagged {
			action = "Поставлена звёздочка"
		}
		return s.addJournal(tx, "action", 0, action, fmt.Sprintf("message_id=%d", messageID))
	})
}

func flagOps(flag string, value bool) (add, remove []string) {
	if value {
		return []string{flag}, nil
	}
	return nil, []string{flag}
}

const labelsLocalMetaPrefix = "labels.local."

// labelsLocalOnly сообщает, что сервер этого ящика не принимает
// пользовательские keywords и метки ящика живут только в локальной базе.
func (s *Service) labelsLocalOnly(ctx context.Context, accountID int64) bool {
	value, ok, err := s.st.GetMeta(ctx, fmt.Sprintf("%s%d", labelsLocalMetaPrefix, accountID))
	return err == nil && ok && value == "1"
}

func (s *Service) markLabelsLocalOnly(ctx context.Context, accountID int64) {
	if err := s.st.SetMeta(ctx, fmt.Sprintf("%s%d", labelsLocalMetaPrefix, accountID), "1"); err != nil {
		s.log.Warn("метки ящика локальные", "account_id", accountID, "error", err)
	}
}

// AddMessageLabels вешает метки на письмо локально и ставит keywords в
// очередь sync. Если сервер не принимает keywords, метка всё равно остаётся
// локально, а sync-воркер пометит ящик как локальный.
func (s *Service) AddMessageLabels(ctx context.Context, messageID int64, labelIDs []int64) error {
	if len(labelIDs) == 0 {
		return nil
	}
	labels, err := s.labelsByIDs(ctx, labelIDs)
	if err != nil {
		return err
	}
	message, err := s.st.GetMessage(ctx, messageID)
	if err != nil {
		return err
	}
	current, err := s.st.MessageLabels(ctx, messageID)
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(current)+len(labels))
	seen := make(map[int64]bool, len(current))
	for _, l := range current {
		ids = append(ids, l.ID)
		seen[l.ID] = true
	}
	keywords := make([]string, 0, len(labels))
	for _, l := range labels {
		keywords = append(keywords, l.Keyword)
		if !seen[l.ID] {
			ids = append(ids, l.ID)
		}
	}
	return s.st.WithTx(ctx, func(tx context.Context) error {
		if !s.labelsLocalOnly(tx, message.AccountID) {
			folder, ferr := s.st.GetFolder(tx, message.FolderID)
			if ferr == nil {
				if err := s.enqueueAction(tx, message.AccountID, contracts.ActionJob{
					Kind: contracts.ActionKeywords, Folder: folder.Name, UID: message.UID, Add: keywords,
				}); err != nil {
					return err
				}
			}
		}
		if err := s.st.SetMessageLabels(tx, messageID, ids); err != nil {
			return err
		}
		if err := s.addJournal(tx, "action", 0, "Поставлены метки", keywordList(labels)); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
}

// RemoveMessageLabels снимает метки с письма локально и ставит снятие
// keywords в очередь sync.
func (s *Service) RemoveMessageLabels(ctx context.Context, messageID int64, labelIDs []int64) error {
	if len(labelIDs) == 0 {
		return nil
	}
	labels, err := s.labelsByIDs(ctx, labelIDs)
	if err != nil {
		return err
	}
	message, err := s.st.GetMessage(ctx, messageID)
	if err != nil {
		return err
	}
	keywords := make([]string, 0, len(labels))
	remove := make(map[int64]bool, len(labels))
	for _, l := range labels {
		keywords = append(keywords, l.Keyword)
		remove[l.ID] = true
	}
	current, err := s.st.MessageLabels(ctx, messageID)
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(current))
	for _, l := range current {
		if !remove[l.ID] {
			ids = append(ids, l.ID)
		}
	}
	return s.st.WithTx(ctx, func(tx context.Context) error {
		if !s.labelsLocalOnly(tx, message.AccountID) {
			folder, ferr := s.st.GetFolder(tx, message.FolderID)
			if ferr == nil {
				if err := s.enqueueAction(tx, message.AccountID, contracts.ActionJob{
					Kind: contracts.ActionKeywords, Folder: folder.Name, UID: message.UID, Remove: keywords,
				}); err != nil {
					return err
				}
			}
		}
		if err := s.st.SetMessageLabels(tx, messageID, ids); err != nil {
			return err
		}
		if err := s.addJournal(tx, "action", 0, "Сняты метки", keywordList(labels)); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
}

func (s *Service) labelsByIDs(ctx context.Context, ids []int64) ([]store.Label, error) {
	out := make([]store.Label, 0, len(ids))
	for _, id := range ids {
		label, err := s.st.GetLabel(ctx, id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, ErrNotFound
			}
			return nil, err
		}
		out = append(out, label)
	}
	return out, nil
}

func keywordList(labels []store.Label) string {
	parts := make([]string, 0, len(labels))
	for _, l := range labels {
		parts = append(parts, l.Keyword)
	}
	return strings.Join(parts, ", ")
}
