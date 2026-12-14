package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Branding название и иконка хаба в левом верхнем углу.
type Branding struct {
	Title string `json:"title"`
	Icon  string `json:"icon"`
}

// ErrInvalidBranding неверные название или иконка.
var ErrInvalidBranding = errors.New("core: неверное название или иконка")

const (
	metaBranding     = "branding"
	defaultBrandName = "mail2one"
	maxBrandIconSize = 512 * 1024
)

// Branding отдаёт сохранённое оформление.
func (s *Service) Branding(ctx context.Context) (Branding, error) {
	raw, ok, err := s.st.GetMeta(ctx, metaBranding)
	if err != nil {
		return Branding{}, err
	}
	out := Branding{Title: defaultBrandName}
	if !ok || strings.TrimSpace(raw) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return Branding{}, fmt.Errorf("core: оформление: %w", err)
	}
	out.Title = strings.TrimSpace(out.Title)
	if out.Title == "" {
		out.Title = defaultBrandName
	}
	return out, nil
}

// SaveBranding проверяет и сохраняет название и иконку.
func (s *Service) SaveBranding(ctx context.Context, in Branding) (Branding, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		in.Title = defaultBrandName
	}
	if len([]rune(in.Title)) > 40 {
		return Branding{}, fmt.Errorf("%w: название длиннее 40 символов", ErrInvalidBranding)
	}
	if strings.ContainsAny(in.Title, "\r\n\t") {
		return Branding{}, fmt.Errorf("%w: название в одну строку", ErrInvalidBranding)
	}
	in.Icon = strings.TrimSpace(in.Icon)
	if in.Icon != "" {
		if err := validateBrandIcon(in.Icon); err != nil {
			return Branding{}, err
		}
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return Branding{}, fmt.Errorf("core: оформление: %w", err)
	}
	if err := s.st.SetMeta(ctx, metaBranding, string(raw)); err != nil {
		return Branding{}, err
	}
	_ = s.addJournal(ctx, journalSystemKind, 0, "Изменено название и иконка", in.Title)
	return in, nil
}

// validateBrandIcon принимает только data URL картинки до 512 КБ.
func validateBrandIcon(icon string) error {
	const prefix = "data:image/"
	if !strings.HasPrefix(icon, prefix) {
		return fmt.Errorf("%w: иконка должна быть картинкой", ErrInvalidBranding)
	}
	comma := strings.IndexByte(icon, ',')
	if comma < 0 {
		return fmt.Errorf("%w: повреждённая иконка", ErrInvalidBranding)
	}
	header := icon[len(prefix):comma]
	mediaType := strings.TrimSuffix(header, ";base64")
	if !strings.HasSuffix(header, ";base64") {
		return fmt.Errorf("%w: иконка должна быть в base64", ErrInvalidBranding)
	}
	switch mediaType {
	case "png", "jpeg", "jpg", "webp", "gif":
	default:
		return fmt.Errorf("%w: формат иконки не поддерживается", ErrInvalidBranding)
	}
	payload := icon[comma+1:]
	if base64.StdEncoding.DecodedLen(len(payload)) > maxBrandIconSize {
		return fmt.Errorf("%w: иконка больше 512 КБ", ErrInvalidBranding)
	}
	decoded, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(decoded) == 0 {
		return fmt.Errorf("%w: не удалось прочитать иконку", ErrInvalidBranding)
	}
	if len(decoded) > maxBrandIconSize {
		return fmt.Errorf("%w: иконка больше 512 КБ", ErrInvalidBranding)
	}
	return nil
}
