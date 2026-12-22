package pdf

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/wcz0/gradedesk/internal/domain"
)

func testJPEGPage(t *testing.T, w, h int) JPEGPage {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 230, G: 235, B: 240, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("jpeg encode: %v", err)
	}
	return JPEGPage{Data: buf.Bytes(), Width: w, Height: h}
}

func hexUTF16ForTest(s string) string {
	var b strings.Builder
	for _, u := range utf16.Encode([]rune(s)) {
		b.WriteString(strings.ToUpper(string("0123456789ABCDEF"[u>>12&0xF]) + string("0123456789ABCDEF"[u>>8&0xF]) +
			string("0123456789ABCDEF"[u>>4&0xF]) + string("0123456789ABCDEF"[u&0xF])))
	}
	return b.String()
}

func TestWriteAnnotatedDigitalPDFEmbedsBackgroundAndMarks(t *testing.T) {
	paper := domain.PaperSize{WidthMM: 210, HeightMM: 297}
	page := testJPEGPage(t, 48, 64)
	raw := WriteAnnotatedDigitalPDF([]DigitalOverlaySheet{{
		SheetNo: 2,
		Image:   page,
		Marks: []MarkItem{{
			QuestionID: "q1", Verdict: "correct",
			MarkBox: domain.NormBox{0.2, 0.3, 0.28, 0.36},
		}},
	}}, paper, [2]float64{0, 0}, []float64{0, 0, 0, 0}, DuplexShort)
	text := string(raw)
	for _, must := range []string{"%PDF-1.4", "/DCTDecode", "/PrintScaling /None", "/Duplex /DuplexFlipShortEdge", "Sheet-002"} {
		if !strings.Contains(text, must) {
			t.Errorf("annotated digital PDF missing %q", must)
		}
	}
	imgs, err := ExtractEmbeddedJPEGs(raw)
	if err != nil || len(imgs) != 1 {
		t.Fatalf("expected one embedded JPEG, got %d (err=%v)", len(imgs), err)
	}
	if !bytes.Equal(imgs[0], page.Data) {
		t.Fatal("embedded JPEG bytes changed")
	}
}

func TestWriteStatReportPDFUsesChineseFontAndPaginates(t *testing.T) {
	questions := make([]ReportQuestion, 0, 40)
	for i := 1; i <= 40; i++ {
		questions = append(questions, ReportQuestion{
			QuestionID: "q", Ordinal: i, Page: 1, Type: "阅读选择",
			Prompt: "请阅读短文后选择正确答案，并说明理由。", Answer: "A",
			Transcription: "选 A", Verdict: "correct", Rate: 1, HasRate: true,
		})
	}
	data := StatReportData{
		Title: "四年级英语单元讲评", SubjectName: "英语",
		Paper: domain.PaperSize{WidthMM: 210, HeightMM: 297}, GeneratedAt: "2026-12-21 10:00",
		Stats:     ReportStats{Total: 40, Graded: 40, Correct: 32, Partial: 4, Incorrect: 4, Accuracy: 85, HasAccuracy: true},
		Questions: questions,
	}
	raw, err := WriteStatReportPDF(data, ReportOptions{Answers: true, Rates: true, Summary: true})
	if err != nil {
		t.Fatalf("WriteStatReportPDF failed: %v", err)
	}
	text := string(raw)
	inflated := inflatePDFStreams(t, raw)
	for _, must := range []string{
		"%PDF-1.4", "/BaseFont /STSong-Light", "/Encoding /UniGB-UCS2-H",
		"/PrintScaling /None", "/Filter /FlateDecode",
	} {
		if !strings.Contains(text, must) {
			t.Errorf("stat report PDF missing %q", must)
		}
	}
	for _, must := range []string{"/F2 ", "<" + hexUTF16ForTest("四年级英语单元讲评") + ">"} {
		if !strings.Contains(inflated, must) {
			t.Errorf("stat report PDF content stream missing %q", must)
		}
	}
	if pages := bytes.Count(raw, []byte("/Type /Page /Parent")); pages < 2 {
		t.Fatalf("expected report to paginate, got %d page(s)", pages)
	}
	if _, err := WriteStatReportPDF(data, ReportOptions{}); err == nil {
		t.Fatal("expected error when no report options selected")
	}
}

func TestWriteScorecardPDFUsesChineseFontAndRosterRows(t *testing.T) {
	data := ScorecardData{
		ClassName: "四年级二班", Title: "Unit 1 单元练习", Date: "2026-12-21",
		Paper: domain.PaperSize{WidthMM: 210, HeightMM: 297},
		Rows: []ScorecardRow{
			{Number: "01", Name: "张三", Submitted: true, Correct: 5, Partial: 1, Incorrect: 1, Blank: 1, Total: 8, Accuracy: 68.75, HasAccuracy: true},
			{Number: "02", Name: "李四"},
		},
	}
	raw, err := WriteScorecardPDF(data)
	if err != nil {
		t.Fatalf("WriteScorecardPDF failed: %v", err)
	}
	text := string(raw)
	inflated := inflatePDFStreams(t, raw)
	for _, must := range []string{
		"%PDF-1.4", "/BaseFont /STSong-Light", "/Encoding /UniGB-UCS2-H",
		"/PrintScaling /None", "/Filter /FlateDecode", "Scorecard-001",
	} {
		if !strings.Contains(text, must) {
			t.Errorf("scorecard PDF missing %q", must)
		}
	}
	if !strings.Contains(inflated, hexUTF16ForTest("四年级二班")) {
		t.Errorf("scorecard PDF content stream missing %q", hexUTF16ForTest("四年级二班"))
	}
	if _, err := WriteScorecardPDF(ScorecardData{}); err == nil {
		t.Fatal("expected error for empty roster")
	}
}
