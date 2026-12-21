package actions

import (
	"context"
	"errors"
	"testing"

	"mail2one/internal/contracts"
)

func TestPermanentActionError(t *testing.T) {
	rejected := errors.New("imap: создание папки Архив: [ALREADYEXISTS] mailbox already exists")
	if !permanentActionError(contracts.ActionFolderCreate, rejected) {
		t.Fatal("отказ сервера на папку должен быть постоянной ошибкой")
	}
	transient := errors.New("imap: создание папки Архив: connection reset by peer")
	if permanentActionError(contracts.ActionFolderCreate, transient) {
		t.Fatal("обрыв соединения должен повторяться")
	}
	if permanentActionError(contracts.ActionFolderRename, context.DeadlineExceeded) {
		t.Fatal("таймаут должен повторяться")
	}
}
