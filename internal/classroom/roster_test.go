package classroom

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	"github.com/wcz0/gradedesk/internal/domain"
)

func pairsOf(students []domain.Student) [][2]string {
	out := make([][2]string, len(students))
	for i, s := range students {
		out[i] = [2]string{s.Name, s.Number}
	}
	return out
}

func TestRosterNumberAfterNameStaysInOwnRoster(t *testing.T) {
	cases := []struct {
		header []string
		row    []string
		want   [][2]string
	}{
		{[]string{"姓名", "学号"}, []string{"示例甲", "001"}, [][2]string{{"示例甲", "001"}}},
		{[]string{"姓名", "学号", "姓名", "学号"}, []string{"示例甲", "001", "示例乙", "002"},
			[][2]string{{"示例甲", "001"}, {"示例乙", "002"}}},
		{[]string{"姓名", "学号", "", "姓名"}, []string{"示例甲", "001", "", "示例乙"},
			[][2]string{{"示例甲", "001"}, {"示例乙", ""}}},
	}
	for _, tc := range cases {
		parsed, err := ParseRosterRows([][]string{tc.header, tc.row})
		if err != nil {
			t.Fatalf("ParseRosterRows(%v) failed: %v", tc.header, err)
		}
		got := pairsOf(parsed.Students)
		if len(got) != len(tc.want) {
			t.Fatalf("header %v: got %v, want %v", tc.header, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("header %v: got %v, want %v", tc.header, got, tc.want)
			}
		}
	}
}

func TestRosterRightHandNumbersStillCheckForDuplicates(t *testing.T) {
	_, err := ParseRosterRows([][]string{
		{"姓名", "学号", "姓名", "学号"},
		{"示例甲", "001", "示例乙", "００１"},
	})
	if err == nil || !strings.Contains(err.Error(), "学号重复") {
		t.Fatalf("expected duplicate number error, got %v", err)
	}
}

func TestRosterMultipleNameColumnsMergeAndDeduplicate(t *testing.T) {
	rows := [][]string{
		{"学号", "姓名", "", "", "学号", "姓名"},
		{"001", "示例甲", "", "", "101", "示例乙"},
		{"002", "示例乙", "", "", "102", "示例丙"},
		{"003", "示例丁", "", "", "003", "示例丁"},
	}
	parsed, err := ParseRosterRows(rows)
	if err != nil {
		t.Fatalf("ParseRosterRows failed: %v", err)
	}
	want := [][2]string{
		{"示例甲", "001"},
		{"示例乙", "002"},
		{"示例丁", "003"},
		{"示例乙", "101"},
		{"示例丙", "102"},
	}
	got := pairsOf(parsed.Students)
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if wantCols := []string{"B", "F"}; strings.Join(parsed.SourceColumns, ",") != strings.Join(wantCols, ",") {
		t.Fatalf("source columns = %v, want %v", parsed.SourceColumns, wantCols)
	}
	if parsed.DuplicatesRemoved != 1 {
		t.Fatalf("duplicates removed = %d, want 1", parsed.DuplicatesRemoved)
	}
}

func TestRosterNameDeduplicationPreservesDifferentStudentNumbers(t *testing.T) {
	result, removed := DeduplicateStudents([]domain.Student{
		{Number: "001", Name: "示例甲"},
		{Number: "", Name: "示例甲"},
		{Number: "002", Name: "示例甲"},
		{Number: "", Name: "示例乙"},
		{Number: "", Name: "示例乙"},
	})
	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	want := []domain.Student{
		{Number: "001", Name: "示例甲"},
		{Number: "002", Name: "示例甲"},
		{Number: "", Name: "示例乙"},
	}
	if len(result) != len(want) {
		t.Fatalf("result = %+v, want %+v", result, want)
	}
	for i := range want {
		if result[i].Number != want[i].Number || result[i].Name != want[i].Name {
			t.Fatalf("result = %+v, want %+v", result, want)
		}
	}
}

func TestRosterTitleRowsAndDuplicateIDs(t *testing.T) {
	rows := [][]string{
		{"六年级名单"},
		{"序号", "学生姓名", "备注"},
		{"001", "同名"},
		{"002", "同名"},
		{},
	}
	parsed, err := ParseRosterRows(rows)
	if err != nil {
		t.Fatalf("ParseRosterRows failed: %v", err)
	}
	got := pairsOf(parsed.Students)
	want := [][2]string{{"同名", "001"}, {"同名", "002"}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %v, want %v", got, want)
	}
	if _, err := ParseRosterRows(append(rows, []string{"００２", "另一个名字"})); err == nil || !strings.Contains(err.Error(), "学号重复") {
		t.Fatalf("expected duplicate number error, got %v", err)
	}
	if _, err := ParseRosterRows(append(rows, []string{"003"})); err == nil || !strings.Contains(err.Error(), "缺少姓名") {
		t.Fatalf("expected missing name error, got %v", err)
	}
}

func TestRosterOrderingRetainsUnnumberedStudents(t *testing.T) {
	ordered := OrderedRosterStudents([]domain.Student{
		{ID: "u1", Name: "无号乙"},
		{ID: "n2", Number: "2", Name: "李四"},
		{ID: "u2", Name: "无号甲"},
		{ID: "n1", Number: "01", Name: "张三"},
	})
	if len(ordered) != 4 {
		t.Fatalf("expected 4 students, got %d", len(ordered))
	}
	if ordered[0].ID != "n1" || ordered[1].ID != "n2" {
		t.Fatalf("numbered order unexpected: %+v", ordered)
	}
	if ordered[2].Number != "" || ordered[3].Number != "" {
		t.Fatalf("unnumbered students should stay at the tail: %+v", ordered)
	}
	seen := map[string]bool{}
	for _, s := range ordered {
		seen[s.ID] = true
	}
	if !seen["u1"] || !seen["u2"] {
		t.Fatalf("unnumbered students were dropped: %+v", ordered)
	}
}

func TestReconcileStudentsKeepsIDsAndUnnumberedMatch(t *testing.T) {
	previous := []domain.Student{
		{ID: "p1", Number: "001", Name: "示例甲"},
		{ID: "p2", Number: "", Name: "示例乙"},
	}
	merged := ReconcileStudents(previous, []domain.Student{
		{Number: "001", Name: "示例甲改"},
		{Number: "", Name: "示例乙"},
		{Number: "009", Name: "示例丙"},
	})
	if len(merged) != 3 {
		t.Fatalf("merged = %+v", merged)
	}
	if merged[0].ID != "p1" || merged[1].ID != "p2" {
		t.Fatalf("expected preserved IDs p1/p2, got %+v", merged)
	}
	if merged[2].ID == "" || merged[2].ID == "p1" || merged[2].ID == "p2" {
		t.Fatalf("expected new ID for new student, got %+v", merged[2])
	}
}

func writeRosterWorkbook(t *testing.T, build func(f *excelize.File)) string {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	build(f)
	path := filepath.Join(t.TempDir(), "名单.xlsx")
	if err := f.SaveAs(path); err != nil {
		t.Fatalf("SaveAs failed: %v", err)
	}
	return path
}

func TestExcelImportReadsZeroPaddedNumberAndTextNumber(t *testing.T) {
	path := writeRosterWorkbook(t, func(f *excelize.File) {
		sheet := f.GetSheetName(0)
		if err := f.SetSheetName(sheet, "名单"); err != nil {
			t.Fatalf("SetSheetName failed: %v", err)
		}
		sheet = "名单"
		_ = f.SetCellValue(sheet, "A1", "学号")
		_ = f.SetCellValue(sheet, "B1", "姓名")
		_ = f.SetCellValue(sheet, "A2", "003")
		_ = f.SetCellValue(sheet, "B2", "示例甲")
		_ = f.SetCellValue(sheet, "A3", 4)
		_ = f.SetCellValue(sheet, "B3", "示例乙")
		format := "000"
		styleID, err := f.NewStyle(&excelize.Style{CustomNumFmt: &format})
		if err != nil {
			t.Fatalf("NewStyle failed: %v", err)
		}
		if err := f.SetCellStyle(sheet, "A3", "A3", styleID); err != nil {
			t.Fatalf("SetCellStyle failed: %v", err)
		}
	})
	sheets, err := ReadRosterSheets(path)
	if err != nil {
		t.Fatalf("ReadRosterSheets failed: %v", err)
	}
	if len(sheets) != 1 || sheets[0].Name != "名单" {
		t.Fatalf("unexpected sheets: %+v", sheets)
	}
	parsed, err := ParseRosterRows(sheets[0].Rows)
	if err != nil {
		t.Fatalf("ParseRosterRows failed: %v", err)
	}
	got := pairsOf(parsed.Students)
	want := [][2]string{{"示例甲", "003"}, {"示例乙", "004"}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestExcelFormulaCellsAreRejected(t *testing.T) {
	path := writeRosterWorkbook(t, func(f *excelize.File) {
		sheet := f.GetSheetName(0)
		_ = f.SetCellValue(sheet, "A1", "学号")
		_ = f.SetCellValue(sheet, "B1", "姓名")
		_ = f.SetCellValue(sheet, "A2", "001")
		_ = f.SetCellFormula(sheet, "B2", `"示例甲"`)
	})
	sheets, err := ReadRosterSheets(path)
	if err != nil {
		t.Fatalf("ReadRosterSheets failed: %v", err)
	}
	if _, err := ParseRosterRows(sheets[0].Rows); err == nil || !strings.Contains(err.Error(), "公式") {
		t.Fatalf("expected formula rejection error, got %v", err)
	}
}

func TestReadRosterCSVWithBOMAndGB18030(t *testing.T) {
	dir := t.TempDir()
	bomPath := filepath.Join(dir, "utf8名单.csv")
	if err := os.WriteFile(bomPath, []byte("\xEF\xBB\xBF姓名,学号\n示例甲,001\n示例乙,\n"), 0o600); err != nil {
		t.Fatalf("write csv failed: %v", err)
	}
	sheets, err := ReadRosterSheets(bomPath)
	if err != nil {
		t.Fatalf("ReadRosterSheets UTF-8 BOM failed: %v", err)
	}
	if len(sheets) != 1 || sheets[0].Name != "utf8名单" {
		t.Fatalf("unexpected sheets: %+v", sheets)
	}
	parsed, err := ParseRosterRows(sheets[0].Rows)
	if err != nil {
		t.Fatalf("ParseRosterRows failed: %v", err)
	}
	got := pairsOf(parsed.Students)
	if len(got) != 2 || got[0] != [2]string{"示例甲", "001"} || got[1] != [2]string{"示例乙", ""} {
		t.Fatalf("unexpected CSV students: %v", got)
	}

	gbk, _, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte("姓名,学号\n示例丙,002\n示例丁,\n"))
	if err != nil {
		t.Fatalf("GB18030 encode failed: %v", err)
	}
	gbkPath := filepath.Join(dir, "gbk名单.csv")
	if err := os.WriteFile(gbkPath, gbk, 0o600); err != nil {
		t.Fatalf("write gbk csv failed: %v", err)
	}
	sheets, err = ReadRosterSheets(gbkPath)
	if err != nil {
		t.Fatalf("ReadRosterSheets GB18030 failed: %v", err)
	}
	parsed, err = ParseRosterRows(sheets[0].Rows)
	if err != nil {
		t.Fatalf("ParseRosterRows GB18030 failed: %v", err)
	}
	got = pairsOf(parsed.Students)
	if len(got) != 2 || got[0] != [2]string{"示例丙", "002"} || got[1] != [2]string{"示例丁", ""} {
		t.Fatalf("unexpected GB18030 CSV students: %v", got)
	}
}
