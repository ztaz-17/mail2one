package security

import (
	"bytes"
	"fmt"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// SanitizeOptions настройки очистки HTML письма.
type SanitizeOptions struct {
	// AllowRemoteImages разрешает картинки с внешних адресов.
	AllowRemoteImages bool
	// AllowInlineImages разрешает встроенные картинки cid: и data: (они
	// приходят внутри письма и не требуют сети). Управляется тем же
	// переключателем «Загружать картинки», что и внешние.
	AllowInlineImages bool
	// RewriteCID переводит cid: на внутренний адрес вложения.
	RewriteCID func(cid string) string
	// RewriteImage переводит внешний URL картинки (img src, background) на
	// локальный прокси. Вызывается только при AllowRemoteImages.
	RewriteImage func(raw string) string
}

// SanitizeHTML оставляет только разрешённые теги, атрибуты и CSS-свойства.
// Всё активное (скрипты, формы, фреймы, обработчики событий) вырезается.
func SanitizeHTML(src string, opts SanitizeOptions) (string, error) {
	context := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(src), context)
	if err != nil {
		return "", fmt.Errorf("security: разбор html: %w", err)
	}
	var buf bytes.Buffer
	for _, node := range nodes {
		for _, clean := range cleanNode(node, opts) {
			if err := html.Render(&buf, clean); err != nil {
				return "", fmt.Errorf("security: рендер html: %w", err)
			}
		}
	}
	return buf.String(), nil
}

var dropTags = map[string]bool{
	"script": true, "style": true, "iframe": true, "frame": true, "frameset": true,
	"object": true, "embed": true, "applet": true, "form": true, "input": true,
	"textarea": true, "select": true, "option": true, "button": true, "link": true,
	"meta": true, "base": true, "title": true, "svg": true, "math": true, "video": true,
	"audio": true, "source": true, "track": true, "canvas": true, "template": true,
	"noscript": true, "head": true, "area": true, "param": true,
}

var allowedTags = map[string]bool{
	"a": true, "abbr": true, "address": true, "article": true, "aside": true, "b": true,
	"blockquote": true, "br": true, "caption": true, "center": true, "code": true,
	"col": true, "colgroup": true, "dd": true, "details": true, "div": true, "dl": true,
	"dt": true, "em": true, "figcaption": true, "figure": true, "font": true, "footer": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "header": true,
	"hr": true, "i": true, "img": true, "li": true, "main": true, "nav": true, "ol": true,
	"p": true, "pre": true, "s": true, "section": true, "small": true, "span": true,
	"strike": true, "strong": true, "sub": true, "summary": true, "sup": true, "table": true,
	"tbody": true, "td": true, "tfoot": true, "th": true, "thead": true, "tr": true,
	"u": true, "ul": true, "var": true, "wbr": true,
}

var allowedAttrs = map[string]bool{
	"title": true, "alt": true, "width": true, "height": true, "align": true, "valign": true,
	"colspan": true, "rowspan": true, "border": true, "cellpadding": true, "cellspacing": true,
	"bgcolor": true, "color": true, "face": true, "size": true, "class": true, "dir": true,
	"lang": true, "style": true, "href": true, "src": true, "background": true,
	"rel": true, "target": true, "datetime": true,
}

var allowedCSS = map[string]bool{
	"color": true, "background-color": true, "background": true,
	"font-family": true, "font-size": true, "font-weight": true, "font-style": true,
	"font-variant": true, "text-decoration": true, "text-align": true, "text-transform": true,
	"line-height": true, "letter-spacing": true, "white-space": true, "word-break": true,
	"overflow-wrap": true, "vertical-align": true, "display": true, "float": true, "clear": true,
	"border": true, "border-top": true, "border-right": true, "border-bottom": true,
	"border-left": true, "border-color": true, "border-style": true, "border-width": true,
	"border-radius": true, "width": true, "height": true, "max-width": true, "max-height": true,
	"min-width": true, "margin": true, "margin-top": true, "margin-right": true,
	"margin-bottom": true, "margin-left": true, "padding": true, "padding-top": true,
	"padding-right": true, "padding-bottom": true, "padding-left": true,
}

func cleanNode(n *html.Node, opts SanitizeOptions) []*html.Node {
	if n.Type == html.TextNode {
		return []*html.Node{n}
	}
	if n.Type != html.ElementNode {
		return nil
	}
	tag := strings.ToLower(n.Data)
	if dropTags[tag] {
		return nil
	}
	if tag == "img" && !cleanImage(n, opts) {
		return nil
	}
	cleanAttrs(n, tag, opts)

	// Чистим детей рекурсивно, отсоединяя их от узла.
	var cleaned []*html.Node
	for child := n.FirstChild; child != nil; {
		next := child.NextSibling
		n.RemoveChild(child)
		cleaned = append(cleaned, cleanNode(child, opts)...)
		child = next
	}
	for _, child := range cleaned {
		n.AppendChild(child)
	}
	if allowedTags[tag] {
		return []*html.Node{n}
	}
	// Неизвестный тег убираем, содержимое оставляем.
	var out []*html.Node
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		out = append(out, child)
	}
	for _, child := range out {
		n.RemoveChild(child)
	}
	return out
}

func cleanImage(n *html.Node, opts SanitizeOptions) bool {
	src := attrValue(n, "src")
	if src == "" {
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(src))
	if strings.HasPrefix(lower, "cid:") {
		if !opts.AllowInlineImages {
			return false
		}
		cid := strings.Trim(strings.TrimSpace(src[4:]), "<>")
		if opts.RewriteCID != nil && cid != "" {
			setAttr(n, "src", opts.RewriteCID(cid))
			removeAttr(n, "srcset")
			return true
		}
		return false
	}
	if strings.HasPrefix(lower, "data:image/") {
		if !opts.AllowInlineImages {
			return false
		}
		return strings.HasPrefix(lower, "data:image/png;base64,") ||
			strings.HasPrefix(lower, "data:image/jpeg;base64,") ||
			strings.HasPrefix(lower, "data:image/gif;base64,") ||
			strings.HasPrefix(lower, "data:image/webp;base64,")
	}
	if !opts.AllowRemoteImages || !isRemoteImageURL(lower) {
		return false
	}
	if opts.RewriteImage != nil {
		rewritten := opts.RewriteImage(strings.TrimSpace(src))
		if rewritten == "" {
			return false
		}
		setAttr(n, "src", rewritten)
	}
	return true
}

// isRemoteImageURL внешний http(s) или протокол-относительный URL картинки.
func isRemoteImageURL(lower string) bool {
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "//")
}

func cleanAttrs(n *html.Node, tag string, opts SanitizeOptions) {
	var kept []html.Attribute
	for _, a := range n.Attr {
		key := strings.ToLower(a.Key)
		if strings.HasPrefix(key, "on") {
			continue
		}
		if !allowedAttrs[key] {
			continue
		}
		value := a.Val
		switch key {
		case "style":
			value = sanitizeStyle(value)
			if value == "" {
				continue
			}
		case "href":
			if !safeURL(value, false) {
				continue
			}
		case "background":
			lower := strings.ToLower(strings.TrimSpace(value))
			if isRemoteImageURL(lower) {
				if !opts.AllowRemoteImages {
					continue
				}
				if opts.RewriteImage != nil {
					rewritten := opts.RewriteImage(strings.TrimSpace(value))
					if rewritten == "" {
						continue
					}
					value = rewritten
				}
			} else if !safeURL(value, true) {
				continue
			}
		case "src":
			if !safeURL(value, true) {
				continue
			}
		}
		kept = append(kept, html.Attribute{Key: key, Val: value})
	}
	n.Attr = kept
	if tag == "a" && attrValue(n, "href") != "" {
		setAttr(n, "rel", "noopener noreferrer")
		setAttr(n, "target", "_blank")
	}
}

func sanitizeStyle(style string) string {
	var out []string
	for _, decl := range strings.Split(style, ";") {
		decl = strings.TrimSpace(decl)
		if decl == "" {
			continue
		}
		name, value, ok := strings.Cut(decl, ":")
		if !ok {
			continue
		}
		name = strings.ToLower(strings.TrimSpace(name))
		value = strings.TrimSpace(value)
		if name == "" || value == "" || !allowedCSS[name] {
			continue
		}
		lower := strings.ToLower(value)
		if strings.Contains(lower, "url(") || strings.Contains(lower, "expression") ||
			strings.Contains(lower, "javascript:") || strings.Contains(lower, "import") ||
			strings.Contains(lower, "behavior") {
			continue
		}
		out = append(out, name+": "+value)
	}
	return strings.Join(out, "; ")
}

func safeURL(raw string, image bool) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "":
		return false
	case strings.HasPrefix(s, "http://"), strings.HasPrefix(s, "https://"):
		return true
	case strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//"):
		// Внутренние адреса, в том числе переписанные из cid:.
		return true
	case strings.HasPrefix(s, "mailto:"):
		return !image
	case strings.HasPrefix(s, "data:image/"):
		return image && (strings.HasPrefix(s, "data:image/png;base64,") ||
			strings.HasPrefix(s, "data:image/jpeg;base64,") ||
			strings.HasPrefix(s, "data:image/gif;base64,") ||
			strings.HasPrefix(s, "data:image/webp;base64,"))
	default:
		return false
	}
}

func attrValue(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func setAttr(n *html.Node, key, value string) {
	for i := range n.Attr {
		if strings.EqualFold(n.Attr[i].Key, key) {
			n.Attr[i].Val = value
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: value})
}

func removeAttr(n *html.Node, key string) {
	out := n.Attr[:0]
	for _, a := range n.Attr {
		if !strings.EqualFold(a.Key, key) {
			out = append(out, a)
		}
	}
	n.Attr = out
}
