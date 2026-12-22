package grading

import "github.com/wcz0/gradedesk/internal/domain"

// 局部重批范围标识。
const (
	RegradeScopePaper = "paper"
	RegradeScopeBatch = "batch"
)

// HasTeacherDecision 判断单题是否存在教师人工改判记录（当前生效或已撤销可恢复）。
// 局部重批必须跳过这些题目，保留教师确认结果。
func HasTeacherDecision(r QuestionResult) bool {
	return r.TeacherActive || r.Original != nil || ValidVerdict(r.TeacherVerdict)
}

// IsObjectiveQuestion 判断题目是否可由本地确定性规则直接重算（无需再次请求模型）。
func IsObjectiveQuestion(q domain.Question) bool {
	switch NormalizeQuestionType(q.Type) {
	case "choice", "tf", "spelling", "fill":
		return true
	}
	return false
}

// StaleAutoQuestionIDs 返回标准答案/评分要点版本已变化、且尚无教师人工改判的自动判分题目 ID。
// 返回顺序与 results 一致，便于稳定生成改动记录。
func StaleAutoQuestionIDs(questions []domain.Question, results []QuestionResult) []string {
	byID := make(map[string]domain.Question, len(questions))
	for _, q := range questions {
		byID[q.ID] = q
	}
	out := make([]string, 0)
	seen := make(map[string]bool, len(results))
	for _, r := range results {
		q, ok := byID[r.QuestionID]
		if !ok || seen[r.QuestionID] || HasTeacherDecision(r) || r.GradedRevision == q.Revision {
			continue
		}
		seen[r.QuestionID] = true
		out = append(out, q.ID)
	}
	return out
}

// PreservedTeacherStaleCount 统计因答案/评分要点变化而陈旧、但因教师人工改判而保留不自动重批的题目数。
func PreservedTeacherStaleCount(questions []domain.Question, results []QuestionResult) int {
	byID := make(map[string]domain.Question, len(questions))
	for _, q := range questions {
		byID[q.ID] = q
	}
	count := 0
	seen := make(map[string]bool, len(results))
	for _, r := range results {
		q, ok := byID[r.QuestionID]
		if !ok || seen[r.QuestionID] || !HasTeacherDecision(r) || r.GradedRevision == q.Revision {
			continue
		}
		seen[r.QuestionID] = true
		count++
	}
	return count
}

// readingForRegrade 复用已缓存的初判读法；旧数据缺少 Primary 时用结果中的转录与结论兜底。
func readingForRegrade(q domain.Question, r QuestionResult) ReadingItem {
	reading := r.Primary
	if reading.ID == "" && reading.Transcription == "" && !reading.Uncertain && !reading.IsBlank &&
		reading.RevisionState == "" && !ValidVerdict(reading.Verdict) && reading.Reason == "" &&
		!reading.RequestFailed && reading.AnswerBBox == nil {
		reading = ReadingItem{ID: q.ID, Transcription: r.Transcription, Verdict: r.Verdict}
	}
	if reading.ID == "" {
		reading.ID = q.ID
	}
	return reading
}

func dualHasSecond(dual *DualReviewRecord) bool {
	if dual == nil {
		return false
	}
	s := dual.Secondary
	return s.ID != "" || s.Transcription != "" || s.Uncertain || s.IsBlank || s.RequestFailed || ValidVerdict(s.Verdict)
}

// RegradeQuestionLocally 用当前标准答案/评分要点重算单道客观题（复用缓存读法，不重新调用模型）。
// 存在教师人工改判或题目为主观题时保持不变并返回 false；成功重算后同步 GradedRevision。
func RegradeQuestionLocally(q domain.Question, r *QuestionResult) bool {
	if r == nil || HasTeacherDecision(*r) || !IsObjectiveQuestion(q) {
		return false
	}
	primary := readingForRegrade(q, *r)
	var verdict Verdict
	needsReview := false
	reason := ""
	if r.DualReview != nil {
		dual := Arbitrate(q, primary, r.DualReview.Secondary, dualHasSecond(r.DualReview))
		r.DualReview = &dual
		verdict = dual.FinalVerdict
		needsReview = dual.FinalVerdict == VerdictNeedsReview
		reason = dual.Note
	} else {
		verdict, needsReview, reason = EvaluateLocal(q, primary)
	}
	if r.CropEdgeRisk {
		needsReview = true
		if reason == "" {
			reason = "题框边缘检测到疑似越界墨迹"
		}
	}
	r.Verdict = verdict
	r.NeedsReview = needsReview
	r.ReviewReason = reason
	r.GradedRevision = q.Revision
	return true
}

// MergeRegradeResults 将局部重批得到的 fresh 结果合并回原结果：只替换 target 中的题目，
// 未涉及题目与教师人工改判结果保持原样，并维持原结果顺序。
func MergeRegradeResults(existing, fresh []QuestionResult, target map[string]bool) []QuestionResult {
	freshByID := make(map[string]QuestionResult, len(fresh))
	for _, r := range fresh {
		freshByID[r.QuestionID] = r
	}
	out := make([]QuestionResult, 0, len(existing)+len(fresh))
	seen := make(map[string]bool, len(existing))
	for _, old := range existing {
		seen[old.QuestionID] = true
		if fr, ok := freshByID[old.QuestionID]; ok && target[old.QuestionID] && !HasTeacherDecision(old) {
			out = append(out, fr)
			continue
		}
		out = append(out, old)
	}
	for _, fr := range fresh {
		if !seen[fr.QuestionID] && target[fr.QuestionID] {
			out = append(out, fr)
		}
	}
	return out
}
