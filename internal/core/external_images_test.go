package core

import (
	"context"
	"strings"
	"testing"
	"time"

	"mail2one/internal/store"
)

func remoteImageRaw(subject string) []byte {
	return []byte("Date: Mon, 01 Jan 2026 10:00:00 +0000\r\n" +
		"From: sender@example.org\r\n" +
		"To: me@mail.ru\r\n" +
		"Subject: " + subject + "\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"\r\n" +
		"<html><body><p>Привет</p><img src=\"https://tracker.example/pixel.png\"></body></html>\r\n")
}

// TestExternalImagesPerAccount: настройка ящика включает и выключает внешние
// картинки в обычных папках; Корзина остаётся закрытой, ручная загрузка
// работает всегда (ADR-009, F-080).
func TestExternalImagesPerAccount(t *testing.T) {
	ctx := context.Background()
	svc, accountID, inboxID := newLocalLabelService(t)
	trashID, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Trash", Role: "trash", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	allow := true
	if _, err := svc.UpdateAccountSettings(ctx, accountID, AccountSettingsInput{AllowExternalImages: &allow}); err != nil {
		t.Fatalf("включение картинок: %v", err)
	}
	if account, err := svc.st.GetAccount(ctx, accountID); err != nil || !account.AllowExternalImages {
		t.Fatalf("настройка не сохранилась: %+v, %v", account, err)
	}

	add := func(folderID int64, uid uint32, subject string) int64 {
		t.Helper()
		id, err := svc.st.UpsertMessage(ctx, store.Message{
			AccountID: accountID, FolderID: folderID, UID: uid, Subject: subject,
			FromAddr: "sender@example.org", ToAddrs: "me@mail.ru", Date: time.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.st.SetBody(ctx, id, remoteImageRaw(subject), "Привет", false); err != nil {
			t.Fatal(err)
		}
		return id
	}
	inboxMessage := add(inboxID, 1, "Входящее с картинкой")
	trashMessage := add(trashID, 2, "Корзина с картинкой")

	// По умолчанию для ящика (после включения) картинки в INBOX грузятся.
	full, err := svc.Message(ctx, inboxMessage)
	if err != nil {
		t.Fatal(err)
	}
	if !full.ImagesAllowed || !full.HasRemote {
		t.Fatalf("ожидались разрешённые картинки: allowed=%v hasRemote=%v", full.ImagesAllowed, full.HasRemote)
	}
	if !strings.Contains(full.HTML, "/api/v1/proxy/image?") ||
		!strings.Contains(full.HTML, "url=https%3A%2F%2Ftracker.example%2Fpixel.png") ||
		strings.Contains(full.HTML, `src="https://tracker.example`) {
		t.Fatalf("внешняя картинка должна идти через подписанный прокси: %s", full.HTML)
	}

	// Выключение настройки ящика блокирует картинки.
	deny := false
	if _, err := svc.UpdateAccountSettings(ctx, accountID, AccountSettingsInput{AllowExternalImages: &deny}); err != nil {
		t.Fatalf("выключение картинок: %v", err)
	}
	full, err = svc.Message(ctx, inboxMessage)
	if err != nil {
		t.Fatal(err)
	}
	if full.ImagesAllowed {
		t.Fatal("картинки остались разрешены после выключения настройки")
	}
	if strings.Contains(full.HTML, "tracker.example") {
		t.Fatalf("внешняя картинка осталась в HTML: %s", full.HTML)
	}
	if !full.HasRemote {
		t.Fatal("письмо с внешней картинкой не помечено has_remote_images")
	}
	// Ручная загрузка конкретного письма работает и при выключенной настройке.
	manual, err := svc.MessageWithImages(ctx, inboxMessage)
	if err != nil {
		t.Fatal(err)
	}
	if !manual.ImagesAllowed || !strings.Contains(manual.HTML, "tracker.example") {
		t.Fatalf("ручная загрузка не сработала: allowed=%v", manual.ImagesAllowed)
	}

	// В Корзине картинки не грузятся даже при включённой настройке ящика.
	if _, err := svc.UpdateAccountSettings(ctx, accountID, AccountSettingsInput{AllowExternalImages: &allow}); err != nil {
		t.Fatal(err)
	}
	trashFull, err := svc.Message(ctx, trashMessage)
	if err != nil {
		t.Fatal(err)
	}
	if trashFull.ImagesAllowed || strings.Contains(trashFull.HTML, "tracker.example") {
		t.Fatalf("в Корзине картинки загрузились: allowed=%v", trashFull.ImagesAllowed)
	}
	// Настройка не сбрасывается при правке других полей ящика.
	if _, err := svc.UpdateAccountSettings(ctx, accountID, AccountSettingsInput{Name: "Новое имя"}); err != nil {
		t.Fatal(err)
	}
	if account, err := svc.st.GetAccount(ctx, accountID); err != nil || !account.AllowExternalImages {
		t.Fatalf("настройка картинок сбросилась: %+v, %v", account, err)
	}
}

// TestVirtualFolderImagePolicy: настройка картинок общей папки перекрывает
// настройку ящика для обычных папок, но не для Спама и Корзины.
func TestVirtualFolderImagePolicy(t *testing.T) {
	ctx := context.Background()
	svc, accountID, inboxID := newLocalLabelService(t)
	trashID, err := svc.st.UpsertFolder(ctx, store.Folder{AccountID: accountID, Name: "Trash", Role: "trash", UIDValidity: 1})
	if err != nil {
		t.Fatal(err)
	}
	allow := true
	if _, err := svc.UpdateAccountSettings(ctx, accountID, AccountSettingsInput{AllowExternalImages: &allow}); err != nil {
		t.Fatal(err)
	}
	add := func(folderID int64, uid uint32, subject string) int64 {
		id, err := svc.st.UpsertMessage(ctx, store.Message{
			AccountID: accountID, FolderID: folderID, UID: uid, Subject: subject,
			FromAddr: "sender@example.org", ToAddrs: "me@mail.ru", Date: time.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.st.SetBody(ctx, id, remoteImageRaw(subject), "Привет", false); err != nil {
			t.Fatal(err)
		}
		return id
	}
	inboxMessage := add(inboxID, 1, "Входящее")
	trashMessage := add(trashID, 2, "Корзина")

	virtual, err := svc.CreateVirtualFolder(ctx, "С картинками", store.VirtualRules{Images: "on_demand"})
	if err != nil {
		t.Fatal(err)
	}
	full, err := svc.MessageInContext(ctx, inboxMessage, false, virtual.ID)
	if err != nil {
		t.Fatal(err)
	}
	if full.ImagesAllowed || strings.Contains(full.HTML, "<img") {
		t.Fatalf("on_demand должен скрывать картинки: %s", full.HTML)
	}
	manual, err := svc.MessageInContext(ctx, inboxMessage, true, virtual.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !manual.ImagesAllowed || !strings.Contains(manual.HTML, "/api/v1/proxy/image?") {
		t.Fatalf("ручная загрузка не сработала: %s", manual.HTML)
	}

	// «Сразу» в общей папке включает картинки даже при выключенной настройке ящика.
	deny := false
	if _, err := svc.UpdateAccountSettings(ctx, accountID, AccountSettingsInput{AllowExternalImages: &deny}); err != nil {
		t.Fatal(err)
	}
	immediate, err := svc.CreateVirtualFolder(ctx, "Сразу", store.VirtualRules{Images: "immediate"})
	if err != nil {
		t.Fatal(err)
	}
	direct, err := svc.MessageInContext(ctx, inboxMessage, false, immediate.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !direct.ImagesAllowed || !strings.Contains(direct.HTML, "/api/v1/proxy/image?") {
		t.Fatalf("immediate должна включать картинки: %s", direct.HTML)
	}
	// Корзина даже в общей папке «сразу» остаётся по кнопке.
	trash, err := svc.MessageInContext(ctx, trashMessage, false, immediate.ID)
	if err != nil {
		t.Fatal(err)
	}
	if trash.ImagesAllowed || strings.Contains(trash.HTML, "<img") {
		t.Fatalf("Корзина должна оставаться закрытой: %s", trash.HTML)
	}
	trashManual, err := svc.MessageInContext(ctx, trashMessage, true, immediate.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !trashManual.ImagesAllowed || !strings.Contains(trashManual.HTML, "/api/v1/proxy/image?") {
		t.Fatalf("ручная загрузка Корзины: %s", trashManual.HTML)
	}
	// Наследование возвращает настройку ящика.
	inherit, err := svc.CreateVirtualFolder(ctx, "Как в ящике", store.VirtualRules{})
	if err != nil {
		t.Fatal(err)
	}
	full, err = svc.MessageInContext(ctx, inboxMessage, false, inherit.ID)
	if err != nil || full.ImagesAllowed {
		t.Fatalf("inherit при выключенном ящике: allowed=%v err=%v", full.ImagesAllowed, err)
	}
	// Неверная политика не сохраняется.
	if _, err := svc.CreateVirtualFolder(ctx, "Плохая", store.VirtualRules{Images: "sometimes"}); err == nil {
		t.Fatal("неизвестная политика картинок должна отклоняться")
	}
}
