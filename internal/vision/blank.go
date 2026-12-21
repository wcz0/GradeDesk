package vision

import "image"

const (
	// defaultBlankInkThreshold 是自动判定空白页的默认深色墨迹覆盖率阈值（约 0.2%）。
	defaultBlankInkThreshold = 0.002
	// inkDarkCutoff 是判定为“深色墨迹”的灰度上限，避免把白纸轻微底噪当成作答内容。
	inkDarkCutoff = uint8(176)
	// blankSampleMaxEdge 限制空白检测采样时的最长边，控制整班批量导入时的内存占用。
	blankSampleMaxEdge = 256
)

// InkCoverage 对输入图像做等比缩小采样后统计深色像素占比（0~1），用于空白页/废卷初筛。
// 直接调用 downscaleGray 采样，不复制原图，不修改调用者输入。
func InkCoverage(img image.Image, maxEdge int) float64 {
	if img == nil {
		return 0
	}
	if maxEdge <= 0 {
		maxEdge = blankSampleMaxEdge
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0
	}
	longest := w
	if h > longest {
		longest = h
	}
	dstW, dstH := w, h
	if longest > maxEdge {
		scale := float64(maxEdge) / float64(longest)
		dstW = maxInt(1, int(float64(w)*scale+0.5))
		dstH = maxInt(1, int(float64(h)*scale+0.5))
	}
	gray := downscaleGray(img, dstW, dstH)
	if len(gray.Pix) == 0 {
		return 0
	}
	dark := 0
	for _, p := range gray.Pix {
		if p < inkDarkCutoff {
			dark++
		}
	}
	return float64(dark) / float64(len(gray.Pix))
}

// IsBlankPage 根据墨迹覆盖率判断页面是否空白：coverage 低于 threshold（<=0 时使用默认 0.2%）即视为空白页。
func IsBlankPage(img image.Image, threshold float64) (coverage float64, blank bool) {
	if threshold <= 0 {
		threshold = defaultBlankInkThreshold
	}
	coverage = InkCoverage(img, 0)
	return coverage, coverage < threshold
}
