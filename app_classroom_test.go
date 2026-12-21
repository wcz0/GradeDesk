package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/wcz0/gradedesk/internal/domain"
)

func findClassByID(t *testing.T, app *App, classID string) domain.Classroom {
	t.Helper()
	classes, err := app.ListClasses(false)
	if err != nil {
		t.Fatalf("ListClasses failed: %v", err)
	}
	for _, c := range classes {
		if c.ID == classID {
			return c
		}
	}
	t.Fatalf("class %s not found in %+v", classID, classes)
	return domain.Classroom{}
}

func writeRosterXLSX(t *testing.T, sheets map[string][][]string, order []string) string {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	first := f.GetSheetName(0)
	if len(order) == 0 {
		t.Fatal("order must contain at least one sheet")
	}
	if err := f.SetSheetName(first, order[0]); err != nil {
		t.Fatalf("SetSheetName failed: %v", err)
	}
	for _, i := range []int{1, 2} {
		if i < len(order) {
			if _, err := f.NewSheet(order[i]); err != nil {
				t.Fatalf("NewSheet failed: %v", err)
			}
		}
	}
	for _, name := range order {
		for r, row := range sheets[name] {
			for c, v := range row {
				if v == "" {
					continue
				}
				cell, err := excelize.CoordinatesToCellName(c+1, r+1)
				if err != nil {
					t.Fatalf("CoordinatesToCellName failed: %v", err)
				}
				if err := f.SetCellValue(name, cell, v); err != nil {
					t.Fatalf("SetCellValue failed: %v", err)
				}
			}
		}
	}
	path := filepath.Join(t.TempDir(), "名单.xlsx")
	if err := f.SaveAs(path); err != nil {
		t.Fatalf("SaveAs failed: %v", err)
	}
	return path
}

func TestManualStudentsWithoutNumbersRemainVisibleAfterSave(t *testing.T) {
	app := newAppWithDir(t.TempDir())
	t.Cleanup(func() { _ = app.classrooms.Close() })

	classID, err := app.CreateClass("测试班")
	if err != nil {
		t.Fatalf("CreateClass failed: %v", err)
	}
	if err := app.SaveClassStudents(classID, []domain.Student{
		{ID: "", Number: "", Name: "示例学生甲"},
		{ID: "", Number: "", Name: "示例学生乙"},
	}); err != nil {
		t.Fatalf("SaveClassStudents failed: %v", err)
	}
	listed := findClassByID(t, app, classID)
	if len(listed.Students) != 2 {
		t.Fatalf("expected 2 unnumbered students after save, got %+v", listed.Students)
	}
	for _, s := range listed.Students {
		if s.ID == "" || s.Number != "" {
			t.Fatalf("unexpected saved unnumbered student: %+v", s)
		}
	}
	if listed.Students[0].Name == listed.Students[1].Name {
		t.Fatalf("expected both distinct names, got %+v", listed.Students)
	}

	dedupedErr := app.SaveClassStudents(classID, []domain.Student{
		{ID: "", Number: "001", Name: "示 例 甲"},
		{ID: "", Number: "", Name: "示例甲"},
		{ID: "", Number: "002", Name: "示例甲"},
	})
	if dedupedErr != nil {
		t.Fatalf("SaveClassStudents dedupe failed: %v", dedupedErr)
	}
	listed = findClassByID(t, app, classID)
	if len(listed.Students) != 2 {
		t.Fatalf("expected 2 students after dedupe, got %+v", listed.Students)
	}
	numbers := map[string]bool{}
	for _, s := range listed.Students {
		numbers[s.Number] = true
		if s.ID == "" {
			t.Fatalf("expected generated student ID, got %+v", s)
		}
	}
	if !numbers["001"] || !numbers["002"] {
		t.Fatalf("expected different numbers of namesakes preserved, got %+v", listed.Students)
	}

	if err := app.SaveClassStudents(classID, []domain.Student{
		{ID: "x1", Number: "009", Name: "甲同学"},
		{ID: "x2", Number: "００９", Name: "乙同学"},
	}); err == nil || !strings.Contains(err.Error(), "学号重复") {
		t.Fatalf("expected duplicate number rejection, got %v", err)
	}
	afterRejected := findClassByID(t, app, classID)
	if len(afterRejected.Students) != 2 {
		t.Fatalf("rejected save must not change roster, got %+v", afterRejected.Students)
	}
}

func TestExcelImportMergesTwoSideBySideRostersAndDeduplicates(t *testing.T) {
	app := newAppWithDir(t.TempDir())
	t.Cleanup(func() { _ = app.classrooms.Close() })

	classID, err := app.CreateClass("示例班")
	if err != nil {
		t.Fatalf("CreateClass failed: %v", err)
	}
	path := writeRosterXLSX(t, map[string][][]string{
		"示例班": {
			{"", "姓名", "", "", "", "", "姓名"},
			{"", "示例甲", "", "", "", "", "示例乙"},
			{"", "示例丙", "", "", "", "", "示例丁"},
			{"", "示例戊", "", "", "", "", "示例甲"},
		},
	}, []string{"示例班"})

	preview, err := app.PreviewRosterImport(classID, path)
	if err != nil {
		t.Fatalf("PreviewRosterImport failed: %v", err)
	}
	if len(preview.Sheets) != 1 {
		t.Fatalf("expected 1 sheet preview, got %+v", preview.Sheets)
	}
	sheet := preview.Sheets[0]
	if sheet.Name != "示例班" || sheet.Error != "" {
		t.Fatalf("unexpected sheet preview: %+v", sheet)
	}
	if sheet.Count != 5 || sheet.DuplicatesRemoved != 1 {
		t.Fatalf("unexpected count/duplicates: %+v", sheet)
	}
	if strings.Join(sheet.SourceColumns, ",") != "B,G" {
		t.Fatalf("source columns = %v, want [B G]", sheet.SourceColumns)
	}
	if len(sheet.Samples) == 0 || sheet.Samples[0] != "示例甲" {
		t.Fatalf("unexpected samples: %v", sheet.Samples)
	}

	imported, err := app.ImportRoster(classID, path, "示例班", false)
	if err != nil {
		t.Fatalf("ImportRoster failed: %v", err)
	}
	if imported.Count != 5 || imported.DuplicatesRemoved != 1 || len(imported.Students) != 5 {
		t.Fatalf("unexpected import result: %+v", imported)
	}
	wantNames := map[string]bool{"示例甲": true, "示例乙": true, "示例丙": true, "示例丁": true, "示例戊": true}
	for _, s := range imported.Students {
		if !wantNames[s.Name] {
			t.Fatalf("unexpected imported student: %+v", s)
		}
		delete(wantNames, s.Name)
		if s.ID == "" {
			t.Fatalf("expected reconciled ID for %s", s.Name)
		}
	}
	if len(wantNames) != 0 {
		t.Fatalf("missing imported students: %v", wantNames)
	}

	listed := findClassByID(t, app, classID)
	if len(listed.Students) != 5 {
		t.Fatalf("listed students = %d, want 5", len(listed.Students))
	}
	idsBefore := map[string]string{}
	for _, s := range listed.Students {
		idsBefore[s.Name] = s.ID
	}
	// 再次导入应保留原学生 ID（无学号且姓名唯一时按姓名回填 ID）。
	again, err := app.ImportRoster(classID, path, "", false)
	if err != nil {
		t.Fatalf("second ImportRoster failed: %v", err)
	}
	for _, s := range again.Students {
		if idsBefore[s.Name] != s.ID {
			t.Fatalf("expected ID preserved on re-import for %s: got %s want %s", s.Name, s.ID, idsBefore[s.Name])
		}
	}
}

func TestRosterImportConflictRequiresConfirmation(t *testing.T) {
	app := newAppWithDir(t.TempDir())
	t.Cleanup(func() { _ = app.classrooms.Close() })

	classID, err := app.CreateClass("示例班")
	if err != nil {
		t.Fatalf("CreateClass failed: %v", err)
	}
	if err := app.SaveClassStudents(classID, []domain.Student{
		{ID: "old1", Number: "001", Name: "示例甲"},
		{ID: "old2", Number: "002", Name: "示例乙"},
	}); err != nil {
		t.Fatalf("SaveClassStudents failed: %v", err)
	}
	path := writeRosterXLSX(t, map[string][][]string{
		"示例班": {
			{"学号", "姓名"},
			{"001", "示例丙"},
			{"002", "示例乙"},
		},
	}, []string{"示例班"})

	preview, err := app.PreviewRosterImport(classID, path)
	if err != nil {
		t.Fatalf("PreviewRosterImport failed: %v", err)
	}
	if len(preview.Sheets) != 1 || len(preview.Sheets[0].Conflicts) != 1 {
		t.Fatalf("expected 1 conflict, got %+v", preview.Sheets)
	}
	c := preview.Sheets[0].Conflicts[0]
	if c.Number != "001" || c.PreviousName != "示例甲" || c.IncomingName != "示例丙" {
		t.Fatalf("unexpected conflict: %+v", c)
	}
	if _, err := app.ImportRoster(classID, path, "示例班", false); err == nil || !strings.Contains(err.Error(), "学号存在冲突") {
		t.Fatalf("expected conflict blocking import, got %v", err)
	}
	still := findClassByID(t, app, classID)
	if still.Students[0].Name != "示例甲" {
		t.Fatalf("blocked import must not change roster: %+v", still.Students)
	}

	confirmed, err := app.ImportRoster(classID, path, "示例班", true)
	if err != nil {
		t.Fatalf("ImportRoster with allowConflicts failed: %v", err)
	}
	if len(confirmed.Conflicts) != 1 || confirmed.Count != 2 {
		t.Fatalf("unexpected confirmed result: %+v", confirmed)
	}
	updated := findClassByID(t, app, classID)
	if len(updated.Students) != 2 {
		t.Fatalf("updated students = %+v", updated.Students)
	}
	foundC := false
	for _, s := range updated.Students {
		if s.Number == "001" {
			if s.Name != "示例丙" || s.ID != "old1" {
				t.Fatalf("expected 001 owner renamed to 示例丙 keeping old1 ID, got %+v", s)
			}
			foundC = true
		}
	}
	if !foundC {
		t.Fatalf("missing student 001 after confirmed import: %+v", updated.Students)
	}
}

func TestRosterImportCSVAndMultiSheetSelection(t *testing.T) {
	app := newAppWithDir(t.TempDir())
	t.Cleanup(func() { _ = app.classrooms.Close() })

	classID, err := app.CreateClass("示例班")
	if err != nil {
		t.Fatalf("CreateClass failed: %v", err)
	}
	csvPath := filepath.Join(t.TempDir(), "花名册.csv")
	if err := os.WriteFile(csvPath, []byte("\xEF\xBB\xBF姓名,学号\n示例甲,001\n示例乙,\n"), 0o600); err != nil {
		t.Fatalf("write csv failed: %v", err)
	}
	preview, err := app.PreviewRosterImport(classID, csvPath)
	if err != nil {
		t.Fatalf("PreviewRosterImport CSV failed: %v", err)
	}
	if len(preview.Sheets) != 1 || preview.Sheets[0].Name != "花名册" || preview.Sheets[0].Count != 2 {
		t.Fatalf("unexpected CSV preview: %+v", preview.Sheets)
	}
	if strings.Join(preview.Sheets[0].SourceColumns, ",") != "A" {
		t.Fatalf("CSV source columns = %v, want [A]", preview.Sheets[0].SourceColumns)
	}
	res, err := app.ImportRoster(classID, csvPath, "", false)
	if err != nil {
		t.Fatalf("ImportRoster CSV failed: %v", err)
	}
	if res.Count != 2 || len(res.Students) != 2 {
		t.Fatalf("unexpected CSV import result: %+v", res)
	}
	if res.Students[0].Number != "001" || res.Students[1].Name != "示例乙" || res.Students[1].Number != "" {
		t.Fatalf("unexpected CSV students: %+v", res.Students)
	}

	multiPath := writeRosterXLSX(t, map[string][][]string{
		"一班": {{"学号", "姓名"}, {"001", "示例丙"}},
		"二班": {{"学号", "姓名"}, {"002", "示例丁"}},
	}, []string{"一班", "二班"})
	multiPreview, err := app.PreviewRosterImport(classID, multiPath)
	if err != nil || len(multiPreview.Sheets) != 2 {
		t.Fatalf("unexpected multi-sheet preview: %+v err=%v", multiPreview.Sheets, err)
	}
	if _, err := app.ImportRoster(classID, multiPath, "", false); err == nil || !strings.Contains(err.Error(), "多个工作表") {
		t.Fatalf("expected multi-sheet selection error, got %v", err)
	}
	if _, err := app.ImportRoster(classID, multiPath, "不存在", false); err == nil || !strings.Contains(err.Error(), "找不到工作表") {
		t.Fatalf("expected missing sheet error, got %v", err)
	}
	imported, err := app.ImportRoster(classID, multiPath, "二班", false)
	if err != nil {
		t.Fatalf("ImportRoster chosen sheet failed: %v", err)
	}
	if imported.Sheet != "二班" || len(imported.Sheets) != 2 || imported.Count != 1 {
		t.Fatalf("unexpected multi-sheet import result: %+v", imported)
	}
	if len(imported.Students) != 1 || imported.Students[0].Name != "示例丁" || imported.Students[0].Number != "002" {
		t.Fatalf("unexpected multi-sheet imported students: %+v", imported.Students)
	}
}
