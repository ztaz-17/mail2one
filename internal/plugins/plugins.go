package plugins

import (
	"context"
	"errors"
	"fmt"
)

// Manifest описание плагина. Perms перечисляет, что плагину разрешено;
// доступ к секретам ящиков и прямой записи в чужие таблицы запрещён всегда.
type Manifest struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	Perms       []string `json:"perms,omitempty"`
	// DefaultEnabled включает плагин без явной настройки (по умолчанию выкл).
	DefaultEnabled bool `json:"-"`
}

// State плагин с текущим состоянием включённости.
type State struct {
	Manifest
	Enabled bool `json:"enabled"`
}

// MetaStore минимальное хранилище состояния плагинов (meta в SQLite).
type MetaStore interface {
	GetMeta(ctx context.Context, key string) (string, bool, error)
	SetMeta(ctx context.Context, key, value string) error
}

var ErrUnknownPlugin = errors.New("plugins: неизвестный плагин")

// Manager реестр встроенных плагинов и их включённость.
type Manager struct {
	store     MetaStore
	manifests []Manifest
	byID      map[string]Manifest
}

// NewManager создаёт менеджер из встроенных плагинов.
func NewManager(store MetaStore, manifests ...Manifest) *Manager {
	m := &Manager{store: store, byID: make(map[string]Manifest, len(manifests))}
	for _, manifest := range manifests {
		if manifest.ID == "" {
			continue
		}
		m.manifests = append(m.manifests, manifest)
		m.byID[manifest.ID] = manifest
	}
	return m
}

// List отдаёт плагины в порядке регистрации.
func (m *Manager) List(ctx context.Context) ([]State, error) {
	out := make([]State, 0, len(m.manifests))
	for _, manifest := range m.manifests {
		enabled, err := m.enabled(ctx, manifest)
		if err != nil {
			return nil, err
		}
		out = append(out, State{Manifest: manifest, Enabled: enabled})
	}
	return out, nil
}

// Enabled сообщает, включён ли плагин.
func (m *Manager) Enabled(ctx context.Context, id string) (bool, error) {
	manifest, ok := m.byID[id]
	if !ok {
		return false, ErrUnknownPlugin
	}
	return m.enabled(ctx, manifest)
}

func (m *Manager) enabled(ctx context.Context, manifest Manifest) (bool, error) {
	value, ok, err := m.store.GetMeta(ctx, pluginKey(manifest.ID))
	if err != nil {
		return false, fmt.Errorf("plugins: состояние %s: %w", manifest.ID, err)
	}
	if !ok {
		return manifest.DefaultEnabled, nil
	}
	return value == "1", nil
}

// SetEnabled включает или выключает плагин.
func (m *Manager) SetEnabled(ctx context.Context, id string, enabled bool) error {
	if _, ok := m.byID[id]; !ok {
		return ErrUnknownPlugin
	}
	value := "0"
	if enabled {
		value = "1"
	}
	if err := m.store.SetMeta(ctx, pluginKey(id), value); err != nil {
		return fmt.Errorf("plugins: сохранение %s: %w", id, err)
	}
	return nil
}

func pluginKey(id string) string { return "plugin:" + id + ":enabled" }
