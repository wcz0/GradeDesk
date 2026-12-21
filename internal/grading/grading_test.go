package grading

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/subjects"
)

func TestNormalizeChoiceAndTF(t *testing.T) {
	if got := NormalizeChoice(" (b) "); got != "B" {
		t.Fatalf("expected B, got %q", got)
	}
	if got := NormalizeChoice("A B"); got != "" {
		t.Fatalf("expected empty for ambiguous multi-letter, got %q", got)
	}
	for _, tc := range []struct{ in, want string }{
		{"√", "T"}, {"正确", "T"}, {"true", "T"}, {"×", "F"}, {"错", "F"}, {"X", "F"}, {"?", ""},
	} {
		if got := NormalizeTF(tc.in); got != tc.want {
			t.Errorf("NormalizeTF(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDecodeGroupJSONPartialFaultTolerance(t *testing.T) {
	raw := "```json\n" + `{
		"items": [
			{"id":"q1","transcription":"A","uncertain":false,"is_blank":false},
			{"id":"q2","transcription":123,"uncertain":false},
			{"id":"q3","transcription":"B","uncertain":false},
			{"id":"q3","transcription":"C","uncertain":false}
		]
	}` + "\n```"
	valid, failed, err := DecodeGroupJSON(raw, []string{"q1", "q2", "q3", "q4"}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(valid) != 1 || valid["q1"].Transcription != "A" {
		t.Fatalf("expected only q1 valid, got %+v", valid)
	}
	if len(failed) != 3 {
		t.Fatalf("expected q2,q3,q4 failed, got %v", failed)
	}
}

func TestDualReviewArbitrationRules(t *testing.T) {
	q := domain.Question{ID: "q1", Type: "choice", Answer: "A"}

	// 初判和复判都明确判错，即使转录不同（B vs C），仍按错题结算。
	bothWrong := Arbitrate(q,
		ReadingItem{ID: "q1", Transcription: "B"},
		ReadingItem{ID: "q1", Transcription: "C"}, true)
	if bothWrong.Status != DualAgreed || !bothWrong.BothWrong || bothWrong.FinalVerdict != VerdictIncorrect {
		t.Fatalf("expected both-wrong agreed incorrect, got %+v", bothWrong)
	}

	// 矛盾结果 -> conflict & needs_review。
	conflict := Arbitrate(q,
		ReadingItem{ID: "q1", Transcription: "A"},
		ReadingItem{ID: "q1", Transcription: "D"}, true)
	if conflict.Status != DualConflict || conflict.FinalVerdict != VerdictNeedsReview {
		t.Fatalf("expected conflict, got %+v", conflict)
	}

	// 复判缺失 -> missing。
	missing := Arbitrate(q, ReadingItem{ID: "q1", Transcription: "A"}, ReadingItem{}, false)
	if missing.Status != DualMissing || missing.FinalVerdict != VerdictNeedsReview {
		t.Fatalf("expected missing, got %+v", missing)
	}

	// 初判请求失败但复判明确 -> resolved。
	resolved := Arbitrate(q,
		ReadingItem{ID: "q1", RequestFailed: true},
		ReadingItem{ID: "q1", Transcription: "A"}, true)
	if resolved.Status != DualResolved || resolved.FinalVerdict != VerdictCorrect {
		t.Fatalf("expected resolved correct, got %+v", resolved)
	}

	// 存在划改痕迹 -> uncertain。
	rev := Arbitrate(q,
		ReadingItem{ID: "q1", Transcription: "A", RevisionState: "crossed_out"},
		ReadingItem{ID: "q1", Transcription: "A"}, true)
	if rev.Status != DualUncertain || rev.FinalVerdict != VerdictNeedsReview {
		t.Fatalf("expected uncertain on revision, got %+v", rev)
	}
}

func TestGradeQuestionsConcurrentWithDualReviewAndCropRisk(t *testing.T) {
	qs := []domain.Question{
		{ID: "q1", Type: "choice", Answer: "A", Rubric: "单选"},
		{ID: "q2", Type: "tf", Answer: "T"},
		{ID: "q3", Type: "choice", Answer: "B"},
	}
	pack := subjects.Preset("英语", "核对大写选项")
	var reviewCalls atomic.Int32

	results, summary, err := GradeQuestions(
		context.Background(),
		&pack,
		qs,
		map[string]bool{"q3": true},
		func(ctx context.Context, group []domain.Question, isReview bool) (map[string]ReadingItem, error) {
			if isReview {
				reviewCalls.Add(1)
				return map[string]ReadingItem{
					"q2": {ID: "q2", Transcription: "×"},
					"q3": {ID: "q3", Transcription: "B"},
				}, nil
			}
			return map[string]ReadingItem{
				"q1": {ID: "q1", Transcription: "A"},
				"q2": {ID: "q2", Uncertain: true},
				"q3": {ID: "q3", Transcription: "B"},
			}, nil
		},
		PipelineOptions{MaxWorkers: 2, GroupSize: 2, EnableDual: true},
	)
	if err != nil {
		t.Fatalf("GradeQuestions failed: %v", err)
	}
	if qs[0].Rubric != "单选" {
		t.Fatal("input question rubric must not be mutated")
	}
	if results[0].Verdict != VerdictCorrect || results[1].Verdict != VerdictIncorrect || !results[2].NeedsReview {
		t.Fatalf("unexpected results: %+v", results)
	}
	if summary.Total != 3 || summary.Correct != 2 || summary.Incorrect != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if reviewCalls.Load() == 0 {
		t.Fatal("expected dual review called for flagged items")
	}
}

func TestGradeQuestionsPropagatesError(t *testing.T) {
	sentinel := errors.New("budget exceeded")
	qs := []domain.Question{{ID: "q1", Type: "choice", Answer: "A"}}
	_, _, err := GradeQuestions(context.Background(), nil, qs, nil, func(context.Context, []domain.Question, bool) (map[string]ReadingItem, error) {
		return nil, sentinel
	}, PipelineOptions{})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
}
