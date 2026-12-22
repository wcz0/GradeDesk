package pdf

import (
	"bytes"
	"compress/zlib"
	"io"
	"strings"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func inflatePDFStreams(t *testing.T, raw []byte) string {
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
		// 去掉 writer 补齐的尾部换行。
		trimmed := bytes.TrimSuffix(streamData, []byte("\n"))
		headerStart := maxInt(0, pos+idx-160)
		header := string(raw[headerStart : pos+idx])
		if strings.Contains(header, "/FlateDecode") {
			r, err := zlib.NewReader(bytes.NewReader(trimmed))
			if err != nil {
				// 某些压缩数据末尾自身带换行，回退完整切片再试一次。
				r, err = zlib.NewReader(bytes.NewReader(streamData))
			}
			if err == nil {
				decompressed, readErr := io.ReadAll(r)
				_ = r.Close()
				if readErr == nil {
					out.Write(decompressed)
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

func TestFlateDecodeReducesPDFSize(t *testing.T) {
	questions := make([]ReportQuestion, 0, 20)
	for i := 1; i <= 20; i++ {
		questions = append(questions, ReportQuestion{
			QuestionID: "q", Ordinal: i, Page: 1, Type: "阅读选择",
			Prompt: "请阅读短文后选择正确答案，并写出关键依据。", Answer: "A",
			Transcription: "选 A", Verdict: "correct", Rate: 0.9, HasRate: true,
		})
	}
	data := StatReportData{
		Title: "FlateDecode 压缩测试", SubjectName: "英语",
		Paper: domain.PaperSize{WidthMM: 210, HeightMM: 297}, GeneratedAt: "2026-12-22",
		Stats:     ReportStats{Total: 20, Graded: 20, Correct: 18, Incorrect: 2, Accuracy: 90, HasAccuracy: true},
		Questions: questions,
	}
	docCompressed := NewDocument()
	pg1 := docCompressed.AddPage(210, 297)
	for i := 0; i < 40; i++ {
		pg1.TextCN(20, float64(20+i*5), 10, "纸羽 GradeDesk 压缩验证文本 "+data.Title, ColorBlack)
	}
	compressed := docCompressed.Bytes()

	docRaw := NewDocument()
	docRaw.SetCompression(false)
	pg2 := docRaw.AddPage(210, 297)
	for i := 0; i < 40; i++ {
		pg2.TextCN(20, float64(20+i*5), 10, "纸羽 GradeDesk 压缩验证文本 "+data.Title, ColorBlack)
	}
	uncompressed := docRaw.Bytes()

	if !bytes.Contains(compressed, []byte("/Filter /FlateDecode")) {
		t.Fatal("expected /Filter /FlateDecode in compressed PDF")
	}
	if len(compressed) >= len(uncompressed) {
		t.Fatalf("expected compressed PDF smaller than uncompressed: compressed=%d uncompressed=%d", len(compressed), len(uncompressed))
	}
	inflated := inflatePDFStreams(t, compressed)
	if !strings.Contains(inflated, hexUTF16ForTest("纸羽 GradeDesk 压缩验证文本")) {
		t.Fatal("decompressed stream missing expected UTF-16 Chinese text")
	}
}

func TestEmbeddedCJKFontSubsetWithSystemFont(t *testing.T) {
	fontBytes, fontName, err := LoadSystemCJKFont()
	if err != nil {
		t.Skipf("no system TrueType CJK font available on this host: %v", err)
	}

	sample := "纸羽 GradeDesk 讲评卷成绩单正确率 85.5%"
	subset, err := SubsetTrueType(fontBytes, fontName, []rune(sample))
	if err != nil {
		t.Fatalf("SubsetTrueType failed (%s): %v", fontName, err)
	}
	if len(subset.TTF) == 0 || len(subset.TTF) >= len(fontBytes)/4 {
		t.Fatalf("expected dramatically smaller subset TTF: full=%d subset=%d", len(fontBytes), len(subset.TTF))
	}
	cmap := string(subset.EncodeToUnicodeCMap())
	if !strings.Contains(cmap, "beginbfchar") || !strings.Contains(cmap, "endcmap") {
		t.Fatalf("invalid ToUnicode CMap: %s", cmap)
	}

	doc := NewDocument()
	doc.SetEmbeddedCJKFont(fontBytes, fontName)
	pg := doc.AddPage(210, 297)
	pg.TextCN(20, 30, 14, sample, ColorBlack)
	raw := doc.Bytes()
	text := string(raw)
	for _, must := range []string{
		"/Subtype /CIDFontType2",
		"/Encoding /Identity-H",
		"/CIDToGIDMap /Identity",
		"/ToUnicode ",
		"/FontFile2 ",
		"/Filter /FlateDecode",
		"/W [0 [",
	} {
		if !strings.Contains(text, must) {
			t.Errorf("embedded subset PDF missing %q", must)
		}
	}
	inflated := inflatePDFStreams(t, raw)
	gidHex := subset.EncodeRunesToGIDHex(sample)
	if !strings.Contains(inflated, "<"+gidHex+">") {
		t.Fatalf("expected GID-encoded text <%s> in inflated content stream", gidHex)
	}
	t.Logf("subset font %s: full=%d B -> subset=%d B, final PDF=%d B", fontName, len(fontBytes), len(subset.TTF), len(raw))
}
