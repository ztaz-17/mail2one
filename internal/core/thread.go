package core

import (
	"context"
	"sort"
	"time"

	"mail2one/internal/messages"
	"mail2one/internal/store"
)

// ThreadNodeView узел дерева переписки: письмо и его ответы.
type ThreadNodeView struct {
	Message  MessageView      `json:"message"`
	Children []ThreadNodeView `json:"children"`
}

type threadMeta struct {
	msg     store.Message
	msgID   string
	inReply string
	refs    []string
	subject string
	date    time.Time
	hasRefs bool
}

// Thread собирает полное дерево переписки для письма: по Message-ID,
// References и In-Reply-To среди всех папок этого ящика. Для писем без
// заголовков-ссылок работает прежний фолбэк по теме письма.
func (s *Service) Thread(ctx context.Context, id int64) ([]ThreadNodeView, error) {
	current, err := s.st.GetMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	all, err := s.st.ListAccountMessages(ctx, current.AccountID)
	if err != nil {
		return nil, err
	}
	metas := make([]threadMeta, 0, len(all))
	for _, m := range all {
		meta := threadMeta{msg: m, msgID: messages.NormalizeThreadID(m.MessageID), subject: m.Subject, date: m.Date}
		if m.HasBody {
			if raw, berr := s.st.GetBody(ctx, m.ID); berr == nil {
				if hdr, herr := messages.ParseThreadHeaders(raw); herr == nil {
					if hdr.MessageID != "" {
						meta.msgID = hdr.MessageID
					}
					meta.inReply = hdr.InReplyTo
					meta.refs = hdr.References
					if meta.subject == "" {
						meta.subject = hdr.Subject
					}
				}
			}
		}
		metas = append(metas, meta)
	}

	currentMeta := -1
	for i := range metas {
		if metas[i].msg.ID == current.ID {
			currentMeta = i
			break
		}
	}
	if currentMeta < 0 {
		// Письмо могло исчезнуть между запросами; отдаём хотя бы его.
		return []ThreadNodeView{{Message: toMessageView(current), Children: []ThreadNodeView{}}}, nil
	}

	// Связная компонента по ссылкам: начинаем с текущего письма и его ссылок,
	// затем подтягиваем всех, кто ссылается на уже найденные id или на кого
	// ссылаются найденные.
	related := map[string]bool{}
	addRelated := func(value string) bool {
		value = messages.NormalizeThreadID(value)
		if value == "" || related[value] {
			return false
		}
		related[value] = true
		return true
	}
	root := &metas[currentMeta]
	addRelated(root.msgID)
	addRelated(root.inReply)
	for _, ref := range root.refs {
		addRelated(ref)
	}
	for changed := true; changed; {
		changed = false
		for i := range metas {
			m := &metas[i]
			connected := (m.msgID != "" && related[m.msgID]) || (m.inReply != "" && related[m.inReply])
			if !connected {
				for _, ref := range m.refs {
					if related[ref] {
						connected = true
						break
					}
				}
			}
			if !connected {
				continue
			}
			if addRelated(m.msgID) {
				changed = true
			}
			if addRelated(m.inReply) {
				changed = true
			}
			for _, ref := range m.refs {
				if addRelated(ref) {
					changed = true
				}
			}
		}
	}

	threadKey := normalizeThreadKey(root.subject)
	included := make([]*threadMeta, 0, len(metas))
	byID := make(map[int64]*threadMeta)
	for i := range metas {
		m := &metas[i]
		connected := (m.msgID != "" && related[m.msgID]) || (m.inReply != "" && related[m.inReply])
		if !connected {
			for _, ref := range m.refs {
				if related[ref] {
					connected = true
					break
				}
			}
		}
		// Фолбэк по теме: без ссылок, либо письмо ещё не скачано целиком.
		bySubject := threadKey != "" && normalizeThreadKey(m.subject) == threadKey && (m.inReply == "" && len(m.refs) == 0)
		if m.msg.ID == current.ID || connected || bySubject {
			included = append(included, m)
			byID[m.msg.ID] = m
		}
	}
	if len(included) == 0 {
		included = append(included, root)
		byID[root.msg.ID] = root
	}

	// Родитель: In-Reply-To, затем последний из References, который есть в
	// найденной переписке. Циклы и ссылки на письма вне выбранного набора
	// ломаем: такие узлы становятся корнями.
	byMsgID := map[string][]int64{}
	for _, m := range included {
		if m.msgID != "" {
			byMsgID[m.msgID] = append(byMsgID[m.msgID], m.msg.ID)
		}
	}
	parent := map[int64]int64{}
	for _, m := range included {
		if candidate := firstIncluded(byMsgID, m.inReply, m.msg.ID); candidate != 0 {
			parent[m.msg.ID] = candidate
			continue
		}
		for i := len(m.refs) - 1; i >= 0; i-- {
			if candidate := firstIncluded(byMsgID, m.refs[i], m.msg.ID); candidate != 0 {
				parent[m.msg.ID] = candidate
				break
			}
		}
	}
	// Убираем циклы: если подъём по родителям возвращается к узлу, рвём связь.
	for _, m := range included {
		seen := map[int64]bool{m.msg.ID: true}
		for p := parent[m.msg.ID]; p != 0; {
			if seen[p] {
				delete(parent, m.msg.ID)
				break
			}
			seen[p] = true
			next := parent[p]
			if next == p {
				delete(parent, m.msg.ID)
				break
			}
			p = next
		}
	}

	children := map[int64][]*threadMeta{}
	roots := make([]*threadMeta, 0)
	for _, m := range included {
		if p := parent[m.msg.ID]; p != 0 {
			children[p] = append(children[p], m)
		} else {
			roots = append(roots, m)
		}
	}
	sortMetas := func(list []*threadMeta) {
		sort.SliceStable(list, func(i, j int) bool {
			if !list[i].date.Equal(list[j].date) {
				return list[i].date.Before(list[j].date)
			}
			return list[i].msg.ID < list[j].msg.ID
		})
	}
	sortMetas(roots)
	var build func(m *threadMeta, seen map[int64]bool) ThreadNodeView
	build = func(m *threadMeta, seen map[int64]bool) ThreadNodeView {
		node := ThreadNodeView{Message: toMessageView(m.msg), Children: []ThreadNodeView{}}
		node.Message.FolderName = m.msg.FolderName
		node.Message.Labels = []LabelView{}
		seen[m.msg.ID] = true
		list := children[m.msg.ID]
		sortMetas(list)
		for _, child := range list {
			if seen[child.msg.ID] {
				continue
			}
			node.Children = append(node.Children, build(child, seen))
		}
		return node
	}
	out := make([]ThreadNodeView, 0, len(roots))
	seen := map[int64]bool{}
	for _, r := range roots {
		if seen[r.msg.ID] {
			continue
		}
		out = append(out, build(r, seen))
	}
	// Если из-за цикла или ошибки кто-то не попал в корни, добавляем его,
	// чтобы письмо не пропало из дерева.
	for _, m := range included {
		if !seen[m.msg.ID] {
			out = append(out, ThreadNodeView{Message: toMessageView(m.msg), Children: []ThreadNodeView{}})
			seen[m.msg.ID] = true
		}
	}
	return out, nil
}

func firstIncluded(index map[string][]int64, msgID string, self int64) int64 {
	msgID = messages.NormalizeThreadID(msgID)
	if msgID == "" {
		return 0
	}
	for _, id := range index[msgID] {
		if id != self {
			return id
		}
	}
	return 0
}
