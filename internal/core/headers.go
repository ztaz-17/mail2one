package core

import (
	"context"
	"mime"
	"strings"

	"github.com/emersion/go-message/charset"
)

const (
	metaHeadersDecodeVersion = "headers_decode_version"
	headersDecodeVersion     = "2"
)

var headerWordDecoder = &mime.WordDecoder{CharsetReader: charset.Reader}

// decodeHeaderWords раскрывает MIME encoded-word (RFC 2047), включая
// KOI8-R/windows-1251 и соседние encoded-word в одной строке.
func decodeHeaderWords(value string) string {
	if !strings.Contains(value, "=?") {
		return value
	}
	decoded, err := headerWordDecoder.DecodeHeader(value)
	if err != nil {
		return value
	}
	return decoded
}

// unescapeDisplayName снимает quoted-pair экранирование из имени отправителя:
// IMAP ENVELOPE от mail.ru отдаёт имя как quoted-string с \" и \\ внутри,
// хотя в самом письме и полном разборе кавычки уже обычные.
func unescapeDisplayName(name string) string {
	if !strings.Contains(name, `\`) {
		return name
	}
	var b strings.Builder
	b.Grow(len(name))
	for i := 0; i < len(name); i++ {
		if name[i] == '\\' && i+1 < len(name) {
			next := name[i+1]
			if next == '"' || next == '\\' {
				b.WriteByte(next)
				i++
				continue
			}
		}
		b.WriteByte(name[i])
	}
	return b.String()
}

// backfillEncodedHeaders один раз расшифровывает темы и имена отправителей,
// которые старые версии сохранили из IMAP ENVELOPE как encoded-word или
// с экранированными кавычками.
func (s *Service) backfillEncodedHeaders(ctx context.Context) {
	version, _, err := s.st.GetMeta(ctx, metaHeadersDecodeVersion)
	if err != nil {
		s.log.Warn("версия декодирования заголовков", "error", err)
	}
	if strings.TrimSpace(version) == headersDecodeVersion {
		return
	}
	list, err := s.st.ListEnvelopeHeadersToNormalize(ctx)
	if err != nil {
		s.log.Warn("список закодированных заголовков", "error", err)
		return
	}
	changed := 0
	for _, item := range list {
		subject := decodeHeaderWords(item.Subject)
		fromName := unescapeDisplayName(decodeHeaderWords(item.FromName))
		if subject == item.Subject && fromName == item.FromName {
			continue
		}
		if err := s.st.UpdateMessageEnvelope(ctx, item.ID, subject, fromName); err != nil {
			s.log.Warn("декодирование заголовков письма", "message_id", item.ID, "error", err)
			continue
		}
		changed++
	}
	if err := s.st.SetMeta(ctx, metaHeadersDecodeVersion, headersDecodeVersion); err != nil {
		s.log.Warn("версия декодирования заголовков", "error", err)
	}
	if changed > 0 {
		s.log.Info("расшифрованы закодированные темы и отправители", "messages", changed)
	}
}
