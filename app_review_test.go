package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
	"github.com/wcz0/gradedesk/internal/pdf"
	"github.com/wcz0/gradedesk/internal/store"
)

func reviewBoxPtr(x0, y0, x1, y1 float64) *domain.NormBox {
	b := domain.NormBox{x0, y0, x1, y1}
	return &b
}

func reviewPaperFixture(pagePath string) []grading.PaperState {
	return []grading.PaperState{
		{
			ID:          "p1",
			Label:       "张三 卷",
			StudentName: "张三",
			StudentNo:   "01",
			Status:      grading.PaperDone,
			Pages: []grading.PaperPageState{
				{Path: pagePath, Name: "第 1 页", Width: 40, Height: 56},
				{Path: pagePath, Name: "第 2 页", Width: 40, Height: 56},
			},
			Results: []grading.QuestionResult{
				{
					QuestionID:    "q1",
					Verdict:       grading.VerdictCorrect,
					Transcription: "A",
					Primary:       grading.ReadingItem{ID: "q1", Transcription: "A", Verdict: grading.VerdictCorrect},
				},
				{
					QuestionID:    "q2",
					Verdict:       grading.VerdictNeedsReview,
					Transcription: "B?",
					NeedsReview:   true,
					ReviewReason:  "双审分歧",
					Primary:       grading.ReadingItem{ID: "q2", Transcription: "B", Verdict: grading.VerdictCorrect, Uncertain: true},
					DualReview: &grading.DualReviewRecord{
						Status:       grading.DualConflict,
						Primary:      grading.ReadingItem{ID: "q2", Transcription: "B", Verdict: grading.VerdictCorrect, Uncertain: true},
						Secondary:    grading.ReadingItem{ID: "q2", Transcription: "D", Verdict: grading.VerdictIncorrect},
						Note:         "两次判定不一致",
						FinalVerdict: grading.VerdictNeedsReview,
					},
				},
				{
					QuestionID:    "q3",
					Verdict:       grading.VerdictIncorrect,
					Transcription: "C",
				},
			},
		},
		{
			ID:     "p2",
			Label:  "李四 卷",
			Status: grading.PaperDone,
			Pages:  []grading.PaperPageState{{Path: pagePath, Name: "第 1 页", Width: 40, Height: 56}},
			Results: []grading.QuestionResult{
				{QuestionID: "q1", Verdict: grading.VerdictBlank},
			},
		},
	}
}

func TestStep4ReviewPaperFlow(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	closed := false
	closeApp := func() {
		if !closed {
			closed = true
			_ = app.classrooms.Close()
		}
	}
	t.Cleanup(closeApp)

	ws, err := app.SaveSheetPageImage(testSheetDataURL(t), "原卷第 1 页", "base")
	if err != nil {
		t.Fatalf("SaveSheetPageImage failed: %v", err)
	}
	pagePath := ws.Sheets[0].Path
	ws.Title = "四年级英语核对"
	ws.SubjectName = "英语"
	ws.Paper = domain.PaperSize{WidthMM: 210, HeightMM: 297}
	ws.Questions = []domain.Question{
		{ID: "q1", Ordinal: 1, Page: 1, Type: "选择", Prompt: "选择正确单词", Answer: "A", MarkBox: reviewBoxPtr(0.2, 0.2, 0.28, 0.26), Confirmed: true},
		{ID: "q2", Ordinal: 2, Page: 1, Type: "拼写", Prompt: "拼写 book", Answer: "book", BBox: reviewBoxPtr(0.4, 0.4, 0.6, 0.5), Confirmed: true},
		{ID: "q3", Ordinal: 3, Page: 2, Type: "语法", Prompt: "第三人称单数", Answer: "goes", MarkBox: reviewBoxPtr(0.3, 0.3, 0.38, 0.36), Confirmed: true},
	}
	ws.Papers = reviewPaperFixture(pagePath)
	if _, err := app.SaveWorkspace(ws); err != nil {
		t.Fatalf("SaveWorkspace failed: %v", err)
	}

	state := app.GetReviewState()
	if state.Source != "papers" || len(state.Papers) != 2 {
		t.Fatalf("unexpected review state source/papers: %+v", state)
	}
	if state.OffsetXMM != 0 || state.OffsetYMM != 0 {
		t.Fatalf("expected zero default offset, got (%v, %v)", state.OffsetXMM, state.OffsetYMM)
	}
	first := state.Papers[0]
	if first.ID != "p1" || first.Label != "张三 卷" || len(first.Pages) != 2 || len(first.Questions) != 3 {
		t.Fatalf("unexpected first review paper: %+v", first)
	}
	q1, q2, q3 := first.Questions[0], first.Questions[1], first.Questions[2]
	if q1.MarkBox != (domain.NormBox{0.2, 0.2, 0.28, 0.26}) || q1.Pending || !q1.HasResult || q1.Overridden || q1.CanUndo {
		t.Fatalf("unexpected q1 review info: %+v", q1)
	}
	// q2 只有题框 BBox：应回退为居中 72% 套印落点框。
	wantQ2Box := domain.NormBox{0.428, 0.414, 0.572, 0.486}
	for i := range wantQ2Box {
		if diff := q2.MarkBox[i] - wantQ2Box[i]; diff < -1e-9 || diff > 1e-9 {
			t.Fatalf("unexpected q2 fallback mark box: %+v", q2.MarkBox)
		}
	}
	if !q2.HasResult || !q2.Pending || q2.Verdict != string(grading.VerdictNeedsReview) {
		t.Fatalf("unexpected q2 pending state: %+v", q2)
	}
	if q2.DualReview == nil || q2.DualReview.Status != grading.DualConflict ||
		q2.DualReview.Primary.Transcription != "B" || q2.DualReview.Secondary.Verdict != grading.VerdictIncorrect {
		t.Fatalf("dual review comparison missing in review state: %+v", q2.DualReview)
	}
	if q3.Page != 2 || q3.Ordinal != 3 {
		t.Fatalf("unexpected q3 page/ordinal: %+v", q3)
	}

	// 首次导出偏移为 0 的套印 PDF 作为基线。
	basePath, err := app.ExportReviewOverlayPDF("p1", "p1-base.pdf")
	if err != nil {
		t.Fatalf("ExportReviewOverlayPDF base failed: %v", err)
	}
	baseBytes := hasPDFMagic(t, basePath)
	if got := bytes.Count(baseBytes, []byte("/Type /Page /Parent")); got != 2 {
		t.Fatalf("expected 2 overlay pages for p1, got %d", got)
	}

	// 人工改判待复核题：保存、刷新汇总并保留撤销/恢复状态。
	state, err = app.OverridePaperVerdict("p1", "q2", string(grading.VerdictCorrect))
	if err != nil {
		t.Fatalf("OverridePaperVerdict failed: %v", err)
	}
	q2 = state.Papers[0].Questions[1]
	if q2.Verdict != string(grading.VerdictCorrect) || q2.Pending || !q2.Overridden || !q2.CanUndo || q2.CanRestore {
		t.Fatalf("unexpected q2 after override: %+v", q2)
	}
	if q2.TeacherVerdict != string(grading.VerdictCorrect) {
		t.Fatalf("expected teacher verdict recorded, got %+v", q2)
	}
	if state.Papers[0].Summary == nil || state.Papers[0].Summary.Correct != 2 || state.Papers[0].Summary.Incorrect != 1 || state.Papers[0].Summary.NeedsReview != 0 {
		t.Fatalf("paper summary not refreshed after override: %+v", state.Papers[0].Summary)
	}
	// 第二份试卷未受影响。
	if state.Papers[1].Questions[0].Verdict != string(grading.VerdictBlank) {
		t.Fatalf("second paper should stay unchanged: %+v", state.Papers[1].Questions[0])
	}

	// 关闭并重开应用验证改判历史已落盘。
	closeApp()
	app = newAppWithDir(dir)
	closed = false
	state = app.GetReviewState()
	q2 = state.Papers[0].Questions[1]
	if q2.Verdict != string(grading.VerdictCorrect) || !q2.Overridden || !q2.CanUndo {
		t.Fatalf("override history did not persist: %+v", q2)
	}

	// 撤销单题改判：回到原始待复核状态，并可再次恢复。
	state, err = app.UndoPaperVerdict("p1", "q2")
	if err != nil {
		t.Fatalf("UndoPaperVerdict failed: %v", err)
	}
	q2 = state.Papers[0].Questions[1]
	if q2.Verdict != string(grading.VerdictNeedsReview) || !q2.Pending || q2.Overridden || q2.CanUndo || !q2.CanRestore {
		t.Fatalf("unexpected q2 after undo: %+v", q2)
	}
	if q2.TeacherVerdict != string(grading.VerdictCorrect) {
		t.Fatalf("teacher verdict lost after undo: %+v", q2)
	}
	if state.Papers[0].Summary == nil || state.Papers[0].Summary.Correct != 1 || state.Papers[0].Summary.NeedsReview != 1 {
		t.Fatalf("paper summary not refreshed after undo: %+v", state.Papers[0].Summary)
	}

	state, err = app.RestorePaperVerdict("p1", "q2")
	if err != nil {
		t.Fatalf("RestorePaperVerdict failed: %v", err)
	}
	q2 = state.Papers[0].Questions[1]
	if q2.Verdict != string(grading.VerdictCorrect) || !q2.Overridden || !q2.CanUndo || q2.CanRestore {
		t.Fatalf("unexpected q2 after restore: %+v", q2)
	}
	if _, err := app.RestorePaperVerdict("p1", "q2"); err == nil {
		t.Fatal("expected duplicate restore while override active to fail")
	}

	// 撤销后再改判为半对：原始快照保持首次改判前的 AI 判定。
	if _, err := app.UndoPaperVerdict("p1", "q2"); err != nil {
		t.Fatalf("second undo failed: %v", err)
	}
	state, err = app.OverridePaperVerdict("p1", "q2", string(grading.VerdictPartial))
	if err != nil {
		t.Fatalf("second override failed: %v", err)
	}
	q2 = state.Papers[0].Questions[1]
	if q2.Verdict != string(grading.VerdictPartial) || q2.TeacherVerdict != string(grading.VerdictPartial) {
		t.Fatalf("unexpected q2 after re-override: %+v", q2)
	}
	if _, err := app.UndoPaperVerdict("p1", "q2"); err != nil {
		t.Fatalf("third undo failed: %v", err)
	}
	state = app.GetReviewState()
	q2 = state.Papers[0].Questions[1]
	if q2.Verdict != string(grading.VerdictNeedsReview) {
		t.Fatalf("original verdict snapshot corrupted: %+v", q2)
	}

	// 非法参数与无历史改判的错误处理。
	if _, err := app.OverridePaperVerdict("p1", "q2", "maybe"); err == nil {
		t.Fatal("expected invalid verdict rejection")
	}
	if _, err := app.OverridePaperVerdict("p1", "missing", "correct"); err == nil {
		t.Fatal("expected missing question rejection")
	}
	if _, err := app.OverridePaperVerdict("nope", "q2", "correct"); err == nil {
		t.Fatal("expected missing paper rejection")
	}
	if _, err := app.UndoPaperVerdict("p1", "q1"); err == nil {
		t.Fatal("expected undo without override to fail")
	}
	if _, err := app.RestorePaperVerdict("p1", "q1"); err == nil {
		t.Fatal("expected restore without override history to fail")
	}
	if _, err := app.ExportReviewOverlayPDF("nope", "x.pdf"); err == nil {
		t.Fatal("expected export for unknown paper to fail")
	}

	// 整批 X/Y 偏移校验、持久化与套印输出联动。
	if _, err := app.SaveMarkOffset(30, 0); err == nil {
		t.Fatal("expected out-of-range X offset rejection")
	}
	if _, err := app.SaveMarkOffset(0, -26); err == nil {
		t.Fatal("expected out-of-range Y offset rejection")
	}
	state, err = app.SaveMarkOffset(3.004, -1.255)
	if err != nil {
		t.Fatalf("SaveMarkOffset failed: %v", err)
	}
	if state.OffsetXMM != 3 || state.OffsetYMM != -1.25 {
		t.Fatalf("offset should be persisted rounded to 0.01mm: (%v, %v)", state.OffsetXMM, state.OffsetYMM)
	}
	// 偏移在所有套印导出路径生效：核对导出与原笔套印 PDF 字节应随之变化。
	offsetPath, err := app.ExportReviewOverlayPDF("p1", "p1-offset.pdf")
	if err != nil {
		t.Fatalf("ExportReviewOverlayPDF offset failed: %v", err)
	}
	offsetBytes := hasPDFMagic(t, offsetPath)
	if bytes.Equal(baseBytes, offsetBytes) {
		t.Fatal("expected review overlay PDF to shift when X/Y offset changes")
	}
	wsNow := app.GetWorkspace()
	if wsNow.MarkOffsetXMM != 3 || wsNow.MarkOffsetYMM != -1.25 {
		t.Fatalf("offset not persisted in workspace: %+v", wsNow.MarkOffsetXMM)
	}
	if wsNow.Papers[0].Results[1].Original == nil || wsNow.Papers[0].Results[1].Original.Verdict != grading.VerdictNeedsReview {
		t.Fatalf("original verdict snapshot not persisted: %+v", wsNow.Papers[0].Results[1])
	}
}

func TestStep4ReviewWorkspaceFallback(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	ws, err := app.LoadSampleAssignment()
	if err != nil || len(ws.Questions) == 0 {
		t.Fatalf("LoadSampleAssignment failed: %v", err)
	}
	out, err := app.RunDemoGrading()
	if err != nil {
		t.Fatalf("RunDemoGrading failed: %v", err)
	}
	ws = out.Workspace
	if _, err := app.SaveSheetPageImage(testSheetDataURL(t), "示范底图", "base"); err != nil {
		t.Fatalf("SaveSheetPageImage failed: %v", err)
	}

	state := app.GetReviewState()
	if state.Source != "workspace" || len(state.Papers) != 1 || state.Papers[0].ID != reviewWorkspacePaperID {
		t.Fatalf("unexpected workspace review state: %+v", state)
	}
	paper := state.Papers[0]
	if len(paper.Questions) != len(ws.Questions) || len(paper.Pages) != 1 || paper.Pages[0].Name != "示范底图" {
		t.Fatalf("unexpected workspace fallback paper: %+v", paper)
	}
	// 工作区虚拟卷的原卷预览应回退到第 1 步底图页面。
	previewURL, err := app.GetPaperPagePreview(reviewWorkspacePaperID, 0, 200)
	if err != nil || !strings.HasPrefix(previewURL, "data:image/jpeg;base64,") {
		t.Fatalf("workspace review preview failed: prefix=%q err=%v", previewURL[:min(24, len(previewURL))], err)
	}
	if _, err := app.GetPaperPagePreview(reviewWorkspacePaperID, 1, 200); err == nil {
		t.Fatal("expected out-of-range workspace preview to fail")
	}
	pendingIdx := -1
	for i, q := range paper.Questions {
		if q.Pending {
			pendingIdx = i
			break
		}
	}
	if pendingIdx < 0 {
		t.Fatalf("expected demo grading to leave a pending question: %+v", paper.Questions)
	}
	targetID := paper.Questions[pendingIdx].ID
	if state.Papers[0].Questions[pendingIdx].DualReview != nil {
		// 离线演示不启用双审，但字段仍需可序列化；此处仅确保非 nil 时数据结构完整。
		_ = state.Papers[0].Questions[pendingIdx].DualReview.Status
	}

	if _, err := app.OverridePaperVerdict(reviewWorkspacePaperID, targetID, string(grading.VerdictIncorrect)); err != nil {
		t.Fatalf("workspace override failed: %v", err)
	}
	state = app.GetReviewState()
	item := state.Papers[0].Questions[pendingIdx]
	if item.Verdict != string(grading.VerdictIncorrect) || item.Pending || !item.Overridden || !item.CanUndo {
		t.Fatalf("unexpected workspace question after override: %+v", item)
	}
	if _, err := app.UndoPaperVerdict("", targetID); err != nil {
		t.Fatalf("workspace undo failed: %v", err)
	}
	state = app.GetReviewState()
	item = state.Papers[0].Questions[pendingIdx]
	if item.Verdict != string(grading.VerdictNeedsReview) || !item.Pending || !item.CanRestore {
		t.Fatalf("unexpected workspace question after undo: %+v", item)
	}
	if _, err := app.RestorePaperVerdict(reviewWorkspacePaperID, targetID); err != nil {
		t.Fatalf("workspace restore failed: %v", err)
	}

	// 工作区虚拟卷导出应先于偏移保存生成基线，再验证偏移影响全部套印导出。
	zeroOverlay, err := app.ExportReviewOverlayPDF(reviewWorkspacePaperID, "workspace-zero.pdf")
	if err != nil {
		t.Fatalf("workspace review export failed: %v", err)
	}
	zeroBytes := hasPDFMagic(t, zeroOverlay)
	zeroPrint, err := app.ExportPrintOverlayPDF(PrintOverlayRequest{Numbers: "1", Mode: "all", Filename: "print-zero.pdf"})
	if err != nil {
		t.Fatalf("print overlay export failed: %v", err)
	}
	zeroPrintBytes := hasPDFMagic(t, zeroPrint.Path)

	if _, err := app.SaveMarkOffset(2.5, 1.5); err != nil {
		t.Fatalf("SaveMarkOffset failed: %v", err)
	}
	offsetOverlay, err := app.ExportReviewOverlayPDF(reviewWorkspacePaperID, "workspace-offset.pdf")
	if err != nil {
		t.Fatalf("workspace review export after offset failed: %v", err)
	}
	if bytes.Equal(zeroBytes, hasPDFMagic(t, offsetOverlay)) {
		t.Fatal("workspace ExportOverlayPDF should reflect saved X/Y offset")
	}
	offsetPrint, err := app.ExportPrintOverlayPDF(PrintOverlayRequest{Numbers: "1", Mode: "all", Filename: "print-offset.pdf"})
	if err != nil {
		t.Fatalf("print overlay export after offset failed: %v", err)
	}
	if bytes.Equal(zeroPrintBytes, hasPDFMagic(t, offsetPrint.Path)) {
		t.Fatal("ExportPrintOverlayPDF should reflect saved X/Y offset")
	}
	// 预览状态（ReviewState）必须返回与导出保存值一致的偏移。
	state = app.GetReviewState()
	if state.OffsetXMM != 2.5 || state.OffsetYMM != 1.5 {
		t.Fatalf("review state offset mismatch: (%v, %v)", state.OffsetXMM, state.OffsetYMM)
	}
}

func TestStep4ReviewMarkBoxSharedWithExport(t *testing.T) {
	page := grading.PaperPageState{Path: "unused.jpg", Name: "第 1 页", Width: 40, Height: 56}
	ws := store.DefaultWorkspace()
	ws.Title = "套印落点同源"
	ws.Questions = []domain.Question{
		{ID: "q1", Ordinal: 1, Page: 1, Type: "选择", Prompt: "题1", Answer: "A", MarkBox: reviewBoxPtr(0.2, 0.2, 0.28, 0.26)},
		{ID: "q2", Ordinal: 2, Page: 1, Type: "拼写", Prompt: "题2", Answer: "book", BBox: reviewBoxPtr(0.4, 0.4, 0.6, 0.5)},
		{ID: "q3", Ordinal: 3, Page: 2, Type: "语法", Prompt: "题3", Answer: "goes"},
	}
	ws.Papers = []grading.PaperState{{
		ID:     "p1",
		Label:  "落点测试卷",
		Status: grading.PaperDone,
		Pages:  []grading.PaperPageState{page, page},
		Results: []grading.QuestionResult{
			{QuestionID: "q1", Verdict: grading.VerdictCorrect},
			{QuestionID: "q2", Verdict: grading.VerdictNeedsReview, NeedsReview: true},
			{QuestionID: "q3", Verdict: grading.VerdictIncorrect},
		},
	}}
	state := buildReviewState(ws)
	sheets := buildReviewOverlaySheets(ws, ws.Papers[0].Results, len(ws.Papers[0].Pages))
	if len(sheets) != 2 || len(sheets[0].Marks) != 2 || len(sheets[1].Marks) != 1 {
		t.Fatalf("unexpected overlay sheets: %+v", sheets)
	}
	// 待复核结论在套印时归一化为 needs_review 圈记；预览/导出落点框必须完全一致。
	seen := map[string]pdf.MarkItem{}
	for _, sheet := range sheets {
		for _, mark := range sheet.Marks {
			seen[mark.QuestionID] = mark
		}
	}
	if seen["q2"].Verdict != string(grading.VerdictNeedsReview) {
		t.Fatalf("pending verdict should normalize to needs_review: %+v", seen["q2"])
	}
	for _, q := range state.Papers[0].Questions {
		mark, ok := seen[q.ID]
		if !ok {
			t.Fatalf("question %s missing from overlay export marks", q.ID)
		}
		if mark.MarkBox != q.MarkBox {
			t.Fatalf("preview/export mark box mismatch for %s: %+v vs %+v", q.ID, mark.MarkBox, q.MarkBox)
		}
	}
}
