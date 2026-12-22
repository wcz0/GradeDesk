package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"strings"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func boxPtr(x0, y0, x1, y1 float64) *domain.NormBox {
	b := domain.NormBox{x0, y0, x1, y1}
	return &b
}

func TestSaveQuestionsNormalizeAndPersist(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	if _, err := app.LoadSampleAssignment(); err != nil {
		t.Fatalf("LoadSampleAssignment failed: %v", err)
	}
	if _, err := app.RunDemoGrading(); err != nil {
		t.Fatalf("RunDemoGrading failed: %v", err)
	}
	wsBefore := app.GetWorkspace()
	keptID := wsBefore.Questions[0].ID

	// 保留一题（兜底保留其批改结果），其余删除；坐标端点颠倒应被纠正，空 ID 自动生成，ordinal 顺序重排。
	saved, err := app.SaveQuestions([]domain.Question{
		{
			ID:        keptID,
			Ordinal:   9,
			Page:      0,
			Type:      "single_choice",
			Prompt:    "  第一题  ",
			Answer:    strings.Repeat("a", 260),
			Rubric:    "要点",
			BBox:      boxPtr(0.8, 0.6, 0.2, 0.1),
			MarkBox:   boxPtr(0.70, 0.16, 0.78, 0.19),
			Confirmed: true,
		},
		{Type: "", Page: 2, Answer: "T", BBox: boxPtr(10, 20, 90, 40)},
	})
	if err != nil {
		t.Fatalf("SaveQuestions failed: %v", err)
	}
	if len(saved.Questions) != 2 {
		t.Fatalf("expected 2 questions, got %d", len(saved.Questions))
	}
	q0 := saved.Questions[0]
	if q0.ID != keptID || q0.Ordinal != 1 || q0.Page != 1 || q0.Type != "choice" || q0.Prompt != "第一题" || !q0.Confirmed {
		t.Fatalf("unexpected normalized question: %+v", q0)
	}
	if len([]rune(q0.Answer)) != 200 {
		t.Fatalf("expected answer clipped to 200 runes, got %d", len([]rune(q0.Answer)))
	}
	if q0.BBox == nil || *q0.BBox != (domain.NormBox{0.2, 0.1, 0.8, 0.6}) {
		t.Fatalf("reversed bbox not corrected: %+v", q0.BBox)
	}
	q1 := saved.Questions[1]
	if q1.ID == "" || q1.Ordinal != 2 || q1.Page != 2 || q1.Type != "short" || q1.Confirmed {
		t.Fatalf("unexpected second question: %+v", q1)
	}
	if q1.BBox == nil || abs(q1.BBox[0]-0.1) > 1e-9 || abs(q1.BBox[2]-0.9) > 1e-9 {
		t.Fatalf("percent bbox not normalized: %+v", q1.BBox)
	}
	// 已删除题目对应的旧批改结果应被清理，仅保留仍存在的题目。
	if len(saved.Results) != 1 || saved.Results[0].QuestionID != keptID {
		t.Fatalf("expected orphan results dropped, got %+v", saved.Results)
	}
	// 重新读取确认落盘。
	reloaded := app.GetWorkspace()
	if len(reloaded.Questions) != 2 || reloaded.Questions[1].ID != saved.Questions[1].ID || !reloaded.Questions[0].Confirmed {
		t.Fatalf("questions not persisted across reload: %+v", reloaded.Questions)
	}

	// 重复 ID、无效题框应被拒绝且不破坏已保存数据。
	if _, err := app.SaveQuestions([]domain.Question{{ID: "dup", BBox: boxPtr(0.1, 0.1, 0.2, 0.2)}, {ID: "dup", BBox: boxPtr(0.1, 0.1, 0.2, 0.2)}}); err == nil {
		t.Fatal("expected duplicate ID rejected")
	}
	if _, err := app.SaveQuestions([]domain.Question{{ID: "bad", BBox: boxPtr(0.1, 0.1, 0.1001, 0.1001)}}); err == nil {
		t.Fatal("expected invalid bbox rejected")
	}
	if after := app.GetWorkspace(); len(after.Questions) != 2 {
		t.Fatalf("rejected save should not modify workspace: %+v", after.Questions)
	}
}

func TestAIDraftQuestionsValidationAndSheetImage(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	app.state.SetSecretBackend(newMemSecretBackend())
	t.Cleanup(func() { _ = app.classrooms.Close() })

	// 未配置 API Key 时应直接拒绝，不发起网络请求。
	if _, err := app.AIDraftQuestions("", 1); err == nil || !strings.Contains(err.Error(), "API Key") {
		t.Fatalf("expected API Key validation error, got %v", err)
	}

	cfg := app.GetModelConfig()
	cfg.APIKeys = "sk-test-placeholder"
	cfg.AllowEmptyKey = true
	cfg.BaseURL = "https://dashscope.aliyuncs.com/compatible-mode/v1"
	if _, err := app.SaveModelConfig(cfg); err != nil {
		t.Fatalf("SaveModelConfig failed: %v", err)
	}
	// 没有任何底图时应提示先导入第 1 步底图，不发起网络请求。
	if _, err := app.AIDraftQuestions("", 1); err == nil || !strings.Contains(err.Error(), "底图") {
		t.Fatalf("expected missing sheet error, got %v", err)
	}

	// 导入一张底图后，拆题请求图像应被缩放到长边上限 1600 并编码为 JPEG。
	srcDir := t.TempDir()
	pngPath := makeTestPNG(t, srcDir, "big-base.png", 1800, 900)
	ws, err := app.ImportSheetFiles([]string{pngPath}, SheetKindBase)
	if err != nil || len(ws.Sheets) != 1 {
		t.Fatalf("ImportSheetFiles failed: %v sheets=%d", err, len(ws.Sheets))
	}
	page := ws.Sheets[0]
	if page.Width != 1800 || page.Height != 900 {
		t.Fatalf("unexpected imported size %dx%d", page.Width, page.Height)
	}
	raw, err := draftSheetImage(page.Path)
	if err != nil {
		t.Fatalf("draftSheetImage failed: %v", err)
	}
	if len(raw) == 0 || raw[0] != 0xFF || raw[1] != 0xD8 {
		t.Fatalf("expected JPEG bytes from draftSheetImage, got %d bytes", len(raw))
	}
	selected, ok := selectDraftSheet(ws.Sheets, "")
	if !ok || selected.ID != page.ID {
		t.Fatalf("selectDraftSheet should fall back to base page: %+v ok=%v", selected, ok)
	}
	if _, ok := selectDraftSheet(ws.Sheets, "missing-id"); ok {
		t.Fatal("unknown sheet ID should not resolve")
	}
}

func TestGetSheetPagePreviewSupportsCanvasResolution(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	srcDir := t.TempDir()
	pngPath := makeTestPNG(t, srcDir, "canvas-base.png", 1200, 600)
	ws, err := app.ImportSheetFiles([]string{pngPath}, SheetKindBase)
	if err != nil || len(ws.Sheets) != 1 {
		t.Fatalf("ImportSheetFiles failed: %v", err)
	}
	preview, err := app.GetSheetPagePreview(ws.Sheets[0].ID, 1800)
	if err != nil {
		t.Fatalf("GetSheetPagePreview failed: %v", err)
	}
	img, err := decodePreviewJPEG(preview)
	if err != nil {
		t.Fatalf("preview decode failed: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 1200 || b.Dy() != 600 {
		t.Fatalf("expected canvas preview kept at 1200x600 (cap 2048), got %dx%d", b.Dx(), b.Dy())
	}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func decodePreviewJPEG(dataURL string) (image.Image, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(dataURL, "data:image/jpeg;base64,"))
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	return img, err
}
