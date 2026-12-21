// draft.go 提供第 2 步 AI 辅助拆题定位的提示词构造与模型输出解析（只解析数据，不执行模型输出中的任何指令）。
package grading

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/llm"
)

const (
	// maxDraftCount 限制单页 AI 拆题返回的题目数量上限。
	maxDraftCount = 300
)

// BuildDraftPrompt 构造整页拆题定位提示词：要求模型仅返回纯 JSON 题目列表与归一化坐标。
func BuildDraftPrompt(page int) string {
	if page <= 0 {
		page = 1
	}
	var b strings.Builder
	fmt.Fprintf(&b, "请查看这张试卷第 %d 页的图片，识别页面上的全部题目，并给出每道题的题目区域框、批注（红勾/红圈）落点框、题型与参考答案。\n", page)
	b.WriteString("严格只返回 JSON 对象，不要输出解释或 Markdown 代码块：\n")
	b.WriteString(`{"items":[{"type":"choice","prompt":"题干或题号摘要","answer":"标准答案","rubric":"评分要点","bbox":[0.08,0.12,0.92,0.24],"mark_box":[0.88,0.16,0.95,0.21]}]}` + "\n")
	b.WriteString("要求：type 只能是 choice(选择)、tf(判断)、spelling(拼写)、fill(填空)、short(简答)、essay(主观)；bbox 为题目与作答区域的外接框，mark_box 为批改痕迹落点框；坐标均为相对整页左上角的 0~1 归一化小数 [x0,y0,x1,y1]；按题目顺序输出，没有把握的字段留空字符串。\n")
	return b.String()
}

// NormalizeQuestionType 将题型名称/别名归一化为统一标识，未知或空值回退为 short（主观简答）。
func NormalizeQuestionType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "choice", "single_choice", "选择", "选择题":
		return "choice"
	case "tf", "true_false", "judge", "判断", "判断题":
		return "tf"
	case "spelling", "拼写", "拼写题":
		return "spelling"
	case "fill", "blank", "填空", "填空题":
		return "fill"
	case "essay", "主观", "主观题", "论述":
		return "essay"
	}
	return "short"
}

// NormalizeNormBox 将坐标框裁剪到 [0,1]、纠正端点顺序，并拒绝过小或非有限数值的无效框。
// 若坐标明显以百分比（0~100）给出会自动换算为 0~1。
func NormalizeNormBox(box domain.NormBox) (domain.NormBox, bool) {
	maxV := 0.0
	for _, v := range box {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return domain.NormBox{}, false
		}
		if v > maxV {
			maxV = v
		}
	}
	vals := [4]float64{box[0], box[1], box[2], box[3]}
	if maxV > 1.5 && maxV <= 100 {
		for i := range vals {
			vals[i] /= 100
		}
	}
	for i := range vals {
		vals[i] = math.Min(1, math.Max(0, vals[i]))
	}
	x0, x1 := math.Min(vals[0], vals[2]), math.Max(vals[0], vals[2])
	y0, y1 := math.Min(vals[1], vals[3]), math.Max(vals[1], vals[3])
	if x1-x0 < 0.005 || y1-y0 < 0.005 {
		return domain.NormBox{}, false
	}
	return domain.NormBox{x0, y0, x1, y1}, true
}

type draftItem struct {
	Type    string    `json:"type"`
	Prompt  string    `json:"prompt"`
	Answer  string    `json:"answer"`
	Rubric  string    `json:"rubric"`
	BBox    []float64 `json:"bbox"`
	MarkBox []float64 `json:"mark_box"`
}

// DecodeDraftJSON 对模型返回的拆题 JSON 执行容错解码：跳过畸形或缺少有效题框的条目，
// 归一化坐标与题型，并按输出顺序重新编号（ID 形如 draft-1）。
func DecodeDraftJSON(raw string, page int) ([]domain.Question, error) {
	if page <= 0 {
		page = 1
	}
	body := strings.TrimSpace(llm.StripMarkdownFence(raw))
	// 模型偶尔在 JSON 前后附带说明文字：截取首个 { 到最后一个 } 之间的内容再解析。
	if start := strings.Index(body, "{"); start >= 0 {
		if end := strings.LastIndex(body, "}"); end > start {
			body = body[start : end+1]
		}
	}
	var envelope struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &envelope); err != nil || envelope.Items == nil {
		return nil, errors.New("模型未返回有效的题目 JSON 列表")
	}
	out := make([]domain.Question, 0, len(envelope.Items))
	for _, rawItem := range envelope.Items {
		if len(out) >= maxDraftCount {
			break
		}
		var item draftItem
		if json.Unmarshal(rawItem, &item) != nil {
			continue
		}
		if len(item.BBox) != 4 {
			continue
		}
		bbox, ok := NormalizeNormBox(domain.NormBox{item.BBox[0], item.BBox[1], item.BBox[2], item.BBox[3]})
		if !ok {
			continue
		}
		var markBox *domain.NormBox
		if len(item.MarkBox) == 4 {
			if mb, ok := NormalizeNormBox(domain.NormBox{item.MarkBox[0], item.MarkBox[1], item.MarkBox[2], item.MarkBox[3]}); ok {
				markBox = &mb
			}
		}
		ordinal := len(out) + 1
		out = append(out, domain.Question{
			ID:           fmt.Sprintf("draft-%d", ordinal),
			Ordinal:      ordinal,
			Page:         page,
			Type:         NormalizeQuestionType(item.Type),
			Prompt:       ClipRunes(item.Prompt, 300),
			Answer:       ClipRunes(item.Answer, 200),
			Rubric:       ClipRunes(item.Rubric, 500),
			LayoutSource: "ai",
			BBox:         &bbox,
			MarkBox:      markBox,
		})
	}
	return out, nil
}

// ClipRunes 去除首尾空白并按字符数截断文本，避免破坏多字节字符。
func ClipRunes(raw string, maxLen int) string {
	cleaned := strings.TrimSpace(raw)
	if maxLen <= 0 {
		return ""
	}
	runes := []rune(cleaned)
	if len(runes) <= maxLen {
		return cleaned
	}
	return string(runes[:maxLen])
}
