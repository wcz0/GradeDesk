package grading

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/llm"
)

// TFStrokeAssessment 描述 T/F 判断题的易混笔画风险评估。
type TFStrokeAssessment struct {
	Risk          bool   `json:"risk"`
	Reason        string `json:"reason,omitempty"`
	NarrowStroke  bool   `json:"narrow_stroke,omitempty"`
	NearUpperTail bool   `json:"near_upper_tail,omitempty"`
}

// AssessTFRisk 对齐上游 core/tf_reader.py：
// 1. 宽高比过窄（inkW < 0.35 * inkH）时极易把细长 T/F 或竖线误读；
// 2. 顶部贴近上一题底边且水平重叠时容易把上行尾笔误当成 T 的横画。
func AssessTFRisk(q domain.Question, r ReadingItem, imgW, imgH int, upperNeighborBox *domain.NormBox) TFStrokeAssessment {
	var res TFStrokeAssessment
	if !IsTFQuestion(q) {
		return res
	}
	if r.AnswerBBox != nil && ValidNormBox(*r.AnswerBBox) && imgW > 0 && imgH > 0 {
		b := *r.AnswerBBox
		bw := (b[2] - b[0]) * float64(imgW)
		bh := (b[3] - b[1]) * float64(imgH)
		if bh > 0 && bw < 0.35*bh {
			res.NarrowStroke = true
			res.Risk = true
			res.Reason = "T/F 笔迹过窄，存在短横漏读或竖线误判风险"
		}
	}
	if upperNeighborBox != nil && ValidNormBox(*upperNeighborBox) {
		target, ok := questionAnchorBox(q)
		if ok {
			ub := *upperNeighborBox
			xOverlap := math.Min(target[2], ub[2]) - math.Max(target[0], ub[0])
			rowH := target[3] - target[1]
			topGap := target[1] - ub[3]
			if xOverlap > 0 && topGap >= -0.015 && topGap < max(0.012, 0.35*rowH) {
				res.NearUpperTail = true
				res.Risk = true
				if res.Reason == "" {
					res.Reason = "紧邻上一题底边，需核验是否混入上行尾笔"
				} else {
					res.Reason += "；且紧邻上一题底边"
				}
			}
		}
	}
	return res
}

// BuildTFCheckPrompt 构造 T/F 独立复读/仲裁提示词。
func BuildTFCheckPrompt(q domain.Question, arbitration bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "唯一目标题 ID：%q（题号 %d）。只读本题作答框内及紧邻框线的笔画。\n", q.ID, q.Ordinal)
	if arbitration {
		b.WriteString("这是独立仲裁。严格依据笔画判断，不猜测；若包含两个未划掉字母须标 uncertain。\n")
	} else {
		b.WriteString("独立复读。排除上行尾笔，仔细检查短横是否确实连接到本题竖线以区分 T/F。\n")
	}
	b.WriteString(`只输出 JSON 对象：{"items":[{"id":"题ID","letter":"T|F|uncertain"}]}`)
	return b.String()
}

// ParseTFReading 严格解析 T/F 专项复读响应，仅接受 T / F / uncertain。
func ParseTFReading(raw, questionID string) (string, bool) {
	body := llm.StripMarkdownFence(raw)
	var envelope struct {
		Items []struct {
			ID     string `json:"id"`
			Letter string `json:"letter"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &envelope); err != nil || len(envelope.Items) != 1 {
		return "", false
	}
	item := envelope.Items[0]
	if item.ID != questionID {
		return "", false
	}
	switch item.Letter {
	case "T", "F", "uncertain":
		return item.Letter, true
	default:
		return "", false
	}
}
