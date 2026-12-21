package core

import (
	"context"
	"errors"

	"mail2one/internal/files"
	"mail2one/internal/plugins"
)

// Plugins список встроенных плагинов и их состояние.
func (s *Service) Plugins(ctx context.Context) ([]plugins.State, error) {
	return s.plugins.List(ctx)
}

// PluginEnabled сообщает, включён ли плагин.
func (s *Service) PluginEnabled(ctx context.Context, id string) (bool, error) {
	return s.plugins.Enabled(ctx, id)
}

// SetPluginEnabled включает/выключает плагин. Для «Облака» заранее готовит
// каталоги хранилища. Запись состояния, журнал и событие атомарны.
func (s *Service) SetPluginEnabled(ctx context.Context, id string, enabled bool) error {
	if s.readOnly {
		return errors.New("core: плагины недоступны в read-only процессе")
	}
	if _, err := s.plugins.Enabled(ctx, id); err != nil {
		if errors.Is(err, plugins.ErrUnknownPlugin) {
			return ErrNotFound
		}
		return err
	}
	if id == files.PluginID && enabled {
		if err := s.files.EnsureStorage(); err != nil {
			return err
		}
	}
	name := id
	for _, state := range mustPlugins(ctx, s) {
		if state.ID == id {
			name = state.Name
			break
		}
	}
	return s.st.WithTx(ctx, func(tx context.Context) error {
		if err := s.plugins.SetEnabled(tx, id, enabled); err != nil {
			return err
		}
		message := "Включён плагин " + name
		if !enabled {
			message = "Выключен плагин " + name
		}
		if err := s.addJournal(tx, journalSystemKind, 0, message, ""); err != nil {
			return err
		}
		s.BroadcastEventCtx(tx, "mail")
		return nil
	})
}

// Files файловый сервер (плагин «Облако»).
func (s *Service) Files() *files.Service {
	return s.files
}

func mustPlugins(ctx context.Context, s *Service) []plugins.State {
	list, err := s.plugins.List(ctx)
	if err != nil {
		return nil
	}
	return list
}
