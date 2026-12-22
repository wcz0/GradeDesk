package printcal

import (
	"errors"
	"math"

	"github.com/wcz0/gradedesk/internal/domain"
)

// BatchReframe 描述本批原卷相对于标准纸面的独立缩印与平移匹配参数
// （对齐上游 core/print_reframe.py，与设备通用五点校准完全解耦）。
type BatchReframe struct {
	ScaleX    float64 `json:"scale_x"`
	ScaleY    float64 `json:"scale_y"`
	OffsetXMM float64 `json:"offset_x_mm"`
	OffsetYMM float64 `json:"offset_y_mm"`
}

// DefaultBatchReframe 返回无缩放、无偏移的默认匹配参数。
func DefaultBatchReframe() BatchReframe {
	return BatchReframe{ScaleX: 1, ScaleY: 1}
}

// ValidateBatchReframe 校验本批原卷缩印参数（防止异常缩放导致落点飞出纸张）。
func ValidateBatchReframe(r BatchReframe) (BatchReframe, error) {
	if r.ScaleX == 0 {
		r.ScaleX = 1
	}
	if r.ScaleY == 0 {
		r.ScaleY = 1
	}
	if math.IsNaN(r.ScaleX) || math.IsInf(r.ScaleX, 0) || r.ScaleX < 0.7 || r.ScaleX > 1.3 {
		return BatchReframe{}, errors.New("横向缩印比例需在 0.70 到 1.30 之间")
	}
	if math.IsNaN(r.ScaleY) || math.IsInf(r.ScaleY, 0) || r.ScaleY < 0.7 || r.ScaleY > 1.3 {
		return BatchReframe{}, errors.New("纵向缩印比例需在 0.70 到 1.30 之间")
	}
	if math.IsNaN(r.OffsetXMM) || math.IsInf(r.OffsetXMM, 0) || math.Abs(r.OffsetXMM) > 50 {
		return BatchReframe{}, errors.New("横向平移需在 -50 到 50 毫米之间")
	}
	if math.IsNaN(r.OffsetYMM) || math.IsInf(r.OffsetYMM, 0) || math.Abs(r.OffsetYMM) > 50 {
		return BatchReframe{}, errors.New("纵向平移需在 -50 到 50 毫米之间")
	}
	return r, nil
}

// ApplyBatchReframe 以纸面中心为原点对逻辑批注点应用本批缩印匹配（独立于设备校准）。
func ApplyBatchReframe(xMM, yMM float64, paper domain.PaperSize, r BatchReframe) (float64, float64) {
	sx, sy := r.ScaleX, r.ScaleY
	if sx == 0 {
		sx = 1
	}
	if sy == 0 {
		sy = 1
	}
	cx := paper.WidthMM / 2.0
	cy := paper.HeightMM / 2.0
	return cx + (xMM-cx)*sx + r.OffsetXMM, cy + (yMM-cy)*sy + r.OffsetYMM
}

// EstimateBatchReframe 根据模板与本批原卷两个对应印刷锚点的归一化位置估算独立缩印与平移。
func EstimateBatchReframe(refA, refB, scanA, scanB [2]float64, paper domain.PaperSize) (BatchReframe, error) {
	dxRef := (refB[0] - refA[0]) * paper.WidthMM
	dyRef := (refB[1] - refA[1]) * paper.HeightMM
	dxScan := (scanB[0] - scanA[0]) * paper.WidthMM
	dyScan := (scanB[1] - scanA[1]) * paper.HeightMM
	if math.Abs(dxRef) < 10 || math.Abs(dyRef) < 10 {
		return BatchReframe{}, errors.New("对应锚点间距过近，无法稳定估算缩印比例")
	}
	sx := dxScan / dxRef
	sy := dyScan / dyRef
	cx, cy := paper.WidthMM/2.0, paper.HeightMM/2.0
	axRef, ayRef := refA[0]*paper.WidthMM, refA[1]*paper.HeightMM
	axScan, ayScan := scanA[0]*paper.WidthMM, scanA[1]*paper.HeightMM
	r := BatchReframe{
		ScaleX:    sx,
		ScaleY:    sy,
		OffsetXMM: axScan - (cx + (axRef-cx)*sx),
		OffsetYMM: ayScan - (cy + (ayRef-cy)*sy),
	}
	return ValidateBatchReframe(r)
}
