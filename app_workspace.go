package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
	"github.com/wcz0/gradedesk/internal/llm"
	"github.com/wcz0/gradedesk/internal/pdf"
	"github.com/wcz0/gradedesk/internal/store"
)

// ── 工作区、批改与复核闭环 ──

// GetWorkspace 返回当前作业工作区（题目、批改结果、纸型与校准偏移）。
func (a *App) GetWorkspace() store.WorkspaceState {
	return a.state.LoadWorkspace()
}

// SaveWorkspace 保存当前作业工作区。
func (a *App) SaveWorkspace(ws store.WorkspaceState) (store.WorkspaceState, error) {
	ws.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	if err := a.saveWorkspace(ws); err != nil {
		return store.WorkspaceState{}, err
	}
	return ws, nil
}

// LoadSampleAssignment 载入一份不含真实学生信息的示范作业，方便首次快速体验完整流程。
func (a *App) LoadSampleAssignment() (store.WorkspaceState, error) {
	ws := a.state.LoadWorkspace()
	ws.Title = "小学英语示范卷（匿名）"
	ws.SubjectName = "英语"
	ws.Paper = domain.PaperSize{WidthMM: 210, HeightMM: 297}
	ws.Questions = grading.SampleQuestions()
	ws.Results = []grading.QuestionResult{}
	ws.LastRunMode = ""
	ws.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	if err := a.saveWorkspace(ws); err != nil {
		return store.WorkspaceState{}, err
	}
	return ws, nil
}

// RunDemoGrading 使用内置离线模拟数据跑通快刷复核与套印 PDF 导出流程（不调用付费 API）。
func (a *App) RunDemoGrading() (GradingRunOutput, error) {
	ws := a.state.LoadWorkspace()
	if len(ws.Questions) == 0 {
		ws.Title = "小学英语示范卷（匿名）"
		ws.Questions = grading.SampleQuestions()
	}
	results, summary := grading.RunDemoSimulation(ws.Questions)
	ws.Results = results
	ws.LastRunMode = "demo"
	ws.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	if err := a.saveWorkspace(ws); err != nil {
		return GradingRunOutput{}, err
	}
	return GradingRunOutput{Workspace: ws, Summary: summary}, nil
}

// RunLiveGrading 使用已配置的真实模型对指定学生试卷图片或扫描版 PDF 执行批改。
func (a *App) RunLiveGrading(imagePath string) (GradingRunOutput, error) {
	cfg := a.state.LoadModelConfig()
	if _, err := llm.ValidateEndpointURL(cfg.BaseURL, "主批改模型"); err != nil {
		return GradingRunOutput{}, err
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return GradingRunOutput{}, errors.New("请先在「模型设置」填写模型 ID。")
	}
	if strings.TrimSpace(cfg.APIKeys) == "" && !cfg.AllowEmptyKey {
		return GradingRunOutput{}, errors.New("请先在「模型设置」填写 API Key，或先使用「离线体验试批」。")
	}

	ws := a.state.LoadWorkspace()
	if len(ws.Questions) == 0 {
		return GradingRunOutput{}, errors.New("当前作业没有题目，请先添加题目或载入示范卷。")
	}

	imgBytes, err := loadAndNormalizeSheetImage(imagePath, ws.Paper)
	if err != nil {
		return GradingRunOutput{}, err
	}
	sheetImage := llm.ImageInput{Tag: "sheet", MIME: "image/jpeg", Data: imgBytes}
	// 同张试卷会被多个题组并发及复核重复发送：仅编码一次 base64 data URL，所有请求共享。
	sheetImage.Prepare()

	pack, err := a.resolveSubjectPack(ws.SubjectName)
	if err != nil {
		return GradingRunOutput{}, err
	}

	guard := llm.NewSpendingGuard(llm.GuardConfig{
		MaxCalls:   cfg.MaxCalls,
		TokenStop:  cfg.TokenStop,
		MaxWorkers: cfg.ParallelLimit,
	})
	client := llm.NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	reader := func(ctx context.Context, group []domain.Question, isReview bool) (map[string]grading.ReadingItem, error) {
		baseURL, modelID, keys := cfg.BaseURL, cfg.Model, cfg.APIKeys
		if isReview && cfg.DualEnabled && strings.TrimSpace(cfg.ReviewModel) != "" {
			if strings.TrimSpace(cfg.ReviewBaseURL) != "" {
				baseURL = cfg.ReviewBaseURL
			}
			modelID = cfg.ReviewModel
			if strings.TrimSpace(cfg.ReviewAPIKeys) != "" {
				keys = cfg.ReviewAPIKeys
			}
		}
		req := llm.ChatRequest{
			Provider:      cfg.Provider,
			BaseURL:       baseURL,
			Model:         modelID,
			APIKeys:       keys,
			AllowEmptyKey: cfg.AllowEmptyKey,
			System:        "你是严谨的阅卷助手。只输出合规 JSON，不要附加多余解释。",
			Prompt:        grading.BuildGroupPrompt(group),
			Images:        []llm.ImageInput{sheetImage},
		}
		resp, callErr := guard.Execute(ctx, req, client.CallOpenAI)
		if callErr != nil {
			return nil, callErr
		}
		ids := make([]string, len(group))
		for i, q := range group {
			ids[i] = q.ID
		}
		valid, _, _ := grading.DecodeGroupJSON(resp.Output, ids, false)
		return valid, nil
	}

	results, summary, runErr := grading.GradeQuestions(
		ctx,
		pack,
		ws.Questions,
		nil,
		reader,
		grading.PipelineOptions{
			MaxWorkers: cfg.ParallelLimit,
			GroupSize:  5,
			EnableDual: cfg.DualEnabled,
		},
	)
	if runErr != nil && len(results) == 0 {
		return GradingRunOutput{}, runErr
	}
	ws.Results = results
	ws.LastRunMode = "live"
	ws.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	if err := a.saveWorkspace(ws); err != nil {
		return GradingRunOutput{}, err
	}
	return GradingRunOutput{Workspace: ws, Summary: summary}, runErr
}

// OverrideVerdict 老师在疑点快刷界面人工改判并保存结果。
func (a *App) OverrideVerdict(questionID string, verdict string) (GradingRunOutput, error) {
	v := grading.Verdict(strings.TrimSpace(verdict))
	if !grading.ValidVerdict(v) {
		return GradingRunOutput{}, fmt.Errorf("不支持的判分结论：%s", verdict)
	}
	ws := a.state.LoadWorkspace()
	found := false
	for i := range ws.Results {
		if ws.Results[i].QuestionID == questionID {
			ws.Results[i].ApplyTeacherVerdict(v)
			found = true
			break
		}
	}
	if !found {
		return GradingRunOutput{}, errors.New("未找到对应题目的批改记录。")
	}
	ws.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	if err := a.saveWorkspace(ws); err != nil {
		return GradingRunOutput{}, err
	}
	return GradingRunOutput{Workspace: ws, Summary: grading.SummarizeResults(ws.Results)}, nil
}

// ExportOverlayPDF 根据当前已确认的批改结果、整批 X/Y 偏移与校准偏移导出仅含红勾/红圈的原纸套印 PDF。
func (a *App) ExportOverlayPDF(filename string) (string, error) {
	ws := a.state.LoadWorkspace()
	if len(ws.Results) == 0 {
		return "", errors.New("当前没有可导出的批改结果，请先运行批改或离线体验。")
	}
	sheets := buildReviewOverlaySheets(ws, ws.Results, len(printAvailablePages(ws)))
	data := pdf.WriteOverlayPDF(
		sheets,
		ws.Paper,
		[2]float64{ws.MarkOffsetXMM, ws.MarkOffsetYMM},
		ws.CalShifts,
		pdf.DuplexNone,
	)
	if filename == "" {
		filename = "overlay-marks.pdf"
	}
	target := filepath.Join(a.dataDir, "prints", filepath.Base(filename))
	if err := pdf.WriteFile(target, data); err != nil {
		return "", err
	}
	return target, nil
}
