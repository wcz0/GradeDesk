package pdf

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"strings"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/printcal"
)

func TestWriteOverlayPDFMetadataAndCalibration(t *testing.T) {
	paper := domain.PaperSize{WidthMM: 195, HeightMM: 270}
	shifts := []float64{0, -8, 0, 0}
	sheets := []OverlaySheet{
		{SheetNo: 1, Marks: []MarkItem{{QuestionID: "q1", Verdict: "incorrect", MarkBox: domain.NormBox{0.46, 0.24, 0.51, 0.26}}}},
		{SheetNo: 2, Marks: []MarkItem{{QuestionID: "q2", Verdict: "correct", MarkBox: domain.NormBox{0.46, 0.59, 0.51, 0.61}}}},
	}
	raw := WriteOverlayPDF(sheets, paper, [2]float64{0, 0}, shifts, DuplexLong)
	text := string(raw)

	for _, must := range []string{"%PDF-1.4", "/PrintScaling /None", "/Duplex /DuplexFlipLongEdge", "Sheet-001", "Sheet-002", "xref", "%%EOF"} {
		if !strings.Contains(text, must) {
			t.Errorf("overlay PDF missing %q", must)
		}
	}
	// 校准函数应在 Y 方向应用负偏移逆变换。
	cmd := printcal.CommandPoint(0, 270*0.25, paper, shifts)
	if math.Abs(cmd.Y-(270*0.25+6.4)) > 1.0 {
		t.Fatalf("unexpected calibrated Y: %v", cmd.Y)
	}
}

func TestWriteCalibrationSheetPDF(t *testing.T) {
	paper := domain.PaperSize{WidthMM: 210, HeightMM: 297}
	raw := WriteCalibrationSheetPDF(paper)
	text := string(raw) + "\n" + inflatePDFStreams(t, raw)
	for _, must := range []string{"GradeDesk   TOP", "210 x 297 mm", "100 mm", "Calibration"} {
		if !strings.Contains(text, must) {
			t.Errorf("calibration PDF missing %q", must)
		}
	}
}

func TestWriteDigitalPDFAndExtractJPEGRoundTrip(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 32, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 32; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}

	pdfData := WriteDigitalPDF([]JPEGPage{{Data: jpgBuf.Bytes(), Width: 32, Height: 48}}, domain.PaperSize{WidthMM: 210, HeightMM: 297})
	extracted, err := ExtractEmbeddedJPEGs(pdfData)
	if err != nil {
		t.Fatalf("ExtractEmbeddedJPEGs failed: %v", err)
	}
	if len(extracted) != 1 {
		t.Fatalf("expected 1 JPEG, got %d", len(extracted))
	}
	decoded, err := jpeg.Decode(bytes.NewReader(extracted[0]))
	if err != nil {
		t.Fatalf("extracted JPEG decode failed: %v", err)
	}
	if decoded.Bounds().Dx() != 32 || decoded.Bounds().Dy() != 48 {
		t.Fatalf("unexpected decoded dimensions: %v", decoded.Bounds())
	}
}

func TestExtractEmbeddedJPEGsReturnsErrOnVectorPDF(t *testing.T) {
	raw := WriteCalibrationSheetPDF(domain.PaperSize{WidthMM: 210, HeightMM: 297})
	if _, err := ExtractEmbeddedJPEGs(raw); err != ErrNoEmbeddedImages {
		t.Fatalf("expected ErrNoEmbeddedImages, got %v", err)
	}
}
