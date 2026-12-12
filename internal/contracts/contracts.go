// Package contracts содержит типы, которые пересекают границы модулей.
// Здесь нет логики: только команды, события и их JSON-представление.
package contracts

import (
	"encoding/json"
	"time"
)

// CommandType вид команды, меняющей состояние.
type CommandType string

const (
	CmdAccountAdd    CommandType = "account.add"
	CmdMessageMove   CommandType = "message.move"
	CmdMessageDelete CommandType = "message.delete"
	CmdMessageSend   CommandType = "message.send"
	CmdRuleApply     CommandType = "rule.apply"
)

// Command намерение изменить состояние. Применяет только ядро.
type Command struct {
	ID        string          `json:"id"`
	Type      CommandType     `json:"type"`
	AccountID string          `json:"account_id,omitempty"`
	MessageID string          `json:"message_id,omitempty"`
	IssuedAt  time.Time       `json:"issued_at"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

// EventType вид события, которое ядро пишет в outbox.
type EventType string

const (
	EvtMessageStored  EventType = "message.stored"
	EvtMessageMoved   EventType = "message.moved"
	EvtMessageDeleted EventType = "message.deleted"
	EvtMessageSent    EventType = "message.sent"
	EvtSyncProgress   EventType = "sync.progress"
	EvtRuleApplied    EventType = "rule.applied"
	EvtAccountChanged EventType = "account.changed"
)

// Event факт, произошедший в ядре. Читатели подписываются, но состояние не меняют.
type Event struct {
	ID        string          `json:"id"`
	Type      EventType       `json:"type"`
	AccountID string          `json:"account_id,omitempty"`
	MessageID string          `json:"message_id,omitempty"`
	Seq       int64           `json:"seq"`
	At        time.Time       `json:"at"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}
