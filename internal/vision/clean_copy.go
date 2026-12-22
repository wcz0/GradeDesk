package vision

import (
	"errors"
	"image"
	"sort"
)

// BuildCleanCopy 对齐上游 core/clean_copy.py：
// 当缺少空白原卷时，对多份已对齐的同版学生扫描页逐像素取高亮中位/分位值（默认 75% 分位），
// 自动消除各份试卷上不同的手写笔迹并保留印刷文字与边框。
func BuildCleanCopy(pages []image.Image) (*image.RGBA, error) {
	if len(pages) < 2 {
		return nil, errors.New("合成空白底图至少需要 2 份同版扫描页")
	}
	first, _ := rgbaForProcessing(pages[0])
	b := first.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("底图尺寸无效")
	}
	rgbas := make([]*image.RGBA, len(pages))
	rgbas[0] = first
	for i := 1; i < len(pages); i++ {
		im, _ := rgbaForProcessing(pages[i])
		if im.Bounds().Dx() != w || im.Bounds().Dy() != h {
			return nil, errors.New("所有用于合成底图的扫描页尺寸必须一致")
		}
		rgbas[i] = im
	}

	n := len(rgbas)
	// 取偏亮的分位索引（>=3 份取 75% 分位，2 份取更亮像素）以剔除深色手写笔迹。
	pickIdx := (n*3 - 1) / 4
	if pickIdx >= n {
		pickIdx = n - 1
	}

	out := image.NewRGBA(image.Rect(0, 0, w, h))
	type lumSample struct {
		lum int
		idx int
	}
	samples := make([]lumSample, n)
	for y := 0; y < h; y++ {
		dstRow := y * out.Stride
		for x := 0; x < w; x++ {
			for i := 0; i < n; i++ {
				src := rgbas[i]
				off := y*src.Stride + x*4
				r := int(src.Pix[off])
				g := int(src.Pix[off+1])
				bl := int(src.Pix[off+2])
				samples[i] = lumSample{lum: r*299 + g*587 + bl*114, idx: i}
			}
			sort.Slice(samples, func(i, j int) bool { return samples[i].lum < samples[j].lum })
			chosen := rgbas[samples[pickIdx].idx]
			coff := y*chosen.Stride + x*4
			doff := dstRow + x*4
			out.Pix[doff] = chosen.Pix[coff]
			out.Pix[doff+1] = chosen.Pix[coff+1]
			out.Pix[doff+2] = chosen.Pix[coff+2]
			out.Pix[doff+3] = 255
		}
	}
	return out, nil
}
