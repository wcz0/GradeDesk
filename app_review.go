package main

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
	"github.com/wcz0/gradedesk/internal/pdf"
	"github.com/wcz0/gradedesk/internal/store"
)

// ── 第 4 步：原卷核对（Step4ReviewView 后端绑定） ──

// reviewWorkspacePaperID 是无学生试卷列表时（离线示范/单卷批改）核对视图使用的虚拟卷标识。
const reviewWorkspacePaperID = "workspace"

// ReviewQuestion 描述核对视图中一道题的套印落点、批改结论与双审对比信息。
type ReviewQuestion struct {
	ID             string                    `json:"id"`
	Ordinal        int                       `json:"ordinal"`
	Page           int                       `json:"page"`
	Type           string                    `json:"type,omitempty"`
	Prompt         string                    `json:"prompt,omitempty"`
	Answer         string                    `json:"answer,omitempty"`
	Rubric         string                    `json:"rubric,omitempty"`
	MarkBox        domain.NormBox            `json:"mark_box"`
	HasResult      bool                      `json:"has_result"`
	Verdict        string                    `json:"verdict,omitempty"`
	Pending        bool                      `json:"pending"`
	Transcription  string                    `json:"transcription,omitempty"`
	ReviewReason   string                    `json:"review_reason,omitempty"`
	CropEdgeRisk   bool                      `json:"crop_edge_risk,omitempty"`
	Primary        grading.ReadingItem       `json:"primary"`
	DualReview     *grading.DualReviewRecord `json:"dual_review,omitempty"`
	Overridden     bool                      `json:"overridden"`
	CanUndo        bool                      `json:"can_undo"`
	CanRestore     bool                      `json:"can_restore"`
	TeacherVerdict string                    `json:"teacher_verdict,omitempty"`
	Revision       int                       `json:"revision,omitempty"`
	GradedRevision int                       `json:"graded_revision,omitempty"`
	// NeedsRegrade 表示标准答案/评分要点已更新且该题尚无教师改判，等待局部重批。
	NeedsRegrade bool `json:"needs_regrade"`
}

// ReviewPaper 描述核对视图中一份学生卷及其逐题核对信息。
type ReviewPaper struct {
	ID            string                   `json:"id"`
	Label         string                   `json:"label"`
	StudentName   string                   `json:"student_name,omitempty"`
	StudentNo     string                   `json:"student_no,omitempty"`
	Excluded      bool                     `json:"excluded"`
	ExcludeReason string                   `json:"exclude_reason,omitempty"`
	Status        string                   `json:"status"`
	Error         string                   `json:"error,omitempty"`
	Pages         []grading.PaperPageState `json:"pages"`
	Summary       *grading.BatchSummary    `json:"summary,omitempty"`
	Questions     []ReviewQuestion         `json:"questions"`
}

// ReviewState 返回第 4 步原卷核对视图所需的全部状态（落点框、偏移、双审信息与撤销状态）。
type ReviewState struct {
	Title       string           `json:"title"`
	SubjectName string           `json:"subject_name,omitempty"`
	Paper       domain.PaperSize `json:"paper"`
	CalShifts   []float64        `json:"cal_shifts"`
	OffsetXMM   float64          `json:"offset_x_mm"`
	OffsetYMM   float64          `json:"offset_y_mm"`
	Source      string           `json:"source"` // papers | workspace
	UpdatedAt   string           `json:"updated_at"`
	Papers      []ReviewPaper    `json:"papers"`
	// History 为标准答案/评分要点修改与局部重批的改动记录（最新在前）。
	History []grading.ReviewHistoryEntry `json:"history"`
}

// buildReviewQuestions 将题目定义与某份学生卷的批改结果合并为核对视图逐题信息；
// 套印落点统一复用 markBoxForQuestion，确保预览与套印 PDF 使用完全一致的坐标。
func buildReviewQuestions(questions []domain.Question, results []grading.QuestionResult) []ReviewQuestion {
	byID := make(map[string]grading.QuestionResult, len(results))
	for _, r := range results {
		byID[r.QuestionID] = r
	}
	out := make([]ReviewQuestion, 0, len(questions))
	for i, q := range questions {
		item := ReviewQuestion{
			ID:       q.ID,
			Ordinal:  q.Ordinal,
			Page:     q.Page,
			Type:     q.Type,
			Prompt:   q.Prompt,
			Answer:   q.Answer,
			Rubric:   q.Rubric,
			MarkBox:  markBoxForQuestion(q, i),
			Revision: q.Revision,
		}
		if item.Ordinal <= 0 {
			item.Ordinal = i + 1
		}
		if item.Page <= 0 {
			item.Page = 1
		}
		if r, ok := byID[q.ID]; ok {
			item.HasResult = true
			item.Verdict = string(r.Verdict)
			item.Pending = isPendingVerdict(r)
			item.Transcription = r.Transcription
			item.ReviewReason = r.ReviewReason
			item.CropEdgeRisk = r.CropEdgeRisk
			item.Primary = r.Primary
			item.DualReview = r.DualReview
			item.Overridden = r.TeacherActive
			item.GradedRevision = r.GradedRevision
			item.NeedsRegrade = !grading.HasTeacherDecision(r) && r.GradedRevision != q.Revision
			item.CanUndo = r.TeacherActive && r.Original != nil && grading.ValidVerdict(r.Original.Verdict)
			item.CanRestore = !r.TeacherActive && r.Original != nil && grading.ValidVerdict(r.TeacherVerdict)
			if grading.ValidVerdict(r.TeacherVerdict) {
				item.TeacherVerdict = string(r.TeacherVerdict)
			}
		}
		out = append(out, item)
	}
	return out
}

func sheetPagesAsPaperPages(sheets []store.SheetState, baseOnly bool) []grading.PaperPageState {
	pages := make([]grading.PaperPageState, 0, len(sheets))
	for _, s := range sheets {
		if baseOnly && s.Kind != SheetKindBase {
			continue
		}
		pages = append(pages, grading.PaperPageState{
			Path:   s.Path,
			Name:   s.Name,
			Width:  s.Width,
			Height: s.Height,
			Bytes:  s.Bytes,
		})
	}
	return pages
}

// workspaceReviewPages 返回工作区虚拟卷的可预览页面：优先第 1 步空白底图，缺失时回退全部底图页。
func workspaceReviewPages(ws store.WorkspaceState) []grading.PaperPageState {
	pages := sheetPagesAsPaperPages(ws.Sheets, true)
	if len(pages) == 0 {
		pages = sheetPagesAsPaperPages(ws.Sheets, false)
	}
	return pages
}

// buildReviewState 从工作区状态构建核对视图快照：有整班学生卷时逐卷核对，否则回退到当前工作区结果。
func buildReviewState(ws store.WorkspaceState) ReviewState {
	st := ReviewState{
		Title:       ws.Title,
		SubjectName: ws.SubjectName,
		Paper:       ws.Paper,
		CalShifts:   ws.CalShifts,
		OffsetXMM:   ws.MarkOffsetXMM,
		OffsetYMM:   ws.MarkOffsetYMM,
		UpdatedAt:   ws.UpdatedAt,
		Papers:      make([]ReviewPaper, 0, len(ws.Papers)),
		History:     append([]grading.ReviewHistoryEntry{}, ws.ReviewHistory...),
	}
	if len(ws.Papers) > 0 {
		st.Source = "papers"
		for _, p := range ws.Papers {
			pages := make([]grading.PaperPageState, len(p.Pages))
			copy(pages, p.Pages)
			st.Papers = append(st.Papers, ReviewPaper{
				ID:            p.ID,
				Label:         p.Label,
				StudentName:   p.StudentName,
				StudentNo:     p.StudentNo,
				Excluded:      p.Excluded,
				ExcludeReason: p.ExcludeReason,
				Status:        p.Status,
				Error:         p.Error,
				Pages:         pages,
				Summary:       p.Summary,
				Questions:     buildReviewQuestions(ws.Questions, p.Results),
			})
		}
		return st
	}
	st.Source = "workspace"
	pages := workspaceReviewPages(ws)
	summary := grading.SummarizeResults(ws.Results)
	label := strings.TrimSpace(ws.Title)
	if label == "" {
		label = "当前作业"
	}
	status := grading.PaperPending
	if len(ws.Results) > 0 {
		status = grading.PaperDone
	}
	st.Papers = append(st.Papers, ReviewPaper{
		ID:        reviewWorkspacePaperID,
		Label:     label,
		Status:    status,
		Pages:     pages,
		Summary:   &summary,
		Questions: buildReviewQuestions(ws.Questions, ws.Results),
	})
	return st
}

// GetReviewState 返回第 4 步原卷核对视图状态（学生卷列表、逐题落点与双审信息、整批偏移）。
func (a *App) GetReviewState() ReviewState {
	return buildReviewState(a.state.LoadWorkspace())
}

// reviewTarget 描述核对改判操作作用的批改结果切片及其所属汇总字段。
type reviewTarget struct {
	results *[]grading.QuestionResult
	summary **grading.BatchSummary
}

func reviewTargetFor(ws *store.WorkspaceState, paperID string) (reviewTarget, error) {
	paperID = strings.TrimSpace(paperID)
	if paperID == "" || paperID == reviewWorkspacePaperID {
		return reviewTarget{results: &ws.Results}, nil
	}
	idx := findPaperIndex(ws.Papers, paperID)
	if idx < 0 {
		return reviewTarget{}, errors.New("未找到对应的学生试卷。")
	}
	return reviewTarget{results: &ws.Papers[idx].Results, summary: &ws.Papers[idx].Summary}, nil
}

func (a *App) commitReviewChange(ws *store.WorkspaceState, target reviewTarget) (ReviewState, error) {
	if target.summary != nil {
		s := grading.SummarizeResults(*target.results)
		*target.summary = &s
	}
	ws.UpdatedAt = nowStamp()
	if err := a.saveWorkspace(*ws); err != nil {
		return ReviewState{}, err
	}
	return buildReviewState(*ws), nil
}

// OverridePaperVerdict 教师在原卷核对视图对单题人工改判（支持整班学生卷或当前工作区结果）。
func (a *App) OverridePaperVerdict(paperID, questionID, verdict string) (ReviewState, error) {
	v := grading.Verdict(strings.TrimSpace(verdict))
	if !grading.ValidVerdict(v) {
		return ReviewState{}, fmt.Errorf("不支持的判分结论：%s", verdict)
	}
	a.papersMu.Lock()
	defer a.papersMu.Unlock()
	ws := a.state.LoadWorkspace()
	target, err := reviewTargetFor(&ws, paperID)
	if err != nil {
		return ReviewState{}, err
	}
	var recorded *store.ReviewJournalEvent
	found := false
	for i := range *target.results {
		if (*target.results)[i].QuestionID == questionID {
			cur := &(*target.results)[i]
			ev := store.ReviewJournalEvent{
				ProjectID:        learningProjectID(ws),
				PaperID:          paperID,
				QuestionID:       questionID,
				Action:           "override",
				AIPrimaryVerdict: string(cur.Primary.Verdict),
				FinalVerdict:     string(v),
				WasPending:       isPendingVerdict(*cur),
			}
			if ev.AIPrimaryVerdict == "" && cur.Original != nil {
				ev.AIPrimaryVerdict = string(cur.Original.Verdict)
			}
			if cur.DualReview != nil {
				ev.AISecondaryVerdict = string(cur.DualReview.Secondary.Verdict)
			}
			cur.ApplyTeacherVerdict(v)
			recorded = &ev
			found = true
			break
		}
	}
	if !found {
		return ReviewState{}, errors.New("未找到对应题目的批改记录，请先完成批改。")
	}
	st, err := a.commitReviewChange(&ws, target)
	if err == nil && recorded != nil {
		_ = a.classrooms.RecordReviewEvent(*recorded)
	}
	return st, err
}

// UndoPaperVerdict 撤销单题当前生效的教师改判，恢复到改判前的 AI 判定。
func (a *App) UndoPaperVerdict(paperID, questionID string) (ReviewState, error) {
	a.papersMu.Lock()
	defer a.papersMu.Unlock()
	ws := a.state.LoadWorkspace()
	target, err := reviewTargetFor(&ws, paperID)
	if err != nil {
		return ReviewState{}, err
	}
	found := false
	for i := range *target.results {
		if (*target.results)[i].QuestionID == questionID {
			if !(*target.results)[i].UndoTeacherVerdict() {
				return ReviewState{}, errors.New("该题没有可撤销的教师改判。")
			}
			found = true
			break
		}
	}
	if !found {
		return ReviewState{}, errors.New("未找到对应题目的批改记录。")
	}
	st, err := a.commitReviewChange(&ws, target)
	if err == nil {
		_ = a.classrooms.RecordReviewEvent(store.ReviewJournalEvent{
			ProjectID:  learningProjectID(ws),
			PaperID:    paperID,
			QuestionID: questionID,
			Action:     "undo",
		})
	}
	return st, err
}

// RestorePaperVerdict 重新应用单题被撤销的教师改判。
func (a *App) RestorePaperVerdict(paperID, questionID string) (ReviewState, error) {
	a.papersMu.Lock()
	defer a.papersMu.Unlock()
	ws := a.state.LoadWorkspace()
	target, err := reviewTargetFor(&ws, paperID)
	if err != nil {
		return ReviewState{}, err
	}
	found := false
	for i := range *target.results {
		if (*target.results)[i].QuestionID == questionID {
			if !(*target.results)[i].RestoreTeacherVerdict() {
				return ReviewState{}, errors.New("该题没有可恢复的教师改判。")
			}
			found = true
			break
		}
	}
	if !found {
		return ReviewState{}, errors.New("未找到对应题目的批改记录。")
	}
	st, err := a.commitReviewChange(&ws, target)
	if err == nil {
		_ = a.classrooms.RecordReviewEvent(store.ReviewJournalEvent{
			ProjectID:  learningProjectID(ws),
			PaperID:    paperID,
			QuestionID: questionID,
			Action:     "restore",
		})
	}
	return st, err
}

func validateMarkOffset(v float64, axis string) (float64, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("%s 轴偏移必须是有限数字。", axis)
	}
	if math.Abs(v) > store.MaxMarkOffsetMM {
		return 0, fmt.Errorf("%s 轴偏移需在 -%.0f 到 %.0f 毫米之间。", axis, store.MaxMarkOffsetMM, store.MaxMarkOffsetMM)
	}
	return math.Round(v*100) / 100, nil
}

// SaveMarkOffset 保存整批套印批注的全局 X/Y 偏移（毫米），预览与所有套印导出共用。
func (a *App) SaveMarkOffset(xMM, yMM float64) (ReviewState, error) {
	x, err := validateMarkOffset(xMM, "X")
	if err != nil {
		return ReviewState{}, err
	}
	y, err := validateMarkOffset(yMM, "Y")
	if err != nil {
		return ReviewState{}, err
	}
	a.papersMu.Lock()
	defer a.papersMu.Unlock()
	ws := a.state.LoadWorkspace()
	ws.MarkOffsetXMM = x
	ws.MarkOffsetYMM = y
	ws.UpdatedAt = nowStamp()
	if err := a.saveWorkspace(ws); err != nil {
		return ReviewState{}, err
	}
	_ = a.classrooms.RecordReviewEvent(store.ReviewJournalEvent{
		ProjectID: learningProjectID(ws),
		Action:    "offset",
		OffsetXMM: x,
		OffsetYMM: y,
	})
	return buildReviewState(ws), nil
}

// GetReviewJournalStats 返回本机 SQLite 复核统计指标与最近流水（不自动上传）。
func (a *App) GetReviewJournalStats(limit int) (store.ReviewJournalStats, error) {
	return a.classrooms.GetReviewJournalStats(limit)
}

// buildReviewOverlaySheets 按题目页码将学生卷批改结果拆分为逐页套印批注。
func buildReviewOverlaySheets(ws store.WorkspaceState, results []grading.QuestionResult, pageCount int) []pdf.OverlaySheet {
	byID := make(map[string]grading.QuestionResult, len(results))
	for _, r := range results {
		byID[r.QuestionID] = r
	}
	maxPage := pageCount
	for _, q := range ws.Questions {
		if q.Page > maxPage {
			maxPage = q.Page
		}
	}
	if maxPage < 1 {
		maxPage = 1
	}
	marks := make([][]pdf.MarkItem, maxPage)
	for i, q := range ws.Questions {
		page := q.Page
		if page <= 0 {
			page = 1
		}
		if page > maxPage {
			continue
		}
		r, ok := byID[q.ID]
		if !ok {
			continue
		}
		verdict := string(r.Verdict)
		if isPendingVerdict(r) {
			verdict = string(grading.VerdictNeedsReview)
		}
		marks[page-1] = append(marks[page-1], pdf.MarkItem{
			QuestionID: q.ID,
			Verdict:    verdict,
			MarkBox:    markBoxForQuestion(q, i),
		})
	}
	sheets := make([]pdf.OverlaySheet, 0, maxPage)
	for p := 0; p < maxPage; p++ {
		items := marks[p]
		if items == nil {
			items = []pdf.MarkItem{}
		}
		sheets = append(sheets, pdf.OverlaySheet{SheetNo: p + 1, Marks: items})
	}
	return sheets
}

// ExportReviewOverlayPDF 导出核对视图当前学生卷的红笔套印 PDF（与预览共用落点框、结论与 X/Y 偏移）。
func (a *App) ExportReviewOverlayPDF(paperID, filename string) (string, error) {
	paperID = strings.TrimSpace(paperID)
	if paperID == "" || paperID == reviewWorkspacePaperID {
		return a.ExportOverlayPDF(filename)
	}
	ws := a.state.LoadWorkspace()
	idx := findPaperIndex(ws.Papers, paperID)
	if idx < 0 {
		return "", errors.New("未找到对应的学生试卷。")
	}
	paper := ws.Papers[idx]
	if len(paper.Results) == 0 {
		return "", errors.New("该试卷还没有可导出的批改结果，请先完成批改。")
	}
	sheets := buildReviewOverlaySheets(ws, paper.Results, len(paper.Pages))
	data := pdf.WriteOverlayPDF(
		sheets,
		ws.Paper,
		[2]float64{ws.MarkOffsetXMM, ws.MarkOffsetYMM},
		ws.CalShifts,
		pdf.DuplexNone,
	)
	if strings.TrimSpace(filename) == "" {
		filename = "review-overlay.pdf"
	}
	path, err := writePrintPDF(a.dataDir, "prints", filename, "review-overlay.pdf", data)
	if err != nil {
		return "", err
	}
	return path, nil
}
