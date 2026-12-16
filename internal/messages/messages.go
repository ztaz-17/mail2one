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
	"golang.org/x/net/html"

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
	mr, err := mail.CreateReader(bytes.NewReader(sanitizeTransferEncoding(repairMultipartBoundaries(raw))))
	// Неизвестная кодировка текста не должна мешать открыть письмо: go-message
	// возвращает рабочий Reader вместе с такой ошибкой.
	if err != nil && !gem.IsUnknownCharset(err) {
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
				out.Text = cleanText(string(body))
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

// snippetLimit — запас текста для превью в списке. Обрезка по ширине строки
// делается в CSS (ellipsis), а не по количеству символов; этого запаса хватает
// даже для очень широкого списка.
const snippetLimit = 1000

// ParseForIndex быстро достаёт сниппет, полный текст для поиска и признак
// вложения, не держа содержимое вложений в памяти.
func ParseForIndex(raw []byte) (snippet string, bodyText string, hasAttach bool, err error) {
	mr, err := mail.CreateReader(bytes.NewReader(sanitizeTransferEncoding(repairMultipartBoundaries(raw))))
	if err != nil && !gem.IsUnknownCharset(err) {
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
				text = cleanText(string(body))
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
	plain := cleanText(text)
	htmlText := htmlToText(htmlBody)
	if !usablePlain(plain) {
		plain = ""
	}
	snippetSrc := plain
	if snippetSrc == "" {
		snippetSrc = htmlText
	}
	full := plain
	if htmlText != "" {
		if full != "" {
			full += "\n" + htmlText
		} else {
			full = htmlText
		}
	}
	return cut(collapseSpace(snippetSrc), snippetLimit), cut(full, 200000), hasAttach, nil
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

// Snippet короткая строка для списка писем. Если text/plain пустой или
// состоит из пустых строк, берём читаемый текст HTML, а не теги и CSS.
func (p *Parsed) Snippet() string {
	src := cleanText(p.Text)
	if !usablePlain(src) {
		src = htmlToText(p.HTML)
	}
	return cut(collapseSpace(src), 200)
}

// BodyForText отдаёт текст письма: сначала text/plain, иначе читаемый текст
// из HTML. Пустые строки по краям убираются, лишние пустые строки схлопываются.
func (p *Parsed) BodyForText() string {
	if text := cleanText(p.Text); usablePlain(text) {
		return text
	}
	return htmlToText(p.HTML)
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

var spaceRe = regexp.MustCompile(`\s+`)

func collapseSpace(s string) string {
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

// cleanText убирает пустые строки по краям, схлопывает подряд идущие пустые
// строки и хвостовые пробелы. Письма часто приходят с десятком пустых строк в
// начале, из-за чего сниппет и текст выглядели пустыми.
func cleanText(s string) string {
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	for _, invisible := range []string{"\u200b", "\u200c", "\u200d", "\u200e", "\u200f", "\u2060", "\ufeff"} {
		s = strings.ReplaceAll(s, invisible, "")
	}
	s = strings.ReplaceAll(s, "\u00a0", " ")
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			continue
		}
		out = append(out, line)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

// usablePlain отбраковывает text/plain, в который отправитель вставил
// HTML/CSS (например, @font-face). Такой текст не показываем в сниппете и не
// индексируем: иначе поиск находит «face» в каждом письме с веб-шрифтами.
func usablePlain(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false
	}
	lower := strings.ToLower(trimmed)
	for _, marker := range []string{"@font-face", "@media", "<style", "<html", "<body", "<div", "<table", "font-family:"} {
		if strings.Contains(lower, marker) {
			return false
		}
	}
	return true
}

var htmlSkipTags = map[string]bool{
	"style": true, "script": true, "head": true, "title": true, "noscript": true,
	"template": true, "svg": true, "math": true, "iframe": true, "object": true,
}

var htmlBlockTags = map[string]bool{
	"p": true, "div": true, "section": true, "article": true, "header": true, "footer": true,
	"main": true, "nav": true, "aside": true, "blockquote": true, "pre": true, "li": true,
	"ul": true, "ol": true, "table": true, "tr": true, "h1": true, "h2": true, "h3": true,
	"h4": true, "h5": true, "h6": true, "hr": true, "details": true, "summary": true,
}

// htmlToText достаёт читаемый текст из HTML письма: без тегов, CSS, скриптов
// и служебных блоков, с сохранением границ абзацев. Нужен для поиска, сниппета
// и текстового режима, чтобы @font-face и разметка не попадали в индекс.
func htmlToText(src string) string {
	if strings.TrimSpace(src) == "" {
		return ""
	}
	tokenizer := html.NewTokenizer(strings.NewReader(src))
	var out strings.Builder
	skipDepth := 0
	for {
		tt := tokenizer.Next()
		if tt == html.ErrorToken {
			return cleanText(out.String())
		}
		switch tt {
		case html.TextToken:
			if skipDepth == 0 {
				out.Write(tokenizer.Text())
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := tokenizer.TagName()
			tag := string(name)
			if htmlSkipTags[tag] {
				if tt == html.StartTagToken {
					skipDepth++
				}
				continue
			}
			if skipDepth > 0 {
				continue
			}
			switch {
			case tag == "br":
				out.WriteByte('\n')
			case tag == "td" || tag == "th":
				out.WriteByte(' ')
			case htmlBlockTags[tag]:
				out.WriteByte('\n')
			}
		case html.EndTagToken:
			name, _ := tokenizer.TagName()
			tag := string(name)
			if htmlSkipTags[tag] {
				if skipDepth > 0 {
					skipDepth--
				}
				continue
			}
			if skipDepth == 0 && htmlBlockTags[tag] {
				out.WriteByte('\n')
			}
		}
	}
}

func cut(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}
