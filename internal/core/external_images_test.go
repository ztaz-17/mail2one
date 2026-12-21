package core

import (
	"context"
	"fmt"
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

// TestExternalImagesPerAccount: одна настройка ящика включает и выключает
// внешние картинки во всех обычных папках; ручная загрузка работает всегда.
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

	// При включённой настройке ящика картинки грузятся и в Корзине: скрытых
	// исключений по ролям папок больше нет, всё решает один переключатель.
	if _, err := svc.UpdateAccountSettings(ctx, accountID, AccountSettingsInput{AllowExternalImages: &allow}); err != nil {
		t.Fatal(err)
	}
	trashFull, err := svc.Message(ctx, trashMessage)
	if err != nil {
		t.Fatal(err)
	}
	if !trashFull.ImagesAllowed || !strings.Contains(trashFull.HTML, "/api/v1/proxy/image?") {
		t.Fatalf("в Корзине картинки не загрузились: allowed=%v html=%s", trashFull.ImagesAllowed, trashFull.HTML)
	}
	// Настройка не сбрасывается при правке других полей ящика.
	if _, err := svc.UpdateAccountSettings(ctx, accountID, AccountSettingsInput{Name: "Новое имя"}); err != nil {
		t.Fatal(err)
	}
	if account, err := svc.st.GetAccount(ctx, accountID); err != nil || !account.AllowExternalImages {
		t.Fatalf("настройка картинок сбросилась: %+v, %v", account, err)
	}
}

// TestVirtualFolderImagePolicy: у общей папки свой переключатель картинок.
// Он действует и для Спама/Корзины, перекрывает настройку ящика в обе
// стороны; ручная загрузка работает всегда.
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

	// Выключено в общей папке: картинок нет, есть ручная загрузка.
	virtual, err := svc.CreateVirtualFolder(ctx, "Без картинок", store.VirtualRules{Images: "on_demand"})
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

	// Включено в общей папке: грузим даже при выключенной настройке ящика,
	// в том числе в Спаме и Корзине.
	deny := false
	if _, err := svc.UpdateAccountSettings(ctx, accountID, AccountSettingsInput{AllowExternalImages: &deny}); err != nil {
		t.Fatal(err)
	}
	immediate, err := svc.CreateVirtualFolder(ctx, "С картинками", store.VirtualRules{Images: "immediate"})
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
	trash, err := svc.MessageInContext(ctx, trashMessage, false, immediate.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !trash.ImagesAllowed || !strings.Contains(trash.HTML, "/api/v1/proxy/image?") {
		t.Fatalf("Спам/Корзина в общей папке immediate должны грузить картинки: %s", trash.HTML)
	}
	// В обычной папке (без virtual) действует настройка ящика.
	regular, err := svc.MessageInContext(ctx, trashMessage, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if regular.ImagesAllowed || strings.Contains(regular.HTML, "<img") {
		t.Fatalf("настройка ящика off должна скрывать картинки в обычной папке: %s", regular.HTML)
	}

	// Старые общие папки без поля images считаются включёнными.
	inherit, err := svc.CreateVirtualFolder(ctx, "Старая", store.VirtualRules{})
	if err != nil {
		t.Fatal(err)
	}
	oldFolder, err := svc.MessageInContext(ctx, trashMessage, false, inherit.ID)
	if err != nil || !oldFolder.ImagesAllowed {
		t.Fatalf("пустая настройка общей папки должна считать картинки включёнными: allowed=%v err=%v", oldFolder.ImagesAllowed, err)
	}
	// Неверная политика не сохраняется.
	if _, err := svc.CreateVirtualFolder(ctx, "Плохая", store.VirtualRules{Images: "sometimes"}); err == nil {
		t.Fatal("неизвестная политика картинок должна отклоняться")
	}
}

// TestInlineImagesAlwaysShown: встроенные cid-картинки — часть письма, они
// показываются всегда; переключатель и кнопка управляют только внешними.
func TestInlineImagesAlwaysShown(t *testing.T) {
	ctx := context.Background()
	svc, accountID, inboxID := newLocalLabelService(t)
	raw := []byte("Date: Mon, 01 Jan 2026 10:00:00 +0000\r\n" +
		"From: sender@example.org\r\nTo: me@mail.ru\r\nSubject: Inline\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/related; boundary=b\r\n\r\n" +
		"--b\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" +
		"<p>Привет</p><img src=\"cid:logo@example\" alt=\"logo\"><img src=\"https://tracker.example/pixel.png\" alt=\"pixel\">\r\n" +
		"--b\r\nContent-Type: image/png\r\nContent-ID: <logo@example>\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==\r\n--b--\r\n")
	id, err := svc.st.UpsertMessage(ctx, store.Message{AccountID: accountID, FolderID: inboxID, UID: 9, Subject: "Inline", FromAddr: "sender@example.org", ToAddrs: "me@mail.ru", Date: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.st.SetBody(ctx, id, raw, "Привет", false); err != nil {
		t.Fatal(err)
	}
	deny := false
	if _, err := svc.UpdateAccountSettings(ctx, accountID, AccountSettingsInput{AllowExternalImages: &deny}); err != nil {
		t.Fatal(err)
	}
	blocked, err := svc.Message(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if blocked.ImagesAllowed || !blocked.HasRemote {
		t.Fatalf("внешняя картинка должна быть заблокирована: allowed=%v hasRemote=%v", blocked.ImagesAllowed, blocked.HasRemote)
	}
	if !strings.Contains(blocked.HTML, "/api/v1/messages/"+fmt.Sprint(id)+"/cid/") {
		t.Fatalf("встроенная картинка должна остаться: %s", blocked.HTML)
	}
	if strings.Contains(blocked.HTML, "tracker.example") {
		t.Fatalf("внешняя картинка не должна грузиться: %s", blocked.HTML)
	}
	manual, err := svc.MessageWithImages(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !manual.ImagesAllowed || !strings.Contains(manual.HTML, "/api/v1/messages/"+fmt.Sprint(id)+"/cid/") ||
		!strings.Contains(manual.HTML, "/api/v1/proxy/image?") {
		t.Fatalf("ручная загрузка: %s", manual.HTML)
	}
}
