package grading

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/llm"
)

const tfRewriteRule = "本题仅有 T/F。重点检查框内旧字是否有明确删除线或涂抹取消。明确取消时即使原字辨不认也要标 crossed_out；不能仅因字迹难辨、被圈住或线条重叠就认定已取消。两处都可能仍有效时保留 ambiguous。"

var (
	reOverwriteCue = regexp.MustCompile(`(?i)叠写|原地涂改|overwritten`)
	reSentenceCue  = regexp.MustCompile(`[A-Za-z]{3,}`)
)

// RevisionExpertResponse 描述划改二次复读专家的结构化输出（对齐上游 core/revision_agent.py）。
type RevisionExpertResponse struct {
	InsideStatus  string          `json:"inside_status"`  // clean | crossed_out | blank | ambiguous
	InsideLetter  string          `json:"inside_letter"`  // "" | single uppercase letter
	OutsideStatus string          `json:"outside_status"` // clean | crossed_out | blank | ambiguous
	OutsideLetter string          `json:"outside_letter"`
	FinalChoice   string          `json:"final_choice"`
	FinalSource   string          `json:"final_source"` // inside | outside | uncertain
	Confidence    string          `json:"confidence"`   // high | medium | low
	Reason        string          `json:"reason"`
	FinalBBox     *domain.NormBox `json:"final_bbox,omitempty"`
}

func validRevisionPartState(s string) bool {
	switch s {
	case "clean", "crossed_out", "blank", "ambiguous":
		return true
	}
	return false
}

// ParseRevisionExpertResponse 严格校验划改复读输出及跨字段一致性。
func ParseRevisionExpertResponse(raw string) (RevisionExpertResponse, error) {
	body := llm.StripMarkdownFence(raw)
	var resp RevisionExpertResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		return RevisionExpertResponse{}, errors.New("改写专家返回格式错误")
	}
	if !validRevisionPartState(resp.InsideStatus) || !validRevisionPartState(resp.OutsideStatus) {
		return RevisionExpertResponse{}, errors.New("改写专家状态字段无效")
	}
	if resp.FinalSource != "inside" && resp.FinalSource != "outside" && resp.FinalSource != "uncertain" {
		return RevisionExpertResponse{}, errors.New("改写专家 final_source 无效")
	}
	if resp.Confidence != "high" && resp.Confidence != "medium" && resp.Confidence != "low" {
		return RevisionExpertResponse{}, errors.New("改写专家 confidence 无效")
	}
	if resp.InsideStatus != "clean" && resp.InsideLetter != "" {
		return RevisionExpertResponse{}, errors.New("非 clean 框内侧不可填写字母")
	}
	if resp.OutsideStatus != "clean" && resp.OutsideLetter != "" {
		return RevisionExpertResponse{}, errors.New("非 clean 框外侧不可填写字母")
	}
	if resp.InsideLetter != "" {
		l := SingleLetter(resp.InsideLetter)
		if l == "" {
			return RevisionExpertResponse{}, errors.New("inside_letter 必须是单个字母")
		}
		resp.InsideLetter = l
	}
	if resp.OutsideLetter != "" {
		l := SingleLetter(resp.OutsideLetter)
		if l == "" {
			return RevisionExpertResponse{}, errors.New("outside_letter 必须是单个字母")
		}
		resp.OutsideLetter = l
	}
	if resp.FinalChoice != "" {
		l := SingleLetter(resp.FinalChoice)
		if l == "" {
			return RevisionExpertResponse{}, errors.New("final_choice 必须是单个字母")
		}
		resp.FinalChoice = l
	}
	if resp.FinalBBox != nil && !ValidNormBox(*resp.FinalBBox) {
		return RevisionExpertResponse{}, errors.New("final_bbox 坐标无效")
	}

	// 跨字段一致性校验。
	if resp.InsideStatus == "ambiguous" || resp.OutsideStatus == "ambiguous" {
		if resp.FinalSource != "uncertain" || resp.FinalChoice != "" || resp.Confidence == "high" {
			return RevisionExpertResponse{}, errors.New("任一侧存在歧义时必须标为 uncertain 且不得为 high 置信度")
		}
		return resp, nil
	}
	if resp.InsideStatus == "clean" && resp.OutsideStatus == "clean" {
		if resp.InsideLetter != "" && resp.OutsideLetter != "" && resp.InsideLetter != resp.OutsideLetter {
			if resp.FinalSource != "uncertain" || resp.FinalChoice != "" || resp.Confidence == "high" {
				return RevisionExpertResponse{}, errors.New("框内外均未划掉且字母不同，必须保留 uncertain")
			}
			return resp, nil
		}
		if resp.FinalSource == "outside" && resp.FinalBBox == nil {
			return RevisionExpertResponse{}, errors.New("采纳框外字母时必须提供 final_bbox")
		}
	}
	if resp.FinalSource == "outside" && (resp.OutsideStatus != "clean" || resp.FinalChoice != resp.OutsideLetter || resp.FinalBBox == nil) {
		return RevisionExpertResponse{}, errors.New("final_source=outside 与框外状态或 bbox 不一致")
	}
	if resp.FinalSource == "inside" && (resp.InsideStatus != "clean" || resp.FinalChoice != resp.InsideLetter) {
		return RevisionExpertResponse{}, errors.New("final_source=inside 与框内状态不一致")
	}
	if resp.FinalSource == "uncertain" && (resp.FinalChoice != "" || resp.Confidence == "high") {
		return RevisionExpertResponse{}, errors.New("final_source=uncertain 时不可给出 final_choice 或 high 置信度")
	}
	return resp, nil
}

// BuildRevisionExpertPrompt 构造划改二次复读专家提示词。
func BuildRevisionExpertPrompt(q domain.Question, isTF bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "目标题 ID：%q（题号 %d）。请按结构区分被划掉的旧字与最后保留的手写选项。\n", q.ID, q.Ordinal)
	if isTF {
		b.WriteString(tfRewriteRule + "\n")
	}
	b.WriteString(`只输出 JSON 对象：{"inside_status":"clean|crossed_out|blank|ambiguous","inside_letter":"","outside_status":"clean|crossed_out|blank|ambiguous","outside_letter":"","final_choice":"","final_source":"inside|outside|uncertain","confidence":"high|medium|low","reason":"","final_bbox":null}`)
	return b.String()
}

// SelectRevisionExpertTargets 返回需要提交划改二次复读专家的单选/判断题目 ID。
func SelectRevisionExpertTargets(questions []domain.Question, results []QuestionResult) []string {
	qByID := make(map[string]domain.Question, len(questions))
	for _, q := range questions {
		qByID[q.ID] = q
	}
	var out []string
	for _, r := range results {
		q, ok := qByID[r.QuestionID]
		if !ok || ChoiceKey(q) == "" || HasTeacherDecision(r) {
			continue
		}
		if r.RevisionExpert == "resolved" || r.RevisionExpert == "ambiguous" || r.GlyphExpert != "" {
			continue
		}
		rev := r.Primary.RevisionState
		hasOther := r.Primary.OtherChoiceBox != nil && ValidNormBox(*r.Primary.OtherChoiceBox)
		hasFinal := r.Primary.FinalAnswerBBox != nil && ValidNormBox(*r.Primary.FinalAnswerBBox)
		if hasOther || ((rev == "replaced" || rev == "ambiguous") && (!hasFinal || r.NeedsReview || r.Verdict == VerdictNeedsReview)) {
			out = append(out, q.ID)
		}
	}
	return out
}

// ReadingHoldsAmbiguity 对齐上游 core/glyph_rescue_agent.py：
// 若存在原地涂改、叠写或两次明确读出不同合法字母，必须保留歧义，不得被宽视野重试覆盖。
func ReadingHoldsAmbiguity(reads ...ReadingItem) bool {
	letters := make(map[string]bool)
	for _, r := range reads {
		if r.RevisionState == "in_place" || reOverwriteCue.MatchString(r.Reason) {
			return true
		}
		if r.RevisionState == "ambiguous" && strings.TrimSpace(r.Transcription) == "" && r.OtherChoiceBox == nil {
			return true
		}
		if !r.Uncertain {
			if l := SingleLetter(r.Transcription); l != "" {
				letters[l] = true
			}
		}
	}
	return len(letters) > 1
}

// GlyphRescuePlan 规划大字/混写/重复字母救援专家目标（repeat | mixed | wide）。
func GlyphRescuePlan(questions []domain.Question, results []QuestionResult) map[string]string {
	qByID := make(map[string]domain.Question, len(questions))
	for _, q := range questions {
		qByID[q.ID] = q
	}
	plan := make(map[string]string)
	for _, r := range results {
		q, ok := qByID[r.QuestionID]
		if !ok || ChoiceKey(q) == "" || HasTeacherDecision(r) || (!r.NeedsReview && r.Verdict != VerdictNeedsReview) {
			continue
		}
		if r.GlyphExpert == "resolved" || r.GlyphExpert == "ambiguous" || r.RevisionExpert == "ambiguous" {
			continue
		}
		reads := []ReadingItem{r.Primary}
		if r.DualReview != nil {
			reads = append(reads, r.DualReview.Secondary)
		}
		if ReadingHoldsAmbiguity(reads...) {
			continue
		}
		hasOther := r.Primary.OtherChoiceBox != nil && ValidNormBox(*r.Primary.OtherChoiceBox)
		if hasOther {
			continue
		}
		clean := strings.TrimSpace(r.Primary.Transcription)
		if len(clean) == 2 && clean[0] == clean[1] && SingleLetter(clean[:1]) != "" {
			plan[q.ID] = "repeat"
		} else if reSentenceCue.MatchString(clean) || (r.DualReview != nil && reSentenceCue.MatchString(r.DualReview.Secondary.Transcription)) {
			plan[q.ID] = "mixed"
		} else if r.Primary.RevisionState == "replaced" && SingleLetter(clean) != "" && r.DualReview != nil && strings.TrimSpace(r.DualReview.Secondary.Transcription) == "" {
			plan[q.ID] = "wide"
		}
	}
	return plan
}

// ApplyRevisionExpertResult 将经过校验的划改二次复读结论应用到单题结果（绝不覆盖教师人工改判）。
func ApplyRevisionExpertResult(q domain.Question, r *QuestionResult, resp RevisionExpertResponse) bool {
	if r == nil || HasTeacherDecision(*r) {
		return false
	}
	if resp.FinalSource == "uncertain" || resp.FinalChoice == "" || resp.Confidence == "low" {
		r.RevisionExpert = "ambiguous"
		r.NeedsReview = true
		r.Verdict = VerdictNeedsReview
		if resp.Reason != "" {
			r.ReviewReason = resp.Reason
		} else {
			r.ReviewReason = "改写复读仍无法确认唯一保留答案"
		}
		return true
	}
	want := NormalizeChoice(q.Answer)
	if want == "" {
		want = NormalizeTF(q.Answer)
	}
	got := NormalizeChoice(resp.FinalChoice)
	if got == "" {
		got = NormalizeTF(resp.FinalChoice)
	}
	if want == "" || got == "" {
		r.RevisionExpert = "ambiguous"
		r.NeedsReview = true
		r.Verdict = VerdictNeedsReview
		r.ReviewReason = "改写复读字母无法与标准答案比对"
		return true
	}
	r.RevisionExpert = "resolved"
	r.Transcription = got
	if resp.FinalBBox != nil {
		b := *resp.FinalBBox
		r.Primary.FinalAnswerBBox = &b
	}
	if got == want {
		r.Verdict = VerdictCorrect
	} else {
		r.Verdict = VerdictIncorrect
	}
	r.NeedsReview = false
	r.ReviewReason = resp.Reason
	return true
}
