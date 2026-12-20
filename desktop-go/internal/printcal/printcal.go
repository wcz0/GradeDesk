// Package printcal 实现物理打印套印校准（与扫描配准严格解耦）。
// 支持 4 参数（上下平移与纵向缩放/斜率）和 6 参数（叠加横向缩放与歪斜）逆向变换，单位均为毫米。
package printcal

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/wcz0/gradedesk/desktop-go/internal/domain"
)

const TopInsetMM = 35.0

// InsetMM 返回校准靶点距上下纸边的内缩距离。
func InsetMM(heightMM float64) float64 {
	if heightMM >= 110 {
		return TopInsetMM
	}
	return heightMM / 4.0
}

// MarginMM 返回校准圆点距左右纸边的距离。
func MarginMM(widthMM float64) float64 {
	if widthMM >= 110 {
		return 22.0
	}
	return widthMM * 0.18
}

// RulerMM 返回校准测试纸横纵直尺刻度长度（毫米）。
func RulerMM(paper domain.PaperSize) int {
	minSide := math.Min(paper.WidthMM, paper.HeightMM)
	v := int(minSide * 0.60)
	if v > 100 {
		return 100
	}
	return v
}

// Point 表示平面毫米坐标。
type Point struct {
	X float64
	Y float64
}

// Targets 返回五点校准测试纸的理论圆点坐标（含左上角方向防呆双圆点）。
func Targets(paper domain.PaperSize) [5]Point {
	w, h := paper.WidthMM, paper.HeightMM
	x0 := MarginMM(w)
	top := InsetMM(h)
	return [5]Point{
		{X: x0, Y: top},
		{X: w - x0, Y: top},
		{X: x0, Y: h - top},
		{X: w - x0, Y: h - top},
		{X: x0 + 19, Y: top},
	}
}

// OutputCalibration 校验 4 参数校准偏移 [topX, topY, bottomX, bottomY]。
func OutputCalibration(topX, topY, bottomX, bottomY float64, paper domain.PaperSize) ([]float64, error) {
	shifts := []float64{topX, topY, bottomX, bottomY}
	for _, v := range shifts {
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 25 {
			return nil, errors.New("每项请输入 −25 到 25 毫米之间的数字")
		}
	}
	if paper.HeightMM < 70 {
		return nil, errors.New("纸张高度至少 70 mm")
	}
	span := paper.HeightMM - 2*InsetMM(paper.HeightMM)
	if math.Abs(shifts[3]-shifts[1]) > 0.15*span {
		return nil, errors.New("上下误差相差过大，请先检查纸型和缩放")
	}
	return shifts, nil
}

// ValidateProfile 校验 4 参数或 6 参数校准配置文件。
func ValidateProfile(values []float64, paper domain.PaperSize) ([]float64, error) {
	if len(values) != 4 && len(values) != 6 {
		return nil, errors.New("校准参数必须为 4 项或 6 项")
	}
	shifts, err := OutputCalibration(values[0], values[1], values[2], values[3], paper)
	if err != nil {
		return nil, err
	}
	if len(values) == 4 {
		return shifts, nil
	}
	for _, v := range values[4:] {
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 0.025 {
			return nil, errors.New("横向缩放或歪斜超限，请检查纸型和扫描裁边")
		}
	}
	return append(shifts, values[4], values[5]), nil
}

// CommandPoint 计算打印机输出指令坐标（对测量到的打印机响应做逆变换）。
// x, y 与 shifts 单位均为毫米。
func CommandPoint(x, y float64, paper domain.PaperSize, shifts []float64) Point {
	if len(shifts) != 4 && len(shifts) != 6 {
		return Point{X: x, Y: y}
	}
	dx0, dy0, dx1, dy1 := shifts[0], shifts[1], shifts[2], shifts[3]
	top := InsetMM(paper.HeightMM)
	span := paper.HeightMM - 2*top
	if len(shifts) == 6 {
		a, c := shifts[4], shifts[5]
		b := (dx1 - dx0) / span
		d := 1 + (dy1-dy0)/span
		u := x - paper.WidthMM/2 - dx0
		v := y - top - dy0
		det := (1+a)*d - b*c
		if det == 0 {
			return Point{X: x, Y: y}
		}
		return Point{
			X: paper.WidthMM/2 + (u*d-v*b)/det,
			Y: top + ((1+a)*v-c*u)/det,
		}
	}
	sentY := (y - dy0 + top*(dy1-dy0)/span) / (1 + (dy1-dy0)/span)
	sentX := x - dx0 - (sentY-top)*(dx1-dx0)/span
	return Point{X: sentX, Y: sentY}
}

// SelectSheets 解析类似 "1,3-5"（兼容中文逗号与短横线）的原纸编号选择表达式。
func SelectSheets(available []int, expr string) ([]int, error) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		out := make([]int, len(available))
		copy(out, available)
		return out, nil
	}
	if len(available) == 0 {
		return nil, errors.New("当前没有可选的原纸编号")
	}
	present := make(map[int]bool, len(available))
	maxNum := available[0]
	for _, n := range available {
		present[n] = true
		if n > maxNum {
			maxNum = n
		}
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(trimmed, "，", ","), "–", "-")
	chosen := map[int]bool{}
	for _, part := range strings.Split(normalized, ",") {
		bounds := strings.Split(strings.TrimSpace(part), "-")
		if len(bounds) > 2 {
			return nil, errors.New("请填写原纸编号，例如 1,3-5")
		}
		nums := make([]int, len(bounds))
		for i, raw := range bounds {
			s := strings.TrimSpace(raw)
			if s == "" || len(s) > 6 {
				return nil, errors.New("请填写原纸编号，例如 1,3-5")
			}
			for _, ch := range s {
				if ch < '0' || ch > '9' {
					return nil, errors.New("请填写原纸编号，例如 1,3-5")
				}
			}
			v, err := strconv.Atoi(s)
			if err != nil {
				return nil, fmt.Errorf("请填写原纸编号，例如 1,3-5")
			}
			nums[i] = v
		}
		a := nums[0]
		b := nums[len(nums)-1]
		if a < 1 || a > b || b > maxNum {
			return nil, errors.New("编号超出范围或顺序有误")
		}
		for n := a; n <= b; n++ {
			if !present[n] {
				return nil, errors.New("范围包含已排除的原纸，请分段选择")
			}
			chosen[n] = true
		}
	}
	out := make([]int, 0, len(chosen))
	for _, n := range available {
		if chosen[n] {
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out, nil
}
