package messages

import (
	"bytes"
	"regexp"
	"strings"
)

var boundaryParam = regexp.MustCompile(`(?i)boundary\s*=\s*(?:"([^"]+)"|([^\s;]+))`)

// repairMultipartBoundaries чинит письма с битыми границами multipart.
// Спам иногда присылает закрывающую границу с мусором после «--»
// (------=_Part_987654321--FF) или обрывает письмо на открывающей границе,
// из-за чего строгий парсер возвращает ошибку и письмо не открывается.
// Здесь закрывающие границы приводятся к каноническому виду, а оборванный
// multipart закрывается, чтобы можно было прочитать все целые части.
func repairMultipartBoundaries(raw []byte) []byte {
	// Работаем только с верхнеуровневым multipart. Иначе текст письма со
	// словом boundary= в теле мог бы получить лишнюю закрывающую границу.
	top := topLevelBoundary(raw)
	if top == "" {
		return raw
	}

	type line struct {
		content []byte
		ending  []byte
	}
	lines := make([]line, 0, 64)
	for i := 0; i < len(raw); {
		start := i
		end := i
		for end < len(raw) && raw[end] != '\n' {
			end++
		}
		if end < len(raw) {
			end++
		}
		content := raw[start:end]
		ending := []byte(nil)
		if bytes.HasSuffix(content, []byte("\r\n")) {
			content = content[:len(content)-2]
			ending = []byte("\r\n")
		} else if bytes.HasSuffix(content, []byte("\n")) {
			content = content[:len(content)-1]
			ending = []byte("\n")
		}
		lines = append(lines, line{content: content, ending: ending})
		i = end
	}
	newline := []byte("\n")
	if bytes.Contains(raw, []byte("\r\n")) {
		newline = []byte("\r\n")
	}

	changed := false
	lastNonEmpty := -1
	lastKind := "" // "open" | "close" | "other"
	lastBoundary := ""
	topClosingSeen := false
	for idx := range lines {
		content := lines[idx].content
		if len(bytes.TrimSpace(content)) > 0 {
			lastNonEmpty = idx
			lastKind = "other"
			lastBoundary = ""
		}
		trimmed := bytes.TrimRight(content, " \t")
		prefix := []byte("--" + top)
		if bytes.HasPrefix(trimmed, prefix) {
			rest := string(trimmed[len(prefix):])
			switch {
			case strings.HasPrefix(rest, "--"):
				// Закрывающая граница: всё после «--» — мусор.
				canonical := append([]byte(nil), prefix...)
				canonical = append(canonical, '-', '-')
				if !bytes.Equal(content, canonical) {
					lines[idx].content = canonical
					changed = true
				}
				lastKind = "close"
				lastBoundary = top
				topClosingSeen = true
			case strings.TrimSpace(rest) == "":
				canonical := append([]byte(nil), prefix...)
				if !bytes.Equal(content, canonical) {
					lines[idx].content = canonical
					changed = true
				}
				lastKind = "open"
				lastBoundary = top
			}
		}
	}

	// Если письмо оборвалось на открывающей границе, превращаем последнюю
	// границу в закрывающую: пустую часть после неё всё равно не прочитать.
	if lastNonEmpty >= 0 && lastKind == "open" && lastBoundary != "" {
		lines[lastNonEmpty].content = []byte("--" + lastBoundary + "--")
		changed = true
		if lastBoundary == top {
			topClosingSeen = true
		}
		lastKind = "close"
	}

	// Убеждаемся, что верхнеуровневый multipart закрыт. Если закрывающая
	// граница уже была (например, дальше идёт epilogue), ничего не добавляем.
	if !topClosingSeen {
		// Закрываем после последней непустой строки, сохраняя переводы строк.
		insertAt := len(lines)
		if lastNonEmpty >= 0 {
			insertAt = lastNonEmpty + 1
		}
		if lastNonEmpty >= 0 && len(lines[lastNonEmpty].ending) == 0 {
			lines[lastNonEmpty].ending = newline
		}
		closing := line{content: []byte("--" + top + "--"), ending: newline}
		lines = append(lines, line{})
		copy(lines[insertAt+1:], lines[insertAt:])
		lines[insertAt] = closing
		changed = true
	}
	if !changed {
		return raw
	}
	var out bytes.Buffer
	for _, l := range lines {
		out.Write(l.content)
		out.Write(l.ending)
	}
	return out.Bytes()
}

// topLevelBoundary возвращает boundary из Content-Type в заголовках письма.
// Вложенные boundary намеренно не собираем: для починки верхнеуровневого
// multipart достаточно его собственной границы.
func topLevelBoundary(raw []byte) string {
	headerEnd := len(raw)
	if idx := bytes.Index(raw, []byte("\r\n\r\n")); idx >= 0 {
		headerEnd = idx
	} else if idx := bytes.Index(raw, []byte("\n\n")); idx >= 0 {
		headerEnd = idx
	}
	header := raw[:headerEnd]
	lines := bytes.Split(header, []byte("\n"))
	for i := 0; i < len(lines); i++ {
		line := bytes.TrimSuffix(lines[i], []byte("\r"))
		colon := bytes.IndexByte(line, ':')
		if colon <= 0 || !strings.EqualFold(strings.TrimSpace(string(line[:colon])), "Content-Type") {
			continue
		}
		value := append([]byte(nil), line[colon+1:]...)
		for i+1 < len(lines) {
			next := bytes.TrimSuffix(lines[i+1], []byte("\r"))
			if len(next) == 0 || (next[0] != ' ' && next[0] != '\t') {
				break
			}
			value = append(value, ' ')
			value = append(value, bytes.TrimSpace(next)...)
			i++
		}
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(string(value))), "multipart/") {
			return ""
		}
		m := boundaryParam.FindSubmatch(value)
		if m == nil {
			return ""
		}
		if len(m[1]) > 0 {
			return string(m[1])
		}
		return string(m[2])
	}
	return ""
}
