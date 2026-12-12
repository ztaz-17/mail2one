// Package rules движок правил: условия, действия, порядок, журнал прогонов.
//
// Правила глобальные. У каждого есть область: все ящики или только выбранный.
// Удаление навсегда в действиях выключено по умолчанию, включается отдельно.
package rules

import "context"

// Rule правило обработки входящих.
type Rule struct {
	ID        string
	Name      string
	Enabled   bool
	AccountID string // пусто = все ящики
	Priority  int
}

// Action действие правила.
type Action struct {
	Type string
	Arg  string
}

// Engine проверяет письмо и отдаёт действия, которые сработали.
type Engine interface {
	Match(ctx context.Context, accountID, messageID string) ([]Action, error)
}
