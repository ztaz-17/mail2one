// Package contracts содержит типы, которые пересекают границы модулей.
// Здесь нет логики: только команды, события, DTO и их JSON-представление.
package contracts

import (
	"encoding/json"
	"errors"
	"time"
)

// ErrConflict операция не выполнена из-за конфликта на сервере.
var ErrConflict = errors.New("contracts: конфликт")

// ErrKeywordsUnsupported сервер не принимает пользовательские IMAP keywords.
// Метки такого ящика хранятся только локально.
var ErrKeywordsUnsupported = errors.New("contracts: сервер не поддерживает keywords")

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

// ServerConfig параметры одного сервера (IMAP или SMTP).
type ServerConfig struct {
	Host     string
	Port     int
	Security string // ssl или starttls
	User     string
	Secret   string // пароль или OAuth access token; живёт только в памяти
	// Auth: пусто/пароль или "xoauth2". Для OAuth-ящиков Secret содержит
	// access token, а core обновляет его перед выдачей конфига.
	Auth string
}

// AccountConfig ящик, готовый к подключению. Секреты расшифрованы ядром.
type AccountConfig struct {
	ID    int64
	Email string
	Name  string
	IMAP  ServerConfig
	SMTP  ServerConfig
}

// FolderInfo описание папки из IMAP LIST/SELECT.
type FolderInfo struct {
	Name        string
	Delimiter   rune
	Role        string // inbox, sent, drafts, trash, junk, archive или пусто
	UIDValidity uint32
	NumMessages uint32
	NumUnseen   uint32
	ReadOnly    bool
}

// Envelope заголовки письма для списка.
type Envelope struct {
	UID        uint32
	Flags      []string
	MessageID  string
	Subject    string
	FromName   string
	FromAddr   string
	To         []string
	Date       time.Time
	InternalAt time.Time
	Size       int64
	HasAttach  bool
}

// RawMessage сырое письмо целиком.
type RawMessage struct {
	UID uint32
	Raw []byte
}
