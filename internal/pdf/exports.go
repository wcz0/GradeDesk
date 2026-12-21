package pdf

import (
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/printcal"
)

// MarkItem 描述单道题在某张学生卷上的批注绘制信息。
type MarkItem struct {
	QuestionID string         `json:"id"`
	Verdict    string         `json:"verdict"` // correct | incorrect | partial | blank
	MarkBox    domain.NormBox `json:"mark_box"`
}

// OverlaySheet 描述单张原纸上的一组批注项。
type OverlaySheet struct {
	SheetNo int
	Marks   []MarkItem
}

// drawOverlayMarks 在单页上按校准逆变换绘制红勾/红圈等矢量批注。
func drawOverlayMarks(pg *PageBuilder, marks []MarkItem, paper domain.PaperSize, offsetMM [2]float64, calShifts []float64) {
	for _, m := range marks {
		cx := ((m.MarkBox[0]+m.MarkBox[2])/2.0)*paper.WidthMM + offsetMM[0]
		cy := ((m.MarkBox[1]+m.MarkBox[3])/2.0)*paper.HeightMM + offsetMM[1]
		cmd := printcal.CommandPoint(cx, cy, paper, calShifts)
		bw := math.Abs(m.MarkBox[2]-m.MarkBox[0]) * paper.WidthMM
		bh := math.Abs(m.MarkBox[3]-m.MarkBox[1]) * paper.HeightMM
		if bw < 4 {
			bw = 4
		}
		if bh < 4 {
			bh = 4
		}
		red := ColorRed
		switch m.Verdict {
		case "correct":
			pg.Checkmark(cmd.X, cmd.Y, math.Max(4.5, math.Min(8.0, bh)), red)
		case "incorrect":
			pg.Ellipse(cmd.X, cmd.Y, bw*0.65, bh*0.65, 0.45, &red, nil)
		case "partial":
			pg.Ellipse(cmd.X, cmd.Y, bw*0.60, bh*0.60, 0.42, &red, nil)
			pg.Line(cmd.X-bw*0.35, cmd.Y+bh*0.35, cmd.X+bw*0.35, cmd.Y-bh*0.35, 0.42, red)
		default:
			pg.Circle(cmd.X, cmd.Y, math.Max(2.8, bh*0.45), 0.40, &red, nil)
		}
	}
}

// WriteOverlayPDF 生成仅含红勾/红圈矢量批注的原纸套印 PDF（自动应用物理校准逆变换）。
func WriteOverlayPDF(sheets []OverlaySheet, paper domain.PaperSize, offsetMM [2]float64, calShifts []float64, duplex DuplexMode) []byte {
	doc := NewDocument()
	doc.SetDuplex(duplex)
	for i, sheet := range sheets {
		pg := doc.AddPage(paper.WidthMM, paper.HeightMM)
		num := sheet.SheetNo
		if num <= 0 {
			num = i + 1
		}
		pg.SetLabel(fmt.Sprintf("Sheet-%03d", num))
		drawOverlayMarks(pg, sheet.Marks, paper, offsetMM, calShifts)
	}
	return doc.Bytes()
}

// WriteCalibrationSheetPDF 生成五点统一校准测试纸（含左上角方向双圆点与横纵标准刻度尺）。
func WriteCalibrationSheetPDF(paper domain.PaperSize) []byte {
	doc := NewDocument()
	pg := doc.AddPage(paper.WidthMM, paper.HeightMM)
	pg.SetLabel("Calibration")
	black := ColorBlack
	for _, pt := range printcal.Targets(paper) {
		pg.Circle(pt.X, pt.Y, 3.0, 0, nil, &black)
	}
	header := fmt.Sprintf("GradeDesk   TOP   /   %g x %g mm   /   100%%", paper.WidthMM, paper.HeightMM)
	fontSize := math.Min(10, paper.WidthMM/14)
	pg.Text(math.Min(17, paper.WidthMM*0.1), printcal.InsetMM(paper.HeightMM)*0.48, fontSize, header, black)

	length := float64(printcal.RulerMM(paper))
	cx, cy := paper.WidthMM/2.0, paper.HeightMM/2.0
	pg.Line(cx-length/2, cy, cx+length/2, cy, 0.23, black)
	pg.Line(cx, cy-length/2, cx, cy+length/2, 0.23, black)
	for _, sign := range []float64{-1, 1} {
		xx := cx + sign*length/2
		yy := cy + sign*length/2
		pg.Line(xx, cy-2, xx, cy+2, 0.23, black)
		pg.Line(cx-2, yy, cx+2, yy, 0.23, black)
	}
	rulerText := fmt.Sprintf("%.0f mm", length)
	pg.Text(cx+3, cy-3, 9, rulerText, black)
	pg.Text(cx+3, cy+length*0.35, 9, rulerText, black)
	return doc.Bytes()
}

// JPEGPage 表示用于写入电子版 PDF 的单页 JPEG 数据。
type JPEGPage struct {
	Data   []byte
	Width  int
	Height int
}

// WriteDigitalPDF 将一组 JPEG 图像封装为带物理尺寸的 PDF 文件。
func WriteDigitalPDF(pages []JPEGPage, paper domain.PaperSize) []byte {
	doc := NewDocument()
	for i, img := range pages {
		pg := doc.AddPage(paper.WidthMM, paper.HeightMM)
		pg.SetLabel(fmt.Sprintf("Page-%03d", i+1))
		pg.EmbedFullPageJPEG(img.Data, img.Width, img.Height)
	}
	return doc.Bytes()
}

// DigitalOverlaySheet 描述带原卷底图与矢量批注的电子版单页。
// 原卷 JPEG 先按物理纸型铺满页面，再叠加经校准的红笔批注。
type DigitalOverlaySheet struct {
	SheetNo int
	Image   JPEGPage
	Marks   []MarkItem
}

// WriteAnnotatedDigitalPDF 将扫描原卷与红笔批注合成电子版 PDF，适合电脑查看或白纸重印。
func WriteAnnotatedDigitalPDF(sheets []DigitalOverlaySheet, paper domain.PaperSize, offsetMM [2]float64, calShifts []float64, duplex DuplexMode) []byte {
	doc := NewDocument()
	doc.SetDuplex(duplex)
	for i, sheet := range sheets {
		pg := doc.AddPage(paper.WidthMM, paper.HeightMM)
		num := sheet.SheetNo
		if num <= 0 {
			num = i + 1
		}
		pg.SetLabel(fmt.Sprintf("Sheet-%03d", num))
		if sheet.Image.Width > 0 && sheet.Image.Height > 0 && len(sheet.Image.Data) > 0 {
			pg.EmbedFullPageJPEG(sheet.Image.Data, sheet.Image.Width, sheet.Image.Height)
		}
		drawOverlayMarks(pg, sheet.Marks, paper, offsetMM, calShifts)
	}
	return doc.Bytes()
}

// WriteFile 原子创建目录并写出 PDF 文件。
func WriteFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
