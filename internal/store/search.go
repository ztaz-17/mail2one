package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// IndexMessage обновляет полнотекстовый индекс письма.
func (s *Store) IndexMessage(ctx context.Context, messageID int64, subject, body, fromName, fromAddr string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM messages_fts WHERE message_id = ?", messageID); err != nil {
			return fmt.Errorf("store: индекс письма: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO messages_fts(message_id, subject, body, from_name, from_addr) VALUES(?, ?, ?, ?, ?)`,
			messageID, subject, body, fromName, fromAddr); err != nil {
			return fmt.Errorf("store: индекс письма: %w", err)
		}
		return nil
	})
}

// DeleteSearchIndex убирает письмо из индекса.
func (s *Store) DeleteSearchIndex(ctx context.Context, messageID int64) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM messages_fts WHERE message_id = ?", messageID); err != nil {
			return fmt.Errorf("store: удаление из индекса: %w", err)
		}
		return nil
	})
}

// ListMessagesWithBodies отдаёт id писем, у которых уже скачано тело.
func (s *Store) ListMessagesWithBodies(ctx context.Context) ([]int64, error) {
	rows, err := s.read.QueryContext(ctx, `
SELECT m.id FROM messages m JOIN bodies b ON b.message_id = m.id ORDER BY m.id`)
	if err != nil {
		return nil, fmt.Errorf("store: письма с телом: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ResetSearchIndex очищает полнотекстовый индекс перед переиндексацией.
func (s *Store) ResetSearchIndex(ctx context.Context) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM messages_fts"); err != nil {
			return fmt.Errorf("store: очистка индекса: %w", err)
		}
		return nil
	})
}

// UpdateSnippet обновляет сниппет и признак вложения без повторного чтения тела.
func (s *Store) UpdateSnippet(ctx context.Context, messageID int64, snippet string, hasAttach bool) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			"UPDATE messages SET snippet = ?, has_attach = ? WHERE id = ?",
			snippet, boolInt(hasAttach), messageID); err != nil {
			return fmt.Errorf("store: сниппет: %w", err)
		}
		return nil
	})
}

// ListMessagesWithoutSearch отдаёт письма, которых нет в индексе.
func (s *Store) ListMessagesWithoutSearch(ctx context.Context, limit int) ([]Message, error) {
	rows, err := s.read.QueryContext(ctx, `
SELECT m.id
FROM messages m
JOIN bodies b ON b.message_id = m.id
LEFT JOIN messages_fts f ON CAST(f.message_id AS INTEGER) = m.id
WHERE f.message_id IS NULL
ORDER BY m.id LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: письма без индекса: %w", err)
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID); err != nil {
			return nil, fmt.Errorf("store: письмо без индекса: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SearchMessages ищет письма по индексу FTS5.
func (s *Store) SearchMessages(ctx context.Context, query string, limit int) ([]Message, error) {
	return s.SearchMessagesFiltered(ctx, query, 0, limit)
}

// SearchScope ограничивает поиск текущим разделом: папкой, меткой или
// условиями общей папки. Пустой scope ищет по всем письмам.
type SearchScope struct {
	FolderID int64
	LabelID  int64
	Virtual  *VirtualRules
}

// SearchMessagesFiltered ищет письма с операторами from:, to:, subject:,
// in:, is:, has:, before:, after:. folderID ограничивает поиск одной папкой.
func (s *Store) SearchMessagesFiltered(ctx context.Context, query string, folderID int64, limit int) ([]Message, error) {
	return s.SearchMessagesScoped(ctx, query, SearchScope{FolderID: folderID}, limit)
}

// SearchMessagesScoped ищет письма в пределах открытого раздела. Условия
// раздела добавляются к операторам запроса, поэтому поиск в «Все входящие»
// не показывает письма из Корзины, Спама и других папок.
func (s *Store) SearchMessagesScoped(ctx context.Context, query string, scope SearchScope, limit int) ([]Message, error) {
	fts, where, args := parseSearchQuery(query, scope.FolderID)
	if scope.LabelID > 0 {
		where = append(where, "EXISTS (SELECT 1 FROM message_labels ml WHERE ml.message_id = m.id AND ml.label_id = ?)")
		args = append(args, scope.LabelID)
	}
	if scope.Virtual != nil {
		conditions, virtualArgs := virtualConditions(*scope.Virtual)
		where = append(where, conditions...)
		args = append(args, virtualArgs...)
	}
	if fts == "" && len(where) == 0 {
		return nil, nil
	}
	sqlQuery := messageListSelect
	order := " ORDER BY m.msg_date DESC, m.id DESC"
	if fts != "" {
		sqlQuery += `
JOIN (SELECT CAST(message_id AS INTEGER) AS id, rank FROM messages_fts WHERE messages_fts MATCH ?) ft
	ON ft.id = m.id`
		args = append([]any{fts}, args...)
		// В списке поиск остаётся хронологическим, как обычный список писем.
		// rank FTS5 нужен только для фильтрации совпадений; порядок по дате.
		order = " ORDER BY m.msg_date DESC, m.id DESC"
	}
	if len(where) > 0 {
		sqlQuery += " WHERE " + strings.Join(where, " AND ")
	}
	sqlQuery += order + " LIMIT ?"
	args = append(args, limit)
	return s.queryMessages(ctx, sqlQuery, args...)
}

// parseSearchQuery раскладывает строку на FTS-часть и SQL-фильтры.
func parseSearchQuery(query string, folderID int64) (string, []string, []any) {
	var ftsParts []string
	var where []string
	var args []any
	if folderID > 0 {
		where = append(where, "m.folder_id = ?")
		args = append(args, folderID)
	}
	for _, token := range splitSearchTokens(query) {
		key, value, ok := strings.Cut(token, ":")
		if !ok || value == "" {
			if term := ftsDefaultTerm(token); term != "" {
				ftsParts = append(ftsParts, term)
			}
			continue
		}
		key = strings.ToLower(key)
		switch key {
		case "from":
			if term := ftsColumnsTerm([]string{"from_addr", "from_name"}, value); term != "" {
				ftsParts = append(ftsParts, term)
			}
		case "to":
			where = append(where, "m.to_addrs LIKE ? ESCAPE '\\'")
			args = append(args, "%"+escapeLike(value)+"%")
		case "subject":
			if term := ftsColumnsTerm([]string{"subject"}, value); term != "" {
				ftsParts = append(ftsParts, term)
			}
		case "body", "text":
			if term := ftsColumnsTerm([]string{"body"}, value); term != "" {
				ftsParts = append(ftsParts, term)
			}
		case "in":
			where = append(where, "(f.name LIKE ? ESCAPE '\\' OR f.role = ?)")
			args = append(args, "%"+escapeLike(value)+"%", strings.ToLower(value))
		case "is":
			switch strings.ToLower(value) {
			case "unread":
				where = append(where, "m.seen = 0")
			case "read", "seen":
				where = append(where, "m.seen = 1")
			case "flagged", "starred":
				where = append(where, "m.flagged = 1")
			case "unflagged":
				where = append(where, "m.flagged = 0")
			default:
				if term := ftsDefaultTerm(token); term != "" {
					ftsParts = append(ftsParts, term)
				}
			}
		case "has":
			if strings.ToLower(value) == "attachment" || strings.ToLower(value) == "attach" {
				where = append(where, "m.has_attach = 1")
			} else if term := ftsDefaultTerm(token); term != "" {
				ftsParts = append(ftsParts, term)
			}
		case "before", "after":
			date, err := time.Parse("2006-01-02", value)
			if err != nil {
				if term := ftsDefaultTerm(token); term != "" {
					ftsParts = append(ftsParts, term)
				}
				continue
			}
			if key == "before" {
				where = append(where, "m.msg_date < ?")
			} else {
				where = append(where, "m.msg_date >= ?")
			}
			args = append(args, date.Unix())
		default:
			if term := ftsDefaultTerm(token); term != "" {
				ftsParts = append(ftsParts, term)
			}
		}
	}
	return strings.Join(ftsParts, " AND "), where, args
}

var russianEndings = []string{
	"ами", "ями", "ого", "его", "ому", "ему", "ыми", "ими", "ость", "ости",
	"ая", "яя", "ое", "ее", "ые", "ие", "ый", "ий", "ой", "ей", "ую", "юю",
	"ом", "ем", "ам", "ям", "ах", "ях", "ов", "ев", "а", "я", "о", "е", "ы",
	"и", "у", "ю", "ь",
}

// ftsColumnsTerm строит запрос по словам в указанных колонках: каждое слово
// ищется как префикс с учётом частых русских окончаний и вариантов е/ё.
func ftsColumnsTerm(columns []string, value string) string {
	words := strings.Fields(value)
	if len(words) == 0 {
		return ""
	}
	parts := make([]string, 0, len(words))
	for _, word := range words {
		variants := ftsWordVariants(word)
		if len(variants) == 0 {
			continue
		}
		alternatives := make([]string, 0, len(variants))
		for _, variant := range variants {
			cols := make([]string, 0, len(columns))
			for _, column := range columns {
				cols = append(cols, column+":"+variant)
			}
			alternatives = append(alternatives, "("+strings.Join(cols, " OR ")+")")
		}
		parts = append(parts, "("+strings.Join(alternatives, " OR ")+")")
	}
	return strings.Join(parts, " AND ")
}

// ftsDefaultTerm — строгий свободный поиск: отправитель и тема. Тело письма
// ищется только явным оператором body:. Так «face» находит письма от
// Facebook, а не любое упоминание слова в рассылках и подписях.
func ftsDefaultTerm(value string) string {
	return ftsColumnsTerm([]string{"from_addr", "from_name", "subject"}, value)
}

func ftsWordForms(word string) string {
	variants := ftsWordVariants(word)
	if len(variants) == 0 {
		return ""
	}
	if len(variants) == 1 {
		return variants[0]
	}
	return "(" + strings.Join(variants, " OR ") + ")"
}

func ftsWordVariants(word string) []string {
	lower := strings.ToLower(strings.TrimSpace(word))
	if lower == "" {
		return nil
	}
	stems := map[string]bool{lower: true}
	if stem := stemRussian(lower); stem != "" && stem != lower {
		stems[stem] = true
	}
	variants := make(map[string]bool, len(stems)*3)
	for stem := range stems {
		variants[stem] = true
		variant := strings.ReplaceAll(stem, "ё", "е")
		if variant != "" {
			variants[variant] = true
		}
		variant = strings.ReplaceAll(stem, "е", "ё")
		if variant != "" {
			variants[variant] = true
		}
	}
	list := make([]string, 0, len(variants))
	for variant := range variants {
		list = append(list, ftsQuote(variant)+"*")
	}
	sort.Strings(list)
	return list
}

func stemRussian(word string) string {
	runes := []rune(word)
	for _, ending := range russianEndings {
		endRunes := []rune(ending)
		if len(runes)-len(endRunes) >= 3 && strings.HasSuffix(word, ending) {
			return string(runes[:len(runes)-len(endRunes)])
		}
	}
	return word
}

// ftsQuote оформляет значение как фразу FTS5.
func ftsQuote(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

// splitSearchTokens делит строку по пробелам, сохраняя значения в кавычках.
func splitSearchTokens(query string) []string {
	var out []string
	var current strings.Builder
	quoted := false
	for _, r := range query {
		switch {
		case r == '"':
			quoted = !quoted
		case (r == ' ' || r == '\t' || r == '\n') && !quoted:
			if current.Len() > 0 {
				out = append(out, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		out = append(out, current.String())
	}
	return out
}

func escapeLike(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `%`, `\%`)
	value = strings.ReplaceAll(value, `_`, `\_`)
	return value
}

// sanitizeSearchQuery превращает пользовательскую строку в безопасный запрос FTS5:
// каждый термин в кавычках, между ними AND. Так спецсимволы не ломают синтаксис.
func sanitizeSearchQuery(query string) string {
	fields := strings.Fields(query)
	if len(fields) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.ReplaceAll(field, `"`, `""`)
		parts = append(parts, `"`+field+`"`)
	}
	return strings.Join(parts, " AND ")
}

var _ = errors.Is
