package pdf

import (
	"bytes"
	"strings"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func TestErrorBookAndPracticeSheetPDF(t *testing.T) {
	data := ErrorBookData{
		ClassName:   "五年级一班",
		StudentName: "王小明",
		GeneratedAt: "2026-12-22",
		Paper:       domain.PaperSize{WidthMM: 210, HeightMM: 297},
		Items: []PracticeItem{
			{AssignmentName: "Unit 2", Ordinal: 1, QuestionType: "拼写", Prompt: "根据首字母拼写：s_____", Expected: "school", StudentAnswer: "schol", Verdict: "incorrect", ErrorTag: "拼写错误"},
			{AssignmentName: "Unit 2", Ordinal: 2, QuestionType: "选择", Prompt: "选择最佳答案", Expected: "B", StudentAnswer: "A", Verdict: "incorrect", ErrorTag: "时态混淆"},
			{AssignmentName: "Unit 3", Ordinal: 5, QuestionType: "拼写", Prompt: "写出复数形式", Expected: "boxes", StudentAnswer: "boxs", Verdict: "incorrect", ErrorTag: "拼写错误"},
		},
	}

	weak := SummarizeWeakTags(data.Items)
	if len(weak) != 2 || weak[0].Tag != "拼写错误" || weak[0].Count != 2 {
		t.Fatalf("unexpected weak tags: %+v", weak)
	}

	book, err := WriteErrorBookPDF(data)
	if err != nil {
		t.Fatalf("WriteErrorBookPDF failed: %v", err)
	}
	if !bytes.Contains(book, []byte("/Filter /FlateDecode")) || !strings.Contains(string(book), "ErrorBook-001") {
		t.Fatal("error book PDF missing FlateDecode or page label")
	}
	if !strings.Contains(inflatePDFStreams(t, book), hexUTF16ForTest("王小明 · 个人错题本")) {
		t.Fatal("error book PDF missing Chinese title")
	}

	sheet, err := WritePracticeSheetPDF(data, true)
	if err != nil {
		t.Fatalf("WritePracticeSheetPDF failed: %v", err)
	}
	if pages := bytes.Count(sheet, []byte("/Type /Page /Parent")); pages != 2 {
		t.Fatalf("expected 2 pages (practice + answer key), got %d", pages)
	}
	if _, err := WriteErrorBookPDF(ErrorBookData{}); err == nil {
		t.Fatal("expected error for empty error book")
	}
}
