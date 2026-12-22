package grading

import (
	"math/rand"
	"strings"

	"github.com/wcz0/gradedesk/internal/domain"
)

// SpotCheckItem 描述第 4 步「抽查自动判分」抽取出的一条只读核验项。
type SpotCheckItem struct {
	PaperID       string  `json:"paper_id"`
	PaperLabel    string  `json:"paper_label"`
	StudentName   string  `json:"student_name,omitempty"`
	QuestionID    string  `json:"question_id"`
	Ordinal       int     `json:"ordinal"`
	Page          int     `json:"page"`
	Type          string  `json:"type,omitempty"`
	Prompt        string  `json:"prompt,omitempty"`
	Answer        string  `json:"answer,omitempty"`
	Transcription string  `json:"transcription,omitempty"`
	Verdict       Verdict `json:"verdict"`
	Pending       bool    `json:"pending"`
	Reason        string  `json:"reason"` // 划改 | T/F | 抽查
}

// SpotCheckCandidate 描述供抽查挑选的一份试卷（或工作区虚拟卷）及其结果。
type SpotCheckCandidate struct {
	PaperID     string
	PaperLabel  string
	StudentName string
	Results     []QuestionResult
}

func isRevisionState(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "ambiguous", "replaced", "in_place":
		return true
	}
	return false
}

// PickSpotCheckItems 从已自动判分、尚未人工改判的题目中抽取核验样本：
// 优先纳入划改与 T/F 易混题，剩余名额使用指定随机种子均匀抽样，便于稳定测试与每轮换批。
func PickSpotCheckItems(candidates []SpotCheckCandidate, questions []domain.Question, count int, seed int64) []SpotCheckItem {
	if count <= 0 {
		count = 6
	}
	if count > 50 {
		count = 50
	}
	qByID := make(map[string]domain.Question, len(questions))
	qOrder := make(map[string]int, len(questions))
	for i, q := range questions {
		qByID[q.ID] = q
		qOrder[q.ID] = i
	}

	var priority []SpotCheckItem
	var normal []SpotCheckItem

	for _, c := range candidates {
		for _, r := range c.Results {
			if HasTeacherDecision(r) || !ValidVerdict(r.Verdict) {
				continue
			}
			q, ok := qByID[r.QuestionID]
			if !ok {
				continue
			}
			ordinal := q.Ordinal
			if ordinal <= 0 {
				ordinal = qOrder[q.ID] + 1
			}
			page := q.Page
			if page <= 0 {
				page = 1
			}
			item := SpotCheckItem{
				PaperID:       c.PaperID,
				PaperLabel:    c.PaperLabel,
				StudentName:   c.StudentName,
				QuestionID:    q.ID,
				Ordinal:       ordinal,
				Page:          page,
				Type:          q.Type,
				Prompt:        q.Prompt,
				Answer:        q.Answer,
				Transcription: r.Transcription,
				Verdict:       r.Verdict,
				Pending:       r.NeedsReview || r.Verdict == VerdictNeedsReview,
			}
			if isRevisionState(r.Primary.RevisionState) || (r.DualReview != nil && isRevisionState(r.DualReview.Secondary.RevisionState)) {
				item.Reason = "划改"
				priority = append(priority, item)
			} else if NormalizeQuestionType(q.Type) == "tf" {
				item.Reason = "T/F"
				priority = append(priority, item)
			} else {
				item.Reason = "抽查"
				normal = append(normal, item)
			}
		}
	}

	rng := rand.New(rand.NewSource(seed))
	rng.Shuffle(len(priority), func(i, j int) { priority[i], priority[j] = priority[j], priority[i] })
	rng.Shuffle(len(normal), func(i, j int) { normal[i], normal[j] = normal[j], normal[i] })

	out := make([]SpotCheckItem, 0, count)
	for _, it := range priority {
		if len(out) >= count {
			break
		}
		out = append(out, it)
	}
	for _, it := range normal {
		if len(out) >= count {
			break
		}
		out = append(out, it)
	}
	return out
}
