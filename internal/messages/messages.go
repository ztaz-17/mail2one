// Package messages читает и разбирает письма: заголовки, тело, вложения, .eml.
//
// Модуль только читает. Любое изменение письма идёт командой через ядро.
package messages

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	gem "github.com/emersion/go-message"
	"github.com/emersion/go-message/mail"

	// Подключает декодеры распространённых кодировок писем (windows-1251 и т.п.).
	_ "github.com/emersion/go-message/charset"
)

// Header один заголовок письма в исходном виде.
type Header struct {
	Name  string
	Value string
}

// Attachment вложение или встроенная картинка.
type Attachment struct {
	Index       int
	Filename    string
	ContentType string
	ContentID   string
	Size        int64
	Inline      bool
	Data        []byte
}

// Parsed разобранное письмо.
type Parsed struct {
	Headers     []Header
	Subject     string
	FromName    string
	FromAddr    string
	To          []string
	Cc          []string
	Date        time.Time
	Text        string
	HTML        string
	Attachments []Attachment
	// CID содержит соответствие Content-ID вложения и его индекса.
	CID map[string]int
}

// Parse разбирает сырое письмо целиком вместе с вложениями.
func Parse(raw []byte) (*Parsed, error) {
	mr, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("messages: разбор письма: %w", err)
	}
	defer mr.Close()

	out := &Parsed{CID: make(map[string]int)}
	out.Headers = readHeaders(mr.Header)
	out.Subject, _ = mr.Header.Subject()
	if list, err := mr.Header.AddressList("From"); err == nil && len(list) > 0 {
		out.FromName = list[0].Name
		out.FromAddr = list[0].Address
	}
	if list, err := mr.Header.AddressList("To"); err == nil {
		for _, a := range list {
			out.To = append(out.To, a.Address)
		}
	}
	if list, err := mr.Header.AddressList("Cc"); err == nil {
		for _, a := range list {
			out.Cc = append(out.Cc, a.Address)
		}
	}
	if d, err := mr.Header.Date(); err == nil {
		out.Date = d
	}

	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil && !gem.IsUnknownCharset(err) {
			return nil, fmt.Errorf("messages: часть письма: %w", err)
		}
		ctype := contentTypeOf(part.Header)
		body, rerr := io.ReadAll(part.Body)
		if rerr != nil {
			return nil, fmt.Errorf("messages: чтение части: %w", rerr)
		}
		switch h := part.Header.(type) {
		case *mail.InlineHeader:
			switch {
			case strings.HasPrefix(ctype, "text/plain") && out.Text == "":
				out.Text = normalizeText(string(body))
			case strings.HasPrefix(ctype, "text/html") && out.HTML == "":
				out.HTML = string(body)
			case strings.HasPrefix(ctype, "image/"):
				out.addAttachment(h, ctype, body, true)
			}
		case *mail.AttachmentHeader:
			out.addAttachment(h, ctype, body, false)
		}
	}
	return out, nil
}

// ParseForIndex быстро достаёт сниппет, полный текст для поиска и признак
// вложения, не держа содержимое вложений в памяти.
func ParseForIndex(raw []byte) (snippet string, bodyText string, hasAttach bool, err error) {
	mr, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return "", "", false, fmt.Errorf("messages: разбор письма: %w", err)
	}
	defer mr.Close()

	var text, htmlBody string
	for {
		part, rerr := mr.NextPart()
		if rerr == io.EOF {
			break
		}
		if rerr != nil && !gem.IsUnknownCharset(rerr) {
			return "", "", false, fmt.Errorf("messages: часть письма: %w", rerr)
		}
		ctype := contentTypeOf(part.Header)
		switch part.Header.(type) {
		case *mail.InlineHeader:
			switch {
			case strings.HasPrefix(ctype, "text/plain") && text == "":
				body, _ := io.ReadAll(part.Body)
				text = normalizeText(string(body))
			case strings.HasPrefix(ctype, "text/html") && htmlBody == "":
				body, _ := io.ReadAll(part.Body)
				htmlBody = string(body)
			default:
				if strings.HasPrefix(ctype, "image/") {
					hasAttach = true
				}
				_, _ = io.Copy(io.Discard, part.Body)
			}
		case *mail.AttachmentHeader:
			hasAttach = true
			_, _ = io.Copy(io.Discard, part.Body)
		}
	}
	full := text
	if strings.TrimSpace(full) == "" {
		full = stripTags(htmlBody)
	}
	return cut(collapseSpace(text), 200), cut(full, 200000), hasAttach, nil
}

func (p *Parsed) addAttachment(header interface {
	ContentType() (string, map[string]string, error)
	ContentDisposition() (string, map[string]string, error)
	Get(string) string
}, ctype string, data []byte, inline bool) {
	name := ""
	if _, params, err := header.ContentDisposition(); err == nil {
		name = params["filename"]
	}
	if name == "" {
		if _, params, err := header.ContentType(); err == nil {
			name = params["name"]
		}
	}
	cid := strings.Trim(strings.TrimSpace(header.Get("Content-Id")), "<>")
	att := Attachment{
		Index:       len(p.Attachments),
		Filename:    name,
		ContentType: ctype,
		ContentID:   cid,
		Size:        int64(len(data)),
		Inline:      inline && cid != "",
		Data:        data,
	}
	p.Attachments = append(p.Attachments, att)
	if cid != "" {
		p.CID[cid] = att.Index
	}
}

// Snippet короткая строка для списка писем.
func (p *Parsed) Snippet() string {
	src := p.Text
	if strings.TrimSpace(src) == "" {
		src = stripTags(p.HTML)
	}
	return cut(collapseSpace(src), 200)
}

// BodyForText отдаёт текст письма: сначала text/plain, иначе текст из HTML.
func (p *Parsed) BodyForText() string {
	if strings.TrimSpace(p.Text) != "" {
		return p.Text
	}
	return stripTags(p.HTML)
}

func contentTypeOf(h mail.PartHeader) string {
	switch hh := h.(type) {
	case *mail.InlineHeader:
		t, _, _ := hh.ContentType()
		return t
	case *mail.AttachmentHeader:
		t, _, _ := hh.ContentType()
		return t
	default:
		return ""
	}
}

func readHeaders(h mail.Header) []Header {
	var out []Header
	fields := h.Fields()
	for fields.Next() {
		out = append(out, Header{Name: fields.Key(), Value: fields.Value()})
	}
	return out
}

var tagRe = regexp.MustCompile(`(?s)<[^>]*>`)

func stripTags(s string) string {
	return tagRe.ReplaceAllString(s, " ")
}

var spaceRe = regexp.MustCompile(`\s+`)

func collapseSpace(s string) string {
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

func normalizeText(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

func cut(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}
