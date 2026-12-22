package grading

import (
	"math"

	"github.com/wcz0/gradedesk/internal/domain"
)

// ValidNormBox 判断归一化坐标框是否合法（0..1 且宽/高为正）。
func ValidNormBox(b domain.NormBox) bool {
	for _, v := range b {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
			return false
		}
	}
	return b[2] > b[0] && b[3] > b[1]
}

// BoxCenter 返回归一化框中心点 (x, y)。
func BoxCenter(b domain.NormBox) (float64, float64) {
	return (b[0] + b[2]) / 2, (b[1] + b[3]) / 2
}

// BoxFraction 返回框 a 落在框 b 内的面积占比。
func BoxFraction(a, b domain.NormBox) float64 {
	if !ValidNormBox(a) || !ValidNormBox(b) {
		return 0
	}
	ix0 := max(a[0], b[0])
	iy0 := max(a[1], b[1])
	ix1 := min(a[2], b[2])
	iy1 := min(a[3], b[3])
	if ix1 <= ix0 || iy1 <= iy0 {
		return 0
	}
	inter := (ix1 - ix0) * (iy1 - iy0)
	area := (a[2] - a[0]) * (a[3] - a[1])
	if area <= 0 {
		return 0
	}
	return inter / area
}

// BoxesIntersect 判断两个归一化框是否相交。
func BoxesIntersect(a, b domain.NormBox) bool {
	if !ValidNormBox(a) || !ValidNormBox(b) {
		return false
	}
	return a[0] < b[2] && a[2] > b[0] && a[1] < b[3] && a[3] > b[1]
}

// questionAnchorBox 返回题目用于墨迹归属判定的基准框（优先题框 BBox，回退批注框 MarkBox）。
func questionAnchorBox(q domain.Question) (domain.NormBox, bool) {
	if q.BBox != nil && ValidNormBox(*q.BBox) {
		return *q.BBox, true
	}
	if q.MarkBox != nil && ValidNormBox(*q.MarkBox) {
		return *q.MarkBox, true
	}
	return domain.NormBox{}, false
}

// NeighborOwnsBox 对齐上游 core/ownership.py：判断候选作答/墨迹框是否实质归属于同页相邻题目。
func NeighborOwnsBox(candidate domain.NormBox, q domain.Question, peers []domain.Question, inkByID map[string]domain.NormBox) bool {
	if !ValidNormBox(candidate) {
		return false
	}
	ownSlot, hasOwnSlot := questionAnchorBox(q)
	ownInk, hasOwnInk := inkByID[q.ID]
	support := 0.0
	if hasOwnInk && ValidNormBox(ownInk) {
		support = BoxFraction(candidate, ownInk)
	}
	bx, by := BoxCenter(candidate)

	for _, p := range peers {
		if p.ID == q.ID || (q.Page > 0 && p.Page > 0 && p.Page != q.Page) {
			continue
		}
		otherInk, hasOtherInk := inkByID[p.ID]
		if hasOtherInk && ValidNormBox(otherInk) {
			if frac := BoxFraction(candidate, otherInk); frac > 0.42 && frac > support+0.17 {
				return true
			}
			if hasOwnInk && ValidNormBox(ownInk) {
				_, py := BoxCenter(otherInk)
				_, oy := BoxCenter(ownInk)
				if dyPeerOwn := math.Abs(py - oy); dyPeerOwn > 0.010 && dyPeerOwn < 0.07 {
					if bx >= otherInk[0]-0.012 && bx <= otherInk[2]+0.012 &&
						math.Abs(by-py)+0.004 < math.Abs(by-oy) && math.Abs(by-py) < 0.013 {
						return true
					}
				}
			}
		}
		peerSlot, hasPeerSlot := questionAnchorBox(p)
		if hasPeerSlot && hasOwnSlot && !BoxesIntersect(peerSlot, ownSlot) {
			if BoxFraction(candidate, peerSlot) > 0.52 && BoxFraction(candidate, ownSlot) < 0.20 {
				return true
			}
		}
	}
	return false
}

// ValidateReadingOwnership 检查单题模型返回的 AnswerBBox 是否误框了相邻题目的笔迹；
// 若命中邻题归属冲突则返回 (true, 原因说明)，由流水线强制转入待复核。
func ValidateReadingOwnership(q domain.Question, r ReadingItem, peers []domain.Question, inkByID map[string]domain.NormBox) (bool, string) {
	if r.AnswerBBox == nil || !ValidNormBox(*r.AnswerBBox) {
		return false, ""
	}
	if NeighborOwnsBox(*r.AnswerBBox, q, peers, inkByID) {
		return true, "检测到作答框疑似归属相邻题目，已转待复核"
	}
	return false, ""
}
