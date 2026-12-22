// Package vision 提供纯 Go（零 OpenCV / 零 CGO）的试卷图像几何预处理与墨迹风险检测。
package vision

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"github.com/wcz0/gradedesk/internal/domain"
)

// ToRGBA 将任意 image.Image 拷贝/转换为连续内存的 *image.RGBA（起点归一化为 0,0）。
func ToRGBA(src image.Image) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if w == 0 || h == 0 {
		return dst
	}
	if r, ok := src.(*image.RGBA); ok {
		rowBytes := w * 4
		for y := 0; y < h; y++ {
			srcOff := r.PixOffset(b.Min.X, b.Min.Y+y)
			copy(dst.Pix[y*dst.Stride:y*dst.Stride+rowBytes], r.Pix[srcOff:srcOff+rowBytes])
		}
		return dst
	}
	// 借助 image/draw 的快速路径处理常见图像类型（YCbCr/NRGBA 等）。
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

// rgbaForProcessing 在调用方仅读取原图且原图已是连续、零起点的 *image.RGBA 时直接复用，避免整图复制。
func rgbaForProcessing(src image.Image) (*image.RGBA, bool) {
	if r, ok := src.(*image.RGBA); ok {
		b := r.Bounds()
		if b.Min.X == 0 && b.Min.Y == 0 && r.Stride == b.Dx()*4 {
			return r, false
		}
	}
	return ToRGBA(src), true
}

// ToGray 将图像转换为标准 Rec.601 灰度图。
func ToGray(src image.Image) *image.Gray {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewGray(image.Rect(0, 0, w, h))
	if w == 0 || h == 0 {
		return dst
	}
	switch s := src.(type) {
	case *image.Gray:
		for y := 0; y < h; y++ {
			srcOff := s.PixOffset(b.Min.X, b.Min.Y+y)
			copy(dst.Pix[y*dst.Stride:y*dst.Stride+w], s.Pix[srcOff:srcOff+w])
		}
	case *image.RGBA:
		for y := 0; y < h; y++ {
			dstRow := y * dst.Stride
			srcOff := s.PixOffset(b.Min.X, b.Min.Y+y)
			for x := 0; x < w; x++ {
				i := srcOff + x*4
				dst.Pix[dstRow+x] = luma8(s.Pix[i], s.Pix[i+1], s.Pix[i+2])
			}
		}
	default:
		for y := 0; y < h; y++ {
			row := y * dst.Stride
			for x := 0; x < w; x++ {
				r, g, bl, _ := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
				dst.Pix[row+x] = luma16(r, g, bl)
			}
		}
	}
	return dst
}

func luma16(r, g, b uint32) uint8 {
	// RGBA() 返回 [0, 65535]（预乘 Alpha）
	lum := (299*r + 587*g + 114*b) / 1000
	return uint8(lum >> 8)
}

func luma8(r, g, b uint8) uint8 {
	return luma16(uint32(r)*0x101, uint32(g)*0x101, uint32(b)*0x101)
}

// lumaAt 读取指定像素的 Rec.601 灰度值，避免为小图缩放生成全尺寸中间灰度图。
func lumaAt(src image.Image, b image.Rectangle, x, y int) uint8 {
	switch s := src.(type) {
	case *image.RGBA:
		i := s.PixOffset(b.Min.X+x, b.Min.Y+y)
		return luma8(s.Pix[i], s.Pix[i+1], s.Pix[i+2])
	case *image.Gray:
		return s.Pix[s.PixOffset(b.Min.X+x, b.Min.Y+y)]
	default:
		r, g, bl, _ := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
		return luma16(r, g, bl)
	}
}

type axisSample struct {
	i0, i1 int
	f      float64
}

// bilinearAxis 预计算目标轴每个像素对应的源坐标与权重。
func bilinearAxis(srcN, dstN int) []axisSample {
	out := make([]axisSample, dstN)
	if srcN <= 0 || dstN <= 0 {
		return out
	}
	last := float64(srcN - 1)
	for i := 0; i < dstN; i++ {
		s := clampFloat((float64(i)+0.5)*float64(srcN)/float64(dstN)-0.5, 0, last)
		i0 := clampInt(int(math.Floor(s)), 0, srcN-1)
		i1 := minInt(srcN-1, i0+1)
		out[i] = axisSample{i0: i0, i1: i1, f: s - float64(i0)}
	}
	return out
}

// downscaleGray 直接对源图像做双线性采样并计算 Rec.601 灰度，避免先生成全尺寸灰度图。
func downscaleGray(src image.Image, dstW, dstH int) *image.Gray {
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dst := image.NewGray(image.Rect(0, 0, dstW, dstH))
	if sw <= 0 || sh <= 0 {
		return dst
	}
	xs := bilinearAxis(sw, dstW)
	ys := bilinearAxis(sh, dstH)
	for y := 0; y < dstH; y++ {
		ay := ys[y]
		row := y * dst.Stride
		for x := 0; x < dstW; x++ {
			ax := xs[x]
			v00 := float64(lumaAt(src, b, ax.i0, ay.i0))
			v10 := float64(lumaAt(src, b, ax.i1, ay.i0))
			v01 := float64(lumaAt(src, b, ax.i0, ay.i1))
			v11 := float64(lumaAt(src, b, ax.i1, ay.i1))
			top := v00*(1-ax.f) + v10*ax.f
			bot := v01*(1-ax.f) + v11*ax.f
			dst.Pix[row+x] = uint8(clampFloat(top*(1-ay.f)+bot*ay.f+0.5, 0, 255))
		}
	}
	return dst
}

// OtsuThreshold 使用大津法计算灰度图最佳二值化阈值。
func OtsuThreshold(gray *image.Gray) uint8 {
	b := gray.Bounds()
	w, h := b.Dx(), b.Dy()
	total := w * h
	if total == 0 {
		return 128
	}
	var hist [256]int
	for y := 0; y < h; y++ {
		row := gray.PixOffset(b.Min.X, b.Min.Y+y)
		for x := 0; x < w; x++ {
			hist[gray.Pix[row+x]]++
		}
	}
	var sumAll float64
	for i := 0; i < 256; i++ {
		sumAll += float64(i * hist[i])
	}
	var sumB float64
	var wB int
	var maxVar float64
	var threshold uint8 = 128
	for t := 0; t < 256; t++ {
		wB += hist[t]
		if wB == 0 {
			continue
		}
		wF := total - wB
		if wF == 0 {
			break
		}
		sumB += float64(t * hist[t])
		mB := sumB / float64(wB)
		mF := (sumAll - sumB) / float64(wF)
		between := float64(wB) * float64(wF) * (mB - mF) * (mB - mF)
		if between > maxVar {
			maxVar = between
			threshold = uint8(t)
		}
	}
	return threshold
}

// ValidBox 检查归一化坐标框是否合法且具有正面积。
func ValidBox(box domain.NormBox) bool {
	x0, y0, x1, y1 := box[0], box[1], box[2], box[3]
	for _, v := range box {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return x0 >= 0 && y0 >= 0 && x1 <= 1 && y1 <= 1 && x1 > x0 && y1 > y0
}

// PadBox 按归一化边距扩展坐标框并裁剪到 [0, 1]。
func PadBox(box domain.NormBox, padX, padY float64) domain.NormBox {
	return domain.NormBox{
		clamp01(box[0] - padX),
		clamp01(box[1] - padY),
		clamp01(box[2] + padX),
		clamp01(box[3] + padY),
	}
}

// CropNormBox 按归一化坐标框裁剪图像。
func CropNormBox(src image.Image, box domain.NormBox) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	x0 := clampInt(int(math.Floor(box[0]*float64(w))), 0, w)
	y0 := clampInt(int(math.Floor(box[1]*float64(h))), 0, h)
	x1 := clampInt(int(math.Ceil(box[2]*float64(w))), x0+1, w)
	y1 := clampInt(int(math.Ceil(box[3]*float64(h))), y0+1, h)
	if x1 <= x0 {
		x1 = minInt(w, x0+1)
	}
	if y1 <= y0 {
		y1 = minInt(h, y0+1)
	}
	dst := image.NewRGBA(image.Rect(0, 0, x1-x0, y1-y0))
	draw.Draw(dst, dst.Bounds(), src, image.Pt(b.Min.X+x0, b.Min.Y+y0), draw.Src)
	return dst
}

// Rotate90CW 按顺时针旋转 90° 的次数（支持任意整数，内部取模 4）。
func Rotate90CW(src image.Image, steps int) *image.RGBA {
	k := ((steps % 4) + 4) % 4
	if k == 0 {
		return ToRGBA(src)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	srcRGBA, _ := rgbaForProcessing(src)
	var dst *image.RGBA
	switch k {
	case 1:
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			sRow := y * srcRGBA.Stride
			dx := h - 1 - y
			for x := 0; x < w; x++ {
				si := sRow + x*4
				di := x*dst.Stride + dx*4
				dst.Pix[di] = srcRGBA.Pix[si]
				dst.Pix[di+1] = srcRGBA.Pix[si+1]
				dst.Pix[di+2] = srcRGBA.Pix[si+2]
				dst.Pix[di+3] = srcRGBA.Pix[si+3]
			}
		}
	case 2:
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			sRow := y * srcRGBA.Stride
			dRow := (h - 1 - y) * dst.Stride
			for x := 0; x < w; x++ {
				si := sRow + x*4
				di := dRow + (w-1-x)*4
				dst.Pix[di] = srcRGBA.Pix[si]
				dst.Pix[di+1] = srcRGBA.Pix[si+1]
				dst.Pix[di+2] = srcRGBA.Pix[si+2]
				dst.Pix[di+3] = srcRGBA.Pix[si+3]
			}
		}
	case 3:
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			sRow := y * srcRGBA.Stride
			for x := 0; x < w; x++ {
				si := sRow + x*4
				di := (w-1-x)*dst.Stride + y*4
				dst.Pix[di] = srcRGBA.Pix[si]
				dst.Pix[di+1] = srcRGBA.Pix[si+1]
				dst.Pix[di+2] = srcRGBA.Pix[si+2]
				dst.Pix[di+3] = srcRGBA.Pix[si+3]
			}
		}
	}
	return dst
}

// ResizeBilinear 使用双线性插值缩放 RGBA 图像（热路径直访 dst.Pix）。
func ResizeBilinear(src *image.RGBA, dstW, dstH int) *image.RGBA {
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		sy := (float64(y)+0.5)*float64(sh)/float64(dstH) - 0.5
		dRow := y * dst.Stride
		for x := 0; x < dstW; x++ {
			sx := (float64(x)+0.5)*float64(sw)/float64(dstW) - 0.5
			c := sampleBilinearRGBA(src, sx, sy)
			di := dRow + x*4
			dst.Pix[di] = c.R
			dst.Pix[di+1] = c.G
			dst.Pix[di+2] = c.B
			dst.Pix[di+3] = c.A
		}
	}
	return dst
}

// ResizeBilinearGray 使用双线性插值缩放灰度图像。
func ResizeBilinearGray(src *image.Gray, dstW, dstH int) *image.Gray {
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewGray(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		sy := clampFloat((float64(y)+0.5)*float64(sh)/float64(dstH)-0.5, 0, float64(sh-1))
		y0 := int(math.Floor(sy))
		y1 := minInt(sh-1, y0+1)
		fy := sy - float64(y0)
		for x := 0; x < dstW; x++ {
			sx := clampFloat((float64(x)+0.5)*float64(sw)/float64(dstW)-0.5, 0, float64(sw-1))
			x0 := int(math.Floor(sx))
			x1 := minInt(sw-1, x0+1)
			fx := sx - float64(x0)

			v00 := float64(src.GrayAt(sb.Min.X+x0, sb.Min.Y+y0).Y)
			v10 := float64(src.GrayAt(sb.Min.X+x1, sb.Min.Y+y0).Y)
			v01 := float64(src.GrayAt(sb.Min.X+x0, sb.Min.Y+y1).Y)
			v11 := float64(src.GrayAt(sb.Min.X+x1, sb.Min.Y+y1).Y)
			top := v00*(1-fx) + v10*fx
			bot := v01*(1-fx) + v11*fx
			dst.Pix[y*dst.Stride+x] = uint8(clampFloat(top*(1-fy)+bot*fy+0.5, 0, 255))
		}
	}
	return dst
}

func sampleBilinearRGBA(src *image.RGBA, sx, sy float64) color.RGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	sx = clampFloat(sx, 0, float64(sw-1))
	sy = clampFloat(sy, 0, float64(sh-1))
	x0 := int(math.Floor(sx))
	y0 := int(math.Floor(sy))
	x1 := minInt(sw-1, x0+1)
	y1 := minInt(sh-1, y0+1)
	fx := sx - float64(x0)
	fy := sy - float64(y0)

	i00 := src.PixOffset(sb.Min.X+x0, sb.Min.Y+y0)
	i10 := src.PixOffset(sb.Min.X+x1, sb.Min.Y+y0)
	i01 := src.PixOffset(sb.Min.X+x0, sb.Min.Y+y1)
	i11 := src.PixOffset(sb.Min.X+x1, sb.Min.Y+y1)

	interp := func(ch int) uint8 {
		v00 := float64(src.Pix[i00+ch])
		v10 := float64(src.Pix[i10+ch])
		v01 := float64(src.Pix[i01+ch])
		v11 := float64(src.Pix[i11+ch])
		top := v00*(1-fx) + v10*fx
		bot := v01*(1-fx) + v11*fx
		return uint8(clampFloat(top*(1-fy)+bot*fy+0.5, 0, 255))
	}
	return color.RGBA{R: interp(0), G: interp(1), B: interp(2), A: interp(3)}
}

func clamp01(v float64) float64 {
	return clampFloat(v, 0, 1)
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
