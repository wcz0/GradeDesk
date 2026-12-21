package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
	"github.com/wcz0/gradedesk/internal/store"
	"github.com/wcz0/gradedesk/internal/subjects"
)

func TestHomeProjectLifecycleDraftAndRecent(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	if info := app.GetSystemInfo(); info.OS != runtime.GOOS || info.Arch != runtime.GOARCH {
		t.Fatalf("unexpected device info: %+v", info)
	}
	if home := app.GetProjectHome(); home.Dirty || home.Draft.Available || len(home.RecentProjects) != 0 {
		t.Fatalf("fresh app should not have draft or recent projects: %+v", home)
	}

	home, err := app.NewProject()
	if err != nil {
		t.Fatalf("NewProject failed: %v", err)
	}
	if home.ProjectPath != "" || !home.Dirty || !home.Draft.Available || home.QuestionCount != 0 {
		t.Fatalf("unexpected new project state: %+v", home)
	}

	ws := app.GetWorkspace()
	ws.Title = "五年级期中测试"
	ws.SubjectName = "数学"
	ws.Questions = []domain.Question{{ID: "q1", Ordinal: 1, Page: 1, Prompt: "1+1=?", Answer: "2", Confirmed: true}}
	if _, err := app.SaveWorkspace(ws); err != nil {
		t.Fatalf("SaveWorkspace failed: %v", err)
	}
	home = app.GetProjectHome()
	if !home.Dirty || !home.Draft.Available || home.Draft.Title != ws.Title || home.Draft.QuestionCount != 1 {
		t.Fatalf("expected unsaved draft summary, got %+v", home)
	}

	targetNoExt := filepath.Join(dir, "my-project")
	expectedPath := targetNoExt + ".gradedesk"
	home, err = app.SaveProjectTo(targetNoExt)
	if err != nil {
		t.Fatalf("SaveProjectTo failed: %v", err)
	}
	if home.ProjectPath != expectedPath || home.ProjectName != "my-project" || home.Dirty || home.Draft.Available {
		t.Fatalf("unexpected saved project state: %+v", home)
	}
	if len(home.RecentProjects) != 1 || home.RecentProjects[0].Path != expectedPath || home.RecentProjects[0].Missing {
		t.Fatalf("unexpected recent projects: %+v", home.RecentProjects)
	}
	raw, err := os.ReadFile(expectedPath)
	if err != nil || !strings.Contains(string(raw), `"version": 2`) || !strings.Contains(string(raw), `"workspace"`) {
		t.Fatalf("project file missing v2/workspace data: err=%v", err)
	}
	proj, err := store.LoadProject(expectedPath)
	if err != nil {
		t.Fatalf("LoadProject failed: %v", err)
	}
	if proj.Notes != ws.Title || len(proj.Questions) != 1 || proj.SubjectPack == nil || proj.SubjectPack.Name != "数学" {
		t.Fatalf("project standard fields not aligned: %+v", proj)
	}
	restored, err := store.WorkspaceFromProject(proj, "")
	if err != nil || restored.Title != ws.Title || len(restored.Questions) != 1 || restored.SubjectName != "数学" {
		t.Fatalf("project workspace not lossless: %+v err=%v", restored, err)
	}

	ws = app.GetWorkspace()
	ws.Title = "五年级期中测试（修改）"
	ws.Results = []grading.QuestionResult{{QuestionID: "q1", Verdict: grading.VerdictCorrect, Transcription: "2"}}
	if _, err := app.SaveWorkspace(ws); err != nil {
		t.Fatalf("SaveWorkspace after save failed: %v", err)
	}
	home = app.GetProjectHome()
	if !home.Dirty || !home.Draft.Available || home.Draft.Title != ws.Title {
		t.Fatalf("expected draft after editing saved project, got %+v", home)
	}

	// 模拟重启：关闭后重建 App，应从首页看到未保存草稿并继续。
	_ = app.classrooms.Close()
	app2 := newAppWithDir(dir)
	t.Cleanup(func() { _ = app2.classrooms.Close() })
	home2 := app2.GetProjectHome()
	if !home2.Dirty || !home2.Draft.Available || home2.Draft.Title != ws.Title || home2.ProjectPath != expectedPath {
		t.Fatalf("draft not recovered after restart: %+v", home2)
	}
	home2, err = app2.ResumeDraft()
	if err != nil || !home2.Dirty || !home2.Draft.Available {
		t.Fatalf("ResumeDraft failed: %+v err=%v", home2, err)
	}
	if got := app2.GetWorkspace(); got.Title != ws.Title || len(got.Results) != 1 {
		t.Fatalf("resumed draft workspace mismatch: %+v", got)
	}

	// 打开历史项目应恢复已保存版本并清空草稿标记。
	home2, err = app2.OpenProject(expectedPath)
	if err != nil {
		t.Fatalf("OpenProject failed: %v", err)
	}
	if home2.Dirty || home2.Draft.Available || home2.WorkspaceTitle != "五年级期中测试" || home2.ProjectName != "my-project" {
		t.Fatalf("unexpected opened project state: %+v", home2)
	}
	if got := app2.GetWorkspace(); got.Title != "五年级期中测试" || len(got.Results) != 0 {
		t.Fatalf("opened project should restore saved version: %+v", got)
	}

	second := filepath.Join(dir, "second.gradedesk")
	home2, err = app2.SaveProjectTo(second)
	if err != nil || len(home2.RecentProjects) != 2 || home2.RecentProjects[0].Path != second {
		t.Fatalf("save as second project failed: %+v err=%v", home2, err)
	}
	home2, err = app2.OpenProject(expectedPath)
	if err != nil || len(home2.RecentProjects) != 2 || home2.RecentProjects[0].Path != expectedPath || home2.RecentProjects[1].Path != second {
		t.Fatalf("recent project order mismatch: %+v err=%v", home2, err)
	}
}

func TestOpenLegacyProjectAndValidation(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	if _, err := app.PickProjectFile(); err == nil {
		t.Fatal("expected PickProjectFile to fail without window context")
	}
	if _, err := app.PickProjectSavePath("x"); err == nil {
		t.Fatal("expected PickProjectSavePath to fail without window context")
	}
	if _, err := app.SaveCurrentProject(); err == nil {
		t.Fatal("expected SaveCurrentProject to fail without active project path")
	}

	path := filepath.Join(dir, "legacy.gradedesk")
	p := domain.NewProject()
	p.Notes = "导入的历史项目"
	pack := subjects.Preset("英语", "按要点判分。")
	p.SubjectPack = &pack
	p.Questions = []map[string]any{{"id": "q1", "ordinal": 1, "page": 1, "prompt": "Hello", "answer": "你好"}}
	if err := store.SaveProject(path, p); err != nil {
		t.Fatalf("SaveProject failed: %v", err)
	}
	home, err := app.OpenProject(path)
	if err != nil {
		t.Fatalf("OpenProject legacy failed: %v", err)
	}
	if home.WorkspaceTitle != "导入的历史项目" || home.ProjectName != "legacy" || home.QuestionCount != 1 || home.Dirty || home.Draft.Available {
		t.Fatalf("unexpected legacy project state: %+v", home)
	}
	ws := app.GetWorkspace()
	if ws.SubjectName != "英语" || len(ws.Questions) != 1 || ws.Questions[0].ID != "q1" || ws.Paper.WidthMM != 210 || ws.Paper.HeightMM != 297 {
		t.Fatalf("legacy workspace not mapped: %+v", ws)
	}

	if _, err := app.OpenProject(filepath.Join(dir, "bad.txt")); err == nil || !strings.Contains(err.Error(), ".gradedesk") {
		t.Fatalf("expected extension validation error, got %v", err)
	}
	badPath := filepath.Join(dir, "bad.gradedesk")
	original := []byte("{}")
	if err := os.WriteFile(badPath, original, 0o600); err != nil {
		t.Fatalf("write bad project failed: %v", err)
	}
	if _, err := app.OpenProject(badPath); err == nil {
		t.Fatal("expected unsupported project to be rejected")
	}
	if _, err := app.SaveProjectTo(badPath); err == nil {
		t.Fatal("expected saving over invalid project to be rejected")
	}
	after, _ := os.ReadFile(badPath)
	if !bytes.Equal(original, after) {
		t.Fatalf("invalid target project was overwritten: %q", after)
	}
}

func TestLegacyWorkspaceDraftDetectedOnRestart(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	ws := store.DefaultWorkspace()
	ws.Title = "旧版草稿"
	ws.Questions = []domain.Question{{ID: "q1", Ordinal: 1, Page: 1}}
	// 绕过项目会话，模拟仅有旧版 workspace-current.json 的升级场景。
	if err := app.state.SaveWorkspace(ws); err != nil {
		t.Fatalf("save legacy workspace failed: %v", err)
	}
	_ = app.classrooms.Close()
	app2 := newAppWithDir(dir)
	t.Cleanup(func() { _ = app2.classrooms.Close() })
	home := app2.GetProjectHome()
	if !home.Dirty || !home.Draft.Available || home.Draft.Title != "旧版草稿" || home.Draft.QuestionCount != 1 {
		t.Fatalf("legacy draft not detected: %+v", home)
	}
	if _, err := app2.ResumeDraft(); err != nil {
		t.Fatalf("ResumeDraft legacy failed: %v", err)
	}
}

func TestUpsertRecentProjectDedupeAndLimit(t *testing.T) {
	recent := []store.RecentProject{}
	for i := 0; i < 12; i++ {
		path := filepath.Join("C:/tmp", "p"+string(rune('a'+i))+".gradedesk")
		recent = store.UpsertRecentProject(recent, store.RecentProject{Path: path, Name: path})
	}
	if len(recent) != 10 {
		t.Fatalf("expected recent list capped at 10, got %d", len(recent))
	}
	deduped := store.UpsertRecentProject(recent, store.RecentProject{Path: recent[3].Path, Name: "again"})
	if len(deduped) != 10 || deduped[0].Name != "again" {
		t.Fatalf("expected duplicate path moved to front, got %+v", deduped[:3])
	}
}
