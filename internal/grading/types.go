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

// QuestionResult 描述单题进入教师复核与导出流程的完整结果。
type QuestionResult struct {
	QuestionID    string            `json:"question_id"`
	Verdict       Verdict           `json:"verdict"`
	Transcription string            `json:"transcription"`
	NeedsReview   bool              `json:"needs_review"`
	ReviewReason  string            `json:"review_reason,omitempty"`
	CropEdgeRisk  bool              `json:"crop_edge_risk,omitempty"`
	Primary       ReadingItem       `json:"primary"`
	DualReview    *DualReviewRecord `json:"dual_review,omitempty"`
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
