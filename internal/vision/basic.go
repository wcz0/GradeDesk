// Package vision 提供纯 Go（零 OpenCV / 零 CGO）的试卷图像几何预处理与墨迹风险检测。
package vision

import (
	"image"
	"image/color"
	"math"

	"github.com/wcz0/gradedesk/internal/domain"
)

// ToRGBA 将任意 image.Image 拷贝/转换为连续内存的 *image.RGBA（起点归一化为 0,0）。
func ToRGBA(src image.Image) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if r, ok := src.(*image.RGBA); ok && b.Min.X == 0 && b.Min.Y == 0 {
		copy(dst.Pix, r.Pix)
		return dst
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(x, y, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// ToGray 将图像转换为标准 Rec.601 灰度图。
func ToGray(src image.Image) *image.Gray {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		row := y * dst.Stride
		for x := 0; x < w; x++ {
			r, g, bl, _ := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			// RGBA() 返回 [0, 65535]
			lum := (299*r + 587*g + 114*bl) / 1000
			dst.Pix[row+x] = uint8(lum >> 8)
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
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			dst.Set(x-x0, y-y0, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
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
	var dst *image.RGBA
	switch k {
	case 1:
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(h-1-y, x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
	case 2:
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(w-1-x, h-1-y, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
	case 3:
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(y, w-1-x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
	}
	return dst
}

// ResizeBilinear 使用双线性插值缩放 RGBA 图像。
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
		for x := 0; x < dstW; x++ {
			sx := (float64(x)+0.5)*float64(sw)/float64(dstW) - 0.5
			dst.SetRGBA(x, y, sampleBilinearRGBA(src, sx, sy))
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
