// Package pdf 提供纯 Go（零 CGO / 零外部工具）的 PDF 矢量批注/校准纸/电子卷生成与扫描版 PDF 内嵌 JPEG 抽取。
package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"math"
	"strings"
	"unicode/utf16"
)

// MMToPT 为毫米转 PDF 点数（1 inch = 25.4 mm = 72 pt）。
const MMToPT = 72.0 / 25.4

// DuplexMode 定义 PDF 查看器打印双面翻页方向偏好。
type DuplexMode string

const (
	DuplexNone  DuplexMode = ""
	DuplexLong  DuplexMode = "DuplexFlipLongEdge"
	DuplexShort DuplexMode = "DuplexFlipShortEdge"
)

// Color 表示 PDF RGB 颜色分量 [0, 1]。
type Color struct {
	R, G, B float64
}

var (
	ColorRed   = Color{R: 0.92, G: 0.12, B: 0.12}
	ColorBlack = Color{R: 0, G: 0, B: 0}
	ColorGray  = Color{R: 0.45, G: 0.48, B: 0.52}
)

type jpegAsset struct {
	width  int
	height int
	data   []byte
}

type cnTextRun struct {
	text string
}

// PageBuilder 用于向单页 PDF 绘制矢量图形、文字与可选 JPEG 底图。
// 坐标系统一采用**左上角为原点、单位为毫米**（与纸张物理尺寸一致），内部自动转为 PDF 左下角原点点数。
type PageBuilder struct {
	widthMM  float64
	heightMM float64
	label    string
	content  strings.Builder
	images   []jpegAsset
	cnRuns   []cnTextRun
}

func (p *PageBuilder) ptX(xMM float64) float64 {
	return xMM * MMToPT
}

func (p *PageBuilder) ptY(yMM float64) float64 {
	return (p.heightMM - yMM) * MMToPT
}

// SetLabel 设置页面逻辑标签（例如 "Sheet-001"）。
func (p *PageBuilder) SetLabel(label string) {
	p.label = label
}

// EmbedFullPageJPEG 将 JPEG 图像等比铺满整页背景。
func (p *PageBuilder) EmbedFullPageJPEG(jpegBytes []byte, imgW, imgH int) {
	idx := len(p.images)
	p.images = append(p.images, jpegAsset{width: imgW, height: imgH, data: jpegBytes})
	pw := p.widthMM * MMToPT
	ph := p.heightMM * MMToPT
	scale := math.Min(pw/float64(imgW), ph/float64(imgH))
	dw := float64(imgW) * scale
	dh := float64(imgH) * scale
	dx := (pw - dw) / 2.0
	dy := (ph - dh) / 2.0
	fmt.Fprintf(&p.content, "q %.3f 0 0 %.3f %.3f %.3f cm /Im%d Do Q\n", dw, dh, dx, dy, idx)
}

// Line 绘制直线。
func (p *PageBuilder) Line(x0, y0, x1, y1, widthMM float64, c Color) {
	fmt.Fprintf(&p.content, "q %.3f %.3f %.3f RG %.3f w 1 J %.3f %.3f m %.3f %.3f l S Q\n",
		c.R, c.G, c.B, widthMM*MMToPT, p.ptX(x0), p.ptY(y0), p.ptX(x1), p.ptY(y1))
}

// Circle 绘制描边或填充圆（使用 4 段三次贝塞尔曲线精确逼近）。
func (p *PageBuilder) Circle(cx, cy, radiusMM, lineWidthMM float64, stroke *Color, fill *Color) {
	p.Ellipse(cx, cy, radiusMM, radiusMM, lineWidthMM, stroke, fill)
}

// Ellipse 绘制椭圆（rx/ry 为半轴，单位毫米）。
func (p *PageBuilder) Ellipse(cx, cy, rxMM, ryMM, lineWidthMM float64, stroke *Color, fill *Color) {
	const k = 0.552284749831
	x := p.ptX(cx)
	y := p.ptY(cy)
	rx := rxMM * MMToPT
	ry := ryMM * MMToPT
	ox := rx * k
	oy := ry * k

	p.content.WriteString("q ")
	if stroke != nil {
		fmt.Fprintf(&p.content, "%.3f %.3f %.3f RG %.3f w ", stroke.R, stroke.G, stroke.B, lineWidthMM*MMToPT)
	}
	if fill != nil {
		fmt.Fprintf(&p.content, "%.3f %.3f %.3f rg ", fill.R, fill.G, fill.B)
	}
	fmt.Fprintf(&p.content, "%.3f %.3f m ", x+rx, y)
	fmt.Fprintf(&p.content, "%.3f %.3f %.3f %.3f %.3f %.3f c ", x+rx, y+oy, x+ox, y+ry, x, y+ry)
	fmt.Fprintf(&p.content, "%.3f %.3f %.3f %.3f %.3f %.3f c ", x-ox, y+ry, x-rx, y+oy, x-rx, y)
	fmt.Fprintf(&p.content, "%.3f %.3f %.3f %.3f %.3f %.3f c ", x-rx, y-oy, x-ox, y-ry, x, y-ry)
	fmt.Fprintf(&p.content, "%.3f %.3f %.3f %.3f %.3f %.3f c ", x+ox, y-ry, x+rx, y-oy, x+rx, y)
	switch {
	case stroke != nil && fill != nil:
		p.content.WriteString("B Q\n")
	case fill != nil:
		p.content.WriteString("f Q\n")
	default:
		p.content.WriteString("S Q\n")
	}
}

// Checkmark 绘制教师红勾。
func (p *PageBuilder) Checkmark(cx, cy, sizeMM float64, c Color) {
	half := sizeMM / 2.0
	fmt.Fprintf(&p.content,
		"q %.3f %.3f %.3f RG %.3f w 1 J 1 j %.3f %.3f m %.3f %.3f l %.3f %.3f l S Q\n",
		c.R, c.G, c.B, 0.48*MMToPT,
		p.ptX(cx-half*0.9), p.ptY(cy-half*0.05),
		p.ptX(cx-half*0.18), p.ptY(cy+half*0.65),
		p.ptX(cx+half*1.05), p.ptY(cy-half*0.75),
	)
}

// Cross 绘制错误红叉。
func (p *PageBuilder) Cross(cx, cy, sizeMM float64, c Color) {
	h := sizeMM * 0.42
	p.Line(cx-h, cy-h, cx+h, cy+h, 0.46, c)
	p.Line(cx+h, cy-h, cx-h, cy+h, 0.46, c)
}

// Text 绘制 ASCII Helvetica 矢量文字（不依赖外置字体文件）。
func (p *PageBuilder) Text(xMM, yMM, fontSizePT float64, text string, c Color) {
	esc := escapePDFString(text)
	fmt.Fprintf(&p.content, "BT /F1 %.2f Tf %.3f %.3f %.3f rg 1 0 0 1 %.3f %.3f Tm (%s) Tj ET\n",
		fontSizePT, c.R, c.G, c.B, p.ptX(xMM), p.ptY(yMM), esc)
}

// TextCN 绘制中英文混排文字：
// 当文档通过 SetEmbeddedCJKFont 启用了 TrueType 子集嵌入时，写入 Identity-H GID 编码；
// 否则回退到标准 CID 字体 STSong-Light（UniGB-UCS2-H 编码）。
func (p *PageBuilder) TextCN(xMM, yMM, fontSizePT float64, text string, c Color) {
	if text == "" {
		return
	}
	idx := len(p.cnRuns)
	p.cnRuns = append(p.cnRuns, cnTextRun{text: text})
	fmt.Fprintf(&p.content, "BT /F2 %.2f Tf %.3f %.3f %.3f rg 1 0 0 1 %.3f %.3f Tm <\x00GDCN%d\x00> Tj ET\n",
		fontSizePT, c.R, c.G, c.B, p.ptX(xMM), p.ptY(yMM), idx)
}

func encodeUTF16BEHex(text string) string {
	units := utf16.Encode([]rune(text))
	var hex strings.Builder
	hex.Grow(len(units) * 4)
	for _, u := range units {
		fmt.Fprintf(&hex, "%04X", u)
	}
	return hex.String()
}

func flateCompress(raw []byte) ([]byte, bool) {
	if len(raw) < 32 {
		return raw, false
	}
	var buf bytes.Buffer
	w, err := zlib.NewWriterLevel(&buf, zlib.BestCompression)
	if err != nil {
		return raw, false
	}
	if _, err := w.Write(raw); err != nil {
		_ = w.Close()
		return raw, false
	}
	if err := w.Close(); err != nil {
		return raw, false
	}
	if buf.Len() >= len(raw) {
		return raw, false
	}
	return buf.Bytes(), true
}

// Rect 绘制可填充/描边的矩形；坐标以左上角为原点、单位为毫米。
func (p *PageBuilder) Rect(xMM, yMM, widthMM, heightMM float64, fill *Color, stroke *Color, lineWidthMM float64) {
	x := p.ptX(xMM)
	yTop := p.ptY(yMM)
	w := widthMM * MMToPT
	h := heightMM * MMToPT
	y := yTop - h
	p.content.WriteString("q ")
	if fill != nil {
		fmt.Fprintf(&p.content, "%.3f %.3f %.3f rg ", fill.R, fill.G, fill.B)
	}
	if stroke != nil {
		fmt.Fprintf(&p.content, "%.3f %.3f %.3f RG %.3f w ", stroke.R, stroke.G, stroke.B, lineWidthMM*MMToPT)
	}
	fmt.Fprintf(&p.content, "%.3f %.3f %.3f %.3f re ", x, y, w, h)
	switch {
	case fill != nil && stroke != nil:
		p.content.WriteString("B Q\n")
	case fill != nil:
		p.content.WriteString("f Q\n")
	case stroke != nil:
		p.content.WriteString("S Q\n")
	default:
		p.content.WriteString("n Q\n")
	}
}

// Document 为轻量级纯 Go PDF 1.4 构建器（默认启用 FlateDecode 流压缩）。
type Document struct {
	pages           []*PageBuilder
	duplex          DuplexMode
	disableCompress bool
	cjkFontBytes    []byte
	cjkFontName     string
}

// NewDocument 创建空白 PDF 文档（默认开启 FlateDecode 流压缩）。
func NewDocument() *Document {
	return &Document{}
}

// SetCompression 控制是否对 PDF 内容流与内嵌字体流启用 FlateDecode 压缩（默认开启）。
func (d *Document) SetCompression(enabled bool) {
	d.disableCompress = !enabled
}

// SetEmbeddedCJKFont 指定用于按需子集化嵌入的 TrueType/TTC 中文字体数据。
// 若未设置或字体无法解析为 TrueType glyf，则自动回退到 STSong-Light（UniGB-UCS2-H）引用。
func (d *Document) SetEmbeddedCJKFont(fontBytes []byte, fontName string) {
	d.cjkFontBytes = fontBytes
	d.cjkFontName = fontName
}

// SetDuplex 设置双面打印翻页偏好。
func (d *Document) SetDuplex(mode DuplexMode) {
	d.duplex = mode
}

// AddPage 新增指定物理毫米尺寸的页面。
func (d *Document) AddPage(widthMM, heightMM float64) *PageBuilder {
	pg := &PageBuilder{widthMM: widthMM, heightMM: heightMM}
	d.pages = append(d.pages, pg)
	return pg
}

// Bytes 序列化完整 PDF 1.4 字节流（含精确 xref 偏移表与 /PrintScaling /None）。
func (d *Document) Bytes() []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n%\xFF\xFF\xFF\xFF\n")

	offsets := make([]int, 1) // 索引 0 为空闲对象
	writeObj := func(id int, body []byte) {
		for len(offsets) <= id {
			offsets = append(offsets, 0)
		}
		offsets[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n", id)
		buf.Write(body)
		if len(body) > 0 && body[len(body)-1] != '\n' {
			buf.WriteByte('\n')
		}
		buf.WriteString("endobj\n")
	}

	var subset *SubsetFont
	if len(d.cjkFontBytes) > 0 {
		var runes []rune
		for _, pg := range d.pages {
			for _, run := range pg.cnRuns {
				runes = append(runes, []rune(run.text)...)
			}
		}
		if len(runes) > 0 {
			if sf, err := SubsetTrueType(d.cjkFontBytes, d.cjkFontName, runes); err == nil {
				subset = sf
			}
		}
	}

	nextID := 1
	catalogID := nextID
	nextID++
	pagesID := nextID
	nextID++
	fontID := nextID
	nextID++
	cjkFontID := nextID
	nextID++
	cidFontID := nextID
	nextID++
	fontDescriptorID := nextID
	nextID++
	var toUnicodeID, fontFile2ID int
	if subset != nil {
		toUnicodeID = nextID
		nextID++
		fontFile2ID = nextID
		nextID++
	}

	pageIDs := make([]int, 0, len(d.pages))
	hasLabels := false
	for _, pg := range d.pages {
		if pg.label != "" {
			hasLabels = true
			break
		}
	}

	for _, pg := range d.pages {
		imgIDs := make([]int, len(pg.images))
		for i, img := range pg.images {
			imgID := nextID
			nextID++
			imgIDs[i] = imgID
			var ib bytes.Buffer
			fmt.Fprintf(&ib, "<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n",
				img.width, img.height, len(img.data))
			ib.Write(img.data)
			ib.WriteString("\nendstream")
			writeObj(imgID, ib.Bytes())
		}

		contentStr := pg.content.String()
		if len(pg.cnRuns) > 0 {
			for idx, run := range pg.cnRuns {
				marker := fmt.Sprintf("\x00GDCN%d\x00", idx)
				var hex string
				if subset != nil {
					hex = subset.EncodeRunesToGIDHex(run.text)
				} else {
					hex = encodeUTF16BEHex(run.text)
				}
				contentStr = strings.Replace(contentStr, marker, hex, 1)
			}
		}
		contentBytes := []byte(contentStr)
		filter := ""
		if !d.disableCompress {
			if compressed, ok := flateCompress(contentBytes); ok {
				contentBytes = compressed
				filter = " /Filter /FlateDecode"
			}
		}
		contentID := nextID
		nextID++
		var cb bytes.Buffer
		fmt.Fprintf(&cb, "<< /Length %d%s >>\nstream\n", len(contentBytes), filter)
		cb.Write(contentBytes)
		if len(contentBytes) > 0 && contentBytes[len(contentBytes)-1] != '\n' {
			cb.WriteByte('\n')
		}
		cb.WriteString("endstream")
		writeObj(contentID, cb.Bytes())

		var xobj strings.Builder
		if len(imgIDs) > 0 {
			xobj.WriteString(" /XObject <<")
			for i, imgID := range imgIDs {
				fmt.Fprintf(&xobj, " /Im%d %d 0 R", i, imgID)
			}
			xobj.WriteString(" >>")
		}

		pageID := nextID
		nextID++
		pageIDs = append(pageIDs, pageID)
		pw := pg.widthMM * MMToPT
		ph := pg.heightMM * MMToPT
		pageDict := fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %.3f %.3f] /Resources << /Font << /F1 %d 0 R /F2 %d 0 R >>%s >> /Contents %d 0 R >>",
			pagesID, pw, ph, fontID, cjkFontID, xobj.String(), contentID)
		writeObj(pageID, []byte(pageDict))
	}

	// Font (Helvetica 标准 Type1 内置字体；F2 按需子集嵌入 Type0/CIDFontType2 或回退 STSong-Light)
	writeObj(fontID, []byte("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"))
	if subset != nil {
		subsetTag := "GDKSUB+" + subset.FontName
		writeObj(cjkFontID, []byte(fmt.Sprintf(
			"<< /Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>",
			subsetTag, cidFontID, toUnicodeID,
		)))
		writeObj(cidFontID, []byte(fmt.Sprintf(
			"<< /Type /Font /Subtype /CIDFontType2 /BaseFont /%s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %d 0 R /CIDToGIDMap /Identity /DW 1000 /W %s >>",
			subsetTag, fontDescriptorID, subset.FormatWidths(),
		)))
		writeObj(fontDescriptorID, []byte(fmt.Sprintf(
			"<< /Type /FontDescriptor /FontName /%s /Flags 4 /FontBBox [%d %d %d %d] /ItalicAngle 0 /Ascent %d /Descent %d /CapHeight %d /StemV 80 /FontFile2 %d 0 R >>",
			subsetTag, subset.BBox[0], subset.BBox[1], subset.BBox[2], subset.BBox[3],
			subset.Ascent, subset.Descent, subset.CapHeight, fontFile2ID,
		)))

		cmapBytes := subset.EncodeToUnicodeCMap()
		cmapFilter := ""
		if !d.disableCompress {
			if compressed, ok := flateCompress(cmapBytes); ok {
				cmapBytes = compressed
				cmapFilter = " /Filter /FlateDecode"
			}
		}
		var cmapBuf bytes.Buffer
		fmt.Fprintf(&cmapBuf, "<< /Length %d%s >>\nstream\n", len(cmapBytes), cmapFilter)
		cmapBuf.Write(cmapBytes)
		cmapBuf.WriteString("\nendstream")
		writeObj(toUnicodeID, cmapBuf.Bytes())

		fontBytes := subset.TTF
		fontLen1 := len(fontBytes)
		fontFilter := ""
		if !d.disableCompress {
			if compressed, ok := flateCompress(fontBytes); ok {
				fontBytes = compressed
				fontFilter = " /Filter /FlateDecode"
			}
		}
		var ffBuf bytes.Buffer
		fmt.Fprintf(&ffBuf, "<< /Length %d /Length1 %d%s >>\nstream\n", len(fontBytes), fontLen1, fontFilter)
		ffBuf.Write(fontBytes)
		ffBuf.WriteString("\nendstream")
		writeObj(fontFile2ID, ffBuf.Bytes())
	} else {
		writeObj(cjkFontID, []byte(fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /STSong-Light /Encoding /UniGB-UCS2-H /DescendantFonts [%d 0 R] >>", cidFontID)))
		writeObj(cidFontID, []byte(fmt.Sprintf("<< /Type /Font /Subtype /CIDFontType0 /BaseFont /STSong-Light /CIDSystemInfo << /Registry (Adobe) /Ordering (GB1) /Supplement 4 >> /FontDescriptor %d 0 R /DW 1000 >>", fontDescriptorID)))
		writeObj(fontDescriptorID, []byte("<< /Type /FontDescriptor /FontName /STSong-Light /Flags 4 /FontBBox [-25 -254 1000 880] /ItalicAngle 0 /Ascent 880 /Descent -120 /CapHeight 880 /StemV 80 >>"))
	}

	// Pages
	var kids strings.Builder
	for i, pid := range pageIDs {
		if i > 0 {
			kids.WriteByte(' ')
		}
		fmt.Fprintf(&kids, "%d 0 R", pid)
	}
	writeObj(pagesID, []byte(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(pageIDs), kids.String())))

	// Catalog（强制 /PrintScaling /None，确保 100% 原纸套印不缩放）
	var vp strings.Builder
	vp.WriteString("<< /PrintScaling /None")
	if d.duplex != DuplexNone {
		fmt.Fprintf(&vp, " /Duplex /%s", d.duplex)
	}
	vp.WriteString(" >>")

	var labels string
	if hasLabels {
		var nums strings.Builder
		for i, pg := range d.pages {
			if pg.label != "" {
				fmt.Fprintf(&nums, "%d << /P (%s) >> ", i, escapePDFString(pg.label))
			}
		}
		labels = fmt.Sprintf(" /PageLabels << /Nums [%s] >>", strings.TrimSpace(nums.String()))
	}
	writeObj(catalogID, []byte(fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R /ViewerPreferences %s%s >>", pagesID, vp.String(), labels)))

	// XRef Table
	xrefOffset := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", nextID)
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i < nextID; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", nextID, catalogID, xrefOffset)
	return buf.Bytes()
}

func escapePDFString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`)
	return r.Replace(s)
}
