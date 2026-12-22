// Package grading 的 sample.go 提供匿名内置示范作业与离线试跑流程（不调用付费 API）。
package grading

import (
	"fmt"
	"strings"

	"github.com/wcz0/gradedesk/internal/domain"
)

// SampleQuestions 返回一份不含任何真实学生信息的匿名示范卷（覆盖选择/判断/拼写三类题型）。
func SampleQuestions() []domain.Question {
	box := func(x0, y0, x1, y1 float64) *domain.NormBox {
		b := domain.NormBox{x0, y0, x1, y1}
		return &b
	}
	return []domain.Question{
		{ID: "q1", Ordinal: 1, Page: 1, Type: "choice", Prompt: "Look at the picture. It is ___ apple.", Answer: "B", MarkBox: box(0.70, 0.16, 0.78, 0.19)},
		{ID: "q2", Ordinal: 2, Page: 1, Type: "choice", Prompt: "She ___ to school every day.", Answer: "C", MarkBox: box(0.70, 0.25, 0.78, 0.28)},
		{ID: "q3", Ordinal: 3, Page: 1, Type: "tf", Prompt: "The cat is under the desk. (T/F)", Answer: "T", MarkBox: box(0.70, 0.34, 0.78, 0.37)},
		{ID: "q4", Ordinal: 4, Page: 1, Type: "tf", Prompt: "They are playing football. (T/F)", Answer: "F", MarkBox: box(0.70, 0.43, 0.78, 0.46)},
		{ID: "q5", Ordinal: 5, Page: 1, Type: "spelling", Prompt: "图书馆（拼写单词）", Answer: "library", MarkBox: box(0.56, 0.54, 0.76, 0.58)},
		{ID: "q6", Ordinal: 6, Page: 1, Type: "choice", Prompt: "Where is my ruler?", Answer: "A", MarkBox: box(0.70, 0.65, 0.78, 0.68)},
	}
}

// RunDemoSimulation 生成确定性的离线试跑结果，用于老师在不填 API Key 时完整体验快刷复核与套印 PDF 导出。
func RunDemoSimulation(questions []domain.Question) ([]QuestionResult, BatchSummary) {
	results := make([]QuestionResult, len(questions))
	for i, q := range questions {
		var r ReadingItem
		r.ID = q.ID
		edgeRisk := false
		switch i % 6 {
		case 0:
			r.Transcription = q.Answer
		case 1:
			r.Transcription = "A"
			if strings.EqualFold(q.Answer, "A") {
				r.Transcription = "D"
			}
		case 2:
			r.Transcription = "√"
		case 3:
			r.Transcription = "T"
			r.Uncertain = true
		case 4:
			r.Transcription = "librery"
			r.RevisionState = "crossed_out"
		case 5:
			r.Transcription = q.Answer
			edgeRisk = true
		}
		verdict, needsRev, reason := EvaluateLocal(q, r)
		if edgeRisk {
			needsRev = true
			reason = "题框边缘检测到疑似越界墨迹（演示）"
		}
		results[i] = QuestionResult{
			QuestionID:     q.ID,
			Verdict:        verdict,
			GradedRevision: q.Revision,
			Transcription:  r.Transcription,
			NeedsReview:    needsRev,
			ReviewReason:   reason,
			CropEdgeRisk:   edgeRisk,
			Primary:        r,
		}
	}
	return results, SummarizeResults(results)
}

// SummarizeResults 汇总任意批改结果切片。
func SummarizeResults(results []QuestionResult) BatchSummary {
	var s BatchSummary
	s.Total = len(results)
	for _, r := range results {
		switch r.Verdict {
		case VerdictCorrect:
			s.Correct++
		case VerdictPartial:
			s.Partial++
		case VerdictIncorrect:
			s.Incorrect++
		case VerdictBlank:
			s.Blank++
		default:
			s.NeedsReview++
		}
	}
	return s
}

// BuildGroupPrompt 构造题组批量识别 JSON 提示词。
func BuildGroupPrompt(group []domain.Question) string {
	var b strings.Builder
	b.WriteString("请识别图片中对应题号的学生手写答案，依据标准答案与评分要点判分，并严格只返回 JSON 对象：")
	b.WriteString(`{"items":[{"id":"题ID","transcription":"识别文本","uncertain":false,"is_blank":false,"revision_state":"","verdict":"correct|partial|incorrect|blank|needs_review","reason":"简要判分依据"}]}` + "\n题目列表：\n")
	for _, q := range group {
		fmt.Fprintf(&b, "- id=%s, 题号=%d, 题型=%s, 题干=%s", q.ID, q.Ordinal, q.Type, q.Prompt)
		if rubric := strings.TrimSpace(q.Rubric); rubric != "" {
			fmt.Fprintf(&b, ", 评分要点=%s", rubric)
		}
		fmt.Fprintf(&b, ", 参考答案=%s\n", q.Answer)
	}
	return b.String()
}
