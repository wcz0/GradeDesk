package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
	"github.com/wcz0/gradedesk/internal/llm"
	"github.com/wcz0/gradedesk/internal/store"
)

const (
	maxReviewHistory        = 100
	maxReviewHistoryChanges = 50
)

func newReviewHistoryEntry(action, scope, summary string) grading.ReviewHistoryEntry {
	return grading.ReviewHistoryEntry{
		ID:      uuid.NewString(),
		Time:    nowStamp(),
		Action:  action,
		Scope:   scope,
		Summary: summary,
	}
}

func recordReviewHistory(ws *store.WorkspaceState, entry grading.ReviewHistoryEntry) {
	if len(entry.Changes) > maxReviewHistoryChanges {
		entry.Changes = entry.Changes[:maxReviewHistoryChanges]
	}
	next := make([]grading.ReviewHistoryEntry, 0, min(len(ws.ReviewHistory)+1, maxReviewHistory))
	next = append(next, entry)
	for _, old := range ws.ReviewHistory {
		if len(next) >= maxReviewHistory {
			break
		}
		next = append(next, old)
	}
	ws.ReviewHistory = next
}

// RegradeResult 描述一次局部/批量重批的结果汇总与最新核对状态。
type RegradeResult struct {
	State                 ReviewState `json:"state"`
	Scope                 string      `json:"scope"`
	RegradedCount         int         `json:"regraded_count"`
	ChangedCount          int         `json:"changed_count"`
	PreservedTeacherCount int         `json:"preserved_teacher_count"`
	LLMRegradedCount      int         `json:"llm_regraded_count"`
	SkippedSubjective     int         `json:"skipped_subjective_count"`
	Message               string      `json:"message"`
}

// SpotCheckAutoGraded 在第 4 步对已自动判分、尚未人工改判的题目做随机抽查
// （优先抽取划改与 T/F 易混题）。paperID 为空或 "all" 时跨整批抽取。
func (a *App) SpotCheckAutoGraded(paperID string, count int) ([]grading.SpotCheckItem, error) {
	ws := a.state.LoadWorkspace()
	paperID = strings.TrimSpace(paperID)
	var candidates []grading.SpotCheckCandidate

	if len(ws.Papers) > 0 {
		if paperID == "" || paperID == "all" {
			for _, p := range ws.Papers {
				if p.Excluded || len(p.Results) == 0 {
					continue
				}
				candidates = append(candidates, grading.SpotCheckCandidate{
					PaperID:     p.ID,
					PaperLabel:  p.Label,
					StudentName: p.StudentName,
					Results:     p.Results,
				})
			}
		} else {
			idx := findPaperIndex(ws.Papers, paperID)
			if idx < 0 {
				return nil, errors.New("未找到对应的学生试卷。")
			}
			p := ws.Papers[idx]
			candidates = append(candidates, grading.SpotCheckCandidate{
				PaperID:     p.ID,
				PaperLabel:  p.Label,
				StudentName: p.StudentName,
				Results:     p.Results,
			})
		}
	} else if len(ws.Results) > 0 {
		label := strings.TrimSpace(ws.Title)
		if label == "" {
			label = "当前作业"
		}
		candidates = append(candidates, grading.SpotCheckCandidate{
			PaperID:    reviewWorkspacePaperID,
			PaperLabel: label,
			Results:    ws.Results,
		})
	}
	return grading.PickSpotCheckItems(candidates, ws.Questions, count, time.Now().UnixNano()), nil
}

// UpdateQuestionAnswerRubric 在第 4 步原地修改单题标准答案或评分要点：
// 内容发生变化时递增题目 Revision 并写入持久化改动历史，等待教师执行局部/批量重批。
func (a *App) UpdateQuestionAnswerRubric(questionID, answer, rubric string) (ReviewState, error) {
	questionID = strings.TrimSpace(questionID)
	if questionID == "" {
		return ReviewState{}, errors.New("缺少题目 ID。")
	}
	a.papersMu.Lock()
	defer a.papersMu.Unlock()
	ws := a.state.LoadWorkspace()
	found := false
	changed := false
	for i := range ws.Questions {
		q := &ws.Questions[i]
		if q.ID != questionID {
			continue
		}
		found = true
		nextAns := strings.TrimSpace(answer)
		nextRubric := strings.TrimSpace(rubric)
		ansChanged := q.Answer != nextAns
		rubricChanged := q.Rubric != nextRubric
		if !ansChanged && !rubricChanged {
			break
		}
		changed = true
		fields := make([]string, 0, 2)
		if ansChanged {
			fields = append(fields, "标准答案")
		}
		if rubricChanged {
			fields = append(fields, "评分要点")
		}
		entry := newReviewHistoryEntry("answer_rubric", "question", fmt.Sprintf("修改第 %d 题%s", q.Ordinal, strings.Join(fields, "与")))
		entry.QuestionID = q.ID
		entry.Ordinal = q.Ordinal
		entry.BeforeAnswer = q.Answer
		entry.AfterAnswer = nextAns
		entry.BeforeRubric = q.Rubric
		entry.AfterRubric = nextRubric
		q.Answer = nextAns
		q.Rubric = nextRubric
		q.Revision++
		recordReviewHistory(&ws, entry)
		break
	}
	if !found {
		return ReviewState{}, errors.New("未找到对应的题目。")
	}
	if changed {
		ws.UpdatedAt = nowStamp()
		if err := a.saveWorkspace(ws); err != nil {
			return ReviewState{}, err
		}
	}
	return buildReviewState(ws), nil
}

// RegradeAfterAnswerChange 在标准答案或评分要点更新后执行单卷（paper）或整批（batch）局部重批：
// 客观题复用已缓存读法在本地秒级重算；主观题在已配置模型且有原卷图时仅重批变更题目；
// 全程跳过教师已人工改判的题目并写入持久化改动历史。
func (a *App) RegradeAfterAnswerChange(scope, paperID string) (RegradeResult, error) {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		scope = grading.RegradeScopePaper
	}
	if scope != grading.RegradeScopePaper && scope != grading.RegradeScopeBatch {
		return RegradeResult{}, fmt.Errorf("不支持的重批范围：%s", scope)
	}

	a.papersMu.Lock()
	defer a.papersMu.Unlock()
	ws := a.state.LoadWorkspace()
	qByID := make(map[string]domain.Question, len(ws.Questions))
	for _, q := range ws.Questions {
		qByID[q.ID] = q
	}

	type regradeTarget struct {
		paperID    string
		paperLabel string
		pages      []grading.PaperPageState
		results    *[]grading.QuestionResult
		summary    **grading.BatchSummary
	}
	var targets []regradeTarget
	if len(ws.Papers) > 0 && scope == grading.RegradeScopeBatch {
		for i := range ws.Papers {
			if ws.Papers[i].Excluded || len(ws.Papers[i].Results) == 0 {
				continue
			}
			targets = append(targets, regradeTarget{
				paperID:    ws.Papers[i].ID,
				paperLabel: ws.Papers[i].Label,
				pages:      ws.Papers[i].Pages,
				results:    &ws.Papers[i].Results,
				summary:    &ws.Papers[i].Summary,
			})
		}
	} else if len(ws.Papers) > 0 && strings.TrimSpace(paperID) != "" && paperID != reviewWorkspacePaperID {
		idx := findPaperIndex(ws.Papers, paperID)
		if idx < 0 {
			return RegradeResult{}, errors.New("未找到对应的学生试卷。")
		}
		targets = append(targets, regradeTarget{
			paperID:    ws.Papers[idx].ID,
			paperLabel: ws.Papers[idx].Label,
			pages:      ws.Papers[idx].Pages,
			results:    &ws.Papers[idx].Results,
			summary:    &ws.Papers[idx].Summary,
		})
	} else {
		label := strings.TrimSpace(ws.Title)
		if label == "" {
			label = "当前作业"
		}
		targets = append(targets, regradeTarget{
			paperID:    reviewWorkspacePaperID,
			paperLabel: label,
			pages:      workspaceReviewPages(ws),
			results:    &ws.Results,
		})
	}

	cfg := a.state.LoadModelConfig()
	canLLM := len(llm.ParseKeys(cfg.APIKeys)) > 0 || cfg.AllowEmptyKey
	pack, _ := a.resolveSubjectPack(ws.SubjectName)
	profile := grading.ResolveModeProfile(ws.GradingMode, cfg.ParallelLimit)
	client := llm.NewClient()
	guard := llm.NewSpendingGuard(llm.GuardConfig{
		MaxCalls:   cfg.MaxCalls,
		TokenStop:  cfg.TokenStop,
		MaxWorkers: 2,
	})

	var (
		regradedCount     int
		changedCount      int
		preservedTeacher  int
		llmRegradedCount  int
		skippedSubjective int
		changes           []grading.ReviewHistoryChange
	)

	for _, t := range targets {
		results := *t.results
		preservedTeacher += grading.PreservedTeacherStaleCount(ws.Questions, results)
		staleIDs := grading.StaleAutoQuestionIDs(ws.Questions, results)
		if len(staleIDs) == 0 {
			continue
		}
		staleSet := make(map[string]bool, len(staleIDs))
		var subjectiveQs []domain.Question
		for _, qid := range staleIDs {
			staleSet[qid] = true
			if q, ok := qByID[qid]; ok && !grading.IsObjectiveQuestion(q) {
				subjectiveQs = append(subjectiveQs, q)
			}
		}

		// 先用缓存读法重算全部变更的客观题（零模型调用）。
		for i := range results {
			r := &results[i]
			if !staleSet[r.QuestionID] {
				continue
			}
			q := qByID[r.QuestionID]
			if !grading.IsObjectiveQuestion(q) {
				continue
			}
			prevVerdict := r.Verdict
			prevPending := isPendingVerdict(*r)
			if grading.RegradeQuestionLocally(q, r) {
				regradedCount++
				nextPending := isPendingVerdict(*r)
				if prevVerdict != r.Verdict || prevPending != nextPending {
					changedCount++
					changes = append(changes, grading.ReviewHistoryChange{
						PaperID:         t.paperID,
						PaperLabel:      t.paperLabel,
						QuestionID:      q.ID,
						Ordinal:         q.Ordinal,
						FromVerdict:     prevVerdict,
						ToVerdict:       r.Verdict,
						FromNeedsReview: prevPending,
						ToNeedsReview:   nextPending,
					})
				}
			}
		}

		// 变更的主观题：有模型配置与原卷图像时，仅针对这些题目发起局部模型重批。
		if len(subjectiveQs) > 0 {
			if !canLLM || len(t.pages) == 0 {
				skippedSubjective += len(subjectiveQs)
			} else {
				fresh, err := a.regradeSubjectiveQuestions(ws, t.paperID, t.pages, subjectiveQs, cfg, pack, profile, guard, client)
				if err != nil {
					skippedSubjective += len(subjectiveQs)
				} else {
					prevByID := make(map[string]grading.QuestionResult, len(results))
					for _, old := range results {
						prevByID[old.QuestionID] = old
					}
					subSet := make(map[string]bool, len(subjectiveQs))
					for _, q := range subjectiveQs {
						subSet[q.ID] = true
					}
					results = grading.MergeRegradeResults(results, fresh, subSet)
					for _, fr := range fresh {
						if !subSet[fr.QuestionID] {
							continue
						}
						old, existed := prevByID[fr.QuestionID]
						if existed && grading.HasTeacherDecision(old) {
							continue
						}
						regradedCount++
						llmRegradedCount++
						prevPending := existed && isPendingVerdict(old)
						nextPending := isPendingVerdict(fr)
						if !existed || old.Verdict != fr.Verdict || prevPending != nextPending {
							changedCount++
							q := qByID[fr.QuestionID]
							changes = append(changes, grading.ReviewHistoryChange{
								PaperID:         t.paperID,
								PaperLabel:      t.paperLabel,
								QuestionID:      q.ID,
								Ordinal:         q.Ordinal,
								FromVerdict:     old.Verdict,
								ToVerdict:       fr.Verdict,
								FromNeedsReview: prevPending,
								ToNeedsReview:   nextPending,
							})
						}
					}
				}
			}
		}

		*t.results = results
		if t.summary != nil {
			s := grading.SummarizeResults(results)
			*t.summary = &s
		}
	}

	if regradedCount == 0 && preservedTeacher == 0 && skippedSubjective == 0 {
		return RegradeResult{
			State:   buildReviewState(ws),
			Scope:   scope,
			Message: "没有检测到需要局部重批的变更题目。",
		}, nil
	}

	scopeText := "当前卷"
	if scope == grading.RegradeScopeBatch {
		scopeText = "整批"
	}
	msg := fmt.Sprintf("%s局部重批完成：重算 %d 题（结论变化 %d 题），保留教师改判 %d 题", scopeText, regradedCount, changedCount, preservedTeacher)
	if llmRegradedCount > 0 {
		msg += fmt.Sprintf("，模型重批主观题 %d 题", llmRegradedCount)
	}
	if skippedSubjective > 0 {
		msg += fmt.Sprintf("，跳过主观题 %d 题（未配置模型或缺少原卷图）", skippedSubjective)
	}

	entry := newReviewHistoryEntry("regrade", scope, msg)
	if scope == grading.RegradeScopePaper && len(targets) == 1 {
		entry.PaperID = targets[0].paperID
		entry.PaperLabel = targets[0].paperLabel
	}
	entry.RegradedCount = regradedCount
	entry.ChangedCount = changedCount
	entry.PreservedTeacherCount = preservedTeacher
	entry.Changes = changes
	recordReviewHistory(&ws, entry)

	ws.UpdatedAt = nowStamp()
	if err := a.saveWorkspace(ws); err != nil {
		return RegradeResult{}, err
	}
	return RegradeResult{
		State:                 buildReviewState(ws),
		Scope:                 scope,
		RegradedCount:         regradedCount,
		ChangedCount:          changedCount,
		PreservedTeacherCount: preservedTeacher,
		LLMRegradedCount:      llmRegradedCount,
		SkippedSubjective:     skippedSubjective,
		Message:               msg,
	}, nil
}

func (a *App) regradeSubjectiveQuestions(
	ws store.WorkspaceState,
	paperID string,
	pages []grading.PaperPageState,
	questions []domain.Question,
	cfg store.ModelConfig,
	pack *domain.SubjectPack,
	profile grading.ModeProfile,
	guard *llm.SpendingGuard,
	client *llm.Client,
) ([]grading.QuestionResult, error) {
	var images []llm.ImageInput
	for i, page := range pages {
		if page.Blank || strings.TrimSpace(page.Path) == "" {
			continue
		}
		imgBytes, err := loadAndNormalizeSheetImage(page.Path, ws.Paper)
		if err != nil {
			continue
		}
		img := llm.ImageInput{Tag: fmt.Sprintf("regrade-%s-p%d", paperID, i+1), MIME: "image/jpeg", Data: imgBytes}
		img.Prepare()
		images = append(images, img)
	}
	if len(images) == 0 {
		return nil, errors.New("缺少可用于重批的原卷图像")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	reader := func(callCtx context.Context, group []domain.Question, isReview bool) (map[string]grading.ReadingItem, error) {
		baseURL, modelID, keys := cfg.BaseURL, cfg.Model, cfg.APIKeys
		if isReview && strings.TrimSpace(cfg.ReviewModel) != "" {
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
			Images:        images,
		}
		resp, callErr := guard.Execute(callCtx, req, client.CallOpenAI)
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
	results, _, err := grading.GradeQuestions(ctx, pack, questions, nil, reader, grading.PipelineOptions{
		MaxWorkers: 1,
		GroupSize:  maxInt(1, profile.GroupSize),
		EnableDual: profile.EnableDual,
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}
