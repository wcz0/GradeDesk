package classroom

import (
	"bytes"
	"strings"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func TestMatchRosterExactFuzzyAndAmbiguous(t *testing.T) {
	students := []domain.Student{
		{ID: "1", Number: "01", Name: "张三"},
		{ID: "2", Number: "101", Name: "李明"},
		{ID: "3", Number: "03", Name: "王小红"},
		{ID: "4", Number: "04", Name: "陈小明"},
	}

	// 精确学号（不应把 "101" 误配成 "01"）。
	r := MatchRoster(students, "姓名：李明  学号：101")
	if r.Status != MatchExact || r.Student == nil || r.Student.ID != "2" {
		t.Fatalf("expected exact match 李明(101), got %+v", r)
	}

	// 模糊 1 字误差（王小虹 -> 王小红）。
	rf := MatchRoster(students, "姓名: 王小虹")
	if rf.Status != MatchFuzzy || rf.Student == nil || rf.Student.ID != "3" {
		t.Fatalf("expected fuzzy match 王小红, got %+v", rf)
	}

	// 同分歧义（同时包含张三与李明且无学号区分）。
	ra := MatchRoster(students, "张三 李明")
	if ra.Status != MatchAmbiguous || len(ra.Candidates) != 2 {
		t.Fatalf("expected ambiguous tie, got %+v", ra)
	}

	// 无匹配。
	rn := MatchRoster(students, "完全不相关的文本 999")
	if rn.Status != MatchNone {
		t.Fatalf("expected none, got %+v", rn)
	}
}

func TestExportGradesCSVWithUTF8BOM(t *testing.T) {
	raw, err := ExportGradesCSV([]GradeRow{
		{Number: "01", Name: "张三", Submitted: true, Correct: 8, Incorrect: 2},
		{Number: "02", Name: "李四", Submitted: false},
	})
	if err != nil {
		t.Fatalf("ExportGradesCSV failed: %v", err)
	}
	if !bytes.HasPrefix(raw, utf8BOM) {
		t.Fatal("expected UTF-8 BOM prefix for Windows Excel compatibility")
	}
	text := string(raw)
	if !strings.Contains(text, "80.0") || !strings.Contains(text, "缺交") || !strings.Contains(text, "已交") {
		t.Fatalf("unexpected CSV content: %s", text)
	}
}
