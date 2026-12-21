package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
)

func mustPaperJSON(t *testing.T, v interface{}) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json marshal failed: %v", err)
	}
	return string(b)
}

func markPaperDone(t *testing.T, app *App, paperID string, results []grading.QuestionResult) {
	t.Helper()
	app.papersMu.Lock()
	defer app.papersMu.Unlock()
	ws := app.state.LoadWorkspace()
	idx := findPaperIndex(ws.Papers, paperID)
	if idx < 0 {
		t.Fatalf("paper %s not found", paperID)
	}
	summary := grading.SummarizeResults(results)
	ws.Papers[idx].Status = grading.PaperDone
	ws.Papers[idx].Error = ""
	ws.Papers[idx].Results = results
	ws.Papers[idx].Summary = &summary
	ws.Papers[idx].UpdatedAt = nowStamp()
	ws.UpdatedAt = nowStamp()
	if err := app.state.SaveWorkspace(ws); err != nil {
		t.Fatalf("save workspace failed: %v", err)
	}
}

func TestAppendLatePapersPreservesGradedBatchAndPrintState(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	if _, err := app.LoadSampleAssignment(); err != nil {
		t.Fatalf("LoadSampleAssignment failed: %v", err)
	}
	srcDir := t.TempDir()
	ws, err := app.ImportPaperStack([]string{
		makePaperScanPNG(t, srcDir, "student-01.png", true),
		makePaperScanPNG(t, srcDir, "student-02.png", true),
	}, false)
	if err != nil || len(ws.Papers) != 2 {
		t.Fatalf("ImportPaperStack failed: len=%d err=%v", len(ws.Papers), err)
	}

	// 原批次尚未批改时拒绝追加补交卷，且不留下任何页面或试卷记录。
	late1 := makePaperScanPNG(t, srcDir, "late-01.png", true)
	if _, err := app.AppendLatePapers([]string{late1}); err == nil || !strings.Contains(err.Error(), "尚未完成批改") {
		t.Fatalf("expected ungraded batch rejection, got %v", err)
	}
	if got := app.GetWorkspace(); len(got.Papers) != 2 {
		t.Fatalf("rejected late append should not change papers: %d", len(got.Papers))
	}

	// 写入原批次批改结果与工作区级打印统计。
	demo, err := app.RunDemoGrading()
	if err != nil {
		t.Fatalf("RunDemoGrading failed: %v", err)
	}
	for _, p := range ws.Papers {
		markPaperDone(t, app, p.ID, demo.Workspace.Results)
	}
	before := app.GetWorkspace()
	beforePrint := app.GetPrintState()
	if len(before.Papers) != 2 || beforePrint.Stats.Graded == 0 {
		t.Fatalf("unexpected graded batch setup: papers=%d stats=%+v", len(before.Papers), beforePrint.Stats)
	}

	after, err := app.AppendLatePapers([]string{late1})
	if err != nil {
		t.Fatalf("AppendLatePapers failed: %v", err)
	}
	if len(after.Papers) != 3 {
		t.Fatalf("expected 3 papers after late append, got %d", len(after.Papers))
	}
	if mustPaperJSON(t, after.Papers[:2]) != mustPaperJSON(t, before.Papers) {
		t.Fatalf("existing papers changed after late append")
	}
	if mustPaperJSON(t, after.Results) != mustPaperJSON(t, before.Results) {
		t.Fatalf("workspace print results changed after late append")
	}
	late := after.Papers[2]
	if !late.Late || late.Status != grading.PaperPending || late.Excluded || len(late.Pages) != 1 {
		t.Fatalf("unexpected late paper: %+v", late)
	}
	if !strings.Contains(late.Label, "补交") || !strings.Contains(late.Label, before.Title) {
		t.Fatalf("late paper label should mark 补交 and batch title: %q", late.Label)
	}
	if !app.isOwnedPaperFile(late.Pages[0].Path) {
		t.Fatalf("late page should live under dataDir/papers: %s", late.Pages[0].Path)
	}
	if _, statErr := os.Stat(late.Pages[0].Path); statErr != nil {
		t.Fatalf("late page file missing: %v", statErr)
	}

	reloaded := app.GetWorkspace()
	if len(reloaded.Papers) != 3 || !reloaded.Papers[2].Late || reloaded.Papers[2].Label != late.Label {
		t.Fatalf("late paper not persisted: %+v", reloaded.Papers)
	}
	afterPrint := app.GetPrintState()
	if mustPaperJSON(t, afterPrint.Stats) != mustPaperJSON(t, beforePrint.Stats) ||
		mustPaperJSON(t, afterPrint.Questions) != mustPaperJSON(t, beforePrint.Questions) {
		t.Fatalf("print state changed after late append: before=%+v after=%+v", beforePrint.Stats, afterPrint.Stats)
	}

	if _, err := app.AppendLatePapers(nil); err == nil {
		t.Fatal("expected empty late paths to be rejected")
	}
}

func TestAppendLatePapersValidatesTemplatePageCountAndRollback(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })
	if _, err := app.LoadSampleAssignment(); err != nil {
		t.Fatalf("LoadSampleAssignment failed: %v", err)
	}
	srcDir := t.TempDir()
	ws, err := app.ImportPaperStack([]string{
		makePaperScanPNG(t, srcDir, "d1-front.png", true),
		makePaperScanPNG(t, srcDir, "d1-back.png", true),
	}, true)
	if err != nil || len(ws.Papers) != 1 || len(ws.Papers[0].Pages) != 2 {
		t.Fatalf("duplex ImportPaperStack failed: papers=%+v err=%v", ws.Papers, err)
	}
	results, _ := grading.RunDemoSimulation(ws.Questions)
	markPaperDone(t, app, ws.Papers[0].ID, results)

	pagesDir := filepath.Join(dir, "papers")
	countFiles := func() int {
		entries, readErr := os.ReadDir(pagesDir)
		if readErr != nil {
			t.Fatalf("read pages dir failed: %v", readErr)
		}
		n := 0
		for _, e := range entries {
			if !e.IsDir() {
				n++
			}
		}
		return n
	}
	beforeFiles := countFiles()
	if _, err := app.AppendLatePapers([]string{makePaperScanPNG(t, srcDir, "late-single.png", true)}); err == nil || !strings.Contains(err.Error(), "补交卷页数与模板不符") {
		t.Fatalf("expected template page mismatch error, got %v", err)
	}
	if got := app.GetWorkspace(); len(got.Papers) != 1 {
		t.Fatalf("mismatched late append should not add papers: %d", len(got.Papers))
	}
	if countFiles() != beforeFiles {
		t.Fatalf("failed late append leaked page files: before=%d after=%d", beforeFiles, countFiles())
	}

	// 两页补交卷按双面模板拆为一份，追加到原批次末尾。
	ws, err = app.AppendLatePapers([]string{
		makePaperScanPNG(t, srcDir, "late-front.png", true),
		makePaperScanPNG(t, srcDir, "late-back.png", true),
	})
	if err != nil {
		t.Fatalf("valid duplex late append failed: %v", err)
	}
	if len(ws.Papers) != 2 || !ws.Papers[1].Late || len(ws.Papers[1].Pages) != 2 ||
		ws.Papers[1].Pages[0].Name != "late-front.png" || ws.Papers[1].Pages[1].Name != "late-back.png" {
		t.Fatalf("unexpected duplex late paper: %+v", ws.Papers)
	}
}

func TestAutoPairLatePaperHeadersOnlyUpdatesLatePapers(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })
	if _, err := app.LoadSampleAssignment(); err != nil {
		t.Fatalf("LoadSampleAssignment failed: %v", err)
	}
	classID, err := app.CreateClass("三年级一班")
	if err != nil {
		t.Fatalf("CreateClass failed: %v", err)
	}
	students := []domain.Student{
		{ID: "s1", Number: "01", Name: "张三"},
		{ID: "s2", Number: "02", Name: "李四"},
		{ID: "s3", Number: "03", Name: "王五"},
	}
	if err := app.SaveClassStudents(classID, students); err != nil {
		t.Fatalf("SaveClassStudents failed: %v", err)
	}
	srcDir := t.TempDir()
	ws, err := app.ImportPaperStack([]string{makePaperScanPNG(t, srcDir, "orig-1.png", true)}, false)
	if err != nil || len(ws.Papers) != 1 {
		t.Fatalf("ImportPaperStack failed: %+v err=%v", ws.Papers, err)
	}
	results, _ := grading.RunDemoSimulation(ws.Questions)
	markPaperDone(t, app, ws.Papers[0].ID, results)
	ws, err = app.AssignPaperStudent(ws.Papers[0].ID, classID, "s1")
	if err != nil {
		t.Fatalf("AssignPaperStudent failed: %v", err)
	}

	ws, err = app.AppendLatePapers([]string{
		makePaperScanPNG(t, srcDir, "late-a.png", true),
		makePaperScanPNG(t, srcDir, "late-b.png", true),
	})
	if err != nil || len(ws.Papers) != 3 {
		t.Fatalf("AppendLatePapers failed: len=%d err=%v", len(ws.Papers), err)
	}
	if _, err := app.SavePaperHeader(ws.Papers[1].ID, "姓名：王五 学号：03"); err != nil {
		t.Fatalf("SavePaperHeader late 1 failed: %v", err)
	}
	if _, err := app.SavePaperHeader(ws.Papers[2].ID, "姓名：李四 学号：02"); err != nil {
		t.Fatalf("SavePaperHeader late 2 failed: %v", err)
	}
	beforePair := app.GetWorkspace()
	if beforePair.Papers[0].StudentID != "s1" || beforePair.Papers[0].MatchStatus != "manual" {
		t.Fatalf("original paper should keep manual assignment: %+v", beforePair.Papers[0])
	}

	ws, err = app.AutoPairLatePaperHeaders(classID)
	if err != nil {
		t.Fatalf("AutoPairLatePaperHeaders failed: %v", err)
	}
	if len(ws.Papers) != 3 {
		t.Fatalf("unexpected paper count after late pairing: %d", len(ws.Papers))
	}
	if mustPaperJSON(t, ws.Papers[0]) != mustPaperJSON(t, beforePair.Papers[0]) {
		t.Fatalf("original paper pairing changed by late-only pairing")
	}
	if ws.Papers[1].ID != beforePair.Papers[1].ID || ws.Papers[1].StudentID != "s3" ||
		ws.Papers[1].StudentName != "王五" || ws.Papers[1].MatchStatus != "exact" {
		t.Fatalf("late paper 1 should match 王五 exact in place: %+v", ws.Papers[1])
	}
	if ws.Papers[2].ID != beforePair.Papers[2].ID || ws.Papers[2].StudentID != "s2" ||
		ws.Papers[2].StudentName != "李四" || ws.Papers[2].MatchStatus != "exact" {
		t.Fatalf("late paper 2 should match 李四 exact in place: %+v", ws.Papers[2])
	}
	if _, err := app.AutoPairLatePaperHeaders("missing-class"); err == nil {
		t.Fatal("expected missing class to be rejected")
	}
	reloaded := app.GetWorkspace()
	if reloaded.Papers[0].StudentID != "s1" || reloaded.Papers[1].StudentID != "s3" || reloaded.Papers[2].StudentID != "s2" {
		t.Fatalf("late pairing not persisted correctly: %+v", reloaded.Papers)
	}
}

func TestStartLateBatchGradingOnlyGradesLatePapers(t *testing.T) {
	srv, calls := newMockGradingServer(t, 0)
	t.Cleanup(srv.Close)
	app := prepareBatchApp(t, srv.URL+"/v1", 2)
	srcDir := t.TempDir()
	ws, err := app.ImportPaperStack([]string{
		makePaperScanPNG(t, srcDir, "orig-01.png", true),
		makePaperScanPNG(t, srcDir, "orig-02.png", true),
	}, false)
	if err != nil || len(ws.Papers) != 2 {
		t.Fatalf("ImportPaperStack failed: len=%d err=%v", len(ws.Papers), err)
	}
	demo, err := app.RunDemoGrading()
	if err != nil {
		t.Fatalf("RunDemoGrading failed: %v", err)
	}
	for _, p := range ws.Papers {
		markPaperDone(t, app, p.ID, demo.Workspace.Results)
	}
	before := app.GetWorkspace()
	beforePrint := app.GetPrintState()
	if beforePrint.Stats.Graded == 0 {
		t.Fatalf("expected graded print stats before late grading: %+v", beforePrint.Stats)
	}

	ws, err = app.AppendLatePapers([]string{
		makePaperScanPNG(t, srcDir, "late-01.png", true),
		makePaperScanPNG(t, srcDir, "late-02.png", true),
	})
	if err != nil || len(ws.Papers) != 4 {
		t.Fatalf("AppendLatePapers failed: len=%d err=%v", len(ws.Papers), err)
	}
	calls.Store(0)
	start, err := app.StartLateBatchGrading()
	if err != nil {
		t.Fatalf("StartLateBatchGrading failed: %v", err)
	}
	if !start.Running || start.Total != 2 || start.Mode != grading.ModeFast {
		t.Fatalf("unexpected late start state: %+v", start)
	}
	final := waitForGradingTask(t, app, 5*time.Second)
	if final.Running || final.Completed != 2 || final.Failed != 0 || final.Cancelled != 0 || final.Percent != 100 {
		t.Fatalf("unexpected final late task state: %+v", final)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("late grading should call model only for 2 late papers, got %d calls", got)
	}

	reloaded := app.GetWorkspace()
	if len(reloaded.Papers) != 4 {
		t.Fatalf("expected 4 papers persisted, got %d", len(reloaded.Papers))
	}
	if mustPaperJSON(t, reloaded.Papers[:2]) != mustPaperJSON(t, before.Papers) {
		t.Fatalf("existing graded papers changed by late grading")
	}
	if mustPaperJSON(t, reloaded.Results) != mustPaperJSON(t, before.Results) {
		t.Fatalf("workspace print results changed by late grading")
	}
	for i := 2; i < 4; i++ {
		p := reloaded.Papers[i]
		if !p.Late || p.Status != grading.PaperDone || p.Error != "" || p.Summary == nil ||
			len(p.Results) != 6 || p.Summary.Correct != 6 || p.Summary.Total != 6 {
			t.Fatalf("late paper %d should be graded: %+v", i, p)
		}
	}
	afterPrint := app.GetPrintState()
	if mustPaperJSON(t, afterPrint.Stats) != mustPaperJSON(t, beforePrint.Stats) ||
		mustPaperJSON(t, afterPrint.Questions) != mustPaperJSON(t, beforePrint.Questions) {
		t.Fatalf("print state changed by late grading: before=%+v after=%+v", beforePrint.Stats, afterPrint.Stats)
	}

	// 已完成的补交卷不会重复调用模型。
	if _, err := app.StartLateBatchGrading(); err == nil || !strings.Contains(err.Error(), "没有待批改的补交试卷") {
		t.Fatalf("expected no pending late papers error, got %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("completed late papers should not be regraded, got %d calls", got)
	}
}
