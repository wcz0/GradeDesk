package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
	"github.com/wcz0/gradedesk/internal/store"
)

func makePaperScanPNG(t *testing.T, dir, name string, content bool) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 120, 170))
	for y := 0; y < 170; y++ {
		for x := 0; x < 120; x++ {
			img.Set(x, y, color.RGBA{R: 248, G: 248, B: 248, A: 255})
		}
	}
	if content {
		dark := color.RGBA{R: 24, G: 24, B: 24, A: 255}
		for y := 20; y < 90; y++ {
			for x := 15; x < 105; x++ {
				img.Set(x, y, dark)
			}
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

func makeScannedPDF(t *testing.T, dir, name string, pageImagePath string) string {
	t.Helper()
	raw, err := os.ReadFile(pageImagePath)
	if err != nil {
		t.Fatalf("read png failed: %v", err)
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode png failed: %v", err)
	}
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("jpeg encode failed: %v", err)
	}
	var pdfBuf bytes.Buffer
	pdfBuf.WriteString("%PDF-1.4\n1 0 obj\n<< /Type /XObject /Subtype /Image /Filter /DCTDecode /Length ")
	pdfBuf.WriteString(strconv.Itoa(jb.Len()))
	pdfBuf.WriteString(" >>\nstream\n")
	pdfBuf.Write(jb.Bytes())
	pdfBuf.WriteString("\nendstream\nendobj\n%%EOF\n")
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, pdfBuf.Bytes(), 0o600); err != nil {
		t.Fatalf("write pdf failed: %v", err)
	}
	return path
}

func TestPaperStackImportSplitExcludeDelete(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	if _, err := app.PickPaperFiles(); err == nil {
		t.Fatal("expected PickPaperFiles to fail without window context")
	}
	if _, err := app.ImportPaperStack(nil, true); err == nil {
		t.Fatal("expected empty path list to be rejected")
	}

	srcDir := t.TempDir()
	frontA := makePaperScanPNG(t, srcDir, "a-front.png", true)
	backA := makePaperScanPNG(t, srcDir, "a-back.png", true)
	blank1 := makePaperScanPNG(t, srcDir, "blank-1.png", false)
	blank2 := makePaperScanPNG(t, srcDir, "blank-2.png", false)

	// 双面交替：前两页拆为第一份学生试卷（正/背），两页空白自动成卷并标记排除。
	ws, err := app.ImportPaperStack([]string{frontA, backA, blank1, blank2}, true)
	if err != nil {
		t.Fatalf("ImportPaperStack duplex failed: %v", err)
	}
	if len(ws.Papers) != 2 {
		t.Fatalf("expected 2 duplex papers, got %d", len(ws.Papers))
	}
	first := ws.Papers[0]
	if first.Excluded || len(first.Pages) != 2 || first.Status != grading.PaperPending || first.Label != "a-front.png" {
		t.Fatalf("unexpected first paper: %+v", first)
	}
	if first.Pages[0].Blank || first.Pages[1].Blank || first.Pages[0].InkCoverage <= 0.05 {
		t.Fatalf("content pages should be non-blank with ink coverage: %+v", first.Pages)
	}
	if first.Pages[0].Width != 120 || first.Pages[0].Height != 170 {
		t.Fatalf("unexpected page dimensions: %+v", first.Pages[0])
	}
	for _, page := range first.Pages {
		if !strings.HasPrefix(filepath.Clean(page.Path), filepath.Clean(filepath.Join(dir, "papers"))) {
			t.Fatalf("paper page should live under dataDir/papers: %s", page.Path)
		}
		if !app.isOwnedPaperFile(page.Path) {
			t.Fatalf("isOwnedPaperFile should accept owned page: %s", page.Path)
		}
		if info, statErr := os.Stat(page.Path); statErr != nil || info.Size() == 0 {
			t.Fatalf("normalized page file missing: %v", statErr)
		}
	}
	second := ws.Papers[1]
	if !second.Excluded || second.ExcludeReason != "blank" || len(second.Pages) != 2 || !second.Pages[0].Blank {
		t.Fatalf("expected blank paper auto excluded: %+v", second)
	}

	// 单面导入追加到已有列表，不影响已拆分试卷。
	ws, err = app.ImportPaperStack([]string{frontA}, false)
	if err != nil {
		t.Fatalf("ImportPaperStack single-sided failed: %v", err)
	}
	if len(ws.Papers) != 3 || len(ws.Papers[2].Pages) != 1 || ws.Papers[2].Pages[0].Name != "a-front.png" {
		t.Fatalf("unexpected papers after single-sided append: %+v", ws.Papers)
	}

	// 预览缩略图与非法页码。
	preview, err := app.GetPaperPagePreview(first.ID, 0, 180)
	if err != nil || !strings.HasPrefix(preview, "data:image/jpeg;base64,") {
		t.Fatalf("GetPaperPagePreview failed: %v header=%.24s", err, preview)
	}
	if _, err := app.GetPaperPagePreview(first.ID, 5, 180); err == nil {
		t.Fatal("expected out-of-range page index to be rejected")
	}

	// 卷头保存：去除首尾空白并清空旧配对信息。
	ws.Papers[0].MatchStatus = "exact"
	ws.Papers[0].StudentID = "stale"
	if err := app.state.SaveWorkspace(ws); err != nil {
		t.Fatalf("save ws failed: %v", err)
	}
	ws, err = app.SavePaperHeader(first.ID, "  姓名：张三 学号：01  ")
	if err != nil {
		t.Fatalf("SavePaperHeader failed: %v", err)
	}
	if ws.Papers[0].HeaderText != "姓名：张三 学号：01" || ws.Papers[0].StudentID != "" || ws.Papers[0].MatchStatus != "" {
		t.Fatalf("unexpected paper after SavePaperHeader: %+v", ws.Papers[0])
	}

	// 手动标记废卷与恢复。
	ws, err = app.SetPaperExcluded(first.ID, true)
	if err != nil || !ws.Papers[0].Excluded || ws.Papers[0].ExcludeReason != "void" {
		t.Fatalf("SetPaperExcluded(true) failed: %+v err=%v", ws.Papers, err)
	}
	ws, err = app.SetPaperExcluded(first.ID, false)
	if err != nil || ws.Papers[0].Excluded || ws.Papers[0].ExcludeReason != "" {
		t.Fatalf("SetPaperExcluded(false) failed: %+v err=%v", ws.Papers, err)
	}

	// 扫描版 PDF（内嵌 JPEG）导入与矢量 PDF 拒绝提示。
	scannedPDF := makeScannedPDF(t, srcDir, "class-scan.pdf", frontA)
	ws, err = app.ImportPaperStack([]string{scannedPDF}, false)
	if err != nil {
		t.Fatalf("ImportPaperStack scanned PDF failed: %v", err)
	}
	if len(ws.Papers) != 4 || ws.Papers[3].Pages[0].Name != "class-scan.pdf 第 1 页" || ws.Papers[3].Pages[0].Blank {
		t.Fatalf("unexpected pdf paper: %+v", ws.Papers[3])
	}
	vectorPDF := filepath.Join(srcDir, "vector.pdf")
	if err := os.WriteFile(vectorPDF, []byte("%PDF-1.4\n1 0 obj\n<< /Length 1 >>\nstream\nx\nendstream\nendobj\n%%EOF"), 0o600); err != nil {
		t.Fatalf("write vector pdf failed: %v", err)
	}
	if _, err := app.ImportPaperStack([]string{vectorPDF}, false); err == nil || !strings.Contains(err.Error(), "矢量 PDF") {
		t.Fatalf("expected vector PDF rejection hint, got %v", err)
	}

	// 删除试卷同步清理应用自有规范化文件，但保留用户原始扫描件。
	removedFiles := []string{first.Pages[0].Path, first.Pages[1].Path}
	ws, err = app.DeletePaper(first.ID)
	if err != nil {
		t.Fatalf("DeletePaper failed: %v", err)
	}
	if len(ws.Papers) != 3 {
		t.Fatalf("expected 3 papers after delete, got %d", len(ws.Papers))
	}
	for _, f := range removedFiles {
		if _, statErr := os.Stat(f); !os.IsNotExist(statErr) {
			t.Fatalf("expected owned page file removed: %s err=%v", f, statErr)
		}
	}
	for _, src := range []string{frontA, backA, blank1, blank2} {
		if _, statErr := os.Stat(src); statErr != nil {
			t.Fatalf("source scan should be kept: %s err=%v", src, statErr)
		}
	}

	// 重新加载确认持久化。
	reloaded := app.GetWorkspace()
	if len(reloaded.Papers) != 3 || reloaded.Papers[0].ID != second.ID {
		t.Fatalf("papers not persisted across reload: %+v", reloaded.Papers)
	}
}

func TestPaperHeaderPairingSortAndManualAssign(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	classID, err := app.CreateClass("三年级一班")
	if err != nil {
		t.Fatalf("CreateClass failed: %v", err)
	}
	students := []domain.Student{
		{ID: "s1", Number: "01", Name: "张三"},
		{ID: "s2", Number: "02", Name: "李四"},
		{ID: "s3", Number: "03", Name: "王五"},
		{ID: "s4", Number: "04", Name: "赵六"},
		{ID: "s5", Number: "05", Name: "陈一"},
		{ID: "s6", Number: "06", Name: "陈一"},
	}
	if err := app.SaveClassStudents(classID, students); err != nil {
		t.Fatalf("SaveClassStudents failed: %v", err)
	}

	srcDir := t.TempDir()
	paths := []string{
		makePaperScanPNG(t, srcDir, "p1.png", true),
		makePaperScanPNG(t, srcDir, "p2.png", true),
		makePaperScanPNG(t, srcDir, "p3.png", true),
		makePaperScanPNG(t, srcDir, "p4.png", true),
		makePaperScanPNG(t, srcDir, "p5.png", true),
	}
	ws, err := app.ImportPaperStack(paths, false)
	if err != nil || len(ws.Papers) != 5 {
		t.Fatalf("ImportPaperStack failed: len=%d err=%v", len(ws.Papers), err)
	}
	ids := make([]string, 5)
	for i := range ws.Papers {
		ids[i] = ws.Papers[i].ID
	}
	headers := map[string]string{
		ids[0]: "姓名：李四 学号：02", // exact -> s2
		ids[1]: "姓名：张三 学号：01", // exact -> s1
		ids[2]: "姓名：赵大",       // fuzzy -> s4（1 字差异）
		ids[3]: "姓名：陈一",       // ambiguous（同名两位候选）
		ids[4]: "学号：99",       // none
	}
	for id, text := range headers {
		if _, err := app.SavePaperHeader(id, text); err != nil {
			t.Fatalf("SavePaperHeader failed: %v", err)
		}
	}

	ws, err = app.AutoPairPaperHeaders(classID)
	if err != nil {
		t.Fatalf("AutoPairPaperHeaders failed: %v", err)
	}
	if len(ws.Papers) != 5 {
		t.Fatalf("unexpected paper count: %d", len(ws.Papers))
	}
	// 名单顺序：张三(s1)、李四(s2)、赵六(s4) 在前，歧义与未匹配稳定排在末尾。
	if ws.Papers[0].ID != ids[1] || ws.Papers[0].StudentID != "s1" || ws.Papers[0].MatchStatus != "exact" {
		t.Fatalf("paper[0] should be 张三 exact: %+v", ws.Papers[0])
	}
	if ws.Papers[1].ID != ids[0] || ws.Papers[1].StudentID != "s2" || ws.Papers[1].StudentName != "李四" {
		t.Fatalf("paper[1] should be 李四: %+v", ws.Papers[1])
	}
	if ws.Papers[2].ID != ids[2] || ws.Papers[2].StudentID != "s4" || ws.Papers[2].MatchStatus != "fuzzy" || ws.Papers[2].MatchScore >= 0.9 {
		t.Fatalf("paper[2] should be 赵六 fuzzy: %+v", ws.Papers[2])
	}
	amb := ws.Papers[3]
	if amb.ID != ids[3] || amb.MatchStatus != "ambiguous" || amb.StudentID != "" || len(amb.MatchCandidates) != 2 {
		t.Fatalf("paper[3] should be ambiguous with 2 candidates: %+v", amb)
	}
	none := ws.Papers[4]
	if none.ID != ids[4] || none.MatchStatus != "none" || none.StudentName != "" {
		t.Fatalf("paper[4] should stay unmatched: %+v", none)
	}

	// 手动指定与清除。
	ws, err = app.AssignPaperStudent(ids[3], classID, "s3")
	if err != nil {
		t.Fatalf("AssignPaperStudent failed: %v", err)
	}
	var assigned *grading.PaperState
	for i := range ws.Papers {
		if ws.Papers[i].ID == ids[3] {
			assigned = &ws.Papers[i]
		}
	}
	if assigned == nil || assigned.StudentID != "s3" || assigned.StudentName != "王五" || assigned.MatchStatus != "manual" {
		t.Fatalf("manual assign not applied: %+v", assigned)
	}
	ws, err = app.AssignPaperStudent(ids[3], classID, "")
	if err != nil {
		t.Fatalf("clear manual assign failed: %v", err)
	}
	for i := range ws.Papers {
		if ws.Papers[i].ID == ids[3] && (ws.Papers[i].StudentID != "" || ws.Papers[i].MatchStatus != "") {
			t.Fatalf("manual assign should be cleared: %+v", ws.Papers[i])
		}
	}
	if _, err := app.AutoPairPaperHeaders("missing-class"); err == nil {
		t.Fatal("expected missing class to be rejected")
	}
	if _, err := app.AssignPaperStudent(ids[3], classID, "missing-student"); err == nil {
		t.Fatal("expected missing student to be rejected")
	}

	// 持久化确认。
	reloaded := app.GetWorkspace()
	if reloaded.Papers[0].StudentName != "张三" || len(reloaded.Papers) != 5 {
		t.Fatalf("auto pairing not persisted: %+v", reloaded.Papers)
	}
}

func newMockGradingServer(t *testing.T, delay time.Duration) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	lineRe := regexp.MustCompile(`(?m)^- id=([^,]+), 题号=\d+, 题型=[^,]+, 题干=.*, 参考答案=(.*)$`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		var payload struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(raw, &payload)
		var prompt strings.Builder
		for _, m := range payload.Messages {
			if m.Role == "system" {
				continue
			}
			var text string
			if err := json.Unmarshal(m.Content, &text); err == nil {
				prompt.WriteString(text)
				prompt.WriteString("\n")
				continue
			}
			var parts []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}
			if err := json.Unmarshal(m.Content, &parts); err == nil {
				for _, part := range parts {
					if part.Type == "text" {
						prompt.WriteString(part.Text)
						prompt.WriteString("\n")
					}
				}
			}
		}
		matches := lineRe.FindAllStringSubmatch(prompt.String(), -1)
		items := make([]map[string]any, 0, len(matches))
		for _, m := range matches {
			items = append(items, map[string]any{
				"id":             m[1],
				"transcription":  m[2],
				"uncertain":      false,
				"is_blank":       false,
				"revision_state": "",
			})
		}
		content, _ := json.Marshal(map[string]any{"items": items})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "qwen3.8-flash",
			"choices": []map[string]any{{
				"finish_reason": "stop",
				"message":       map[string]string{"content": string(content)},
			}},
			"usage": map[string]int{"total_tokens": 20},
		})
	}))
	return srv, &calls
}

func waitForGradingTask(t *testing.T, app *App, timeout time.Duration) GradingTaskState {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		st := app.GetGradingTask()
		if !st.Running {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("grading task did not finish within %v: %+v", timeout, st)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func prepareBatchApp(t *testing.T, baseURL string, parallel int) *App {
	t.Helper()
	app := newAppWithDir(t.TempDir())
	app.state.SetSecretBackend(newMemSecretBackend())
	t.Cleanup(func() { _ = app.classrooms.Close() })
	cfg := store.DefaultModelConfig()
	cfg.BaseURL = baseURL
	cfg.Model = "qwen3.8-flash"
	cfg.APIKeys = "test-key"
	cfg.ParallelLimit = parallel
	cfg.MaxCalls = 20
	cfg.TokenStop = 100000
	if _, err := app.SaveModelConfig(cfg); err != nil {
		t.Fatalf("SaveModelConfig failed: %v", err)
	}
	if _, err := app.LoadSampleAssignment(); err != nil {
		t.Fatalf("LoadSampleAssignment failed: %v", err)
	}
	return app
}

func TestBatchGradingEventsAndPaperResults(t *testing.T) {
	srv, calls := newMockGradingServer(t, 0)
	t.Cleanup(srv.Close)
	app := prepareBatchApp(t, srv.URL+"/v1", 2)

	var mu sync.Mutex
	var events []struct {
		name string
		data []interface{}
	}
	app.eventEmit = func(name string, data ...interface{}) {
		mu.Lock()
		events = append(events, struct {
			name string
			data []interface{}
		}{name: name, data: append([]interface{}(nil), data...)})
		mu.Unlock()
	}

	// 没有试卷时拒绝启动。
	if _, err := app.StartBatchGrading(); err == nil || !strings.Contains(err.Error(), "没有可批改的试卷") {
		t.Fatalf("expected no-paper error, got %v", err)
	}

	srcDir := t.TempDir()
	p1 := makePaperScanPNG(t, srcDir, "student-01.png", true)
	p2 := makePaperScanPNG(t, srcDir, "student-02.png", true)
	p3 := makePaperScanPNG(t, srcDir, "blank.png", false)
	ws, err := app.ImportPaperStack([]string{p1, p2, p3}, false)
	if err != nil {
		t.Fatalf("ImportPaperStack failed: %v", err)
	}
	if len(ws.Papers) != 3 || !ws.Papers[2].Excluded {
		t.Fatalf("unexpected imported papers: %+v", ws.Papers)
	}
	if _, err := app.SaveGradingMode("fast"); err != nil {
		t.Fatalf("SaveGradingMode failed: %v", err)
	}

	start, err := app.StartBatchGrading()
	if err != nil {
		t.Fatalf("StartBatchGrading failed: %v", err)
	}
	if !start.Running || start.Total != 2 || start.Mode != grading.ModeFast {
		t.Fatalf("unexpected start state: %+v", start)
	}
	final := waitForGradingTask(t, app, 5*time.Second)
	if final.Running || final.Completed != 2 || final.Failed != 0 || final.Cancelled != 0 || final.Percent != 100 {
		t.Fatalf("unexpected final task state: %+v", final)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 model calls (one group per paper), got %d", calls.Load())
	}

	reloaded := app.GetWorkspace()
	if len(reloaded.Papers) != 3 {
		t.Fatalf("expected 3 papers persisted, got %d", len(reloaded.Papers))
	}
	for i := 0; i < 2; i++ {
		p := reloaded.Papers[i]
		if p.Status != grading.PaperDone || p.Error != "" || p.Summary == nil || len(p.Results) != 6 {
			t.Fatalf("paper %d should be graded: %+v", i, p)
		}
		if p.Summary.Total != 6 || p.Summary.Correct != 6 || p.Results[0].Verdict != grading.VerdictCorrect {
			t.Fatalf("unexpected paper %d summary/results: summary=%+v first=%+v", i, p.Summary, p.Results[0])
		}
		if p.UpdatedAt == "" {
			t.Fatalf("paper %d should record UpdatedAt", i)
		}
	}
	if !reloaded.Papers[2].Excluded || reloaded.Papers[2].Status != grading.PaperPending || reloaded.Papers[2].Summary != nil {
		t.Fatalf("excluded paper should not be graded: %+v", reloaded.Papers[2])
	}

	mu.Lock()
	captured := append([]struct {
		name string
		data []interface{}
	}(nil), events...)
	mu.Unlock()
	taskEvents := 0
	paperEvents := 0
	sawDoneTask := false
	for _, ev := range captured {
		switch ev.name {
		case eventGradingTask:
			taskEvents++
			st, ok := ev.data[0].(GradingTaskState)
			if !ok {
				t.Fatalf("grading:task payload type = %T", ev.data[0])
			}
			if !st.Running && st.Completed == 2 && st.Percent == 100 {
				sawDoneTask = true
			}
		case eventGradingPaper:
			paperEvents++
			p, ok := ev.data[0].(grading.PaperState)
			if !ok || p.Status != grading.PaperDone {
				t.Fatalf("unexpected grading:paper payload: %+v", ev.data[0])
			}
		}
	}
	if taskEvents < 3 || paperEvents != 2 || !sawDoneTask {
		t.Fatalf("unexpected events: task=%d paper=%d sawDone=%v", taskEvents, paperEvents, sawDoneTask)
	}

	if _, err := app.CancelGradingTask(); err == nil {
		t.Fatal("expected cancel to error when no task is running")
	}
	if _, err := app.SaveGradingMode("turbo"); err == nil {
		t.Fatal("expected invalid grading mode to be rejected")
	}
}

func TestBatchGradingCancelKeepsCompletedAndMarksCancelled(t *testing.T) {
	srv, calls := newMockGradingServer(t, 250*time.Millisecond)
	t.Cleanup(srv.Close)
	app := prepareBatchApp(t, srv.URL+"/v1", 2)
	var mu sync.Mutex
	var events []string
	app.eventEmit = func(name string, data ...interface{}) {
		mu.Lock()
		events = append(events, name)
		mu.Unlock()
	}

	srcDir := t.TempDir()
	paths := []string{
		makePaperScanPNG(t, srcDir, "s1.png", true),
		makePaperScanPNG(t, srcDir, "s2.png", true),
		makePaperScanPNG(t, srcDir, "s3.png", true),
	}
	if _, err := app.ImportPaperStack(paths, false); err != nil {
		t.Fatalf("ImportPaperStack failed: %v", err)
	}
	if _, err := app.SaveGradingMode("economy"); err != nil {
		t.Fatalf("SaveGradingMode failed: %v", err)
	}
	start, err := app.StartBatchGrading()
	if err != nil {
		t.Fatalf("StartBatchGrading failed: %v", err)
	}
	if start.Mode != grading.ModeEconomy || start.Total != 3 {
		t.Fatalf("unexpected start snapshot: %+v", start)
	}

	// 等待第一份试卷的模型请求真正发出后再取消。
	deadline := time.Now().Add(3 * time.Second)
	for calls.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("mock model never received a request: %+v", app.GetGradingTask())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancelState, err := app.CancelGradingTask()
	if err != nil {
		t.Fatalf("CancelGradingTask failed: %v", err)
	}
	if !cancelState.CancelRequested {
		t.Fatalf("expected CancelRequested in cancel snapshot: %+v", cancelState)
	}
	final := waitForGradingTask(t, app, 3*time.Second)
	if final.Running || !final.CancelRequested || final.Completed != 0 || final.Cancelled != 3 || final.Percent != 100 {
		t.Fatalf("unexpected final state after cancel: %+v", final)
	}
	if !strings.Contains(final.Message, "取消") {
		t.Fatalf("expected cancel message, got %q", final.Message)
	}
	if calls.Load() > 1 {
		t.Fatalf("economy mode should dispatch at most 1 call after cancel, got %d", calls.Load())
	}

	ws := app.GetWorkspace()
	for _, p := range ws.Papers {
		if p.Status != grading.PaperCancelled || p.Error == "" || p.Results != nil || p.Summary != nil {
			t.Fatalf("paper should be marked cancelled without results: %+v", p)
		}
	}

	mu.Lock()
	captured := append([]string(nil), events...)
	mu.Unlock()
	if len(captured) == 0 || captured[len(captured)-1] != eventGradingTask {
		t.Fatalf("expected final grading:task event, got %v", captured)
	}
}
