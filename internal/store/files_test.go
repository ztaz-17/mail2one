package store

import (
	"context"
	"errors"
	"testing"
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
