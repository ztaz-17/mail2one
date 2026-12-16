package core

import (
	"context"
	"testing"
	"time"

	"mail2one/internal/store"
)

func rawThreadMessage(subject, messageID, inReplyTo, references string) []byte {
	headers := "From: sender@example.org\r\n" +
		"To: me@mail.ru\r\n" +
		"Subject: " + subject + "\r\n" +
		"Date: Mon, 01 Jan 2026 10:00:00 +0000\r\n"
	if messageID != "" {
		headers += "Message-Id: <" + messageID + ">\r\n"
	}
	if inReplyTo != "" {
		headers += "In-Reply-To: <" + inReplyTo + ">\r\n"
	}
	if references != "" {
		headers += "References: " + references + "\r\n"
	}
	headers += "MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n"
	return []byte(headers + "Текст письма " + subject + "\r\n")
}

// TestThreadTreeAcrossFolders: дерево строится по References/In-Reply-To через
// все папки ящика, вложенность и порядок сохраняются, чужие темы не
// подмешиваются.
func TestThreadTreeAcrossFolders(t *testing.T) {
	ctx := context.Background()
	svc, accountID, inboxID := newLocalLabelService(t)
	trashID, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Trash", Role: "trash", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	add := func(folderID int64, uid uint32, subject, messageID, inReplyTo, references string, offset int) int64 {
		t.Helper()
		id, err := svc.st.UpsertMessage(ctx, store.Message{
			AccountID: accountID, FolderID: folderID, UID: uid, MessageID: messageID,
			Subject: subject, FromAddr: "sender@example.org", ToAddrs: "me@mail.ru",
			Date: base.Add(time.Duration(offset) * time.Minute),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.st.SetBody(ctx, id, rawThreadMessage(subject, messageID, inReplyTo, references), "Текст", false); err != nil {
			t.Fatal(err)
		}
		return id
	}
	rootID := add(inboxID, 1, "Проект", "root@example.org", "", "", 0)
	replyID := add(trashID, 2, "Re: Проект", "reply@example.org", "root@example.org", "<root@example.org>", 1)
	reply2ID := add(inboxID, 3, "Re: Проект", "reply2@example.org", "reply@example.org", "<root@example.org> <reply@example.org>", 2)
	otherID := add(inboxID, 4, "Другая тема", "other@example.org", "", "", 3)

	nodes, err := svc.Thread(ctx, rootID)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0].Message.ID != rootID {
		t.Fatalf("корень дерева: %+v", nodes)
	}
	if len(nodes[0].Children) != 1 || nodes[0].Children[0].Message.ID != replyID {
		t.Fatalf("первый ответ: %+v", nodes[0].Children)
	}
	if len(nodes[0].Children[0].Children) != 1 || nodes[0].Children[0].Children[0].Message.ID != reply2ID {
		t.Fatalf("вложенный ответ: %+v", nodes[0].Children[0].Children)
	}
	if nodes[0].Children[0].Message.FolderRole != "trash" {
		t.Fatalf("письмо из Корзины не попало в дерево с ролью папки: %+v", nodes[0].Children[0].Message)
	}
	for _, node := range []struct {
		message  MessageView
		children []ThreadNodeView
	}{{nodes[0].Message, nodes[0].Children}, {nodes[0].Children[0].Message, nodes[0].Children[0].Children}} {
		if node.message.ID == otherID {
			t.Fatal("чужая тема попала в дерево")
		}
	}
	// Запрос из середины цепочки возвращает то же дерево.
	fromReply, err := svc.Thread(ctx, reply2ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(fromReply) != 1 || len(fromReply[0].Children) != 1 || len(fromReply[0].Children[0].Children) != 1 {
		t.Fatalf("дерево из середины цепочки: %+v", fromReply)
	}
	// Одиночное письмо без ссылок - один узел.
	alone, err := svc.Thread(ctx, otherID)
	if err != nil {
		t.Fatal(err)
	}
	if len(alone) != 1 || alone[0].Message.ID != otherID || len(alone[0].Children) != 0 {
		t.Fatalf("одиночное письмо: %+v", alone)
	}
}
