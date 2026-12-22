package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRenameClassAndValidateOpenPath(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	cid, err := app.CreateClass("六年级一班")
	if err != nil {
		t.Fatalf("CreateClass failed: %v", err)
	}
	if _, err := app.RenameClass(cid, "六年级一班（更新）"); err != nil {
		t.Fatalf("RenameClass failed: %v", err)
	}
	list, err := app.ListClasses(false)
	if err != nil || len(list) != 1 || list[0].Name != "六年级一班（更新）" {
		t.Fatalf("expected renamed class, got %+v err=%v", list, err)
	}
	if err := app.SetClassArchived(cid, true); err != nil {
		t.Fatalf("SetClassArchived failed: %v", err)
	}
	active, _ := app.ListClasses(false)
	all, _ := app.ListClasses(true)
	if len(active) != 0 || len(all) != 1 || !all[0].Archived {
		t.Fatalf("expected class archived: active=%d all=%+v", len(active), all)
	}
	if _, _, err := validateExistingLocalPath(filepath.Join(dir, "missing.pdf")); err == nil {
		t.Fatal("expected missing path rejected")
	}
	if _, _, err := validateExistingLocalPath("bad\npath"); err == nil {
		t.Fatal("expected control character path rejected")
	}
}

func TestImportUploadedPhotosBoundaryAndSuccess(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	outside := makeTestPNG(t, t.TempDir(), "outside.png", 400, 500)
	if _, err := app.ImportUploadedPhotos([]string{outside}); err == nil {
		t.Fatal("expected file outside uploads directory rejected")
	}

	uploadDir := filepath.Join(dir, "uploads", "20261222-093000")
	if err := os.MkdirAll(uploadDir, 0o755); err != nil {
		t.Fatalf("mkdir uploadDir: %v", err)
	}
	inside := makeTestPNG(t, uploadDir, "photo1.png", 500, 700)
	ws, err := app.ImportUploadedPhotos([]string{inside})
	if err != nil {
		t.Fatalf("ImportUploadedPhotos failed: %v", err)
	}
	if len(ws.Papers) != 1 || len(ws.Papers[0].Pages) != 1 {
		t.Fatalf("expected 1 paper imported from upload photo, got %+v", ws.Papers)
	}
}
