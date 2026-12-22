package vision

import (
	"image"
	"image/color"
	"math"

	"github.com/wcz0/gradedesk/internal/domain"
)

// DefaultHeaderPrivacyBoxes 返回常见的卷头顶部姓名/学号隐私遮挡区域（左上与顶部条带）。
func DefaultHeaderPrivacyBoxes() []domain.NormBox {
	return []domain.NormBox{
		{0.0, 0.0, 1.0, 0.075},
	}
}

// MaskHeaderPrivacy 对齐上游 core/privacy.py：
// 在向联网视觉模型发送试卷图像前，将指定归一化区域以不透明浅灰纯色遮挡，
// 不修改调用方传入的原图。
func MaskHeaderPrivacy(src image.Image, boxes []domain.NormBox) *image.RGBA {
	orig := ToRGBA(src)
	b := orig.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	copy(out.Pix, orig.Pix)
	if len(boxes) == 0 || w <= 0 || h <= 0 {
		return out
	}

	maskColor := color.RGBA{R: 226, G: 230, B: 235, A: 255}
	for _, box := range boxes {
		x0 := int(math.Floor(math.Max(0, math.Min(1, box[0])) * float64(w)))
		y0 := int(math.Floor(math.Max(0, math.Min(1, box[1])) * float64(h)))
		x1 := int(math.Ceil(math.Max(0, math.Min(1, box[2])) * float64(w)))
		y1 := int(math.Ceil(math.Max(0, math.Min(1, box[3])) * float64(h)))
		if x1 <= x0 || y1 <= y0 {
			continue
		}
		for y := y0; y < y1; y++ {
			off := y * out.Stride
			for x := x0; x < x1; x++ {
				i := off + x*4
				out.Pix[i] = maskColor.R
				out.Pix[i+1] = maskColor.G
				out.Pix[i+2] = maskColor.B
				out.Pix[i+3] = maskColor.A
			}
		}
	}
	return out
}
