package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/wcz0/gradedesk/internal/classroom"
	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
	"github.com/wcz0/gradedesk/internal/llm"
	"github.com/wcz0/gradedesk/internal/pdf"
	"github.com/wcz0/gradedesk/internal/store"
	"github.com/wcz0/gradedesk/internal/vision"
)

const (
	// eventGradingTask 推送整班后台批改任务进度快照（GradingTaskState）。
	eventGradingTask = "grading:task"
	// eventGradingPaper 在单份学生试卷批改结束后推送更新后的试卷（grading.PaperState）。
	eventGradingPaper = "grading:paper"
	// paperMaxHeaderLen 限制单份试卷卷头识别文本长度。
	paperMaxHeaderLen = 200
)

// GradingTaskState 描述整班后台批改任务的实时进度（Wails Events 与 GetGradingTask 同步）。
type GradingTaskState struct {
	Running         bool   `json:"running"`
	Mode            string `json:"mode,omitempty"`
	Total           int    `json:"total"`
	Completed       int    `json:"completed"`
	Failed          int    `json:"failed"`
	Cancelled       int    `json:"cancelled"`
	Active          string `json:"active,omitempty"`
	Percent         int    `json:"percent"`
	CancelRequested bool   `json:"cancel_requested,omitempty"`
	StartedAt       string `json:"started_at,omitempty"`
	FinishedAt      string `json:"finished_at,omitempty"`
	Message         string `json:"message,omitempty"`
}

// ── 第 3 步：整班扫描件拆分、卷头配对与并发批改任务 ──

func (a *App) pickPaperFiles(title string) ([]string, error) {
	ctx := a.appContext()
	if ctx == nil {
		return nil, errors.New("窗口尚未就绪，暂时无法打开文件选择对话框。")
	}
	paths, err := wailsruntime.OpenMultipleFilesDialog(ctx, wailsruntime.OpenDialogOptions{
		Title: title,
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "试卷扫描件 (*.pdf;*.jpg;*.jpeg;*.png)", Pattern: "*.pdf;*.jpg;*.jpeg;*.png"},
			{DisplayName: "扫描版 PDF (*.pdf)", Pattern: "*.pdf"},
			{DisplayName: "图片 (*.jpg;*.jpeg;*.png)", Pattern: "*.jpg;*.jpeg;*.png"},
		},
	})
	if err != nil {
		return nil, err
	}
	if paths == nil {
		return []string{}, nil
	}
	return paths, nil
}

// PickPaperFiles 打开系统原生文件选择对话框，一次选择整班学生试卷扫描件（图片或扫描版 PDF）。
func (a *App) PickPaperFiles() ([]string, error) {
	return a.pickPaperFiles("选择整班学生试卷扫描件（可多选图片或扫描版 PDF）")
}

// PickLatePaperFiles 打开系统原生文件选择对话框，仅选择补交学生试卷扫描件（用于追加到已批改批次）。
func (a *App) PickLatePaperFiles() ([]string, error) {
	return a.pickPaperFiles("选择补交学生试卷扫描件（仅补交学生卷，可多选图片或扫描版 PDF）")
}

// ImportPaperStack 导入整叠学生试卷扫描件（图片或内嵌 JPEG 的扫描版 PDF）。
// duplex=true 时按扫描顺序每两页（正面/背面）拆分为同一学生的一份试卷；duplex=false 时每页单独成卷。
// 页面会自动规范化并计算墨迹覆盖率，整份试卷均为空白页时自动标记排除（blank）；原始文件不会被修改。
// loadPaperPages 读取并规范化一批图片或扫描版 PDF 为试卷页面；单个文件失败记入 failures 并继续处理其余文件。
func (a *App) loadPaperPages(paths []string) ([]grading.PaperPageState, []string) {
	var pages []grading.PaperPageState
	var failures []string
	for _, raw := range paths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		name := filepath.Base(p)
		if strings.EqualFold(filepath.Ext(p), ".pdf") {
			info, statErr := os.Stat(p)
			if statErr != nil {
				failures = append(failures, fmt.Sprintf("%s：无法读取文件", name))
				continue
			}
			if info.Size() > sheetMaxPDFBytes {
				failures = append(failures, fmt.Sprintf("%s：文件过大（%.1f MB），请拆分后再导入", name, float64(info.Size())/(1<<20)))
				continue
			}
			source, readErr := os.ReadFile(p)
			if readErr != nil {
				failures = append(failures, fmt.Sprintf("%s：无法读取文件", name))
				continue
			}
			jpegs, extractErr := pdf.ExtractEmbeddedJPEGs(source)
			if extractErr != nil {
				failures = append(failures, fmt.Sprintf("%s：未检测到内嵌扫描图像，矢量 PDF 请先导出为图片后再导入", name))
				continue
			}
			for i, jpg := range jpegs {
				page, err := a.storePaperImage(jpg, fmt.Sprintf("%s 第 %d 页", name, i+1))
				if err != nil {
					failures = append(failures, fmt.Sprintf("%s 第 %d 页：%s", name, i+1, err.Error()))
					continue
				}
				pages = append(pages, page)
			}
			continue
		}
		data, readErr := readSheetSourceFile(p)
		if readErr != nil {
			failures = append(failures, fmt.Sprintf("%s：%s", name, readErr.Error()))
			continue
		}
		page, storeErr := a.storePaperImage(data, name)
		if storeErr != nil {
			failures = append(failures, fmt.Sprintf("%s：%s", name, storeErr.Error()))
			continue
		}
		pages = append(pages, page)
	}
	return pages, failures
}

// ImportPaperStack 导入整叠学生试卷扫描件（图片或内嵌 JPEG 的扫描版 PDF）。
// duplex=true 时按扫描顺序每两页（正面/背面）拆分为同一学生的一份试卷；duplex=false 时每页单独成卷。
// 页面会自动规范化并计算墨迹覆盖率，整份试卷均为空白页时自动标记排除（blank）；原始文件不会被修改。
func (a *App) ImportPaperStack(paths []string, duplex bool) (store.WorkspaceState, error) {
	if len(paths) == 0 {
		return store.WorkspaceState{}, errors.New("未选择任何文件。")
	}
	pages, failures := a.loadPaperPages(paths)
	if len(pages) == 0 {
		if len(failures) > 0 {
			return store.WorkspaceState{}, errors.New(strings.Join(failures, "；"))
		}
		return store.WorkspaceState{}, errors.New("没有可导入的试卷扫描页。")
	}

	imported := grading.SplitPapers(pages, duplex, uuid.NewString)
	a.papersMu.Lock()
	ws := a.state.LoadWorkspace()
	ws.Papers = append(ws.Papers, imported...)
	ws.UpdatedAt = nowStamp()
	saveErr := a.saveWorkspace(ws)
	a.papersMu.Unlock()
	if saveErr != nil {
		return store.WorkspaceState{}, saveErr
	}
	if len(failures) > 0 {
		return ws, errors.New(strings.Join(failures, "；"))
	}
	return ws, nil
}

// GetPaperPagePreview 返回指定试卷某页（从 0 开始）的缩略图 JPEG Data URL；
// 工作区虚拟卷（workspace）回退到第 1 步底图页面，用于第 4 步原卷核对预览。
func (a *App) GetPaperPagePreview(paperID string, pageIndex, maxEdge int) (string, error) {
	ws := a.state.LoadWorkspace()
	var pages []grading.PaperPageState
	if strings.TrimSpace(paperID) == reviewWorkspacePaperID {
		pages = workspaceReviewPages(ws)
	} else {
		idx := findPaperIndex(ws.Papers, paperID)
		if idx < 0 {
			return "", errors.New("未找到对应的学生试卷。")
		}
		pages = ws.Papers[idx].Pages
	}
	if pageIndex < 0 || pageIndex >= len(pages) {
		return "", errors.New("试卷页码超出范围。")
	}
	raw, err := os.ReadFile(pages[pageIndex].Path)
	if err != nil {
		return "", fmt.Errorf("无法读取试卷页面文件：%w", err)
	}
	return previewImageDataURL(raw, maxEdge)
}

// SetPaperExcluded 手动排除（标记废卷）或恢复某份学生试卷。
func (a *App) SetPaperExcluded(paperID string, excluded bool) (store.WorkspaceState, error) {
	a.papersMu.Lock()
	defer a.papersMu.Unlock()
	ws := a.state.LoadWorkspace()
	idx := findPaperIndex(ws.Papers, paperID)
	if idx < 0 {
		return store.WorkspaceState{}, errors.New("未找到对应的学生试卷。")
	}
	paper := &ws.Papers[idx]
	paper.Excluded = excluded
	if excluded {
		paper.ExcludeReason = "void"
	} else {
		paper.ExcludeReason = ""
		if paper.Status == "" {
			paper.Status = grading.PaperPending
		}
	}
	ws.UpdatedAt = nowStamp()
	if err := a.saveWorkspace(ws); err != nil {
		return store.WorkspaceState{}, err
	}
	return ws, nil
}

// SavePaperHeader 保存某份试卷的卷头文字，同时清除旧的自动配对结果，等待重新批量配对或手动指定。
func (a *App) SavePaperHeader(paperID, headerText string) (store.WorkspaceState, error) {
	a.papersMu.Lock()
	defer a.papersMu.Unlock()
	ws := a.state.LoadWorkspace()
	idx := findPaperIndex(ws.Papers, paperID)
	if idx < 0 {
		return store.WorkspaceState{}, errors.New("未找到对应的学生试卷。")
	}
	text := strings.TrimSpace(headerText)
	if runes := []rune(text); len(runes) > paperMaxHeaderLen {
		text = string(runes[:paperMaxHeaderLen])
	}
	paper := &ws.Papers[idx]
	paper.HeaderText = text
	paper.StudentID = ""
	paper.StudentName = ""
	paper.StudentNo = ""
	paper.MatchStatus = ""
	paper.MatchScore = 0
	paper.MatchReason = ""
	paper.MatchCandidates = nil
	ws.UpdatedAt = nowStamp()
	if err := a.saveWorkspace(ws); err != nil {
		return store.WorkspaceState{}, err
	}
	return ws, nil
}

// AssignPaperStudent 手动将某份试卷指定给班级名单中的学生；studentID 为空表示清除指定。
func (a *App) AssignPaperStudent(paperID, classID, studentID string) (store.WorkspaceState, error) {
	studentID = strings.TrimSpace(studentID)
	var target *domain.Student
	if studentID != "" {
		items, err := a.classrooms.List(true)
		if err != nil {
			return store.WorkspaceState{}, err
		}
		for _, c := range items {
			if c.ID != classID {
				continue
			}
			for i := range c.Students {
				if c.Students[i].ID == studentID {
					chosen := c.Students[i]
					target = &chosen
					break
				}
			}
			break
		}
		if target == nil {
			return store.WorkspaceState{}, errors.New("未找到对应的班级学生。")
		}
	}
	a.papersMu.Lock()
	defer a.papersMu.Unlock()
	ws := a.state.LoadWorkspace()
	idx := findPaperIndex(ws.Papers, paperID)
	if idx < 0 {
		return store.WorkspaceState{}, errors.New("未找到对应的学生试卷。")
	}
	paper := &ws.Papers[idx]
	paper.MatchCandidates = nil
	if target == nil {
		paper.StudentID = ""
		paper.StudentName = ""
		paper.StudentNo = ""
		paper.MatchStatus = ""
		paper.MatchScore = 0
		paper.MatchReason = ""
	} else {
		paper.StudentID = target.ID
		paper.StudentName = target.Name
		paper.StudentNo = target.Number
		paper.MatchStatus = "manual"
		paper.MatchScore = 1
		paper.MatchReason = "教师手动指定"
	}
	ws.UpdatedAt = nowStamp()
	if err := a.saveWorkspace(ws); err != nil {
		return store.WorkspaceState{}, err
	}
	return ws, nil
}

// rosterForClass 返回指定班级的学生名单，供卷头配对复用。
func (a *App) rosterForClass(classID string) ([]domain.Student, error) {
	items, err := a.classrooms.List(true)
	if err != nil {
		return nil, err
	}
	for _, c := range items {
		if c.ID == classID {
			return c.Students, nil
		}
	}
	return nil, errors.New("未找到对应班级，请先在「班级名单」中创建班级。")
}

// applyRosterMatch 用一名学生的卷头文字与班级名单匹配，并写回试卷的配对字段。
func applyRosterMatch(paper *grading.PaperState, roster []domain.Student) {
	paper.MatchCandidates = nil
	paper.MatchScore = 0
	paper.MatchReason = ""
	header := strings.TrimSpace(paper.HeaderText)
	if header == "" {
		paper.StudentID = ""
		paper.StudentName = ""
		paper.StudentNo = ""
		paper.MatchStatus = ""
		return
	}
	res := classroom.MatchRoster(roster, header)
	switch res.Status {
	case classroom.MatchExact, classroom.MatchFuzzy:
		if res.Student == nil {
			paper.StudentID = ""
			paper.StudentName = ""
			paper.StudentNo = ""
			paper.MatchStatus = string(classroom.MatchNone)
			paper.MatchReason = res.Reason
			return
		}
		paper.StudentID = res.Student.ID
		paper.StudentName = res.Student.Name
		paper.StudentNo = res.Student.Number
		paper.MatchStatus = string(res.Status)
		paper.MatchScore = res.Score
		paper.MatchReason = res.Reason
	case classroom.MatchAmbiguous:
		paper.StudentID = ""
		paper.StudentName = ""
		paper.StudentNo = ""
		paper.MatchStatus = string(classroom.MatchAmbiguous)
		paper.MatchScore = res.Score
		paper.MatchReason = res.Reason
		names := make([]string, 0, len(res.Candidates))
		for _, cand := range res.Candidates {
			names = append(names, cand.Name)
		}
		paper.MatchCandidates = names
	default:
		paper.StudentID = ""
		paper.StudentName = ""
		paper.StudentNo = ""
		paper.MatchStatus = string(classroom.MatchNone)
		paper.MatchReason = res.Reason
	}
}

// AutoPairPaperHeaders 按当前选中班级名单批量匹配所有试卷的卷头文字，并按名单顺序重排试卷。
func (a *App) AutoPairPaperHeaders(classID string) (store.WorkspaceState, error) {
	roster, err := a.rosterForClass(classID)
	if err != nil {
		return store.WorkspaceState{}, err
	}
	a.papersMu.Lock()
	defer a.papersMu.Unlock()
	ws := a.state.LoadWorkspace()
	for i := range ws.Papers {
		applyRosterMatch(&ws.Papers[i], roster)
	}
	ws.Papers = grading.SortPapersByStudent(ws.Papers, roster)
	ws.UpdatedAt = nowStamp()
	if err := a.saveWorkspace(ws); err != nil {
		return store.WorkspaceState{}, err
	}
	return ws, nil
}

// AutoPairLatePaperHeaders 仅对补交试卷执行卷头匹配：原有学生的配对结果与试卷顺序保持不变。
func (a *App) AutoPairLatePaperHeaders(classID string) (store.WorkspaceState, error) {
	roster, err := a.rosterForClass(classID)
	if err != nil {
		return store.WorkspaceState{}, err
	}
	a.papersMu.Lock()
	defer a.papersMu.Unlock()
	ws := a.state.LoadWorkspace()
	matched := 0
	for i := range ws.Papers {
		if !ws.Papers[i].Late {
			continue
		}
		applyRosterMatch(&ws.Papers[i], roster)
		matched++
	}
	if matched == 0 {
		return store.WorkspaceState{}, errors.New("当前批次还没有补交试卷，请先追加补交卷。")
	}
	ws.UpdatedAt = nowStamp()
	if err := a.saveWorkspace(ws); err != nil {
		return store.WorkspaceState{}, err
	}
	return ws, nil
}

// DeletePaper 从整班列表中移除某份学生试卷，并删除应用数据目录内的规范化页面文件（保留用户原始文件）。
func (a *App) DeletePaper(paperID string) (store.WorkspaceState, error) {
	a.papersMu.Lock()
	ws := a.state.LoadWorkspace()
	idx := findPaperIndex(ws.Papers, paperID)
	if idx < 0 {
		a.papersMu.Unlock()
		return store.WorkspaceState{}, errors.New("未找到对应的学生试卷。")
	}
	target := ws.Papers[idx]
	ws.Papers = append(ws.Papers[:idx], ws.Papers[idx+1:]...)
	ws.UpdatedAt = nowStamp()
	saveErr := a.saveWorkspace(ws)
	a.papersMu.Unlock()
	if saveErr != nil {
		return store.WorkspaceState{}, saveErr
	}
	for _, page := range target.Pages {
		if a.isOwnedPaperFile(page.Path) {
			_ = os.Remove(page.Path)
		}
	}
	return ws, nil
}

// removeOwnedPaperPages 删除应用数据目录 papers 子目录内的规范化页面文件（用于补交校验失败时回滚）。
func (a *App) removeOwnedPaperPages(pages []grading.PaperPageState) {
	for _, page := range pages {
		if a.isOwnedPaperFile(page.Path) {
			_ = os.Remove(page.Path)
		}
	}
}

// batchTemplatePageCount 推断当前批次每份试卷的模板页数（1 单面或 2 正背双面）：
// 优先取第 1 步底图页数，缺失时回退到原批次试卷的实际页数。
func batchTemplatePageCount(ws store.WorkspaceState) (int, error) {
	base := 0
	for _, s := range ws.Sheets {
		if s.Kind == SheetKindBase {
			base++
		}
	}
	if base == 1 || base == 2 {
		return base, nil
	}
	if base > 2 {
		return 0, errors.New("当前批次模板页数不是 1 或 2 页，暂不支持追加补交卷。")
	}
	for i := range ws.Papers {
		if ws.Papers[i].Excluded || ws.Papers[i].Late {
			continue
		}
		if n := len(ws.Papers[i].Pages); n == 1 || n == 2 {
			return n, nil
		}
	}
	for i := range ws.Papers {
		if n := len(ws.Papers[i].Pages); n == 1 || n == 2 {
			return n, nil
		}
	}
	return 0, errors.New("无法确定当前批次的模板页数，暂不支持追加补交卷。")
}

// AppendLatePapers 向已批改的作业批次末尾追加补交学生卷：保留原有学生的编号、配对、批改结果与打印记录，
// 仅对补交部分执行模板页数校验、空白页识别与后续配对/批改。
func (a *App) AppendLatePapers(paths []string) (store.WorkspaceState, error) {
	if len(paths) == 0 {
		return store.WorkspaceState{}, errors.New("未选择任何文件。")
	}
	pages, failures := a.loadPaperPages(paths)
	if len(pages) == 0 {
		if len(failures) > 0 {
			return store.WorkspaceState{}, errors.New(strings.Join(failures, "；"))
		}
		return store.WorkspaceState{}, errors.New("没有可导入的补交试卷扫描页。")
	}

	a.papersMu.Lock()
	ws := a.state.LoadWorkspace()
	if len(ws.Questions) == 0 {
		a.papersMu.Unlock()
		a.removeOwnedPaperPages(pages)
		return store.WorkspaceState{}, errors.New("当前作业没有题目，请先完成第 2 步题框与答案核对。")
	}
	graded := 0
	for i := range ws.Papers {
		if !ws.Papers[i].Excluded && (ws.Papers[i].Status == grading.PaperDone || len(ws.Papers[i].Results) > 0) {
			graded++
		}
	}
	if len(ws.Papers) == 0 || graded == 0 {
		a.papersMu.Unlock()
		a.removeOwnedPaperPages(pages)
		return store.WorkspaceState{}, errors.New("当前批次尚未完成批改，请先完成整班批改后再追加补交卷。")
	}
	templatePages, err := batchTemplatePageCount(ws)
	if err != nil {
		a.papersMu.Unlock()
		a.removeOwnedPaperPages(pages)
		return store.WorkspaceState{}, err
	}
	if len(pages)%templatePages != 0 {
		a.papersMu.Unlock()
		a.removeOwnedPaperPages(pages)
		return store.WorkspaceState{}, errors.New("补交卷页数与模板不符。双面请按正、背交替导入并保留空白背面。")
	}

	imported := grading.SplitPapers(pages, templatePages == 2, uuid.NewString)
	existing := len(ws.Papers)
	batchName := strings.TrimSpace(ws.Title)
	if batchName == "" {
		batchName = "当前批次"
	}
	for j := range imported {
		imported[j].Late = true
		imported[j].Label = fmt.Sprintf("%s / %03d · 补交", batchName, existing+j+1)
	}
	ws.Papers = append(ws.Papers, imported...)
	ws.UpdatedAt = nowStamp()
	saveErr := a.saveWorkspace(ws)
	a.papersMu.Unlock()
	if saveErr != nil {
		return store.WorkspaceState{}, saveErr
	}
	if len(failures) > 0 {
		return ws, errors.New(strings.Join(failures, "；"))
	}
	return ws, nil
}

// SaveGradingMode 保存整班批改模式（fast 快速 / accurate 精准 / economy 经济）。
func (a *App) SaveGradingMode(mode string) (store.WorkspaceState, error) {
	normalized, err := grading.NormalizeGradingMode(mode)
	if err != nil {
		return store.WorkspaceState{}, err
	}
	a.papersMu.Lock()
	defer a.papersMu.Unlock()
	ws := a.state.LoadWorkspace()
	ws.GradingMode = normalized
	ws.UpdatedAt = nowStamp()
	if err := a.saveWorkspace(ws); err != nil {
		return store.WorkspaceState{}, err
	}
	return ws, nil
}

// GetGradingTask 返回当前或最近一次整班批改任务的状态快照（用于页面初始化时恢复进度显示）。
func (a *App) GetGradingTask() GradingTaskState {
	a.batchMu.Lock()
	defer a.batchMu.Unlock()
	if a.batchTask == nil {
		return GradingTaskState{Running: false, Message: "尚未开始整班批改"}
	}
	return *a.batchTask
}

// StartBatchGrading 在后台并发批改所有未排除的学生试卷，并通过 Wails Events 实时推送进度。
// 返回初始任务状态；进度事件为 grading:task，单份试卷完成事件为 grading:paper。
func (a *App) StartBatchGrading() (GradingTaskState, error) {
	return a.startBatchGrading(false)
}

// StartLateBatchGrading 仅对尚未批改完成的补交试卷执行并发批改：
// 不重置、不覆盖原批次学生的状态、批改结果与打印记录，已完成的补交卷不会重复调用模型。
func (a *App) StartLateBatchGrading() (GradingTaskState, error) {
	return a.startBatchGrading(true)
}

func (a *App) startBatchGrading(lateOnly bool) (GradingTaskState, error) {
	cfg := a.state.LoadModelConfig()
	if _, err := llm.ValidateEndpointURL(cfg.BaseURL, "主批改模型"); err != nil {
		return GradingTaskState{}, err
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return GradingTaskState{}, errors.New("请先在「模型设置」填写模型 ID。")
	}
	if strings.TrimSpace(cfg.APIKeys) == "" && !cfg.AllowEmptyKey {
		return GradingTaskState{}, errors.New("请先在「模型设置」填写 API Key，或先使用「离线体验试批」。")
	}

	a.batchMu.Lock()
	if a.batchTask != nil && a.batchTask.Running {
		a.batchMu.Unlock()
		return GradingTaskState{}, errors.New("已有整班批改任务正在运行，请等待完成或先取消。")
	}
	a.batchMu.Unlock()

	a.papersMu.Lock()
	ws := a.state.LoadWorkspace()
	if len(ws.Questions) == 0 {
		a.papersMu.Unlock()
		return GradingTaskState{}, errors.New("当前作业没有题目，请先完成第 2 步题框与答案核对。")
	}
	jobIdxs := make([]int, 0, len(ws.Papers))
	if lateOnly {
		for i := range ws.Papers {
			paper := &ws.Papers[i]
			if !paper.Late || paper.Excluded || paper.Status == grading.PaperDone {
				continue
			}
			paper.Status = grading.PaperPending
			paper.Error = ""
			jobIdxs = append(jobIdxs, i)
		}
		if len(jobIdxs) == 0 {
			a.papersMu.Unlock()
			return GradingTaskState{}, errors.New("没有待批改的补交试卷：请先追加补交卷，或恢复被排除的补交卷。")
		}
	} else {
		for i := range ws.Papers {
			if ws.Papers[i].Excluded {
				continue
			}
			ws.Papers[i].Status = grading.PaperPending
			ws.Papers[i].Error = ""
			jobIdxs = append(jobIdxs, i)
		}
		if len(jobIdxs) == 0 {
			a.papersMu.Unlock()
			return GradingTaskState{}, errors.New("没有可批改的试卷：请先导入学生扫描件，或恢复被排除的试卷。")
		}
	}
	pack, packErr := a.resolveSubjectPack(ws.SubjectName)
	if packErr != nil {
		a.papersMu.Unlock()
		return GradingTaskState{}, packErr
	}
	profile := grading.ResolveModeProfile(ws.GradingMode, cfg.ParallelLimit)
	ws.GradingMode = profile.Mode
	ws.UpdatedAt = nowStamp()
	if err := a.saveWorkspace(ws); err != nil {
		a.papersMu.Unlock()
		return GradingTaskState{}, err
	}
	a.papersMu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	task := &GradingTaskState{
		Running:   true,
		Mode:      profile.Mode,
		Total:     len(jobIdxs),
		StartedAt: nowStamp(),
		Message:   "正在准备批改…",
	}
	a.batchMu.Lock()
	if a.batchTask != nil && a.batchTask.Running {
		a.batchMu.Unlock()
		cancel()
		return GradingTaskState{}, errors.New("已有整班批改任务正在运行，请等待完成或先取消。")
	}
	a.batchTask = task
	a.batchCancel = cancel
	snapshot := *task
	a.batchMu.Unlock()

	a.emitEvent(eventGradingTask, snapshot)
	go a.runBatchGrading(ctx, profile, cfg, pack, ws, jobIdxs, cancel)
	return snapshot, nil
}

// CancelGradingTask 请求取消正在运行的整班批改任务；已完成的试卷结果会保留。
func (a *App) CancelGradingTask() (GradingTaskState, error) {
	a.batchMu.Lock()
	if a.batchTask == nil || !a.batchTask.Running {
		st := GradingTaskState{}
		if a.batchTask != nil {
			st = *a.batchTask
		}
		a.batchMu.Unlock()
		return st, errors.New("当前没有运行中的批改任务。")
	}
	a.batchTask.CancelRequested = true
	a.batchTask.Message = "正在取消批改任务…"
	cancel := a.batchCancel
	st := *a.batchTask
	a.batchMu.Unlock()
	if cancel != nil {
		cancel()
	}
	a.emitEvent(eventGradingTask, st)
	return st, nil
}

func (a *App) cancelBatchOnShutdown() {
	a.batchMu.Lock()
	cancel := a.batchCancel
	a.batchMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// ── 内部辅助 ──

func nowStamp() string {
	return time.Now().Format("2006-01-02 15:04:05")
}

func findPaperIndex(papers []grading.PaperState, id string) int {
	for i := range papers {
		if papers[i].ID == id {
			return i
		}
	}
	return -1
}

// storePaperImage 将扫描页规范化为最长边不超过 sheetMaxEdge 的 JPEG 并写入应用数据目录 papers 子目录，
// 同时统计墨迹覆盖率以自动识别空白页。
func (a *App) storePaperImage(data []byte, name string) (grading.PaperPageState, error) {
	if len(data) > sheetMaxSourceBytes {
		return grading.PaperPageState{}, fmt.Errorf("页面过大（%.1f MB），请压缩后再导入", float64(len(data))/(1<<20))
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return grading.PaperPageState{}, errors.New("不支持的图像格式，请使用 JPEG 或 PNG")
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return grading.PaperPageState{}, errors.New("图片尺寸无效")
	}
	longest := w
	if h > longest {
		longest = h
	}
	if longest > sheetMaxEdge {
		scale := float64(sheetMaxEdge) / float64(longest)
		dstW, dstH := maxInt(1, int(float64(w)*scale+0.5)), maxInt(1, int(float64(h)*scale+0.5))
		img = vision.ResizeBilinear(vision.ToRGBA(img), dstW, dstH)
		w, h = dstW, dstH
	}
	coverage, blank := vision.IsBlankPage(img, 0)
	var out bytes.Buffer
	if err := jpegEncode(&out, img, sheetJPEGQuality); err != nil {
		return grading.PaperPageState{}, err
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		cleanName = "未命名页面"
	}
	if runes := []rune(cleanName); len(runes) > 120 {
		cleanName = string(runes[:120])
	}
	id := uuid.NewString()
	page := grading.PaperPageState{
		Path:        filepath.Join(a.dataDir, "papers", id+".jpg"),
		Name:        cleanName,
		Width:       w,
		Height:      h,
		Bytes:       int64(out.Len()),
		InkCoverage: coverage,
		Blank:       blank,
	}
	if err := writeSheetFile(page.Path, out.Bytes()); err != nil {
		return grading.PaperPageState{}, err
	}
	return page, nil
}

// isOwnedPaperFile 判断路径是否位于应用数据目录的 papers 子目录内，避免误删用户原始扫描件。
func (a *App) isOwnedPaperFile(path string) bool {
	papersDir := filepath.Clean(filepath.Join(a.dataDir, "papers"))
	return filepath.Clean(filepath.Dir(path)) == papersDir
}

func (a *App) emitEvent(name string, data ...interface{}) {
	if a.eventEmit != nil {
		a.eventEmit(name, data...)
		return
	}
	ctx := a.appContext()
	if ctx == nil {
		return
	}
	wailsruntime.EventsEmit(ctx, name, data...)
}

func (a *App) updateGradingTask(fn func(t *GradingTaskState)) GradingTaskState {
	a.batchMu.Lock()
	defer a.batchMu.Unlock()
	if a.batchTask == nil {
		return GradingTaskState{}
	}
	fn(a.batchTask)
	return *a.batchTask
}

func joinActiveLabels(active map[int]string) string {
	if len(active) == 0 {
		return ""
	}
	labels := make([]string, 0, len(active))
	for _, label := range active {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	return strings.Join(labels, "、")
}

type gradingJob struct {
	idx   int
	paper grading.PaperState
}

type gradingOutcome struct {
	idx   int
	paper grading.PaperState
}

// runBatchGrading 是后台整班批改任务主循环：并发处理各份试卷并在主协程集中更新工作区，
// 每完成一份试卷即落盘并推送事件，支持随时取消。
func (a *App) runBatchGrading(
	ctx context.Context,
	profile grading.ModeProfile,
	cfg store.ModelConfig,
	pack *domain.SubjectPack,
	ws store.WorkspaceState,
	jobIdxs []int,
	cancel context.CancelFunc,
) {
	defer cancel()

	jobs := make([]gradingJob, 0, len(jobIdxs))
	for _, idx := range jobIdxs {
		if idx < 0 || idx >= len(ws.Papers) || ws.Papers[idx].Excluded {
			continue
		}
		jobs = append(jobs, gradingJob{idx: idx, paper: ws.Papers[idx]})
	}
	total := len(jobs)
	counts := struct{ done, failed, cancelled int }{}

	guard := llm.NewSpendingGuard(llm.GuardConfig{
		MaxCalls:   cfg.MaxCalls,
		TokenStop:  cfg.TokenStop,
		MaxWorkers: maxInt(profile.MaxWorkers, 1) + 2,
	})
	client := llm.NewClient()

	workers := profile.MaxWorkers
	if workers > total {
		workers = total
	}
	if workers < 1 {
		workers = 1
	}

	jobCh := make(chan gradingJob, total)
	startedCh := make(chan int, total)
	resultCh := make(chan gradingOutcome, total)
	for _, job := range jobs {
		jobCh <- job
	}
	close(jobCh)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobCh {
				if ctx.Err() != nil {
					cancelled := job.paper
					cancelled.Status = grading.PaperCancelled
					cancelled.Error = "已取消"
					cancelled.Results = nil
					cancelled.Summary = nil
					cancelled.UpdatedAt = nowStamp()
					resultCh <- gradingOutcome{idx: job.idx, paper: cancelled}
					continue
				}
				startedCh <- job.idx
				done := a.gradeOnePaper(ctx, profile, cfg, pack, ws, job.paper, guard, client)
				resultCh <- gradingOutcome{idx: job.idx, paper: done}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(resultCh)
	}()

	active := make(map[int]string)
	remaining := total
	for remaining > 0 {
		select {
		case idx := <-startedCh:
			if ws.Papers[idx].Status != grading.PaperPending {
				continue
			}
			ws.Papers[idx].Status = grading.PaperRunning
			active[idx] = ws.Papers[idx].Label
			processed := counts.done + counts.failed + counts.cancelled
			task := a.updateGradingTask(func(t *GradingTaskState) {
				t.Active = joinActiveLabels(active)
				t.Message = fmt.Sprintf("正在批改：%s（%d/%d）", ws.Papers[idx].Label, processed, total)
			})
			a.emitEvent(eventGradingTask, task)
		case out := <-resultCh:
			delete(active, out.idx)
			ws.Papers[out.idx] = out.paper
			remaining--
			switch out.paper.Status {
			case grading.PaperDone:
				counts.done++
			case grading.PaperCancelled:
				counts.cancelled++
			default:
				counts.failed++
			}
			processed := counts.done + counts.failed + counts.cancelled
			ws.UpdatedAt = nowStamp()
			a.papersMu.Lock()
			_ = a.saveWorkspace(ws)
			a.papersMu.Unlock()
			percent := processed * 100 / total
			if percent > 100 {
				percent = 100
			}
			task := a.updateGradingTask(func(t *GradingTaskState) {
				t.Completed = counts.done
				t.Failed = counts.failed
				t.Cancelled = counts.cancelled
				t.Percent = percent
				t.Active = joinActiveLabels(active)
				t.Message = fmt.Sprintf("已完成 %d/%d 份（成功 %d，失败 %d，取消 %d）", processed, total, counts.done, counts.failed, counts.cancelled)
			})
			a.emitEvent(eventGradingPaper, out.paper)
			a.emitEvent(eventGradingTask, task)
		}
	}
	wg.Wait()

	a.batchMu.Lock()
	if a.batchTask != nil {
		a.batchTask.Running = false
		a.batchTask.Percent = 100
		a.batchTask.Active = ""
		a.batchTask.FinishedAt = nowStamp()
		if counts.done == 0 && counts.failed == 0 && counts.cancelled > 0 {
			a.batchTask.Message = "整班批改已取消"
		} else {
			a.batchTask.Message = fmt.Sprintf("整班批改结束：成功 %d 份，失败 %d 份，已取消 %d 份", counts.done, counts.failed, counts.cancelled)
		}
	}
	a.batchCancel = nil
	var final GradingTaskState
	if a.batchTask != nil {
		final = *a.batchTask
	}
	a.batchMu.Unlock()
	a.emitEvent(eventGradingTask, final)
}

// gradeOnePaper 对一份学生试卷的全部非空白页面执行并发题组批改（单份内部串行题组，跨试卷并发）。
func (a *App) gradeOnePaper(
	ctx context.Context,
	profile grading.ModeProfile,
	cfg store.ModelConfig,
	pack *domain.SubjectPack,
	ws store.WorkspaceState,
	paper grading.PaperState,
	guard *llm.SpendingGuard,
	client *llm.Client,
) grading.PaperState {
	now := nowStamp()
	fail := func(err error) grading.PaperState {
		paper.UpdatedAt = now
		paper.Results = nil
		paper.Summary = nil
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			paper.Status = grading.PaperCancelled
			paper.Error = "已取消"
			return paper
		}
		paper.Status = grading.PaperFailed
		paper.Error = err.Error()
		return paper
	}
	if ctx.Err() != nil {
		return fail(context.Canceled)
	}

	var images []llm.ImageInput
	for i, page := range paper.Pages {
		if page.Blank {
			continue
		}
		imgBytes, err := loadAndNormalizeSheetImage(page.Path, ws.Paper)
		if err != nil {
			return fail(fmt.Errorf("第 %d 页读取失败：%w", i+1, err))
		}
		img := llm.ImageInput{Tag: fmt.Sprintf("paper-%s-p%d", paper.ID, i+1), MIME: "image/jpeg", Data: imgBytes}
		img.Prepare()
		images = append(images, img)
	}
	if len(images) == 0 {
		return fail(errors.New("试卷没有可用于批改的有效页面"))
	}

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

	results, summary, err := grading.GradeQuestions(
		ctx,
		pack,
		ws.Questions,
		nil,
		reader,
		grading.PipelineOptions{
			MaxWorkers: 1,
			GroupSize:  profile.GroupSize,
			EnableDual: profile.EnableDual,
		},
	)
	if err != nil {
		if ctx.Err() != nil || len(results) == 0 {
			return fail(err)
		}
		// 部分题组失败时保留已完成题目的结果并标记失败，供教师重试。
		paper.Results = results
		paper.Summary = &summary
		paper.Status = grading.PaperFailed
		paper.Error = err.Error()
		paper.UpdatedAt = now
		return paper
	}
	paper.Results = results
	paper.Summary = &summary
	paper.Status = grading.PaperDone
	paper.Error = ""
	paper.UpdatedAt = now
	return paper
}
