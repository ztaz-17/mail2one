package core

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// Ключ meta, под которым хранятся индивидуальные настройки интерфейса.
// У хаба один пользователь (логин + мастер-пароль), поэтому настройки
// привязаны к профилю на сервере, а не к браузеру.
const metaUIPreferences = "ui_preferences"

// Preferences отдаёт сохранённые настройки интерфейса. Пустая карта значит,
// что пользователь ещё ничего не сохранял: клиент возьмёт значения из
// localStorage и запишет их на сервер первым входом.
func (s *Service) Preferences(ctx context.Context) (map[string]any, error) {
	raw, ok, err := s.st.GetMeta(ctx, metaUIPreferences)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if !ok || strings.TrimSpace(raw) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("core: настройки интерфейса: %w", err)
	}
	return out, nil
}

// SavePreferences объединяет переданные поля с сохранёнными и проверяет
// значения. Возвращает полный набор настроек после сохранения.
func (s *Service) SavePreferences(ctx context.Context, patch map[string]any) (map[string]any, error) {
	current, err := s.Preferences(ctx)
	if err != nil {
		return nil, err
	}
	for key, value := range patch {
		if err := validatePreference(key, value); err != nil {
			return nil, err
		}
		current[key] = value
	}
	raw, err := json.Marshal(current)
	if err != nil {
		return nil, fmt.Errorf("core: настройки интерфейса: %w", err)
	}
	if err := s.st.SetMeta(ctx, metaUIPreferences, string(raw)); err != nil {
		return nil, err
	}
	return current, nil
}

func validatePreference(key string, value any) error {
	switch key {
	case "page_size":
		v, ok := intPreference(value)
		if !ok || (v != 25 && v != 50 && v != 100 && v != 200) {
			return fmt.Errorf("%w: page_size", ErrInvalidPreference)
		}
	case "send_delay":
		v, ok := intPreference(value)
		if !ok || v < 0 || v > 86400 {
			return fmt.Errorf("%w: send_delay", ErrInvalidPreference)
		}
	case "idle_lock_minutes":
		v, ok := intPreference(value)
		if !ok || v < 0 || v > 1440 {
			return fmt.Errorf("%w: idle_lock_minutes", ErrInvalidPreference)
		}
	case "sidebar_collapsed":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%w: sidebar_collapsed", ErrInvalidPreference)
		}
	case "send_shortcut":
		v, ok := value.(string)
		if !ok || (v != "ctrl-enter" && v != "enter") {
			return fmt.Errorf("%w: send_shortcut", ErrInvalidPreference)
		}
	case "theme_mode":
		v, ok := value.(string)
		if !ok || (v != "system" && v != "light" && v != "dark") {
			return fmt.Errorf("%w: theme_mode", ErrInvalidPreference)
		}
	case "locale":
		v, ok := value.(string)
		if !ok || (v != "ru" && v != "en") {
			return fmt.Errorf("%w: locale", ErrInvalidPreference)
		}
	case "reading_action":
		v, ok := value.(string)
		if !ok || (v != "next" && v != "list") {
			return fmt.Errorf("%w: reading_action", ErrInvalidPreference)
		}
	default:
		return fmt.Errorf("%w: %s", ErrInvalidPreference, key)
	}
	return nil
}

func intPreference(value any) (int, bool) {
	switch v := value.(type) {
	case float64:
		if math.Trunc(v) != v || math.IsInf(v, 0) || math.IsNaN(v) {
			return 0, false
		}
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	case json.Number:
		n, err := v.Int64()
		if err != nil {
			return 0, false
		}
		return int(n), true
	default:
		return 0, false
	}
}

// ErrInvalidPreference неизвестная или неверная настройка интерфейса.
var ErrInvalidPreference = fmt.Errorf("core: неверная настройка интерфейса")
