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
	ID              string          `json:"id"`
	Transcription   string          `json:"transcription"`
	LiteralChars    []string        `json:"literal_chars,omitempty"`
	Uncertain       bool            `json:"uncertain"`
	IsBlank         bool            `json:"is_blank"`
	RevisionState   string          `json:"revision_state,omitempty"`
	Verdict         Verdict         `json:"verdict,omitempty"`
	Reason          string          `json:"reason,omitempty"`
	AnswerBBox      *domain.NormBox `json:"answer_bbox,omitempty"`
	OtherChoiceBox  *domain.NormBox `json:"other_choice_box,omitempty"`
	FinalAnswerBBox *domain.NormBox `json:"final_answer_bbox,omitempty"`
	RequestFailed   bool            `json:"model_request_failed,omitempty"`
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
	QuestionID    string      `json:"question_id"`
	Verdict       Verdict     `json:"verdict"`
	Transcription string      `json:"transcription"`
	NeedsReview   bool        `json:"needs_review"`
	ReviewReason  string      `json:"review_reason,omitempty"`
	CropEdgeRisk  bool        `json:"crop_edge_risk,omitempty"`
	Primary       ReadingItem `json:"primary"`
	// GradedRevision 记录该题判分时使用的标准答案/评分要点版本；与题目当前 Revision 不一致时需局部重批。
	GradedRevision int               `json:"graded_revision,omitempty"`
	DualReview     *DualReviewRecord `json:"dual_review,omitempty"`
	RevisionExpert string            `json:"revision_expert,omitempty"` // resolved | ambiguous
	GlyphExpert    string            `json:"glyph_expert,omitempty"`    // resolved | ambiguous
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

// ReviewHistoryChange 记录一次局部重批中单道题的结论变化。
type ReviewHistoryChange struct {
	PaperID         string  `json:"paper_id,omitempty"`
	PaperLabel      string  `json:"paper_label,omitempty"`
	QuestionID      string  `json:"question_id"`
	Ordinal         int     `json:"ordinal,omitempty"`
	FromVerdict     Verdict `json:"from_verdict,omitempty"`
	ToVerdict       Verdict `json:"to_verdict,omitempty"`
	FromNeedsReview bool    `json:"from_needs_review,omitempty"`
	ToNeedsReview   bool    `json:"to_needs_review,omitempty"`
}

// ReviewHistoryEntry 记录第 4 步标准答案/评分要点修改与局部重批的持久化历史（按时间倒序保存）。
type ReviewHistoryEntry struct {
	ID                    string                `json:"id"`
	Time                  string                `json:"time"`
	Action                string                `json:"action"`          // answer_rubric | regrade
	Scope                 string                `json:"scope,omitempty"` // question | paper | batch
	PaperID               string                `json:"paper_id,omitempty"`
	PaperLabel            string                `json:"paper_label,omitempty"`
	QuestionID            string                `json:"question_id,omitempty"`
	Ordinal               int                   `json:"ordinal,omitempty"`
	Summary               string                `json:"summary"`
	BeforeAnswer          string                `json:"before_answer,omitempty"`
	AfterAnswer           string                `json:"after_answer,omitempty"`
	BeforeRubric          string                `json:"before_rubric,omitempty"`
	AfterRubric           string                `json:"after_rubric,omitempty"`
	RegradedCount         int                   `json:"regraded_count,omitempty"`
	ChangedCount          int                   `json:"changed_count,omitempty"`
	PreservedTeacherCount int                   `json:"preserved_teacher_count,omitempty"`
	Changes               []ReviewHistoryChange `json:"changes,omitempty"`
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
