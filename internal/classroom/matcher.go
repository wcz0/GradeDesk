// Package classroom 提供纯 Go 的班级名单模糊配对与成绩/学情 UTF-8 CSV 导出。
package classroom

import (
	"sort"
	"strings"
	"unicode"

	"github.com/wcz0/gradedesk/internal/domain"
)

// MatchStatus 描述卷头识别文本与班级名单的匹配确定度。
type MatchStatus string

const (
	MatchExact     MatchStatus = "exact"
	MatchFuzzy     MatchStatus = "fuzzy"
	MatchAmbiguous MatchStatus = "ambiguous"
	MatchNone      MatchStatus = "none"
)

// MatchResult 返回最佳候选学生及歧义标记（歧义时不自动锁定，交教师确认）。
type MatchResult struct {
	Status     MatchStatus      `json:"status"`
	Student    *domain.Student  `json:"student,omitempty"`
	Score      float64          `json:"score"`
	Reason     string           `json:"reason,omitempty"`
	Candidates []domain.Student `json:"candidates,omitempty"`
}

func normalizeToken(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// MatchRoster 根据卷头 OCR/大模型识别文本匹配班级名单中的学生。
// 优先级：精确学号 > 精确姓名 > 单字容错模糊匹配；若出现并列最高分则标记 ambiguous。
func MatchRoster(students []domain.Student, headerText string) MatchResult {
	norm := normalizeToken(headerText)
	if norm == "" || len(students) == 0 {
		return MatchResult{Status: MatchNone}
	}

	type scored struct {
		student domain.Student
		score   float64
		status  MatchStatus
		reason  string
	}
	var hits []scored

	for _, s := range students {
		num := normalizeToken(s.Number)
		name := normalizeToken(s.Name)

		var (
			best   float64
			status = MatchNone
			reason string
		)
		// 精确学号匹配
		if num != "" && containsExactNumber(headerText, num) {
			best = 1.0
			status = MatchExact
			reason = "学号精确匹配"
		}
		// 精确姓名包含匹配
		if name != "" && strings.Contains(norm, name) {
			score := 0.96
			if len([]rune(name)) >= 3 {
				score = 0.98
			}
			if score > best {
				best = score
				status = MatchExact
				reason = "姓名精确匹配"
			} else if best == 1.0 {
				reason = "学号与姓名双重匹配"
			}
		}
		// 单字编辑距离模糊匹配（仅对 >=2 字姓名启用，防止误配单字）
		if best == 0 && len([]rune(name)) >= 2 {
			if dist := minSubstringDistance([]rune(name), []rune(norm)); dist == 1 {
				best = 0.72
				status = MatchFuzzy
				reason = "姓名近似匹配（1 字差异），请核对"
			}
		}
		if best > 0 {
			hits = append(hits, scored{student: s, score: best, status: status, reason: reason})
		}
	}

	if len(hits) == 0 {
		return MatchResult{Status: MatchNone}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		return hits[i].score > hits[j].score
	})

	top := hits[0]
	var tied []domain.Student
	for _, h := range hits {
		if h.score == top.score {
			tied = append(tied, h.student)
		}
	}
	if len(tied) > 1 {
		return MatchResult{
			Status:     MatchAmbiguous,
			Score:      top.score,
			Reason:     "存在多位同分候选学生，请人工确认",
			Candidates: tied,
		}
	}
	chosen := top.student
	return MatchResult{
		Status:     top.status,
		Student:    &chosen,
		Score:      top.score,
		Reason:     top.reason,
		Candidates: []domain.Student{chosen},
	}
}

// containsExactNumber 确保数字学号不会误命中更长数字的子串（如 "01" 不误配 "101"）。
func containsExactNumber(raw, targetNum string) bool {
	if targetNum == "" {
		return false
	}
	var cur strings.Builder
	flush := func() bool {
		if cur.Len() > 0 {
			matched := strings.EqualFold(cur.String(), targetNum)
			cur.Reset()
			return matched
		}
		return false
	}
	for _, r := range raw {
		if r >= 0xFF10 && r <= 0xFF19 {
			r -= 0xFEE0
		}
		if unicode.IsDigit(r) {
			cur.WriteRune(r)
			continue
		}
		if flush() {
			return true
		}
	}
	return flush()
}

func minSubstringDistance(needle, haystack []rune) int {
	n, m := len(needle), len(haystack)
	if n == 0 || m == 0 {
		return n + m
	}
	best := n
	for start := 0; start+n <= m; start++ {
		d := levenshtein(needle, haystack[start:start+n])
		if d < best {
			best = d
			if best == 0 {
				return 0
			}
		}
	}
	return best
}

func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := cur[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			cur[j] = m
		}
		prev = cur
	}
	return prev[len(b)]
}
