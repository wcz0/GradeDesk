package grading

import (
	"context"
	"strings"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func TestChoicesAndConflictRules(t *testing.T) {
	if got := SingleLetter("（ｂ）"); got != "B" {
		t.Fatalf("expected full-width choice normalized to B, got %q", got)
	}
	if got := SingleLetter("AB"); got != "" {
		t.Fatalf("expected multi-letter empty, got %q", got)
	}
	if !HasChoiceConflict("A还是B") || !HasChoiceConflict("有两个未划掉字母") {
		t.Fatal("expected choice conflicts flagged")
	}
	if HasChoiceConflict("划掉A另写B") {
		t.Fatal("explicit strikethrough correction should not be treated as conflict")
	}

	multiQ := domain.Question{ID: "m1", Type: "多选题", Answer: "A"}
	if ChoiceKey(multiQ) != "" {
		t.Fatal("multi-select question must not return single ChoiceKey")
	}
	singleQ := domain.Question{ID: "c1", Type: "choice", Answer: "B"}
	v, rev, _ := EvaluateLocal(singleQ, ReadingItem{ID: "c1", Transcription: "A", Reason: "A还是B"})
	if v != VerdictNeedsReview || !rev {
		t.Fatalf("expected conflict reason forcing needs_review, got %v rev=%v", v, rev)
	}
}

func TestSpellingLocalAndDenseLineGrouping(t *testing.T) {
	q := domain.Question{ID: "s1", Type: "单词拼写", Prompt: "根据首字母拼写", Answer: "sunflower / apple pie"}
	spec, ok := ParseSpellingSpec(q)
	if !ok || len(spec.Keys) != 2 {
		t.Fatalf("expected spelling spec parsed, ok=%v spec=%+v", ok, spec)
	}
	// 开放语义给分题不进入字面拼写判定。
	openQ := domain.Question{ID: "o1", Type: "拼写", Rubric: "意思对即可", Answer: "apple"}
	if _, ok := ParseSpellingSpec(openQ); ok {
		t.Fatal("semantic rubric must disable literal spelling grading")
	}

	// 单词内部断开判半对。
	singleWordQ := domain.Question{ID: "sw1", Type: "拼写", Answer: "sunflower"}
	v, rev, _ := EvaluateLocal(singleWordQ, ReadingItem{ID: "sw1", Transcription: "sun flower"})
	if v != VerdictPartial || !rev {
		t.Fatalf("expected split word graded partial with review, got %v rev=%v", v, rev)
	}

	// 含不确定字符但已读清字母排除了全部参考答案时直接判错。
	v2, rev2, _ := EvaluateLocal(singleWordQ, ReadingItem{ID: "sw1", Transcription: "cat?", Uncertain: true})
	if v2 != VerdictIncorrect || rev2 {
		t.Fatalf("expected certainly wrong uncertain spelling graded incorrect, got %v rev=%v", v2, rev2)
	}

	// 区分大小写。
	csQ := domain.Question{ID: "cs1", Type: "拼写", Rubric: "区分大小写", Answer: "China"}
	v3, _, _ := EvaluateLocal(csQ, ReadingItem{ID: "cs1", Transcription: "china"})
	if v3 != VerdictIncorrect {
		t.Fatalf("expected case-sensitive mismatch incorrect, got %v", v3)
	}

	// 双审空格豁免。
	phraseQ := domain.Question{ID: "p1", Type: "单词拼写", Answer: "apple pie"}
	rec := Arbitrate(phraseQ,
		ReadingItem{ID: "p1", Transcription: "applepie"},
		ReadingItem{ID: "p1", Transcription: "applepie"},
		true,
	)
	if rec.Status != DualAgreed || rec.FinalVerdict != VerdictCorrect {
		t.Fatalf("expected spacing agreement resolved correct, got %+v", rec)
	}

	// 归一化 Levenshtein。
	if sim := SpellingSimilarity("appl", []string{"apple"}); sim < 0.79 || sim > 0.81 {
		t.Fatalf("unexpected similarity: %v", sim)
	}

	// 密集拼写行分组。
	b1 := domain.NormBox{0.1, 0.10, 0.4, 0.14}
	b2 := domain.NormBox{0.5, 0.11, 0.8, 0.15}
	b3 := domain.NormBox{0.1, 0.25, 0.4, 0.29}
	lines := SplitDenseSpellingLines([]domain.Question{
		{ID: "d1", Page: 1, BBox: &b1},
		{ID: "d2", Page: 1, BBox: &b2},
		{ID: "d3", Page: 1, BBox: &b3},
	})
	if len(lines) != 2 || len(lines[0]) != 2 || len(lines[1]) != 1 {
		t.Fatalf("unexpected dense spelling lines: %+v", lines)
	}
}

func TestOwnershipAndPipelineFlagging(t *testing.T) {
	q1Box := domain.NormBox{0.10, 0.10, 0.40, 0.16}
	q2Box := domain.NormBox{0.10, 0.22, 0.40, 0.28}
	q1 := domain.Question{ID: "q1", Ordinal: 1, Page: 1, Type: "choice", Answer: "A", BBox: &q1Box}
	q2 := domain.Question{ID: "q2", Ordinal: 2, Page: 1, Type: "choice", Answer: "B", BBox: &q2Box}
	steal := domain.NormBox{0.12, 0.23, 0.35, 0.27} // 完全落在 q2 内

	if !NeighborOwnsBox(steal, q1, []domain.Question{q1, q2}, nil) {
		t.Fatal("expected box inside peer slot flagged as neighbor-owned")
	}
	own := domain.NormBox{0.12, 0.11, 0.35, 0.15}
	if NeighborOwnsBox(own, q1, []domain.Question{q1, q2}, nil) {
		t.Fatal("expected box inside own slot accepted")
	}

	results, _, err := GradeQuestions(
		context.Background(),
		nil,
		[]domain.Question{q1, q2},
		nil,
		func(_ context.Context, group []domain.Question, _ bool) (map[string]ReadingItem, error) {
			return map[string]ReadingItem{
				"q1": {ID: "q1", Transcription: "A", AnswerBBox: &steal},
				"q2": {ID: "q2", Transcription: "B", AnswerBBox: &steal},
			}, nil
		},
		PipelineOptions{MaxWorkers: 1, GroupSize: 2},
	)
	if err != nil {
		t.Fatalf("GradeQuestions failed: %v", err)
	}
	if !results[0].NeedsReview || !strings.Contains(results[0].ReviewReason, "相邻题目") {
		t.Fatalf("expected q1 flagged for neighbor ownership, got %+v", results[0])
	}
	if results[1].NeedsReview || results[1].Verdict != VerdictCorrect {
		t.Fatalf("expected q2 unaffected correct, got %+v", results[1])
	}
}

func TestTFReaderAndRevisionRescue(t *testing.T) {
	upper := domain.NormBox{0.2, 0.10, 0.4, 0.15}
	target := domain.NormBox{0.2, 0.155, 0.4, 0.20}
	narrow := domain.NormBox{0.25, 0.16, 0.26, 0.195}
	tfQ := domain.Question{ID: "t1", Ordinal: 1, Page: 1, Type: "tf", Answer: "T", BBox: &target}

	assess := AssessTFRisk(tfQ, ReadingItem{ID: "t1", AnswerBBox: &narrow}, 1000, 1000, &upper)
	if !assess.Risk || !assess.NarrowStroke || !assess.NearUpperTail {
		t.Fatalf("expected both narrow stroke and upper tail risks, got %+v", assess)
	}
	if prompt := BuildTFCheckPrompt(tfQ, true); !strings.Contains(prompt, "独立仲裁") {
		t.Fatalf("unexpected TF prompt: %s", prompt)
	}
	if letter, ok := ParseTFReading("```json\n{\"items\":[{\"id\":\"t1\",\"letter\":\"F\"}]}\n```", "t1"); !ok || letter != "F" {
		t.Fatalf("expected parsed F, got %q ok=%v", letter, ok)
	}

	// 划改专家响应校验：采纳框外但缺少 final_bbox 必须拒绝。
	badJSON := `{"inside_status":"crossed_out","inside_letter":"","outside_status":"clean","outside_letter":"B","final_choice":"B","final_source":"outside","confidence":"high","reason":"框外清晰","final_bbox":null}`
	if _, err := ParseRevisionExpertResponse(badJSON); err == nil {
		t.Fatal("expected outside choice without final_bbox rejected")
	}

	// 合法框外改写响应并应用。
	goodJSON := `{"inside_status":"crossed_out","inside_letter":"","outside_status":"clean","outside_letter":"B","final_choice":"B","final_source":"outside","confidence":"high","reason":"框内已划掉，框外清晰为B","final_bbox":[0.5,0.2,0.55,0.25]}`
	resp, err := ParseRevisionExpertResponse(goodJSON)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	choiceQ := domain.Question{ID: "c1", Ordinal: 1, Type: "choice", Answer: "B"}
	otherBox := domain.NormBox{0.5, 0.2, 0.55, 0.25}
	res := QuestionResult{
		QuestionID:  "c1",
		Verdict:     VerdictNeedsReview,
		NeedsReview: true,
		Primary:     ReadingItem{ID: "c1", RevisionState: "replaced", OtherChoiceBox: &otherBox},
	}
	if targets := SelectRevisionExpertTargets([]domain.Question{choiceQ}, []QuestionResult{res}); len(targets) != 1 || targets[0] != "c1" {
		t.Fatalf("expected c1 selected for revision expert, got %v", targets)
	}
	if ok := ApplyRevisionExpertResult(choiceQ, &res, resp); !ok || res.Verdict != VerdictCorrect || res.NeedsReview || res.RevisionExpert != "resolved" {
		t.Fatalf("unexpected applied revision result: %+v", res)
	}

	// 字形救援：原地涂改（in_place）必须保留歧义，不入救援计划。
	hold := QuestionResult{
		QuestionID:  "c1",
		Verdict:     VerdictNeedsReview,
		NeedsReview: true,
		Primary:     ReadingItem{ID: "c1", Transcription: "AA", RevisionState: "in_place"},
	}
	if plan := GlyphRescuePlan([]domain.Question{choiceQ}, []QuestionResult{hold}); len(plan) != 0 {
		t.Fatalf("in_place overwrite must stay ambiguous, got plan=%v", plan)
	}
	repeat := QuestionResult{
		QuestionID:  "c1",
		Verdict:     VerdictNeedsReview,
		NeedsReview: true,
		Primary:     ReadingItem{ID: "c1", Transcription: "BB"},
	}
	if plan := GlyphRescuePlan([]domain.Question{choiceQ}, []QuestionResult{repeat}); plan["c1"] != "repeat" {
		t.Fatalf("expected repeat rescue plan, got %v", plan)
	}
}
