// Package grading 实现并发题组批改流水线、本地确定性判分规则、局部容错 JSON 解码与双模型独立复核仲裁。
package grading

import "github.com/wcz0/gradedesk/internal/domain"

// Verdict 描述单题判分结论。
type Verdict string

const (
	VerdictCorrect     Verdict = "correct"
	VerdictPartial     Verdict = "partial"
	VerdictIncorrect   Verdict = "incorrect"
	VerdictNeedsReview Verdict = "needs_review"
	VerdictBlank       Verdict = "blank"
)

// DualStatus 描述双模型独立复核比对状态。
type DualStatus string

const (
	DualAgreed    DualStatus = "agreed"
	DualResolved  DualStatus = "resolved"
	DualConflict  DualStatus = "conflict"
	DualUncertain DualStatus = "uncertain"
	DualMissing   DualStatus = "missing"
)

// ReadingItem 表示模型对单道题的识别/初判输出。
type ReadingItem struct {
	ID            string          `json:"id"`
	Transcription string          `json:"transcription"`
	Uncertain     bool            `json:"uncertain"`
	IsBlank       bool            `json:"is_blank"`
	RevisionState string          `json:"revision_state,omitempty"`
	Verdict       Verdict         `json:"verdict,omitempty"`
	Reason        string          `json:"reason,omitempty"`
	AnswerBBox    *domain.NormBox `json:"answer_bbox,omitempty"`
	RequestFailed bool            `json:"model_request_failed,omitempty"`
}

// DualReviewRecord 记录初判与复判模型的独立比对结果。
type DualReviewRecord struct {
	Status       DualStatus  `json:"status"`
	Primary      ReadingItem `json:"primary"`
	Secondary    ReadingItem `json:"secondary"`
	BothWrong    bool        `json:"both_wrong,omitempty"`
	Note         string      `json:"note,omitempty"`
	FinalVerdict Verdict     `json:"final_verdict"`
}

// VerdictSnapshot 保存教师人工改判前的原始判分状态，用于单题撤销与恢复。
type VerdictSnapshot struct {
	Verdict      Verdict `json:"verdict"`
	NeedsReview  bool    `json:"needs_review"`
	ReviewReason string  `json:"review_reason,omitempty"`
}

// QuestionResult 描述单题进入教师复核与导出流程的完整结果。
// Original 与 TeacherVerdict/TeacherActive 记录教师人工改判历史：
// 撤销改判时恢复 Original 快照，再次恢复改判则重新应用 TeacherVerdict。
type QuestionResult struct {
	QuestionID     string            `json:"question_id"`
	Verdict        Verdict           `json:"verdict"`
	Transcription  string            `json:"transcription"`
	NeedsReview    bool              `json:"needs_review"`
	ReviewReason   string            `json:"review_reason,omitempty"`
	CropEdgeRisk   bool              `json:"crop_edge_risk,omitempty"`
	Primary        ReadingItem       `json:"primary"`
	DualReview     *DualReviewRecord `json:"dual_review,omitempty"`
	Original       *VerdictSnapshot  `json:"original,omitempty"`
	TeacherVerdict Verdict           `json:"teacher_verdict,omitempty"`
	TeacherActive  bool              `json:"teacher_active,omitempty"`
}

// ValidVerdict 判断判分结论是否属于受支持的取值。
func ValidVerdict(v Verdict) bool {
	switch v {
	case VerdictCorrect, VerdictPartial, VerdictIncorrect, VerdictNeedsReview, VerdictBlank:
		return true
	}
	return false
}

// ApplyTeacherVerdict 记录教师对单题的人工改判；首次改判时保留原始判定快照，供单题撤销/恢复。
func (r *QuestionResult) ApplyTeacherVerdict(v Verdict) {
	if r.Original == nil {
		r.Original = &VerdictSnapshot{Verdict: r.Verdict, NeedsReview: r.NeedsReview, ReviewReason: r.ReviewReason}
	}
	r.TeacherVerdict = v
	r.TeacherActive = true
	r.Verdict = v
	r.NeedsReview = v == VerdictNeedsReview
	r.ReviewReason = "教师已人工确认"
}

// UndoTeacherVerdict 撤销当前生效的教师改判并恢复到原始 AI 判定；无可撤销改判时返回 false。
func (r *QuestionResult) UndoTeacherVerdict() bool {
	if !r.TeacherActive || r.Original == nil || !ValidVerdict(r.Original.Verdict) {
		return false
	}
	r.Verdict = r.Original.Verdict
	r.NeedsReview = r.Original.NeedsReview
	r.ReviewReason = r.Original.ReviewReason
	r.TeacherActive = false
	return true
}

// RestoreTeacherVerdict 重新应用被撤销的教师改判；无历史改判或改判已生效时返回 false。
func (r *QuestionResult) RestoreTeacherVerdict() bool {
	if r.TeacherActive || r.Original == nil || !ValidVerdict(r.TeacherVerdict) {
		return false
	}
	r.Verdict = r.TeacherVerdict
	r.NeedsReview = r.TeacherVerdict == VerdictNeedsReview
	r.ReviewReason = "教师已人工确认"
	r.TeacherActive = true
	return true
}

// BatchSummary 汇总一批试卷的批改结果计数。
type BatchSummary struct {
	Total       int `json:"total"`
	Correct     int `json:"correct"`
	Partial     int `json:"partial"`
	Incorrect   int `json:"incorrect"`
	Blank       int `json:"blank"`
	NeedsReview int `json:"needs_review"`
}
