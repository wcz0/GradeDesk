package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wcz0/gradedesk/internal/classroom"
	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
	"github.com/wcz0/gradedesk/internal/store"
)

func TestAppFacadeEndToEndFlow(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	info := app.GetSystemInfo()
	if info.Mode != "go-wails-native" || info.DataDir != dir {
		t.Fatalf("unexpected system info: %+v", info)
	}

	// 模型配置保存与读取。
	cfg := store.DefaultModelConfig()
	cfg.Provider = "openrouter"
	cfg.BaseURL = "https://openrouter.ai/api/v1"
	cfg.Model = "google/gemini-3.5-flash"
	cfg.MaxCalls = 40
	if _, err := app.SaveModelConfig(cfg); err != nil {
		t.Fatalf("SaveModelConfig failed: %v", err)
	}
	if loaded := app.GetModelConfig(); loaded.Model != "google/gemini-3.5-flash" || loaded.MaxCalls != 40 {
		t.Fatalf("unexpected model config: %+v", loaded)
	}

	// 载入示范作业 -> 离线试批 -> 教师改判 -> 导出矢量套印 PDF。
	ws, err := app.LoadSampleAssignment()
	if err != nil || len(ws.Questions) == 0 {
		t.Fatalf("LoadSampleAssignment failed: %v", err)
	}
	runOut, err := app.RunDemoGrading()
	if err != nil || runOut.Summary.Total != len(ws.Questions) {
		t.Fatalf("RunDemoGrading failed: %+v err=%v", runOut.Summary, err)
	}
	updated, err := app.OverrideVerdict(ws.Questions[3].ID, string(grading.VerdictCorrect))
	if err != nil {
		t.Fatalf("OverrideVerdict failed: %v", err)
	}
	if updated.Workspace.Results[3].Verdict != grading.VerdictCorrect {
		t.Fatalf("expected q4 overridden to correct, got %+v", updated.Workspace.Results[3])
	}
	overlayPath, err := app.ExportOverlayPDF("sample-overlay.pdf")
	if err != nil {
		t.Fatalf("ExportOverlayPDF failed: %v", err)
	}
	overlayRaw, err := os.ReadFile(overlayPath)
	if err != nil || !strings.HasPrefix(string(overlayRaw), "%PDF-1.4") {
		t.Fatalf("invalid overlay PDF at %s (err=%v)", filepath.Base(overlayPath), err)
	}

	// 班级 -> 名单 -> 卷头配对 -> 导出 CSV。
	cid, err := app.CreateClass("五年级二班")
	if err != nil {
		t.Fatalf("CreateClass failed: %v", err)
	}
	err = app.SaveClassStudents(cid, []domain.Student{
		{ID: "s1", Number: "01", Name: "张三"},
		{ID: "s2", Number: "02", Name: "李四"},
	})
	if err != nil {
		t.Fatalf("SaveClassStudents failed: %v", err)
	}
	match, err := app.MatchRosterHeader(cid, "姓名：李四 学号：02")
	if err != nil || match.Status != classroom.MatchExact || match.Student == nil || match.Student.ID != "s2" {
		t.Fatalf("unexpected roster match: %+v err=%v", match, err)
	}
	csvPath, err := app.ExportGradesCSV(cid, "test.csv")
	if err != nil {
		t.Fatalf("ExportGradesCSV failed: %v", err)
	}
	if _, err := os.Stat(csvPath); err != nil {
		t.Fatalf("exported CSV missing: %v", err)
	}

	// 导出五点校准测试纸。
	pdfPath, err := app.ExportCalibrationSheetPDF(domain.PaperSize{WidthMM: 210, HeightMM: 297}, "a4.pdf")
	if err != nil {
		t.Fatalf("ExportCalibrationSheetPDF failed: %v", err)
	}
	rawPDF, err := os.ReadFile(pdfPath)
	if err != nil || !strings.HasPrefix(string(rawPDF), "%PDF-1.4") {
		t.Fatalf("invalid exported calibration PDF at %s (err=%v)", filepath.Base(pdfPath), err)
	}

	// 局域网上传服务启停。
	status, err := app.StartMobileUpload()
	if err != nil || !status.Running || !strings.HasPrefix(status.URL, "http://") {
		t.Fatalf("StartMobileUpload failed: %+v err=%v", status, err)
	}
	if err := app.StopMobileUpload(); err != nil {
		t.Fatalf("StopMobileUpload failed: %v", err)
	}
	if st := app.GetMobileUploadStatus(); st.Running {
		t.Fatal("expected mobile upload stopped")
	}

	// 退役模型检查。
	if chk := app.CheckDeprecatedModel("deepseek-chat"); !chk.Deprecated {
		t.Fatal("expected deepseek-chat flagged deprecated")
	}
}
