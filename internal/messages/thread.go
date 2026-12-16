package messages

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	gem "github.com/emersion/go-message"
	"github.com/emersion/go-message/mail"
)

// ThreadHeaders заголовки, по которым строится дерево переписки.
// MessageID и ссылки уже нормализованы: без угловых скобок, в нижнем регистре.
type ThreadHeaders struct {
	MessageID  string
	InReplyTo  string
	References []string
	Subject    string
}

var threadIDRe = regexp.MustCompile(`<[^<>\s]+>`)

// NormalizeThreadID приводит Message-ID к виду для сравнения.
func NormalizeThreadID(value string) string {
	value = strings.TrimSpace(value)
	value = strings.Trim(value, "<>")
	value = strings.TrimSpace(value)
	return strings.ToLower(value)
}

func parseThreadIDList(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	matches := threadIDRe.FindAllString(value, -1)
	if len(matches) == 0 {
		// Некоторые клиенты пишут id без угловых скобок.
		matches = strings.Fields(value)
	}
	out := make([]string, 0, len(matches))
	seen := map[string]bool{}
	for _, match := range matches {
		id := NormalizeThreadID(match)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// ParseThreadHeaders читает только заголовки письма, не разбирая тело и
// вложения: нужно для дерева переписки без лишней работы на больших письмах.
func ParseThreadHeaders(raw []byte) (ThreadHeaders, error) {
	mr, err := mail.CreateReader(bytes.NewReader(sanitizeTransferEncoding(repairMultipartBoundaries(raw))))
	if err != nil && !gem.IsUnknownCharset(err) {
		return ThreadHeaders{}, fmt.Errorf("messages: заголовки треда: %w", err)
	}
	defer mr.Close()

	out := ThreadHeaders{}
	if value, terr := mr.Header.Text("Message-Id"); terr == nil {
		ids := parseThreadIDList(value)
		if len(ids) > 0 {
			out.MessageID = ids[0]
		}
	}
	if value, terr := mr.Header.Text("In-Reply-To"); terr == nil {
		ids := parseThreadIDList(value)
		if len(ids) > 0 {
			out.InReplyTo = ids[0]
		}
	}
	if value, terr := mr.Header.Text("References"); terr == nil {
		out.References = parseThreadIDList(value)
	}
	if subject, serr := mr.Header.Subject(); serr == nil {
		out.Subject = subject
	}
	return out, nil
}
