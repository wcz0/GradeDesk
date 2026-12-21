package pdf

import (
	"bytes"
	"errors"
)

// ErrNoEmbeddedImages 表示 PDF 中未发现可直接抽取的 JPEG 扫描图像流（可能为原生矢量电子 PDF，需交前端 pdf.js 渲染）。
var ErrNoEmbeddedImages = errors.New("未在 PDF 中检测到内嵌扫描 JPEG 图像")

var (
	streamMarker    = []byte("stream")
	endStreamMarker = []byte("endstream")
	dctFilter       = []byte("/DCTDecode")
	jpegSOI         = []byte{0xFF, 0xD8, 0xFF}
	jpegEOI         = []byte{0xFF, 0xD9}
)

// ExtractEmbeddedJPEGs 从扫描仪生成的纯图 PDF 中直接抽取内嵌 JPEG 页面流（免外部 PDF 渲染器）。
func ExtractEmbeddedJPEGs(pdfBytes []byte) ([][]byte, error) {
	var out [][]byte
	pos := 0
	for pos < len(pdfBytes) {
		idx := bytes.Index(pdfBytes[pos:], streamMarker)
		if idx < 0 {
			break
		}
		streamStart := pos + idx
		// 检查对象字典头部（向前最多 512 字节）是否包含 /DCTDecode。
		dictStart := streamStart - 512
		if dictStart < 0 {
			dictStart = 0
		}
		header := pdfBytes[dictStart:streamStart]
		dataStart := streamStart + len(streamMarker)
		// 跳过 PDF 规定的 \r\n 或 \n 换行符。
		if dataStart < len(pdfBytes) && pdfBytes[dataStart] == '\r' {
			dataStart++
		}
		if dataStart < len(pdfBytes) && pdfBytes[dataStart] == '\n' {
			dataStart++
		}
		endIdx := bytes.Index(pdfBytes[dataStart:], endStreamMarker)
		if endIdx < 0 {
			break
		}
		dataEnd := dataStart + endIdx
		if bytes.Contains(header, dctFilter) {
			raw := bytes.TrimRight(pdfBytes[dataStart:dataEnd], "\r\n")
			soi := bytes.Index(raw, jpegSOI)
			eoi := bytes.LastIndex(raw, jpegEOI)
			if soi >= 0 && eoi > soi {
				copied := make([]byte, eoi+2-soi)
				copy(copied, raw[soi:eoi+2])
				out = append(out, copied)
			}
		}
		pos = dataEnd + len(endStreamMarker)
	}
	if len(out) == 0 {
		return nil, ErrNoEmbeddedImages
	}
	return out, nil
}
