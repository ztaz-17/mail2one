package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestFileStorage(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	rootFolder, err := st.CreateFileFolder(ctx, 0, "Документы")
	if err != nil {
		t.Fatal(err)
	}
	child, err := st.CreateFileFolder(ctx, rootFolder.ID, "2026")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateFileFolder(ctx, 0, "Документы"); !errors.Is(err, ErrFileExists) {
		t.Fatalf("дубль папки: %v", err)
	}
	if _, err := st.CreateFileFolder(ctx, 999, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("нет родителя: %v", err)
	}
	file, err := st.CreateFile(ctx, FileEntry{FolderID: rootFolder.ID, Name: "Отчёт.pdf", Size: 123, MIME: "application/pdf", Blob: "blob-1", SHA256: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateFile(ctx, FileEntry{FolderID: rootFolder.ID, Name: "Отчёт.pdf", Size: 1, Blob: "blob-2"}); !errors.Is(err, ErrFileExists) {
		t.Fatalf("дубль файла: %v", err)
	}
	files, err := st.ListFiles(ctx, rootFolder.ID)
	if err != nil || len(files) != 1 || files[0].Name != "Отчёт.pdf" {
		t.Fatalf("файлы: %+v err=%v", files, err)
	}
	folders, err := st.ListFileFolders(ctx, rootFolder.ID)
	if err != nil || len(folders) != 1 || folders[0].ID != child.ID {
		t.Fatalf("папки: %+v err=%v", folders, err)
	}
	if used, err := st.FileStorageUsed(ctx); err != nil || used != 123 {
		t.Fatalf("занято: %d err=%v", used, err)
	}
	if err := st.DeleteFileFolder(ctx, rootFolder.ID); !errors.Is(err, ErrFileFolderNotEmpty) {
		t.Fatalf("непустая папка удалилась: %v", err)
	}
	renamed, err := st.RenameFile(ctx, file.ID, "Отчёт-2.pdf")
	if err != nil || renamed.Name != "Отчёт-2.pdf" {
		t.Fatalf("переименование: %+v err=%v", renamed, err)
	}
	deleted, err := st.DeleteFile(ctx, file.ID)
	if err != nil || deleted.Blob != "blob-1" {
		t.Fatalf("удаление: %+v err=%v", deleted, err)
	}
	if _, err := st.GetFile(ctx, file.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("файл остался: %v", err)
	}
	if err := st.DeleteFileFolder(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteFileFolder(ctx, rootFolder.ID); err != nil {
		t.Fatal(err)
	}
}

func TestFileLinksAndExpiredAutoDelete(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "links.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	file, err := st.CreateFile(ctx, FileEntry{Name: "attachment.bin", Size: 10, Blob: "blob-att", AutoDelete: true})
	if err != nil {
		t.Fatal(err)
	}
	if !file.AutoDelete {
		t.Fatal("auto_delete не сохранился")
	}
	if err := st.CreateFileLink(ctx, "tok-1", file.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	link, err := st.GetFileLink(ctx, "tok-1")
	if err != nil || link.FileID != file.ID {
		t.Fatalf("ссылка: %+v, %v", link, err)
	}
	// Состарим файл и найдём его как просроченный.
	if _, err := st.db.ExecContext(ctx, "UPDATE files SET created_at = ? WHERE id = ?", time.Now().Add(-40*24*time.Hour).Unix(), file.ID); err != nil {
		t.Fatal(err)
	}
	ids, err := st.ListExpiredAutoDeleteFileIDs(ctx, time.Now().Add(-30*24*time.Hour).Unix())
	if err != nil || len(ids) != 1 || ids[0] != file.ID {
		t.Fatalf("просроченные: %v, %v", ids, err)
	}
	if _, err := st.DeleteFile(ctx, file.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetFileLink(ctx, "tok-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ссылка должна удалиться каскадом: %v", err)
	}
}
