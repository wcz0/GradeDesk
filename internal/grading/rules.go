package grading

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/llm"
)

// NormalizeChoice 从识别文本中提取单个选择题字母（A-F）；若包含多个不同字母或无法确定则返回空串。
func NormalizeChoice(raw string) string {
	cleaned := strings.ToUpper(strings.TrimSpace(raw))
	var found rune
	for _, r := range cleaned {
		switch r {
		case ' ', '\t', '\n', '\r', '(', ')', '（', '）', '.', '、', ',', '，', ':', '：':
			continue
		}
		if r >= 'A' && r <= 'F' {
			if found != 0 && found != r {
				return "" // 多字母（疑似多选或划改），交人工复核
			}
			found = r
			continue
		}
		return ""
	}
	if found == 0 {
		return ""
	}
	return string(found)
}

// NormalizeTF 归一化判断题常见写法（T/F/√/×/对/错等）。
func NormalizeTF(raw string) string {
	cleaned := strings.ToUpper(strings.TrimSpace(raw))
	cleaned = strings.Trim(cleaned, "()（）.、,，:： ")
	switch cleaned {
	case "T", "TRUE", "Y", "YES", "√", "✓", "✔", "对", "正确", "是":
		return "T"
	case "F", "FALSE", "N", "NO", "×", "✕", "✗", "✘", "X", "错", "错误", "否":
		return "F"
	default:
		return ""
	}
}

// NormalizeText 对填空/短答文本执行空白折叠与全角转半角基础归一化。
func NormalizeText(raw string) string {
	var b strings.Builder
	lastSpace := true
	for _, r := range strings.TrimSpace(raw) {
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		} else if r == 0x3000 {
			r = ' '
		}
		if unicode.IsSpace(r) {
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		b.WriteRune(unicode.ToLower(r))
		lastSpace = false
	}
	return strings.TrimSpace(b.String())
}

// EvaluateLocal 使用本地确定性规则判读单题。
// 返回 (verdict, needsReview, reason)；若无法本地高置信度判定，needsReview=true。
func EvaluateLocal(q domain.Question, r ReadingItem) (Verdict, bool, string) {
	if r.RequestFailed {
		return VerdictNeedsReview, true, "模型请求失败"
	}
	if r.IsBlank {
		return VerdictBlank, false, ""
	}
	if r.Uncertain {
		if spec, ok := ParseSpellingSpec(q); ok {
			return EvaluateSpellingLocal(q, r, spec)
		}
		return VerdictNeedsReview, true, "识别结果不确定"
	}
	if r.RevisionState != "" && r.RevisionState != "none" {
		return VerdictNeedsReview, true, "检测到划改或重写痕迹"
	}

	expected := strings.TrimSpace(q.Answer)
	if expected == "" {
		return VerdictNeedsReview, true, "缺少标准答案"
	}

	switch strings.ToLower(strings.TrimSpace(q.Type)) {
	case "choice", "single_choice":
		return EvaluateChoiceLocal(q, r)

	case "tf", "true_false":
		want := NormalizeTF(expected)
		got := NormalizeTF(r.Transcription)
		if want == "" || got == "" {
			return VerdictNeedsReview, true, "判断符号不明确"
		}
		if got == want {
			return VerdictCorrect, false, ""
		}
		return VerdictIncorrect, false, ""

	case "spelling", "fill", "blank":
		if spec, ok := ParseSpellingSpec(q); ok {
			return EvaluateSpellingLocal(q, r, spec)
		}
		want := NormalizeText(expected)
		got := NormalizeText(r.Transcription)
		if got == "" {
			return VerdictNeedsReview, true, "转录为空"
		}
		if got == want {
			return VerdictCorrect, false, ""
		}
		// 若模型明确给出了判分结果则优先参考，否则保守标记待复核或错题。
		if r.Verdict == VerdictPartial {
			return VerdictPartial, true, "部分正确"
		}
		if r.Verdict == VerdictIncorrect {
			return VerdictIncorrect, false, ""
		}
		return VerdictIncorrect, true, "拼写/填空与标准答案不符，请确认等价表达"

	default:
		if IsTFQuestion(q) {
			want := NormalizeTF(expected)
			got := NormalizeTF(r.Transcription)
			if want == "" || got == "" {
				return VerdictNeedsReview, true, "判断符号不明确"
			}
			if got == want {
				return VerdictCorrect, false, ""
			}
			return VerdictIncorrect, false, ""
		}
		if ChoiceKey(q) != "" {
			return EvaluateChoiceLocal(q, r)
		}
		if spec, ok := ParseSpellingSpec(q); ok {
			return EvaluateSpellingLocal(q, r, spec)
		}
		if r.Verdict == VerdictCorrect || r.Verdict == VerdictIncorrect || r.Verdict == VerdictPartial {
			return r.Verdict, r.Verdict == VerdictPartial, r.Reason
		}
		return VerdictNeedsReview, true, "主观题需模型或教师确认"
	}
}

// DecodeGroupJSON 对模型返回的题组 JSON 执行局部容错解码。
// 单条畸形或重复 ID 不会抹掉同组内其他有效题目（继承上游 core/pipeline.py 关键不变量）。
func DecodeGroupJSON(raw string, expectedIDs []string, gradingMode bool) (valid map[string]ReadingItem, failedIDs []string, err error) {
	body := llm.StripMarkdownFence(raw)
	var envelope struct {
		Items []json.RawMessage `json:"items"`
	}
	if unmarshalErr := json.Unmarshal([]byte(body), &envelope); unmarshalErr != nil || envelope.Items == nil {
		return nil, append([]string(nil), expectedIDs...), errors.New("模型未返回有效的题目列表")
	}

	buckets := make(map[string][]json.RawMessage, len(expectedIDs))
	wantSet := make(map[string]bool, len(expectedIDs))
	for _, id := range expectedIDs {
		wantSet[id] = true
	}

	for _, itemRaw := range envelope.Items {
		var meta struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(itemRaw, &meta) != nil || !wantSet[meta.ID] {
			continue
		}
		buckets[meta.ID] = append(buckets[meta.ID], itemRaw)
	}

	valid = make(map[string]ReadingItem, len(expectedIDs))
	for _, id := range expectedIDs {
		rows := buckets[id]
		if len(rows) != 1 {
			failedIDs = append(failedIDs, id)
			continue
		}
		var item ReadingItem
		if json.Unmarshal(rows[0], &item) != nil {
			failedIDs = append(failedIDs, id)
			continue
		}
		// 严格检查关键字段类型，防止缺失 transcription/uncertain 的半成品进入缓存。
		if !gradingMode {
			var probe map[string]json.RawMessage
			if json.Unmarshal(rows[0], &probe) != nil {
				failedIDs = append(failedIDs, id)
				continue
			}
			tRaw, hasT := probe["transcription"]
			uRaw, hasU := probe["uncertain"]
			var tStr string
			var uBool bool
			if !hasT || !hasU || json.Unmarshal(tRaw, &tStr) != nil || json.Unmarshal(uRaw, &uBool) != nil {
				failedIDs = append(failedIDs, id)
				continue
			}
		}
		valid[id] = item
	}
	return valid, failedIDs, nil
}
