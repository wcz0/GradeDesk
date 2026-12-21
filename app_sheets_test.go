package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeTestPNG(t *testing.T, dir, name string, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: 220, B: 240, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode failed: %v", err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write png failed: %v", err)
	}
	return path
}

func TestSheetImportRotateReorderDelete(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	if _, err := app.PickSheetFiles(); err == nil {
		t.Fatal("expected PickSheetFiles to fail without window context")
	}

	srcDir := t.TempDir()
	pngPath := makeTestPNG(t, srcDir, "base-page.png", 120, 80)

	ws, err := app.ImportSheetFiles([]string{pngPath}, SheetKindBase)
	if err != nil {
		t.Fatalf("ImportSheetFiles failed: %v", err)
	}
	if len(ws.Sheets) != 1 {
		t.Fatalf("expected 1 sheet, got %d", len(ws.Sheets))
	}
	first := ws.Sheets[0]
	if first.Kind != SheetKindBase || first.Name != "base-page.png" || first.Rotation != 0 {
		t.Fatalf("unexpected imported sheet: %+v", first)
	}
	if first.Width != 120 || first.Height != 80 {
		t.Fatalf("unexpected dimensions: %dx%d", first.Width, first.Height)
	}
	if info, statErr := os.Stat(first.Path); statErr != nil || info.Size() == 0 {
		t.Fatalf("normalized sheet file missing: %v", statErr)
	}
	if !app.isOwnedSheetFile(first.Path) {
		t.Fatalf("sheet file should live under dataDir/sheets: %s", first.Path)
	}

	// PDF 不在此入口处理：应给出明确提示且不改变页面列表。
	if _, err := app.ImportSheetFiles([]string{"fake.pdf"}, SheetKindTeacher); err == nil || !strings.Contains(err.Error(), "PDF") {
		t.Fatalf("expected PDF rejection hint, got %v", err)
	}

	// 模拟前端 pdf.js 渲染回传的页面图片。
	img := image.NewRGBA(image.Rect(0, 0, 60, 200))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode failed: %v", err)
	}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	ws, err = app.SaveSheetPageImage(dataURL, "teacher.pdf 第 1 页", SheetKindTeacher)
	if err != nil {
		t.Fatalf("SaveSheetPageImage failed: %v", err)
	}
	if len(ws.Sheets) != 2 || ws.Sheets[1].Kind != SheetKindTeacher || ws.Sheets[1].Width != 60 || ws.Sheets[1].Height != 200 {
		t.Fatalf("unexpected sheets after pdf page save: %+v", ws.Sheets)
	}
	second := ws.Sheets[1]
	if _, err := app.SaveSheetPageImage("data:text/plain;base64,AAAA", "x", SheetKindBase); err == nil {
		t.Fatal("expected non-image data URL to be rejected")
	}

	// 预览缩略图限制最长边。
	preview, err := app.GetSheetPagePreview(second.ID, 100)
	if err != nil {
		t.Fatalf("GetSheetPagePreview failed: %v", err)
	}
	if !strings.HasPrefix(preview, "data:image/jpeg;base64,") {
		t.Fatalf("unexpected preview header: %.30s", preview)
	}
	rawPreview, decErr := base64.StdEncoding.DecodeString(strings.TrimPrefix(preview, "data:image/jpeg;base64,"))
	if decErr != nil {
		t.Fatalf("preview base64 decode failed: %v", decErr)
	}
	pimg, _, decErr := image.Decode(bytes.NewReader(rawPreview))
	if decErr != nil {
		t.Fatalf("preview decode failed: %v", decErr)
	}
	if b := pimg.Bounds(); b.Dx() != 30 || b.Dy() != 100 {
		t.Fatalf("expected preview 30x100, got %dx%d", b.Dx(), b.Dy())
	}

	// 顺时针旋转 90°：宽高互换，累计角度更新。
	ws, err = app.RotateSheetPage(first.ID, 1)
	if err != nil {
		t.Fatalf("RotateSheetPage failed: %v", err)
	}
	rotated := ws.Sheets[0]
	if rotated.Rotation != 90 || rotated.Width != 80 || rotated.Height != 120 {
		t.Fatalf("unexpected rotated sheet: %+v", rotated)
	}

	// 顺序调整：把第 2 页提到第 1 页前面。
	ws, err = app.ReorderSheetPages([]string{second.ID, first.ID})
	if err != nil {
		t.Fatalf("ReorderSheetPages failed: %v", err)
	}
	if ws.Sheets[0].ID != second.ID || ws.Sheets[1].ID != first.ID {
		t.Fatalf("reorder not applied: %+v", ws.Sheets)
	}

	// 删除页面同时移除规范化文件，但保留用户原始文件。
	removedPath := rotated.Path
	ws, err = app.DeleteSheetPage(first.ID)
	if err != nil {
		t.Fatalf("DeleteSheetPage failed: %v", err)
	}
	if len(ws.Sheets) != 1 || ws.Sheets[0].ID != second.ID {
		t.Fatalf("unexpected sheets after delete: %+v", ws.Sheets)
	}
	if _, statErr := os.Stat(removedPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected normalized file removed, got %v", statErr)
	}
	if _, statErr := os.Stat(pngPath); statErr != nil {
		t.Fatalf("source png should be kept: %v", statErr)
	}

	// 重新加载确认持久化到当前工作区。
	reloaded := app.GetWorkspace()
	if len(reloaded.Sheets) != 1 || reloaded.Sheets[0].ID != second.ID {
		t.Fatalf("sheets not persisted across reload: %+v", reloaded.Sheets)
	}

	// PDF 读取接口：仅允许 .pdf，并返回原始字节的 Base64。
	pdfPath := filepath.Join(srcDir, "paper.pdf")
	pdfRaw := []byte("%PDF-1.4 test")
	if err := os.WriteFile(pdfPath, pdfRaw, 0o600); err != nil {
		t.Fatalf("write pdf failed: %v", err)
	}
	b64, err := app.ReadLocalPDFBase64(pdfPath)
	if err != nil {
		t.Fatalf("ReadLocalPDFBase64 failed: %v", err)
	}
	decoded, _ := base64.StdEncoding.DecodeString(b64)
	if !bytes.Equal(decoded, pdfRaw) {
		t.Fatalf("pdf base64 mismatch: %q", decoded)
	}
	if _, err := app.ReadLocalPDFBase64(pngPath); err == nil {
		t.Fatal("expected non-pdf path to be rejected")
	}
}
