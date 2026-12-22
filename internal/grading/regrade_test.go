package grading

import (
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func TestRegradeLocalAndPreservesTeacherDecision(t *testing.T) {
	questions := []domain.Question{
		{ID: "q1", Ordinal: 1, Type: "choice", Answer: "B", Revision: 1},
		{ID: "q2", Ordinal: 2, Type: "choice", Answer: "C", Revision: 1},
		{ID: "q3", Ordinal: 3, Type: "short", Answer: "新要点", Revision: 1},
	}
	results := []QuestionResult{
		{QuestionID: "q1", Verdict: VerdictIncorrect, GradedRevision: 0, Transcription: "B", Primary: ReadingItem{ID: "q1", Transcription: "B"}},
		{QuestionID: "q2", Verdict: VerdictCorrect, GradedRevision: 0, Transcription: "A", TeacherActive: true, TeacherVerdict: VerdictCorrect, Original: &VerdictSnapshot{Verdict: VerdictIncorrect}},
		{QuestionID: "q3", Verdict: VerdictPartial, GradedRevision: 0, Transcription: "旧答"},
	}

	stale := StaleAutoQuestionIDs(questions, results)
	if len(stale) != 2 || stale[0] != "q1" || stale[1] != "q3" {
		t.Fatalf("unexpected stale ids: %v", stale)
	}
	if got := PreservedTeacherStaleCount(questions, results); got != 1 {
		t.Fatalf("expected 1 preserved teacher stale, got %d", got)
	}

	if ok := RegradeQuestionLocally(questions[0], &results[0]); !ok {
		t.Fatal("expected q1 locally regraded")
	}
	if results[0].Verdict != VerdictCorrect || results[0].GradedRevision != 1 {
		t.Fatalf("expected q1 correct at rev 1, got %+v", results[0])
	}
	if ok := RegradeQuestionLocally(questions[1], &results[1]); ok {
		t.Fatal("expected teacher-overridden q2 skipped")
	}
	if ok := RegradeQuestionLocally(questions[2], &results[2]); ok {
		t.Fatal("expected subjective q3 skipped by local regrade")
	}

	merged := MergeRegradeResults(results, []QuestionResult{
		{QuestionID: "q2", Verdict: VerdictIncorrect, GradedRevision: 1},
		{QuestionID: "q3", Verdict: VerdictCorrect, GradedRevision: 1},
	}, map[string]bool{"q2": true, "q3": true})
	if merged[1].Verdict != VerdictCorrect || !merged[1].TeacherActive {
		t.Fatalf("expected q2 teacher decision preserved in merge, got %+v", merged[1])
	}
	if merged[2].Verdict != VerdictCorrect || merged[2].GradedRevision != 1 {
		t.Fatalf("expected q3 merged to correct, got %+v", merged[2])
	}
}

func TestPickSpotCheckItemsPrioritizesRiskAndSkipsTeacher(t *testing.T) {
	questions := []domain.Question{
		{ID: "q1", Ordinal: 1, Page: 1, Type: "choice", Answer: "A"},
		{ID: "q2", Ordinal: 2, Page: 1, Type: "tf", Answer: "T"},
		{ID: "q3", Ordinal: 3, Page: 1, Type: "choice", Answer: "B"},
		{ID: "q4", Ordinal: 4, Page: 1, Type: "choice", Answer: "C"},
	}
	candidates := []SpotCheckCandidate{{
		PaperID:    "p1",
		PaperLabel: "试卷 1",
		Results: []QuestionResult{
			{QuestionID: "q1", Verdict: VerdictCorrect, Transcription: "A"},
			{QuestionID: "q2", Verdict: VerdictCorrect, Transcription: "T"},
			{QuestionID: "q3", Verdict: VerdictIncorrect, Transcription: "D", Primary: ReadingItem{ID: "q3", RevisionState: "replaced"}},
			{QuestionID: "q4", Verdict: VerdictCorrect, TeacherActive: true, TeacherVerdict: VerdictCorrect},
		},
	}}

	items := PickSpotCheckItems(candidates, questions, 3, 42)
	if len(items) != 3 {
		t.Fatalf("expected 3 items (q4 skipped), got %d: %+v", len(items), items)
	}
	reasons := map[string]string{}
	for _, it := range items {
		if it.QuestionID == "q4" {
			t.Fatal("teacher-overridden question must not appear in spot check")
		}
		reasons[it.QuestionID] = it.Reason
	}
	if reasons["q3"] != "划改" || reasons["q2"] != "T/F" || reasons["q1"] != "抽查" {
		t.Fatalf("unexpected spot check reasons: %+v", reasons)
	}
}
