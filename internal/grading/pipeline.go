package grading

import (
	"context"
	"sync"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/subjects"
)

// GroupReader 抽象单组题目的识别调用（可由 llm.SpendingGuard 驱动或单元测试注入）。
type GroupReader func(ctx context.Context, group []domain.Question, isReview bool) (map[string]ReadingItem, error)

// PipelineOptions 控制并发度、题组大小与双审开关。
type PipelineOptions struct {
	MaxWorkers int
	GroupSize  int
	EnableDual bool
}

// GradeQuestions 对一批题目按题组并发执行识别、本地判分、可选双审仲裁及墨迹裁边风险标记。
func GradeQuestions(
	ctx context.Context,
	pack *domain.SubjectPack,
	questions []domain.Question,
	cropRisks map[string]bool,
	reader GroupReader,
	opts PipelineOptions,
) ([]QuestionResult, BatchSummary, error) {
	if opts.MaxWorkers <= 0 {
		opts.MaxWorkers = 4
	}
	if opts.GroupSize <= 0 {
		opts.GroupSize = 5
	}

	// 应用学科纯数据规则（不原地修改输入切片）。
	effective, err := subjects.ApplyRules(pack, questions)
	if err != nil {
		return nil, BatchSummary{}, err
	}

	results := make([]QuestionResult, len(effective))
	groups := make([][]int, 0, (len(effective)+opts.GroupSize-1)/opts.GroupSize)
	for i := 0; i < len(effective); i += opts.GroupSize {
		end := i + opts.GroupSize
		if end > len(effective) {
			end = len(effective)
		}
		idxs := make([]int, 0, end-i)
		for j := i; j < end; j++ {
			idxs = append(idxs, j)
		}
		groups = append(groups, idxs)
	}

	sem := make(chan struct{}, opts.MaxWorkers)
	var wg sync.WaitGroup
	var firstErr error
	var errMu sync.Mutex
	setErr := func(e error) {
		if e == nil {
			return
		}
		errMu.Lock()
		if firstErr == nil {
			firstErr = e
		}
		errMu.Unlock()
	}

	for _, idxs := range groups {
		idxs := idxs
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				setErr(ctx.Err())
				return
			}

			qs := make([]domain.Question, len(idxs))
			for k, idx := range idxs {
				qs[k] = effective[idx]
			}
			readings, callErr := reader(ctx, qs, false)
			if callErr != nil {
				setErr(callErr)
			}

			needDual := make([]int, 0)
			for _, idx := range idxs {
				q := effective[idx]
				r, ok := readings[q.ID]
				if !ok {
					r = ReadingItem{ID: q.ID, RequestFailed: true}
				}
				verdict, needsRev, reason := EvaluateLocal(q, r)
				edgeRisk := cropRisks[q.ID]
				if edgeRisk {
					needsRev = true
					if reason == "" {
						reason = "题框边缘检测到疑似越界墨迹"
					}
				}
				if ownRisk, ownNote := ValidateReadingOwnership(q, r, effective, nil); ownRisk {
					needsRev = true
					if reason == "" {
						reason = ownNote
					}
				}
				results[idx] = QuestionResult{
					QuestionID:     q.ID,
					Verdict:        verdict,
					GradedRevision: q.Revision,
					Transcription:  r.Transcription,
					NeedsReview:    needsRev,
					ReviewReason:   reason,
					CropEdgeRisk:   edgeRisk,
					Primary:        r,
				}
				if opts.EnableDual && needsRev {
					needDual = append(needDual, idx)
				}
			}

			if len(needDual) == 0 {
				return
			}
			reviewQs := make([]domain.Question, len(needDual))
			for k, idx := range needDual {
				reviewQs[k] = effective[idx]
			}
			secondMap, secErr := reader(ctx, reviewQs, true)
			if secErr != nil {
				setErr(secErr)
			}
			for _, idx := range needDual {
				q := effective[idx]
				sec, hasSec := secondMap[q.ID]
				dual := Arbitrate(q, results[idx].Primary, sec, hasSec)
				results[idx].DualReview = &dual
				results[idx].Verdict = dual.FinalVerdict
				if dual.FinalVerdict == VerdictNeedsReview {
					results[idx].NeedsReview = true
					results[idx].ReviewReason = dual.Note
				} else if !results[idx].CropEdgeRisk {
					results[idx].NeedsReview = false
					results[idx].ReviewReason = dual.Note
				}
			}
		}()
	}
	wg.Wait()

	var summary BatchSummary
	summary.Total = len(results)
	for _, r := range results {
		switch r.Verdict {
		case VerdictCorrect:
			summary.Correct++
		case VerdictPartial:
			summary.Partial++
		case VerdictIncorrect:
			summary.Incorrect++
		case VerdictBlank:
			summary.Blank++
		default:
			summary.NeedsReview++
		}
	}
	return results, summary, firstErr
}
