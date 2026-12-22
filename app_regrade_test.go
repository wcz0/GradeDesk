package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
	"github.com/wcz0/gradedesk/internal/store"
)

func TestRegradeAndSpotCheckEndToEnd(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	app.state.SetSecretBackend(newMemSecretBackend())
	t.Cleanup(func() { _ = app.classrooms.Close() })

	srcDir := t.TempDir()
	pageImg := makeTestPNG(t, srcDir, "p1.png", 600, 800)
	ws, err := app.ImportSheetFiles([]string{pageImg}, SheetKindBase)
	if err != nil {
		t.Fatalf("ImportSheetFiles failed: %v", err)
	}

	questions := []domain.Question{
		{ID: "q1", Ordinal: 1, Page: 1, Type: "choice", Answer: "A", Prompt: "Q1"},
		{ID: "q2", Ordinal: 2, Page: 1, Type: "tf", Answer: "T", Prompt: "Q2"},
		{ID: "q3", Ordinal: 3, Page: 1, Type: "short", Answer: "旧要点", Rubric: "要点A", Prompt: "Q3"},
	}
	ws.Questions = questions
	ws.Papers = []grading.PaperState{
		{
			ID:     "p1",
			Label:  "001",
			Status: grading.PaperDone,
			Pages:  []grading.PaperPageState{{Path: ws.Sheets[0].Path, Name: "p1.png", Width: 600, Height: 800}},
			Results: []grading.QuestionResult{
				{QuestionID: "q1", Verdict: grading.VerdictIncorrect, GradedRevision: 0, Transcription: "B", Primary: grading.ReadingItem{ID: "q1", Transcription: "B"}},
				{QuestionID: "q2", Verdict: grading.VerdictCorrect, GradedRevision: 0, Transcription: "T", TeacherActive: true, TeacherVerdict: grading.VerdictCorrect, Original: &grading.VerdictSnapshot{Verdict: grading.VerdictIncorrect}},
				{QuestionID: "q3", Verdict: grading.VerdictPartial, GradedRevision: 0, Transcription: "学生答案"},
			},
		},
		{
			ID:     "p2",
			Label:  "002",
			Status: grading.PaperDone,
			Pages:  []grading.PaperPageState{{Path: ws.Sheets[0].Path, Name: "p1.png", Width: 600, Height: 800}},
			Results: []grading.QuestionResult{
				{QuestionID: "q1", Verdict: grading.VerdictIncorrect, GradedRevision: 0, Transcription: "B", Primary: grading.ReadingItem{ID: "q1", Transcription: "B"}},
				{QuestionID: "q2", Verdict: grading.VerdictIncorrect, GradedRevision: 0, Transcription: "F", Primary: grading.ReadingItem{ID: "q2", Transcription: "F", RevisionState: "replaced"}},
				{QuestionID: "q3", Verdict: grading.VerdictIncorrect, GradedRevision: 0, Transcription: "另一答案"},
			},
		},
	}
	if err := app.saveWorkspace(ws); err != nil {
		t.Fatalf("saveWorkspace failed: %v", err)
	}

	// 1. 抽查自动判分：跳过 p1.q2（教师改判），优先检出 p2.q2（划改）。
	spot, err := app.SpotCheckAutoGraded("all", 3)
	if err != nil {
		t.Fatalf("SpotCheckAutoGraded failed: %v", err)
	}
	if len(spot) != 3 {
		t.Fatalf("expected 3 spot check items, got %d", len(spot))
	}
	if spot[0].PaperID != "p2" || spot[0].QuestionID != "q2" || spot[0].Reason != "划改" {
		t.Fatalf("expected p2.q2 (划改) prioritized first, got %+v", spot[0])
	}

	// 2. 更新 q1 标准答案为 B（应递增 Revision 并记录历史）；无变化时不重复递增。
	st, err := app.UpdateQuestionAnswerRubric("q1", "B", "")
	if err != nil {
		t.Fatalf("UpdateQuestionAnswerRubric failed: %v", err)
	}
	if !st.Papers[0].Questions[0].NeedsRegrade || len(st.History) != 1 || st.History[0].Action != "answer_rubric" {
		t.Fatalf("unexpected state after answer change: needs_regrade=%v history=%+v", st.Papers[0].Questions[0].NeedsRegrade, st.History)
	}
	st2, err := app.UpdateQuestionAnswerRubric("q1", "B", "")
	if err != nil || len(st2.History) != 1 {
		t.Fatalf("expected no-op update to keep history len 1, got %d err=%v", len(st2.History), err)
	}

	// 3. 更新 q2 标准答案为 F（p1.q2 有教师改判必须保留，p2.q2 自动变正确）。
	if _, err := app.UpdateQuestionAnswerRubric("q2", "F", ""); err != nil {
		t.Fatalf("UpdateQuestionAnswerRubric q2 failed: %v", err)
	}

	// 4. 整批局部重批客观题（无模型配置，纯本地零调用）。
	res, err := app.RegradeAfterAnswerChange(grading.RegradeScopeBatch, "")
	if err != nil {
		t.Fatalf("RegradeAfterAnswerChange batch failed: %v", err)
	}
	if res.RegradedCount != 3 || res.ChangedCount != 3 || res.PreservedTeacherCount != 1 {
		t.Fatalf("unexpected regrade counts: %+v", res)
	}
	if res.State.Papers[0].Questions[0].Verdict != string(grading.VerdictCorrect) {
		t.Fatalf("expected p1.q1 updated to correct, got %+v", res.State.Papers[0].Questions[0])
	}
	if res.State.Papers[0].Questions[1].Verdict != string(grading.VerdictCorrect) || !res.State.Papers[0].Questions[1].Overridden {
		t.Fatalf("expected p1.q2 teacher override preserved, got %+v", res.State.Papers[0].Questions[1])
	}
	if res.State.Papers[1].Questions[1].Verdict != string(grading.VerdictNeedsReview) || !res.State.Papers[1].Questions[1].Pending || res.State.Papers[1].Questions[1].NeedsRegrade {
		t.Fatalf("expected revised p2.q2 kept as needs_review after local regrade, got %+v", res.State.Papers[1].Questions[1])
	}
	if res.State.History[0].Action != "regrade" || res.State.History[0].ChangedCount != 3 {
		t.Fatalf("expected regrade history entry prepended, got %+v", res.State.History[0])
	}

	// 5. 修改主观题 q3 评分要点后，通过 mock LLM 只重批 q3 且仅作用 p1。
	var mu sync.Mutex
	var prompts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Content any `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body.Messages)
		mu.Lock()
		prompts = append(prompts, string(raw))
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": `{"items":[{"id":"q3","transcription":"学生答案","uncertain":false,"is_blank":false,"verdict":"correct","reason":"符合新要点"}]}`,
				},
			}},
		})
	}))
	t.Cleanup(srv.Close)

	cfg := store.DefaultModelConfig()
	cfg.BaseURL = srv.URL + "/v1"
	cfg.APIKeys = "test-regrade-key"
	cfg.Model = "qwen3.8-flash"
	if err := app.state.SaveModelConfig(cfg); err != nil {
		t.Fatalf("SaveModelConfig failed: %v", err)
	}
	if _, err := app.UpdateQuestionAnswerRubric("q3", "新要点", "要点B"); err != nil {
		t.Fatalf("UpdateQuestionAnswerRubric q3 failed: %v", err)
	}
	subRes, err := app.RegradeAfterAnswerChange(grading.RegradeScopePaper, "p1")
	if err != nil {
		t.Fatalf("RegradeAfterAnswerChange paper failed: %v", err)
	}
	if subRes.LLMRegradedCount != 1 || subRes.State.Papers[0].Questions[2].Verdict != string(grading.VerdictCorrect) {
		t.Fatalf("unexpected subjective regrade result: %+v", subRes)
	}
	if subRes.State.Papers[1].Questions[2].Verdict != string(grading.VerdictIncorrect) {
		t.Fatalf("expected p2.q3 untouched by single-paper regrade, got %+v", subRes.State.Papers[1].Questions[2])
	}
	if len(prompts) != 1 || !strings.Contains(prompts[0], "id=q3") || strings.Contains(prompts[0], "id=q1") || !strings.Contains(prompts[0], "要点B") {
		t.Fatalf("expected only q3 with new rubric sent to LLM, got prompts=%v", prompts)
	}
}
