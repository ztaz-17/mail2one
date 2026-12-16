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

// DeleteLabel снимает keyword с писем на сервере и удаляет метку локально.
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
	// Группируем письма по ящику и папке, чтобы не открывать сессию на каждое.
	type target struct {
		accountID int64
		folder    string
		uids      []uint32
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
	for accountID, folders := range byAccount {
		if s.labelsLocalOnly(ctx, accountID) {
			continue
		}
		session, err := s.openAccountSession(ctx, accountID)
		if err != nil {
			return err
		}
		localOnly := false
		for folderName, uids := range folders {
			for _, uid := range uids {
				if err := session.SetFlags(ctx, folderName, uid, nil, []string{label.Keyword}); err != nil {
					if errors.Is(err, contracts.ErrKeywordsUnsupported) {
						s.markLabelsLocalOnly(ctx, accountID)
						localOnly = true
						break
					}
					_ = session.Close()
					return err
				}
			}
			if localOnly {
				break
			}
		}
		if err := session.Close(); err != nil {
			return err
		}
	}
	if err := s.st.DeleteLabel(ctx, id); err != nil {
		return err
	}
	_ = s.addJournal(ctx, "action", 0, "Удалена метка "+label.Name, label.Keyword)
	return nil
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

// keywordIsLabel отличает пользовательскую метку от системных пометок
// и служебных keywords сервера вроде $Junk.
func keywordIsLabel(flag string) bool {
	if flag == "" {
		return false
	}
	if strings.HasPrefix(flag, "\\") || strings.HasPrefix(flag, "$") {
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

// setMessageServerFlags пишет пометки в сервер и в локальную копию.
func (s *Service) setMessageServerFlags(ctx context.Context, messageID int64, add, remove []string) error {
	message, err := s.st.GetMessage(ctx, messageID)
	if err != nil {
		return err
	}
	folder, err := s.st.GetFolder(ctx, message.FolderID)
	if err != nil {
		return err
	}
	session, err := s.openAccountSession(ctx, message.AccountID)
	if err != nil {
		return err
	}
	defer session.Close()
	if err := session.SetFlags(ctx, folder.Name, message.UID, add, remove); err != nil {
		return err
	}
	var seen, flagged *bool
	for _, flag := range add {
		switch flag {
		case "\\Seen":
			value := true
			seen = &value
		case "\\Flagged":
			value := true
			flagged = &value
		}
	}
	for _, flag := range remove {
		switch flag {
		case "\\Seen":
			value := false
			seen = &value
		case "\\Flagged":
			value := false
			flagged = &value
		}
	}
	if seen != nil || flagged != nil {
		if err := s.st.UpdateMessageFlags(ctx, messageID, seen, flagged); err != nil {
			return err
		}
		// Счётчики папки пересчитываем сразу, чтобы дерево обновилось без
		// ожидания полной синхронизации с IMAP.
		_ = s.st.RecalcFolderCounts(ctx, message.FolderID)
	}
	return nil
}

// SetMessageSeen ставит или снимает пометку прочитано.
func (s *Service) SetMessageSeen(ctx context.Context, messageID int64, seen bool) error {
	add, remove := flagOps("\\Seen", seen)
	if err := s.setMessageServerFlags(ctx, messageID, add, remove); err != nil {
		return err
	}
	action := "Снята пометка прочитано"
	if seen {
		action = "Письмо помечено прочитанным"
	}
	_ = s.addJournal(ctx, "action", 0, action, fmt.Sprintf("message_id=%d", messageID))
	return nil
}

// SetMessageFlagged ставит или снимает звёздочку.
func (s *Service) SetMessageFlagged(ctx context.Context, messageID int64, flagged bool) error {
	add, remove := flagOps("\\Flagged", flagged)
	if err := s.setMessageServerFlags(ctx, messageID, add, remove); err != nil {
		return err
	}
	action := "Снята звёздочка"
	if flagged {
		action = "Поставлена звёздочка"
	}
	_ = s.addJournal(ctx, "action", 0, action, fmt.Sprintf("message_id=%d", messageID))
	return nil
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

// AddMessageLabels вешает метки на письмо и пишет keywords на сервер.
// Если сервер не принимает keywords, метка сохраняется локально; синхронизация
// такого ящика локальные метки не затирает.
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
	localOnly := s.labelsLocalOnly(ctx, message.AccountID)
	if !localOnly {
		keywords := make([]string, 0, len(labels))
		for _, l := range labels {
			keywords = append(keywords, l.Keyword)
		}
		if err := s.setMessageServerFlags(ctx, messageID, keywords, nil); err != nil {
			if errors.Is(err, contracts.ErrKeywordsUnsupported) {
				s.markLabelsLocalOnly(ctx, message.AccountID)
				localOnly = true
			} else {
				return err
			}
		}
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
	for _, l := range labels {
		if !seen[l.ID] {
			ids = append(ids, l.ID)
		}
	}
	if err := s.st.SetMessageLabels(ctx, messageID, ids); err != nil {
		return err
	}
	detail := keywordList(labels)
	if localOnly {
		detail += " (локально)"
	}
	_ = s.addJournal(ctx, "action", 0, "Поставлены метки", detail)
	return nil
}

// RemoveMessageLabels снимает метки с письма и снимает keywords на сервере.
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
	localOnly := s.labelsLocalOnly(ctx, message.AccountID)
	if !localOnly {
		if err := s.setMessageServerFlags(ctx, messageID, nil, keywords); err != nil {
			if errors.Is(err, contracts.ErrKeywordsUnsupported) {
				s.markLabelsLocalOnly(ctx, message.AccountID)
				localOnly = true
			} else {
				return err
			}
		}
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
	if err := s.st.SetMessageLabels(ctx, messageID, ids); err != nil {
		return err
	}
	detail := keywordList(labels)
	if localOnly {
		detail += " (локально)"
	}
	_ = s.addJournal(ctx, "action", 0, "Сняты метки", detail)
	return nil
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
