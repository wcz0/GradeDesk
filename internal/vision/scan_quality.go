package vision

import (
	"image"
	"math"

	"github.com/wcz0/gradedesk/internal/domain"
)

// ScanQualityReport 描述单页扫描件的尺寸一致性、清晰度与曝光质量评估。
type ScanQualityReport struct {
	OK           bool     `json:"ok"`
	Width        int      `json:"width"`
	Height       int      `json:"height"`
	AspectRatio  float64  `json:"aspect_ratio"`
	Sharpness    float64  `json:"sharpness"`
	MeanLuma     float64  `json:"mean_luma"`
	Issues       []string `json:"issues,omitempty"`
	ShouldReject bool     `json:"should_reject,omitempty"`
}

// CheckScanQuality 对齐上游 core/scan_size.py 与 core/scan_quality.py：
// 检查扫描尺寸过小、宽高比偏离目标纸型（如误选 A3/A4 或严重裁边）、曝光过暗/过亮与模糊风险。
func CheckScanQuality(img image.Image, paper domain.PaperSize) ScanQualityReport {
	if img == nil {
		return ScanQualityReport{Issues: []string{"图像为空"}, ShouldReject: true}
	}
	rgba, _ := rgbaForProcessing(img)
	b := rgba.Bounds()
	w, h := b.Dx(), b.Dy()
	rep := ScanQualityReport{Width: w, Height: h}
	if w <= 0 || h <= 0 {
		rep.Issues = []string{"图像尺寸无效"}
		rep.ShouldReject = true
		return rep
	}
	if w < 400 || h < 400 {
		rep.Issues = append(rep.Issues, "扫描分辨率过低（长宽低于 400 px），请提高扫描 DPI 后重试")
		rep.ShouldReject = true
	}

	ratio := float64(w) / float64(h)
	rep.AspectRatio = ratio
	if paper.WidthMM > 0 && paper.HeightMM > 0 {
		want := paper.WidthMM / paper.HeightMM
		// 允许横竖放倒（比较两种方向中更接近的比例）。
		diff := math.Min(math.Abs(ratio-want)/want, math.Abs(ratio-1/want)/(1/want))
		if diff > 0.16 {
			rep.Issues = append(rep.Issues, "扫描宽高比与所选纸型差异过大，请检查是否裁边或选错纸型")
			rep.ShouldReject = true
		}
	}

	// 下采样采样计算亮度均值与拉普拉斯方差（避免整图分配）。
	stepX := maxInt(1, w/160)
	stepY := maxInt(1, h/160)
	var sumLuma, count float64
	lumaAt := func(x, y int) float64 {
		i := y*rgba.Stride + x*4
		return 0.299*float64(rgba.Pix[i]) + 0.587*float64(rgba.Pix[i+1]) + 0.114*float64(rgba.Pix[i+2])
	}
	var lapSum, lapSq, lapCount float64
	for y := stepY; y < h-stepY; y += stepY {
		for x := stepX; x < w-stepX; x += stepX {
			c := lumaAt(x, y)
			sumLuma += c
			count++
			lap := lumaAt(x-stepX, y) + lumaAt(x+stepX, y) + lumaAt(x, y-stepY) + lumaAt(x, y+stepY) - 4*c
			lapSum += lap
			lapSq += lap * lap
			lapCount++
		}
	}
	if count > 0 {
		rep.MeanLuma = sumLuma / count
		if rep.MeanLuma < 85 {
			rep.Issues = append(rep.Issues, "画面偏暗，可能影响识别准确率")
		} else if rep.MeanLuma > 252 {
			rep.Issues = append(rep.Issues, "画面过亮或接近全白，请检查扫描仪盖板或进纸方向")
		}
	}
	if lapCount > 0 {
		meanLap := lapSum / lapCount
		rep.Sharpness = math.Max(0, lapSq/lapCount-meanLap*meanLap)
		if rep.Sharpness < 45 {
			rep.Issues = append(rep.Issues, "画面对比度或清晰度偏低，建议核对对焦与分辨率")
		}
	}
	rep.OK = len(rep.Issues) == 0 && !rep.ShouldReject
	return rep
}
