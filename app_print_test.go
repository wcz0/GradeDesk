package main

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
)

func inflatePDFStreamsForMainTest(t *testing.T, raw []byte) string {
	t.Helper()
	var out strings.Builder
	pos := 0
	for {
		idx := bytes.Index(raw[pos:], []byte("stream\n"))
		if idx < 0 {
			break
		}
		start := pos + idx + len("stream\n")
		endRel := bytes.Index(raw[start:], []byte("endstream"))
		if endRel < 0 {
			break
		}
		streamData := raw[start : start+endRel]
		trimmed := bytes.TrimSuffix(streamData, []byte("\n"))
		headerStart := pos + idx - 160
		if headerStart < 0 {
			headerStart = 0
		}
		header := string(raw[headerStart : pos+idx])
		if strings.Contains(header, "/FlateDecode") {
			r, err := zlib.NewReader(bytes.NewReader(trimmed))
			if err != nil {
				r, err = zlib.NewReader(bytes.NewReader(streamData))
			}
			if err == nil {
				b, readErr := io.ReadAll(r)
				_ = r.Close()
				if readErr == nil {
					out.Write(b)
					pos = start + endRel + len("endstream")
					continue
				}
			}
		} else if !strings.Contains(header, "/DCTDecode") {
			out.Write(streamData)
		}
		pos = start + endRel + len("endstream")
	}
	return out.String()
}

func testSheetDataURL(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 56))
	for y := 0; y < 56; y++ {
		for x := 0; x < 40; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 225, G: 232, B: 238, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode sheet: %v", err)
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func hasPDFMagic(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read exported PDF %s: %v", path, err)
	}
	if !strings.HasPrefix(string(raw), "%PDF-1.4") || !bytes.HasSuffix(raw, []byte("%%EOF\n")) {
		t.Fatalf("invalid PDF structure at %s", path)
	}
	return raw
}

func utf16HexForMainTest(s string) string {
	var b strings.Builder
	for _, u := range utf16.Encode([]rune(s)) {
		const digits = "0123456789ABCDEF"
		b.WriteByte(digits[u>>12&0xF])
		b.WriteByte(digits[u>>8&0xF])
		b.WriteByte(digits[u>>4&0xF])
		b.WriteByte(digits[u&0xF])
	}
	return b.String()
}

func TestStep5PrintExportAndLearningArchiveFlow(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	dataURL := testSheetDataURL(t)
	ws, err := app.SaveSheetPageImage(dataURL, "第 1 页", "base")
	if err != nil {
		t.Fatalf("SaveSheetPageImage page1 failed: %v", err)
	}
	ws, err = app.SaveSheetPageImage(dataURL, "第 2 页", "base")
	if err != nil {
		t.Fatalf("SaveSheetPageImage page2 failed: %v", err)
	}

	box := func(x0, y0, x1, y1 float64) *domain.NormBox {
		b := domain.NormBox{x0, y0, x1, y1}
		return &b
	}
	ws.Title = "四年级英语阶段练习"
	ws.SubjectName = "英语"
	ws.Paper = domain.PaperSize{WidthMM: 210, HeightMM: 297}
	ws.Questions = []domain.Question{
		{ID: "q1", Ordinal: 1, Page: 1, Type: "选择", Prompt: "选择正确单词", Answer: "A", MarkBox: box(0.2, 0.2, 0.28, 0.26), Confirmed: true},
		{ID: "q2", Ordinal: 2, Page: 1, Type: "拼写", Prompt: "拼写单词 book", Answer: "book", MarkBox: box(0.2, 0.5, 0.28, 0.56), Confirmed: true},
		{ID: "q3", Ordinal: 3, Page: 2, Type: "语法", Prompt: "用适当形式填空", Answer: "goes", MarkBox: box(0.3, 0.3, 0.38, 0.36), Confirmed: true},
		{ID: "q4", Ordinal: 4, Page: 2, Type: "阅读", Prompt: "阅读短文判断", Answer: "T", MarkBox: box(0.3, 0.6, 0.38, 0.66), Confirmed: true},
	}
	ws.Results = []grading.QuestionResult{
		{QuestionID: "q1", Verdict: grading.VerdictCorrect, Transcription: "A"},
		{QuestionID: "q2", Verdict: grading.VerdictPartial, Transcription: "boook", ReviewReason: "教师已人工确认"},
		{QuestionID: "q3", Verdict: grading.VerdictIncorrect, Transcription: "go"},
		{QuestionID: "q4", Verdict: grading.VerdictNeedsReview, Transcription: "T?", NeedsReview: true, ReviewReason: "待复核"},
	}
	ws, err = app.SaveWorkspace(ws)
	if err != nil {
		t.Fatalf("SaveWorkspace failed: %v", err)
	}

	state := app.GetPrintState()
	if len(state.Pages) != 2 || state.Pages[0].Side != "front" || state.Pages[1].Side != "back" || !state.Pages[0].HasImage {
		t.Fatalf("unexpected print pages: %+v", state.Pages)
	}
	if state.Stats.Total != 4 || state.Stats.Graded != 3 || state.Stats.Correct != 1 || state.Stats.Partial != 1 || state.Stats.Incorrect != 1 || state.Stats.NeedsReview != 1 {
		t.Fatalf("unexpected print stats: %+v", state.Stats)
	}
	if !state.Stats.HasAccuracy || state.Stats.Accuracy < 49.9 || state.Stats.Accuracy > 50.1 {
		t.Fatalf("expected 50%% accuracy, got %+v", state.Stats)
	}

	all, err := app.ExportPrintOverlayPDF(PrintOverlayRequest{Numbers: "1,2", Mode: "all", Filename: "all.pdf"})
	if err != nil || all.Pages != 2 || len(all.Sheets) != 2 || all.Sheets[0] != 1 || all.Sheets[1] != 2 {
		t.Fatalf("overlay all failed: %+v err=%v", all, err)
	}
	rawAll := hasPDFMagic(t, all.Path)
	for _, must := range []string{"/PrintScaling /None", "Sheet-001", "Sheet-002"} {
		if !strings.Contains(string(rawAll), must) {
			t.Errorf("overlay all PDF missing %q", must)
		}
	}

	front, err := app.ExportPrintOverlayPDF(PrintOverlayRequest{Numbers: "1-2", Mode: "front", Filename: "front.pdf"})
	if err != nil || front.Pages != 1 || len(front.Sheets) != 1 || front.Sheets[0] != 1 {
		t.Fatalf("overlay front failed: %+v err=%v", front, err)
	}
	back, err := app.ExportPrintOverlayPDF(PrintOverlayRequest{Numbers: "1-2", Mode: "back", Filename: "back.pdf"})
	if err != nil || back.Pages != 1 || len(back.Sheets) != 1 || back.Sheets[0] != 2 {
		t.Fatalf("overlay back failed: %+v err=%v", back, err)
	}
	duplex, err := app.ExportPrintOverlayPDF(PrintOverlayRequest{Numbers: "1-2", Mode: "duplex", DuplexMode: "short", Filename: "duplex-short.pdf"})
	if err != nil || duplex.Pages != 2 || duplex.DuplexMode != "short" || len(duplex.Sheets) != 2 || duplex.Sheets[0] != 1 || duplex.Sheets[1] != 2 {
		t.Fatalf("overlay duplex failed: %+v err=%v", duplex, err)
	}
	if !strings.Contains(string(hasPDFMagic(t, duplex.Path)), "/Duplex /DuplexFlipShortEdge") {
		t.Fatal("duplex short-edge preference missing")
	}
	if _, err := app.ExportPrintOverlayPDF(PrintOverlayRequest{Numbers: "3", Mode: "all"}); err == nil {
		t.Fatal("expected out-of-range number rejected")
	}
	if _, err := app.ExportPrintOverlayPDF(PrintOverlayRequest{Numbers: "1", Mode: "duplex"}); err == nil {
		t.Fatal("expected incomplete front/back pair rejected for duplex")
	}

	digitalAnnotated, err := app.ExportPrintDigitalPDF(PrintDigitalRequest{Numbers: "1", Annotated: true, Filename: "digital-annotated.pdf"})
	if err != nil || digitalAnnotated.Pages != 1 || digitalAnnotated.Kind != "digital-annotated" {
		t.Fatalf("digital annotated export failed: %+v err=%v", digitalAnnotated, err)
	}
	rawAnnotated := hasPDFMagic(t, digitalAnnotated.Path)
	for _, must := range []string{"/DCTDecode", "Sheet-001", "/PrintScaling /None"} {
		if !strings.Contains(string(rawAnnotated), must) {
			t.Errorf("annotated digital PDF missing %q", must)
		}
	}
	digitalOriginal, err := app.ExportPrintDigitalPDF(PrintDigitalRequest{Numbers: "1-2", Annotated: false, Filename: "digital-original.pdf"})
	if err != nil || digitalOriginal.Pages != 2 || digitalOriginal.Kind != "digital-original" {
		t.Fatalf("digital original export failed: %+v err=%v", digitalOriginal, err)
	}
	if !strings.Contains(string(hasPDFMagic(t, digitalOriginal.Path)), "/DCTDecode") {
		t.Fatal("digital original PDF missing JPEG image")
	}

	report, err := app.ExportPrintStatReportPDF(PrintStatReportRequest{Answers: true, Rates: true, Summary: true, Filename: "report.pdf"})
	if err != nil || report.Pages < 1 {
		t.Fatalf("stat report export failed: %+v err=%v", report, err)
	}
	rawReportBytes := hasPDFMagic(t, report.Path)
	rawReport := string(rawReportBytes)
	inflatedReport := inflatePDFStreamsForMainTest(t, rawReportBytes)
	for _, must := range []string{"/BaseFont /STSong-Light", "/Encoding /UniGB-UCS2-H", "/Filter /FlateDecode"} {
		if !strings.Contains(rawReport, must) {
			t.Errorf("stat report PDF missing %q", must)
		}
	}
	if !strings.Contains(inflatedReport, "<"+utf16HexForMainTest(ws.Title)+">") {
		t.Errorf("stat report PDF content stream missing %q", "<"+utf16HexForMainTest(ws.Title)+">")
	}

	classID, err := app.CreateClass("四年级二班")
	if err != nil {
		t.Fatalf("CreateClass failed: %v", err)
	}
	if err := app.SaveClassStudents(classID, []domain.Student{
		{ID: "s1", Number: "01", Name: "张三"},
		{ID: "s2", Number: "02", Name: "李四"},
	}); err != nil {
		t.Fatalf("SaveClassStudents failed: %v", err)
	}

	// 未归档前可指定学生用当前结果导出成绩单。
	currentCard, err := app.ExportPrintScorecardPDF(PrintScorecardRequest{ClassID: classID, StudentID: "s1", Filename: "current-card.pdf"})
	if err != nil || currentCard.Pages < 1 {
		t.Fatalf("current scorecard export failed: %+v err=%v", currentCard, err)
	}
	hasPDFMagic(t, currentCard.Path)

	archived, err := app.ArchiveToLearning(ArchiveLearningRequest{
		ClassID: classID, StudentID: "s1", AssignmentName: "Unit 4 练习", Date: "2026-12-21",
	})
	if err != nil {
		t.Fatalf("ArchiveToLearning failed: %v", err)
	}
	if archived.SavedRows != 3 || archived.PendingSkipped != 1 || archived.StudentName != "张三" || archived.ClassName != "四年级二班" || archived.AssignmentID == "" {
		t.Fatalf("unexpected archive result: %+v", archived)
	}
	records, err := app.classrooms.ListAssignmentRecords(learningProjectID(ws), classID)
	if err != nil || len(records) != 3 {
		t.Fatalf("expected 3 archived records, got %+v err=%v", records, err)
	}
	if _, err := app.ArchiveToLearning(ArchiveLearningRequest{ClassID: classID, StudentID: "ghost", Date: "2026-12-21"}); err == nil {
		t.Fatal("expected unknown student archive rejected")
	}

	classCard, err := app.ExportPrintScorecardPDF(PrintScorecardRequest{ClassID: classID, Filename: "class-card.pdf"})
	if err != nil || classCard.Pages < 1 {
		t.Fatalf("class scorecard export failed: %+v err=%v", classCard, err)
	}
	rawCardBytes := hasPDFMagic(t, classCard.Path)
	rawCard := string(rawCardBytes)
	inflatedCard := inflatePDFStreamsForMainTest(t, rawCardBytes)
	for _, must := range []string{
		"/BaseFont /STSong-Light", "/Encoding /UniGB-UCS2-H",
		"/PrintScaling /None", "/Filter /FlateDecode",
	} {
		if !strings.Contains(rawCard, must) {
			t.Errorf("scorecard PDF missing %q", must)
		}
	}
	for _, must := range []string{"<" + utf16HexForMainTest("张三") + ">", "<" + utf16HexForMainTest("李四") + ">"} {
		if !strings.Contains(inflatedCard, must) {
			t.Errorf("scorecard PDF content stream missing %q", must)
		}
	}
}
