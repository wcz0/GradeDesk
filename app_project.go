package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/store"
)

const projectTimeLayout = "2006-01-02 15:04:05"

// ProjectDraftInfo 描述首页可恢复的未保存草稿摘要。
type ProjectDraftInfo struct {
	Available     bool   `json:"available"`
	Title         string `json:"title"`
	UpdatedAt     string `json:"updated_at"`
	QuestionCount int    `json:"question_count"`
	SheetCount    int    `json:"sheet_count"`
}

// ProjectRecentInfo 描述最近项目条目及文件是否存在。
type ProjectRecentInfo struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	UpdatedAt string `json:"updated_at"`
	Missing   bool   `json:"missing"`
}

// ProjectHomeState 返回首页项目管理、草稿恢复与状态卡片所需数据。
type ProjectHomeState struct {
	ProjectPath    string              `json:"project_path"`
	ProjectName    string              `json:"project_name"`
	Dirty          bool                `json:"dirty"`
	Draft          ProjectDraftInfo    `json:"draft"`
	RecentProjects []ProjectRecentInfo `json:"recent_projects"`
	WorkspaceTitle string              `json:"workspace_title"`
	Paper          domain.PaperSize    `json:"paper"`
	QuestionCount  int                 `json:"question_count"`
	SheetCount     int                 `json:"sheet_count"`
	UpdatedAt      string              `json:"updated_at"`
}

// ── 首页：项目管理、最近项目与未保存草稿恢复 ──

// GetProjectHome 汇总当前项目、未保存草稿与最近项目状态（兼容旧版仅有工作区文件的草稿）。
func (a *App) GetProjectHome() ProjectHomeState {
	a.projectMu.Lock()
	defer a.projectMu.Unlock()
	sess, exists := a.projectSession.Load()
	ws := a.state.LoadWorkspace()
	return a.projectHomeStateLocked(ws, sess, exists)
}

// NewProject 创建空白工作区并标记为未保存草稿，不立即绑定 .gradedesk 文件。
func (a *App) NewProject() (ProjectHomeState, error) {
	a.projectMu.Lock()
	defer a.projectMu.Unlock()
	ws := store.DefaultWorkspace()
	ws.UpdatedAt = time.Now().Format(projectTimeLayout)
	if err := a.state.SaveWorkspace(ws); err != nil {
		return ProjectHomeState{}, err
	}
	sess, _ := a.projectSession.Load()
	sess.ActivePath = ""
	sess.Dirty = true
	sess.DraftUpdatedAt = ws.UpdatedAt
	if err := a.projectSession.Save(sess); err != nil {
		return ProjectHomeState{}, err
	}
	return a.projectHomeStateLocked(ws, sess, true), nil
}

// ResumeDraft 显式恢复上次未保存草稿并保持草稿标记，供重启后从首页继续编辑。
func (a *App) ResumeDraft() (ProjectHomeState, error) {
	a.projectMu.Lock()
	defer a.projectMu.Unlock()
	ws := a.state.LoadWorkspace()
	sess, exists := a.projectSession.Load()
	draftAvailable := sess.Dirty || (!exists && !isPristineWorkspace(ws))
	if !draftAvailable {
		return ProjectHomeState{}, errors.New("当前没有可恢复的未保存草稿。")
	}
	sess.Dirty = true
	if sess.DraftUpdatedAt == "" || !exists {
		sess.DraftUpdatedAt = ws.UpdatedAt
	}
	if sess.DraftUpdatedAt == "" {
		sess.DraftUpdatedAt = time.Now().Format(projectTimeLayout)
	}
	if err := a.projectSession.Save(sess); err != nil {
		return ProjectHomeState{}, err
	}
	return a.projectHomeStateLocked(ws, sess, true), nil
}

// PickProjectFile 打开系统原生文件选择对话框，选择一个 .gradedesk 项目文件。
func (a *App) PickProjectFile() (string, error) {
	ctx := a.appContext()
	if ctx == nil {
		return "", errors.New("窗口尚未就绪，暂时无法打开项目选择对话框。")
	}
	path, err := wailsruntime.OpenFileDialog(ctx, wailsruntime.OpenDialogOptions{
		Title: "打开 GradeDesk 项目",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "GradeDesk 项目 (*.gradedesk)", Pattern: "*.gradedesk"},
		},
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(path), nil
}

// PickProjectSavePath 打开系统原生保存对话框，返回用户选择的 .gradedesk 路径。
func (a *App) PickProjectSavePath(defaultName string) (string, error) {
	ctx := a.appContext()
	if ctx == nil {
		return "", errors.New("窗口尚未就绪，暂时无法打开项目保存对话框。")
	}
	path, err := wailsruntime.SaveFileDialog(ctx, wailsruntime.SaveDialogOptions{
		Title:           "保存 GradeDesk 项目",
		DefaultFilename: safeProjectFileName(defaultName),
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "GradeDesk 项目 (*.gradedesk)", Pattern: "*.gradedesk"},
		},
		CanCreateDirectories: true,
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(path), nil
}

// OpenProject 读取指定 .gradedesk 项目文件，切换当前工作区并写入最近项目列表。
func (a *App) OpenProject(rawPath string) (ProjectHomeState, error) {
	a.projectMu.Lock()
	defer a.projectMu.Unlock()
	target, err := normalizeProjectPath(rawPath)
	if err != nil {
		return ProjectHomeState{}, err
	}
	proj, err := store.LoadProject(target)
	if err != nil {
		if errors.Is(err, store.ErrUnsupportedProject) {
			return ProjectHomeState{}, fmt.Errorf("无法打开项目：%w", err)
		}
		return ProjectHomeState{}, fmt.Errorf("无法打开项目文件：%w", err)
	}
	ws, err := store.WorkspaceFromProject(proj, projectNameFromPath(target))
	if err != nil {
		return ProjectHomeState{}, err
	}
	if strings.TrimSpace(ws.UpdatedAt) == "" {
		ws.UpdatedAt = time.Now().Format(projectTimeLayout)
	}
	if err := a.state.SaveWorkspace(ws); err != nil {
		return ProjectHomeState{}, err
	}
	now := time.Now().Format(projectTimeLayout)
	sess, _ := a.projectSession.Load()
	sess.ActivePath = target
	sess.Dirty = false
	sess.DraftUpdatedAt = ""
	sess.Recent = store.UpsertRecentProject(sess.Recent, store.RecentProject{
		Path:      target,
		Name:      projectNameFromPath(target),
		UpdatedAt: now,
	})
	if err := a.projectSession.Save(sess); err != nil {
		return ProjectHomeState{}, err
	}
	return a.projectHomeStateLocked(ws, sess, true), nil
}

// SaveProjectTo 将当前工作区另存到指定 .gradedesk 路径，并更新当前项目与最近项目列表。
func (a *App) SaveProjectTo(path string) (ProjectHomeState, error) {
	a.projectMu.Lock()
	defer a.projectMu.Unlock()
	return a.saveProjectLocked(path)
}

// SaveCurrentProject 保存到当前已绑定的项目文件；未绑定文件时返回提示。
func (a *App) SaveCurrentProject() (ProjectHomeState, error) {
	a.projectMu.Lock()
	defer a.projectMu.Unlock()
	sess, _ := a.projectSession.Load()
	if strings.TrimSpace(sess.ActivePath) == "" {
		return ProjectHomeState{}, errors.New("当前项目尚未保存为文件，请使用「另存为」。")
	}
	return a.saveProjectLocked(sess.ActivePath)
}

// ── 内部辅助 ──

func (a *App) saveWorkspace(ws store.WorkspaceState) error {
	if err := a.state.SaveWorkspace(ws); err != nil {
		return err
	}
	a.projectMu.Lock()
	defer a.projectMu.Unlock()
	sess, _ := a.projectSession.Load()
	sess.Dirty = true
	if strings.TrimSpace(ws.UpdatedAt) != "" {
		sess.DraftUpdatedAt = ws.UpdatedAt
	} else {
		sess.DraftUpdatedAt = time.Now().Format(projectTimeLayout)
	}
	return a.projectSession.Save(sess)
}

func (a *App) projectHomeStateLocked(ws store.WorkspaceState, sess store.ProjectSession, sessionExists bool) ProjectHomeState {
	draftAvailable := sess.Dirty || (!sessionExists && !isPristineWorkspace(ws))
	draft := ProjectDraftInfo{Available: draftAvailable}
	if draftAvailable {
		draft.Title = ws.Title
		draft.UpdatedAt = sess.DraftUpdatedAt
		if draft.UpdatedAt == "" {
			draft.UpdatedAt = ws.UpdatedAt
		}
		draft.QuestionCount = len(ws.Questions)
		draft.SheetCount = len(ws.Sheets)
	}
	recent := make([]ProjectRecentInfo, 0, len(sess.Recent))
	for _, item := range sess.Recent {
		if strings.TrimSpace(item.Path) == "" {
			continue
		}
		missing := false
		if info, err := os.Stat(item.Path); err != nil || info.IsDir() {
			missing = true
		}
		recent = append(recent, ProjectRecentInfo{
			Path:      item.Path,
			Name:      item.Name,
			UpdatedAt: item.UpdatedAt,
			Missing:   missing,
		})
	}
	projectPath := strings.TrimSpace(sess.ActivePath)
	projectName := ""
	if projectPath != "" {
		projectName = projectNameFromPath(projectPath)
	}
	return ProjectHomeState{
		ProjectPath:    projectPath,
		ProjectName:    projectName,
		Dirty:          draftAvailable,
		Draft:          draft,
		RecentProjects: recent,
		WorkspaceTitle: ws.Title,
		Paper:          ws.Paper,
		QuestionCount:  len(ws.Questions),
		SheetCount:     len(ws.Sheets),
		UpdatedAt:      ws.UpdatedAt,
	}
}

func (a *App) saveProjectLocked(rawPath string) (ProjectHomeState, error) {
	target, err := normalizeProjectPath(rawPath)
	if err != nil {
		return ProjectHomeState{}, err
	}
	if info, statErr := os.Stat(target); statErr == nil && info.IsDir() {
		return ProjectHomeState{}, errors.New("项目保存路径不能是目录。")
	}
	var existing *domain.Project
	if _, statErr := os.Stat(target); statErr == nil {
		existing, err = store.LoadProject(target)
		if err != nil {
			return ProjectHomeState{}, fmt.Errorf("目标位置已有无法识别的项目文件，未覆盖：%w", err)
		}
	} else if !os.IsNotExist(statErr) {
		return ProjectHomeState{}, fmt.Errorf("无法检查项目保存位置：%w", statErr)
	}
	ws := a.state.LoadWorkspace()
	now := time.Now().Format(projectTimeLayout)
	ws.UpdatedAt = now
	pack, err := a.resolveSubjectPack(ws.SubjectName)
	if err != nil {
		return ProjectHomeState{}, err
	}
	proj, err := store.ProjectFromWorkspace(ws, pack, existing)
	if err != nil {
		return ProjectHomeState{}, err
	}
	if err := store.SaveProject(target, proj); err != nil {
		return ProjectHomeState{}, fmt.Errorf("保存项目失败：%w", err)
	}
	if err := a.state.SaveWorkspace(ws); err != nil {
		return ProjectHomeState{}, fmt.Errorf("项目已写入，但更新工作区状态失败：%w", err)
	}
	sess, _ := a.projectSession.Load()
	sess.ActivePath = target
	sess.Dirty = false
	sess.DraftUpdatedAt = ""
	sess.Recent = store.UpsertRecentProject(sess.Recent, store.RecentProject{
		Path:      target,
		Name:      projectNameFromPath(target),
		UpdatedAt: now,
	})
	if err := a.projectSession.Save(sess); err != nil {
		return ProjectHomeState{}, err
	}
	return a.projectHomeStateLocked(ws, sess, true), nil
}

func isPristineWorkspace(ws store.WorkspaceState) bool {
	defaultTitle := store.DefaultWorkspace().Title
	if title := strings.TrimSpace(ws.Title); title != "" && title != defaultTitle {
		return false
	}
	if strings.TrimSpace(ws.SubjectName) != "" || strings.TrimSpace(ws.LastRunMode) != "" {
		return false
	}
	if len(ws.Questions) > 0 || len(ws.Results) > 0 || len(ws.Sheets) > 0 {
		return false
	}
	if ws.MarkOffsetXMM != 0 || ws.MarkOffsetYMM != 0 {
		return false
	}
	if ws.Paper.WidthMM != 210 || ws.Paper.HeightMM != 297 {
		return false
	}
	for _, v := range ws.CalShifts {
		if v != 0 {
			return false
		}
	}
	return true
}

func normalizeProjectPath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", errors.New("项目文件路径为空。")
	}
	p = filepath.Clean(p)
	ext := filepath.Ext(p)
	if ext == "" {
		p += ".gradedesk"
		ext = ".gradedesk"
	}
	if !strings.EqualFold(ext, ".gradedesk") {
		return "", errors.New("项目文件必须使用 .gradedesk 扩展名。")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("项目文件路径无效：%w", err)
	}
	return abs, nil
}

func projectNameFromPath(path string) string {
	base := filepath.Base(path)
	if ext := filepath.Ext(base); strings.EqualFold(ext, ".gradedesk") {
		base = strings.TrimSuffix(base, ext)
	}
	base = strings.TrimSpace(base)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "未命名项目"
	}
	return base
}

func safeProjectFileName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "未命名项目"
	}
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r) {
			b.WriteRune('_')
		} else {
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(strings.TrimRight(b.String(), ". "))
	if out == "" {
		out = "未命名项目"
	}
	if strings.EqualFold(filepath.Ext(out), ".gradedesk") {
		return out
	}
	return out + ".gradedesk"
}
