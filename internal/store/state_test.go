package store

import (
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
)

func TestLocalStateStoreRoundTrip(t *testing.T) {
	s := NewLocalStateStore(t.TempDir())

	cfg := DefaultModelConfig()
	cfg.Provider = "deepseek"
	cfg.BaseURL = "https://api.deepseek.com/v1"
	cfg.Model = "deepseek-flash"
	cfg.MaxCalls = 30
	if err := s.SaveModelConfig(cfg); err != nil {
		t.Fatalf("SaveModelConfig failed: %v", err)
	}
	gotCfg := s.LoadModelConfig()
	if gotCfg.Provider != "deepseek" || gotCfg.Model != "deepseek-flash" || gotCfg.MaxCalls != 30 {
		t.Fatalf("model config mismatch: %+v", gotCfg)
	}

	ws := DefaultWorkspace()
	ws.Title = "Unit 3 Quiz"
	ws.Questions = []domain.Question{{ID: "q1", Ordinal: 1, Page: 1, Type: "choice", Answer: "A"}}
	ws.Results = []grading.QuestionResult{{QuestionID: "q1", Verdict: grading.VerdictCorrect, Transcription: "A"}}
	ws.LastRunMode = "demo"
	if err := s.SaveWorkspace(ws); err != nil {
		t.Fatalf("SaveWorkspace failed: %v", err)
	}
	gotWS := s.LoadWorkspace()
	if gotWS.Title != "Unit 3 Quiz" || len(gotWS.Questions) != 1 || len(gotWS.Results) != 1 {
		t.Fatalf("workspace mismatch: %+v", gotWS)
	}
}
