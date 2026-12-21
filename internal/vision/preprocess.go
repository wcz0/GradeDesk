package vision

import (
	"image"
	"math"

	"github.com/wcz0/gradedesk/internal/domain"
)

// DilateGray 对灰度图执行方形半径膨胀（提取明亮背景纸面，抑制文字笔画）。
func DilateGray(src *image.Gray, radius int) *image.Gray {
	if radius <= 0 {
		out := image.NewGray(src.Bounds())
		copy(out.Pix, src.Pix)
		return out
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	tmp := image.NewGray(image.Rect(0, 0, w, h))
	// 可分离一维最大值滤波：先水平再垂直，复杂度 O(w*h*r)。
	for y := 0; y < h; y++ {
		srcRow := src.PixOffset(b.Min.X, b.Min.Y+y)
		dstRow := y * tmp.Stride
		for x := 0; x < w; x++ {
			x0 := maxInt(0, x-radius)
			x1 := minInt(w-1, x+radius)
			var m uint8
			for xx := x0; xx <= x1; xx++ {
				if v := src.Pix[srcRow+xx]; v > m {
					m = v
				}
			}
			tmp.Pix[dstRow+x] = m
		}
	}
	dst := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0 := maxInt(0, y-radius)
		y1 := minInt(h-1, y+radius)
		dstRow := y * dst.Stride
		for x := 0; x < w; x++ {
			var m uint8
			for yy := y0; yy <= y1; yy++ {
				if v := tmp.Pix[yy*tmp.Stride+x]; v > m {
					m = v
				}
			}
			dst.Pix[dstRow+x] = m
		}
	}
	return dst
}

// BoxBlurGray 对灰度图执行可分离均值模糊。
func BoxBlurGray(src *image.Gray, radius int) *image.Gray {
	if radius <= 0 {
		out := image.NewGray(src.Bounds())
		copy(out.Pix, src.Pix)
		return out
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	tmp := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		srcRow := src.PixOffset(b.Min.X, b.Min.Y+y)
		dstRow := y * tmp.Stride
		for x := 0; x < w; x++ {
			x0 := maxInt(0, x-radius)
			x1 := minInt(w-1, x+radius)
			sum := 0
			for xx := x0; xx <= x1; xx++ {
				sum += int(src.Pix[srcRow+xx])
			}
			tmp.Pix[dstRow+x] = uint8(sum / (x1 - x0 + 1))
		}
	}
	dst := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0 := maxInt(0, y-radius)
		y1 := minInt(h-1, y+radius)
		dstRow := y * dst.Stride
		count := y1 - y0 + 1
		for x := 0; x < w; x++ {
			sum := 0
			for yy := y0; yy <= y1; yy++ {
				sum += int(tmp.Pix[yy*tmp.Stride+x])
			}
			dst.Pix[dstRow+x] = uint8(sum / count)
		}
	}
	return dst
}

// EqualizeIllumination 消除手机拍摄试卷时的局部阴影与光照不均（等价于上游 core/mobile.py 增益图方案）。
// 返回新图像，不修改调用方传入的 src。
func EqualizeIllumination(src *image.RGBA) *image.RGBA {
	return equalizeIllumination(src, false)
}

// equalizeIllumination 在 inPlace 为 true 且 src 起点为 (0,0) 时就地写回，避免额外分配整幅 RGBA。
func equalizeIllumination(src *image.RGBA, inPlace bool) *image.RGBA {
	sb := src.Bounds()
	w, h := sb.Dx(), sb.Dy()
	if w <= 0 || h <= 0 {
		return image.NewRGBA(image.Rect(0, 0, w, h))
	}
	// 直接下采样得到小灰度图，跳过全分辨率灰度图与全分辨率背景图两份临时缓冲。
	small := downscaleGray(src, 80, 100)
	dilated := DilateGray(small, 2)
	bgSmall := BoxBlurGray(dilated, 4)
	bb := bgSmall.Bounds()
	xs := bilinearAxis(bb.Dx(), w)
	ys := bilinearAxis(bb.Dy(), h)

	var dst *image.RGBA
	if inPlace && sb.Min.X == 0 && sb.Min.Y == 0 {
		dst = src
	} else {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	for y := 0; y < h; y++ {
		ay := ys[y]
		bgRow0 := bgSmall.PixOffset(bb.Min.X, bb.Min.Y+ay.i0)
		bgRow1 := bgSmall.PixOffset(bb.Min.X, bb.Min.Y+ay.i1)
		srcRow := src.PixOffset(sb.Min.X, sb.Min.Y+y)
		dstRow := dst.PixOffset(dst.Rect.Min.X, dst.Rect.Min.Y+y)
		for x := 0; x < w; x++ {
			ax := xs[x]
			v00 := float64(bgSmall.Pix[bgRow0+ax.i0])
			v10 := float64(bgSmall.Pix[bgRow0+ax.i1])
			v01 := float64(bgSmall.Pix[bgRow1+ax.i0])
			v11 := float64(bgSmall.Pix[bgRow1+ax.i1])
			top := v00*(1-ax.f) + v10*ax.f
			bot := v01*(1-ax.f) + v11*ax.f
			light := float64(uint8(clampFloat(top*(1-ay.f)+bot*ay.f+0.5, 0, 255)))
			if light < 1 {
				light = 1
			}
			gain := 245.0 / light
			if gain < 1.0 {
				gain = 1.0
			} else if gain > 1.45 {
				gain = 1.45
			}
			si := srcRow + x*4
			di := dstRow + x*4
			dst.Pix[di+0] = uint8(clampFloat(float64(src.Pix[si+0])*gain+0.5, 0, 255))
			dst.Pix[di+1] = uint8(clampFloat(float64(src.Pix[si+1])*gain+0.5, 0, 255))
			dst.Pix[di+2] = uint8(clampFloat(float64(src.Pix[si+2])*gain+0.5, 0, 255))
			dst.Pix[di+3] = src.Pix[si+3]
		}
	}
	return dst
}

// DetectDocumentQuad 在暗色桌面背景上检测明亮纸张四角坐标 [TL, TR, BR, BL]。
// 若无法可靠匹配目标纸张长宽比或面积不足，返回 found=false。
func DetectDocumentQuad(src image.Image, paper domain.PaperSize) (quad [4]Point, found bool) {
	b := src.Bounds()
	origW, origH := b.Dx(), b.Dy()
	if origW < 20 || origH < 20 || paper.WidthMM <= 0 || paper.HeightMM <= 0 {
		return quad, false
	}

	targetW := 240
	if origW < targetW {
		targetW = origW
	}
	scale := float64(targetW) / float64(origW)
	targetH := maxInt(20, int(math.Round(float64(origH)*scale)))
	gray := downscaleGray(src, targetW, targetH)
	thr := OtsuThreshold(gray)

	// 若整图亮度分布极窄（纯白扫描件无桌面边界），跳过透视拉正。
	var minLum, maxLum uint8 = 255, 0
	for _, v := range gray.Pix {
		if v < minLum {
			minLum = v
		}
		if v > maxLum {
			maxLum = v
		}
	}
	if int(maxLum)-int(minLum) < 40 {
		return quad, false
	}

	var (
		brightCount int
		tl, tr      Point
		br, bl      Point
		minSum      = math.Inf(1)
		maxSum      = math.Inf(-1)
		minDiff     = math.Inf(1)
		maxDiff     = math.Inf(-1)
	)
	for y := 0; y < targetH; y++ {
		row := y * gray.Stride
		for x := 0; x < targetW; x++ {
			if gray.Pix[row+x] <= thr {
				continue
			}
			brightCount++
			fx, fy := float64(x), float64(y)
			sum := fx + fy
			diff := fx - fy
			if sum < minSum {
				minSum = sum
				tl = Point{X: fx, Y: fy}
			}
			if sum > maxSum {
				maxSum = sum
				br = Point{X: fx, Y: fy}
			}
			if diff > maxDiff {
				maxDiff = diff
				tr = Point{X: fx, Y: fy}
			}
			if diff < minDiff {
				minDiff = diff
				bl = Point{X: fx, Y: fy}
			}
		}
	}

	frameArea := float64(targetW * targetH)
	if float64(brightCount) < 0.30*frameArea || float64(brightCount) > 0.96*frameArea {
		return quad, false
	}
	smallQuad := [4]Point{tl, tr, br, bl}
	if QuadArea(smallQuad) < 0.38*frameArea {
		return quad, false
	}
	qw := (dist(tl, tr) + dist(bl, br)) / 2.0
	qh := (dist(tl, bl) + dist(tr, br)) / 2.0
	if qh < 1 || math.Abs(qw/qh-paper.WidthMM/paper.HeightMM) > 0.22 {
		return quad, false
	}

	invScale := 1.0 / scale
	for i := 0; i < 4; i++ {
		quad[i] = Point{
			X: clampFloat(smallQuad[i].X*invScale, 0, float64(origW-1)),
			Y: clampFloat(smallQuad[i].Y*invScale, 0, float64(origH-1)),
		}
	}
	return quad, true
}

// CorrectPhoto 自动检测纸张四角并执行透视拉正与光照均衡；未检出纸边时仅执行光照均衡。
func CorrectPhoto(src image.Image, paper domain.PaperSize, maxHeight int) (*image.RGBA, bool, error) {
	rgba, owned := rgbaForProcessing(src)
	if maxHeight <= 0 {
		maxHeight = 3200
	}
	warped := false
	if quad, ok := DetectDocumentQuad(rgba, paper); ok {
		h := int(math.Round((dist(quad[0], quad[3]) + dist(quad[1], quad[2])) / 2.0))
		if h > maxHeight {
			h = maxHeight
		}
		if h < 100 {
			h = 100
		}
		w := int(math.Round(float64(h) * paper.WidthMM / paper.HeightMM))
		out, err := WarpPerspective(rgba, quad, w, h)
		if err != nil {
			return nil, false, err
		}
		// WarpPerspective 返回新分配的图像，可直接就地做光照均衡。
		return equalizeIllumination(out, true), true, nil
	}
	// 仅当 rgba 是本次新建副本时才允许就地修改，避免污染调用方原图。
	return equalizeIllumination(rgba, owned), warped, nil
}

// InkEdgeRisk 描述题框裁图四边是否存在被截断的手写墨迹风险。
type InkEdgeRisk struct {
	Top    bool `json:"top"`
	Bottom bool `json:"bottom"`
	Left   bool `json:"left"`
	Right  bool `json:"right"`
}

// Any 返回任一边缘存在裁边风险。
func (r InkEdgeRisk) Any() bool {
	return r.Top || r.Bottom || r.Left || r.Right
}

// InkNearCropEdge 检测裁图四边薄条带内是否存在明显墨迹像素（避免漏看学生越界作答）。
func InkNearCropEdge(crop image.Image, marginPX int, darkThreshold uint8, minRatio float64) InkEdgeRisk {
	gray := ToGray(crop)
	b := gray.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return InkEdgeRisk{}
	}
	if marginPX <= 0 {
		marginPX = maxInt(2, minInt(6, minInt(w, h)/16))
	}
	if darkThreshold == 0 {
		darkThreshold = 150
	}
	if minRatio <= 0 {
		minRatio = 0.03
	}

	edgeDarkRatio := func(x0, y0, x1, y1 int) float64 {
		dark, total := 0, 0
		for y := y0; y < y1; y++ {
			row := gray.PixOffset(b.Min.X, b.Min.Y+y)
			for x := x0; x < x1; x++ {
				total++
				if gray.Pix[row+x] < darkThreshold {
					dark++
				}
			}
		}
		if total == 0 {
			return 0
		}
		return float64(dark) / float64(total)
	}

	my := minInt(marginPX, h)
	mx := minInt(marginPX, w)
	return InkEdgeRisk{
		Top:    edgeDarkRatio(0, 0, w, my) >= minRatio,
		Bottom: edgeDarkRatio(0, h-my, w, h) >= minRatio,
		Left:   edgeDarkRatio(0, 0, mx, h) >= minRatio,
		Right:  edgeDarkRatio(w-mx, 0, w, h) >= minRatio,
	}
}

// AlignTranslation 使用低分辨率绝对差最小化（SAD）估计扫描件相对空白底图的整数像素平移 (dx, dy)。
// 返回的 (dx, dy) 表示 scan(x+dx, y+dy) 最接近 template(x, y)。
func AlignTranslation(template, scan image.Image, maxShiftPX int) (dx, dy int) {
	if maxShiftPX <= 0 {
		maxShiftPX = 16
	}
	tSmall := downscaleGray(template, 160, 220)
	sSmall := downscaleGray(scan, 160, 220)
	b := tSmall.Bounds()
	w, h := b.Dx(), b.Dy()
	origW := template.Bounds().Dx()
	scaleBack := float64(origW) / float64(w)
	r := clampInt(int(math.Ceil(float64(maxShiftPX)/scaleBack)), 1, 20)

	bestScore := math.MaxInt64
	var bestX, bestY int
	for sy := -r; sy <= r; sy++ {
		for sx := -r; sx <= r; sx++ {
			var sad int64
			var count int64
			yStart := maxInt(0, -sy)
			yEnd := minInt(h, h-sy)
			xStart := maxInt(0, -sx)
			xEnd := minInt(w, w-sx)
			for y := yStart; y < yEnd; y += 2 {
				tr := y * tSmall.Stride
				sr := (y + sy) * sSmall.Stride
				for x := xStart; x < xEnd; x += 2 {
					diff := int(tSmall.Pix[tr+x]) - int(sSmall.Pix[sr+x+sx])
					if diff < 0 {
						diff = -diff
					}
					sad += int64(diff)
					count++
				}
			}
			if count > 0 {
				avg := (sad * 1000) / count
				if int64(bestScore) > avg {
					bestScore = int(avg)
					bestX, bestY = sx, sy
				}
			}
		}
	}
	return int(math.Round(float64(bestX) * scaleBack)), int(math.Round(float64(bestY) * scaleBack))
}
