package messages

import (
	"bytes"
	"strings"
)

// sanitizeTransferEncoding чинит письма с невалидным Content-Transfer-Encoding.
// Спам часто пишет туда произвольные токены («amazonses», случайные строки),
// хотя тело на самом деле обычный 8bit HTML. go-message на таком заголовке
// возвращает ошибку и письмо не открывается. Неизвестные значения заменяем на
// 8bit; корректные base64/quoted-printable/7bit/8bit/binary оставляем как есть.
// Заодно убираем комментарии и переносы внутри значения, которые парсер не
// понимает.
//
// Заголовок ищем только в начале строки (колонка 0). Продолжения других
// заголовков (например, DKIM-Signature h=...) могут содержать текст
// "Content-Transfer-Encoding:Content-Type;" и раньше принимались за настоящий
// заголовок: base64-письмо превращалось в 8bit и открывалось как есть.
func sanitizeTransferEncoding(raw []byte) []byte {
	var out bytes.Buffer
	changed := false
	for i := 0; i < len(raw); {
		lineStart := i
		lineEnd := len(raw)
		if nl := bytes.IndexByte(raw[i:], '\n'); nl >= 0 {
			lineEnd = i + nl + 1
		}
		line := raw[lineStart:lineEnd]
		content := bytes.TrimSuffix(line, []byte("\n"))
		content = bytes.TrimSuffix(content, []byte("\r"))
		if len(content) == 0 || content[0] == ' ' || content[0] == '\t' {
			// Продолжение заголовка или пустая строка: не заголовок.
			out.Write(line)
			i = lineEnd
			continue
		}
		colon := bytes.IndexByte(content, ':')
		if colon <= 0 || !strings.EqualFold(strings.TrimSpace(string(content[:colon])), "Content-Transfer-Encoding") {
			out.Write(line)
			i = lineEnd
			continue
		}

		// Собираем продолжения перенесённого заголовка.
		parts := [][]byte{content[colon+1:]}
		end := lineEnd
		for end < len(raw) {
			nextEnd := len(raw)
			if nl := bytes.IndexByte(raw[end:], '\n'); nl >= 0 {
				nextEnd = end + nl + 1
			}
			next := bytes.TrimSuffix(raw[end:nextEnd], []byte("\n"))
			next = bytes.TrimSuffix(next, []byte("\r"))
			if len(next) == 0 || (next[0] != ' ' && next[0] != '\t') {
				break
			}
			parts = append(parts, next)
			end = nextEnd
		}

		original := strings.TrimSpace(string(bytes.Join(parts, []byte(" "))))
		token, valid := canonicalTransferEncoding(original)
		normalized := strings.ToLower(original)
		// Валидный одиночный токен (в любом регистре) не трогаем. Всё
		// остальное: комментарии, мусор, случайные строки — переписываем.
		needsRewrite := !valid || token != normalized || strings.ContainsAny(original, " \t(")
		if !needsRewrite {
			out.Write(raw[lineStart:end])
		} else {
			changed = true
			ending := "\n"
			if bytes.HasSuffix(line, []byte("\r\n")) {
				ending = "\r\n"
			}
			out.WriteString("Content-Transfer-Encoding: ")
			out.WriteString(token)
			out.WriteString(ending)
		}
		i = end
	}
	if !changed {
		return raw
	}
	return out.Bytes()
}

// canonicalTransferEncoding возвращает значение, понятное go-message.
// Неизвестное значение считается 8bit: такие письма обычно и есть сырой
// текст/HTML без кодирования.
func canonicalTransferEncoding(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", true
	}
	token := value
	if idx := strings.IndexAny(token, " \t("); idx >= 0 {
		token = token[:idx]
	}
	token = strings.ToLower(token)
	switch token {
	case "quoted-printable", "base64", "7bit", "8bit", "binary":
		return token, true
	default:
		return "8bit", false
	}
}
