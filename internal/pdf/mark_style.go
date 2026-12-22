package pdf

import "math"

// MarkStyle 控制套印红勾/红圈线宽、缩放倍率、未作答圈题号与题号位置微调
// （对齐上游 core/mark_settings.py / core/check_style.py / core/number_adjust.py）。
type MarkStyle struct {
	CheckScale             float64 `json:"check_scale"`
	LineWidthMM            float64 `json:"line_width_mm"`
	CircleUnansweredNumber bool    `json:"circle_unanswered_number"`
	NumberOffsetXMM        float64 `json:"number_offset_x_mm"`
	NumberOffsetYMM        float64 `json:"number_offset_y_mm"`
}

// DefaultMarkStyle 返回清晰醒目的默认批注样式。
func DefaultMarkStyle() MarkStyle {
	return MarkStyle{
		CheckScale:             1.0,
		LineWidthMM:            0.48,
		CircleUnansweredNumber: true,
	}
}

// NormalizeMarkStyle 将样式参数钳制到安全物理范围内（防止异常缩放或偏移）。
func NormalizeMarkStyle(s MarkStyle) MarkStyle {
	if math.IsNaN(s.CheckScale) || math.IsInf(s.CheckScale, 0) || s.CheckScale <= 0 {
		s.CheckScale = 1.0
	}
	s.CheckScale = math.Max(0.5, math.Min(2.0, s.CheckScale))

	if math.IsNaN(s.LineWidthMM) || math.IsInf(s.LineWidthMM, 0) || s.LineWidthMM <= 0 {
		s.LineWidthMM = 0.48
	}
	s.LineWidthMM = math.Max(0.2, math.Min(1.5, s.LineWidthMM))

	if math.IsNaN(s.NumberOffsetXMM) || math.IsInf(s.NumberOffsetXMM, 0) {
		s.NumberOffsetXMM = 0
	}
	if math.IsNaN(s.NumberOffsetYMM) || math.IsInf(s.NumberOffsetYMM, 0) {
		s.NumberOffsetYMM = 0
	}
	s.NumberOffsetXMM = math.Max(-15, math.Min(15, s.NumberOffsetXMM))
	s.NumberOffsetYMM = math.Max(-15, math.Min(15, s.NumberOffsetYMM))
	return s
}

// ApplyMarkStyle 将自定义样式与偏移应用到单页红笔批注绘制。
func ApplyMarkStyle(pg *PageBuilder, verdict string, cx, cy, sizeMM float64, style MarkStyle) {
	st := NormalizeMarkStyle(style)
	sz := sizeMM * st.CheckScale
	switch verdict {
	case "correct":
		pg.Checkmark(cx, cy, sz, ColorRed)
	case "incorrect":
		pg.Cross(cx, cy, sz, ColorRed)
	case "blank":
		if st.CircleUnansweredNumber {
			pg.Circle(cx+st.NumberOffsetXMM, cy+st.NumberOffsetYMM, sz*0.55, st.LineWidthMM, &ColorRed, nil)
		}
	case "partial":
		pg.Checkmark(cx-sz*0.18, cy, sz*0.85, ColorRed)
		pg.Line(cx+sz*0.1, cy+sz*0.35, cx+sz*0.55, cy+sz*0.35, st.LineWidthMM, ColorRed)
	}
}
