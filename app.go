package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/wcz0/gradedesk/internal/classroom"
	"github.com/wcz0/gradedesk/internal/crashlog"
	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
	"github.com/wcz0/gradedesk/internal/llm"
	"github.com/wcz0/gradedesk/internal/mobile"
	"github.com/wcz0/gradedesk/internal/pdf"
	"github.com/wcz0/gradedesk/internal/printcal"
	"github.com/wcz0/gradedesk/internal/store"
	"github.com/wcz0/gradedesk/internal/subjects"
	"github.com/wcz0/gradedesk/internal/updater"
	"github.com/wcz0/gradedesk/internal/version"
	"github.com/wcz0/gradedesk/internal/vision"
)

// App 是暴露给 Wails 前端的统一薄门面，所有业务逻辑均位于 internal/ 包中。
type App struct {
	ctxMu          sync.RWMutex
	ctx            context.Context
	dataDir        string
	classrooms     *store.ClassRegister
	prefs          *store.PrefStore
	state          *store.LocalStateStore
	projectSession *store.ProjectSessionStore
	crash          *crashlog.Recorder

	projectMu  sync.Mutex
	mobileMu   sync.Mutex
	receiver   *mobile.Receiver
	receiverQR string

	// papersMu 序列化整班试卷（第 3 步）相关的工作区读写。
	papersMu sync.Mutex
	// batchMu 保护后台整班批改任务状态与取消函数。
	batchMu     sync.Mutex
	batchTask   *GradingTaskState
	batchCancel context.CancelFunc
	// updateMu 保护自动更新下载取消函数。
	updateMu     sync.Mutex
	updateCancel context.CancelFunc
	// eventEmit 供测试注入事件发射器；为空时通过 Wails Events 推送。
	eventEmit func(name string, data ...interface{})
}

// SystemInfo 返回当前 Go + Wails 运行时信息。
type SystemInfo struct {
	Version      string `json:"version"`
	UpstreamBase string `json:"upstream_base"`
	DisplayName  string `json:"display_name"`
	DataDir      string `json:"data_dir"`
	Mode         string `json:"mode"`
	OS           string `json:"os"`
	Arch         string `json:"arch"`
	Hostname     string `json:"hostname"`
}

// MobileUploadStatus 描述局域网手机临时上传服务状态。
type MobileUploadStatus struct {
	Running   bool     `json:"running"`
	URL       string   `json:"url"`
	QRDataURL string   `json:"qr_data_url,omitempty"`
	Files     []string `json:"files"`
}

// DeprecatedModelCheck 返回模型退役检查结果。
type DeprecatedModelCheck struct {
	Deprecated bool                 `json:"deprecated"`
	Notice     llm.DeprecatedNotice `json:"notice"`
}

// GradingRunOutput 返回一次批改（或离线演示）的结果与统计摘要。
type GradingRunOutput struct {
	Workspace store.WorkspaceState `json:"workspace"`
	Summary   grading.BatchSummary `json:"summary"`
}

// NewApp 初始化本地数据目录与核心存储服务（零 Python Sidecar）。
func NewApp() *App {
	dir, err := store.DefaultDataDir()
	if err != nil {
		dir = ".gradedesk-data"
	}
	return newAppWithDir(dir)
}

func newAppWithDir(dir string) *App {
	return &App{
		dataDir:        dir,
		classrooms:     store.NewClassRegister(filepath.Join(dir, "classrooms.sqlite3")),
		prefs:          store.NewPrefStore(filepath.Join(dir, "preferences.json")),
		state:          store.NewLocalStateStore(dir),
		projectSession: store.NewProjectSessionStore(dir),
		crash:          crashlog.NewRecorder(dir),
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctxMu.Lock()
	a.ctx = ctx
	a.ctxMu.Unlock()
}

func (a *App) appContext() context.Context {
	a.ctxMu.RLock()
	defer a.ctxMu.RUnlock()
	return a.ctx
}

// focusMainWindow 在用户重复启动应用时唤起已存在的主窗口。
func (a *App) focusMainWindow() {
	ctx := a.appContext()
	if ctx == nil {
		return
	}
	wailsruntime.WindowUnminimise(ctx)
	wailsruntime.WindowShow(ctx)
}

func (a *App) shutdown(_ context.Context) {
	a.cancelBatchOnShutdown()
	_ = a.StopMobileUpload()
	_ = a.classrooms.Close()
}

// GetSystemInfo 返回应用版本、基准提交与本机数据目录。
func (a *App) GetSystemInfo() SystemInfo {
	hostname, _ := os.Hostname()
	return SystemInfo{
		Version:      version.AppVersion,
		UpstreamBase: version.UpstreamBase,
		DisplayName:  version.AppDisplayName,
		DataDir:      a.dataDir,
		Mode:         "go-wails-native",
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		Hostname:     hostname,
	}
}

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

// ── 模型设置 ──

// GetModelConfig 返回本机保存的模型配置。
func (a *App) GetModelConfig() store.ModelConfig {
	return a.state.LoadModelConfig()
}

// SaveModelConfig 校验并保存模型配置（API Key 写入系统级加密存储，非敏感字段 0600 落盘）。
func (a *App) SaveModelConfig(cfg store.ModelConfig) (store.ModelConfig, error) {
	if _, err := llm.ValidateEndpointURL(cfg.BaseURL, "主批改模型"); err != nil {
		return store.ModelConfig{}, err
	}
	if llm.IsKnownTextOnlyModel(cfg.Model) {
		return store.ModelConfig{}, errors.New("该模型已知为纯文本模型，不支持试卷识图。请选择支持视觉的多模态模型（如 qwen3.8-flash、gemini-3.5-flash、deepseek-flash）。")
	}
	if cfg.DualEnabled && strings.TrimSpace(cfg.ReviewBaseURL) != "" {
		if _, err := llm.ValidateEndpointURL(cfg.ReviewBaseURL, "复核模型"); err != nil {
			return store.ModelConfig{}, err
		}
	}
	if cfg.MaxCalls <= 0 {
		cfg.MaxCalls = 60
	}
	if cfg.TokenStop <= 0 {
		cfg.TokenStop = 150000
	}
	if cfg.ParallelLimit <= 0 {
		cfg.ParallelLimit = 4
	}
	if err := a.state.SaveModelConfig(cfg); err != nil {
		return store.ModelConfig{}, err
	}
	return cfg, nil
}

// TestModelConnection 向当前配置的模型端点发起一次轻量连通性测试。
func (a *App) TestModelConnection(cfg store.ModelConfig) (string, error) {
	if _, err := llm.ValidateEndpointURL(cfg.BaseURL, "测试连接"); err != nil {
		return "", err
	}
	keys := llm.ParseKeys(cfg.APIKeys)
	key := ""
	if len(keys) > 0 {
		key = keys[0]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := llm.NewClient()
	client.MaxRetries = 0
	resp, err := client.CallOpenAI(ctx, llm.ChatRequest{
		Provider:        cfg.Provider,
		BaseURL:         cfg.BaseURL,
		Model:           cfg.Model,
		AllowEmptyKey:   cfg.AllowEmptyKey,
		Prompt:          `请只回复 {"ok":true}`,
		MaxOutputTokens: 20,
	}, key)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("连接成功：%s（耗时 %d ms）", resp.Model, resp.ElapsedMS), nil
}

// TestModelVision 发送一张纯红 64×64 PNG 测试图，真实检测模型是否支持并正确识别视觉输入。
func (a *App) TestModelVision(cfg store.ModelConfig) (llm.VisionProbeResult, error) {
	if _, err := llm.ValidateEndpointURL(cfg.BaseURL, "视觉检测"); err != nil {
		return llm.VisionProbeResult{}, err
	}
	if llm.IsKnownTextOnlyModel(cfg.Model) {
		return llm.VisionProbeResult{
			Connected:       false,
			VisionSupported: false,
			Model:           cfg.Model,
			Message:         "该模型已知为纯文本模型，不支持试卷识图，请换用多模态视觉模型。",
		}, nil
	}
	keys := llm.ParseKeys(cfg.APIKeys)
	key := ""
	if len(keys) > 0 {
		key = keys[0]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := llm.NewClient()
	client.MaxRetries = 0
	return client.ProbeVision(ctx, llm.ChatRequest{
		Provider:      cfg.Provider,
		BaseURL:       cfg.BaseURL,
		Model:         cfg.Model,
		AllowEmptyKey: cfg.AllowEmptyKey,
	}, key)
}

// ── 学科规则 ──

// SubjectPreset 描述可展示的学科规则预设（内置只读或自定义 SQLite 持久化）。
type SubjectPreset struct {
	Schema  int    `json:"schema"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Rule    string `json:"rule"`
	Builtin bool   `json:"builtin"`
}

// ListSubjectPresets 返回内置预设与自定义学科规则预设。
func (a *App) ListSubjectPresets() ([]SubjectPreset, error) {
	custom, err := a.classrooms.ListSubjectPresets()
	if err != nil {
		return nil, err
	}
	builtins := subjects.Builtins()
	items := make([]SubjectPreset, 0, len(builtins)+len(custom))
	for _, p := range builtins {
		items = append(items, subjectPresetFromPack(p, true))
	}
	for _, p := range custom {
		items = append(items, subjectPresetFromPack(p, false))
	}
	return items, nil
}

// ValidateSubjectPackJSON 校验上传的学科规则包 JSON 内容。
func (a *App) ValidateSubjectPackJSON(raw string) (domain.SubjectPack, error) {
	return subjects.ValidateJSON([]byte(raw))
}

// SaveSubjectPreset 通过表单字段校验并保存自定义学科规则预设到 SQLite。
func (a *App) SaveSubjectPreset(name, version, rule string) (SubjectPreset, error) {
	pack := domain.SubjectPack{
		Schema:  1,
		Name:    strings.TrimSpace(name),
		Version: strings.TrimSpace(version),
		Rule:    strings.TrimSpace(rule),
	}
	saved, err := a.classrooms.SaveSubjectPreset(pack)
	if err != nil {
		return SubjectPreset{}, err
	}
	return subjectPresetFromPack(saved, false), nil
}

// ImportSubjectPackJSON 严格校验 JSON 规则包并保存为自定义预设。
func (a *App) ImportSubjectPackJSON(raw string) (SubjectPreset, error) {
	pack, err := subjects.ValidateJSON([]byte(raw))
	if err != nil {
		return SubjectPreset{}, err
	}
	saved, err := a.classrooms.SaveSubjectPreset(pack)
	if err != nil {
		return SubjectPreset{}, err
	}
	return subjectPresetFromPack(saved, false), nil
}

// DeleteSubjectPreset 删除自定义学科预设；内置预设只读不可删。
func (a *App) DeleteSubjectPreset(name string) error {
	found, err := a.classrooms.DeleteSubjectPreset(strings.TrimSpace(name))
	if err != nil {
		return err
	}
	if !found {
		return errors.New("未找到该自定义学科预设。")
	}
	return nil
}

func subjectPresetFromPack(pack domain.SubjectPack, builtin bool) SubjectPreset {
	return SubjectPreset{
		Schema:  pack.Schema,
		Name:    pack.Name,
		Version: pack.Version,
		Rule:    pack.Rule,
		Builtin: builtin,
	}
}

func (a *App) resolveSubjectPack(name string) (*domain.SubjectPack, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	builtins := subjects.Builtins()
	for i := range builtins {
		if builtins[i].Name == name {
			copied := builtins[i]
			return &copied, nil
		}
	}
	pack, found, err := a.classrooms.GetSubjectPreset(name)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	return &pack, nil
}

// ── 班级与名单 ──

// ListClasses 返回本地 SQLite 中的班级列表，并按学号排序（暂无学号的学生保留在末尾）。
func (a *App) ListClasses(includeArchived bool) ([]domain.Classroom, error) {
	items, err := a.classrooms.List(includeArchived)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].Students = classroom.OrderedRosterStudents(items[i].Students)
	}
	return items, nil
}

// CreateClass 创建新班级并返回班级 ID。
func (a *App) CreateClass(name string) (string, error) {
	return a.classrooms.SaveName(name, "")
}

// SetClassArchived 归档或恢复班级。
func (a *App) SetClassArchived(classID string, archived bool) error {
	return a.classrooms.SetArchived(classID, archived)
}

// SaveClassStudents 归一化并去重学生名单后使用乐观锁写回；学号不同的同名同学分别保留，无学号学生不会被丢弃。
func (a *App) SaveClassStudents(classID string, students []domain.Student) error {
	items, err := a.classrooms.List(true)
	if err != nil {
		return err
	}
	normalized := make([]domain.Student, 0, len(students))
	for _, s := range students {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			continue
		}
		id := strings.TrimSpace(s.ID)
		if id == "" {
			id = strings.ReplaceAll(uuid.NewString(), "-", "")
		}
		normalized = append(normalized, domain.Student{
			ID:     id,
			Name:   name,
			Number: strings.TrimSpace(s.Number),
			Note:   s.Note,
		})
	}
	normalized, _ = classroom.DeduplicateStudents(normalized)
	if err := classroom.ValidateUniqueStudentNumbers(normalized); err != nil {
		return err
	}
	for _, c := range items {
		if c.ID == classID {
			return a.classrooms.ReplaceStudents(c, normalized)
		}
	}
	return errors.New("未找到对应班级。")
}

// MatchRosterHeader 根据卷头识别文本匹配班级名单中的学生候选。
func (a *App) MatchRosterHeader(classID, headerText string) (classroom.MatchResult, error) {
	items, err := a.classrooms.List(true)
	if err != nil {
		return classroom.MatchResult{}, err
	}
	for _, c := range items {
		if c.ID == classID {
			return classroom.MatchRoster(c.Students, headerText), nil
		}
	}
	return classroom.MatchResult{Status: classroom.MatchNone, Reason: "未找到对应班级"}, nil
}

// ExportGradesCSV 导出指定班级名单的成绩模板 CSV（UTF-8 BOM，兼容 Windows Excel）。
func (a *App) ExportGradesCSV(classID, filename string) (string, error) {
	items, err := a.classrooms.List(true)
	if err != nil {
		return "", err
	}
	var targetClass *domain.Classroom
	for i := range items {
		if items[i].ID == classID {
			targetClass = &items[i]
			break
		}
	}
	if targetClass == nil {
		return "", errors.New("未找到对应班级。")
	}
	rows := make([]classroom.GradeRow, len(targetClass.Students))
	for i, s := range targetClass.Students {
		rows[i] = classroom.GradeRow{Number: s.Number, Name: s.Name}
	}
	data, err := classroom.ExportGradesCSV(rows)
	if err != nil {
		return "", err
	}
	if filename == "" {
		filename = "grades-export.csv"
	}
	outPath := filepath.Join(a.dataDir, "exports", filepath.Base(filename))
	if err := classroom.WriteCSVFile(outPath, data); err != nil {
		return "", err
	}
	return outPath, nil
}

// ── 打印校准 ──

// ComputeCalibrationPoint 根据 4/6 参数打印校准偏移计算套印目标指令坐标（毫米）。
func (a *App) ComputeCalibrationPoint(x, y float64, paper domain.PaperSize, shifts []float64) (printcal.Point, error) {
	valid, err := printcal.ValidateProfile(shifts, paper)
	if err != nil {
		return printcal.Point{}, err
	}
	return printcal.CommandPoint(x, y, paper, valid), nil
}

// ExportCalibrationSheetPDF 生成五点统一校准测试纸 PDF 并写入数据目录。
func (a *App) ExportCalibrationSheetPDF(paper domain.PaperSize, filename string) (string, error) {
	if filename == "" {
		filename = "calibration-sheet.pdf"
	}
	target := filepath.Join(a.dataDir, "prints", filepath.Base(filename))
	data := pdf.WriteCalibrationSheetPDF(paper)
	if err := pdf.WriteFile(target, data); err != nil {
		return "", err
	}
	return target, nil
}

// ── 模型目录 ──

// ListLLMProviders 返回内置多厂商 AI 模型目录。
func (a *App) ListLLMProviders() []llm.ProviderSpec {
	return llm.Providers()
}

// ValidateLLMEndpoint 校验模型接口 HTTPS/回环 URL 安全规范。
func (a *App) ValidateLLMEndpoint(rawURL string) (string, error) {
	return llm.NormalizeChatCompletionsURL(rawURL)
}

// CheckDeprecatedModel 检查模型 ID 是否属于已知退役或弃用列表。
func (a *App) CheckDeprecatedModel(modelID string) DeprecatedModelCheck {
	notice, ok := llm.CheckDeprecatedModel(modelID)
	return DeprecatedModelCheck{Deprecated: ok, Notice: notice}
}

// ── 检查更新与自动更新（GitHub Releases） ──

// CheckForUpdate 查询 GitHub 发布页是否存在新版本。
func (a *App) CheckForUpdate() (updater.CheckResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return updater.NewClient().Check(ctx, version.AppVersion)
}

// CancelUpdate 取消正在进行中的自动更新下载任务。
func (a *App) CancelUpdate() {
	a.updateMu.Lock()
	cancel := a.updateCancel
	a.updateMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// ApplyUpdate 流式下载最新匹配的安装包、边下边算 SHA-256、推送下载进度并在重启后自动展示更新内容。
func (a *App) ApplyUpdate() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	a.updateMu.Lock()
	a.updateCancel = cancel
	a.updateMu.Unlock()
	defer func() {
		a.updateMu.Lock()
		a.updateCancel = nil
		a.updateMu.Unlock()
		cancel()
	}()
	client := updater.NewClient()
	check, err := client.Check(ctx, version.AppVersion)
	if err != nil {
		return err
	}
	if !check.HasUpdate {
		return errors.New("当前已是最新版本。")
	}
	if check.Asset == nil {
		return errors.New("最新版本暂未提供当前系统的自动更新包，请前往 GitHub 发布页手动下载。")
	}
	bin, err := client.DownloadAndExtractWithProgress(ctx, *check.Asset, false, func(p updater.DownloadProgress) {
		a.emitEvent("updater:progress", p)
	})
	if err != nil {
		return err
	}
	if err := updater.SavePendingNotes(a.dataDir, updater.PendingNotes{
		Version:   check.LatestVersion,
		Name:      check.ReleaseName,
		Body:      check.ReleaseNotes,
		HTMLURL:   check.HTMLURL,
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}); err != nil {
		return err
	}
	if err := updater.ApplyAndScheduleRestart(bin); err != nil {
		return err
	}
	if ctx := a.appContext(); ctx != nil {
		go func() {
			time.Sleep(250 * time.Millisecond)
			wailsruntime.Quit(ctx)
		}()
	}
	return nil
}

// ConsumePendingUpdateNotes 读取并清除更新完成后首次打开待展示的新版本说明。
func (a *App) ConsumePendingUpdateNotes() *updater.PendingNotes {
	return updater.ConsumePendingNotes(a.dataDir)
}

// OpenExternalURL 在系统默认浏览器中打开安全的 HTTPS 链接。
func (a *App) OpenExternalURL(rawURL string) {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(rawURL)), "https://") {
		return
	}
	if ctx := a.appContext(); ctx != nil {
		wailsruntime.BrowserOpenURL(ctx, rawURL)
	}
}

// ── 报错捕获与 GitHub Issue 反馈 ──

// ReportFrontendError 记录前端捕获的全局错误或组件异常（自动脱敏）。
func (a *App) ReportFrontendError(source, message, stack string) crashlog.Entry {
	return a.crash.Record(source, message, stack)
}

// ListErrorLogs 返回最近的脱敏错误日志（最新在前）。
func (a *App) ListErrorLogs() []crashlog.Entry {
	return a.crash.List()
}

// ClearErrorLogs 清空内存与本机错误日志文件。
func (a *App) ClearErrorLogs() error {
	return a.crash.Clear()
}

// FormatErrorReport 生成可复制粘贴的 Markdown 脱敏报错摘要。
func (a *App) FormatErrorReport(userNote string) string {
	return a.crash.FormatReport(version.AppVersion, userNote)
}

// OpenGitHubIssue 生成预填脱敏日志的 GitHub Issue 链接并在默认浏览器打开。
func (a *App) OpenGitHubIssue(userNote string) string {
	issueURL := a.crash.BuildIssueURL(crashlog.DefaultRepo, version.AppVersion, userNote)
	if ctx := a.appContext(); ctx != nil {
		wailsruntime.BrowserOpenURL(ctx, issueURL)
	}
	return issueURL
}

// ── 局域网手机采集 ──

// StartMobileUpload 启动临时随机路由局域网上传服务（自动探测局域网 IPv4，回退 127.0.0.1）。
func (a *App) StartMobileUpload() (MobileUploadStatus, error) {
	a.mobileMu.Lock()
	defer a.mobileMu.Unlock()
	if a.receiver != nil {
		return MobileUploadStatus{Running: true, URL: a.receiver.URL(), QRDataURL: a.receiverQR, Files: a.receiver.Files()}, nil
	}
	host := detectLANIP()
	folder := filepath.Join(a.dataDir, "uploads", time.Now().Format("20060102-150405"))
	r, err := mobile.Start(host, folder)
	if err != nil {
		return MobileUploadStatus{}, err
	}
	qr, _ := mobile.QRCodeDataURL(r.URL(), 240)
	r.SetOnFiles(func(files []string) {
		a.emitEvent("mobile:upload", MobileUploadStatus{Running: true, URL: r.URL(), QRDataURL: qr, Files: files})
	})
	a.receiver = r
	a.receiverQR = qr
	return MobileUploadStatus{Running: true, URL: r.URL(), QRDataURL: qr, Files: r.Files()}, nil
}

// StopMobileUpload 停止局域网临时上传服务。
func (a *App) StopMobileUpload() error {
	a.mobileMu.Lock()
	r := a.receiver
	a.receiver = nil
	a.receiverQR = ""
	a.mobileMu.Unlock()
	if r == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return r.Close(ctx)
}

// GetMobileUploadStatus 返回当前上传服务运行状态与已接收文件列表。
func (a *App) GetMobileUploadStatus() MobileUploadStatus {
	a.mobileMu.Lock()
	defer a.mobileMu.Unlock()
	if a.receiver == nil {
		return MobileUploadStatus{Running: false, Files: []string{}}
	}
	// 二维码地址在服务生命周期内固定，复用启动时缓存的 Data URL，避免每次轮询重复生成 PNG。
	return MobileUploadStatus{Running: true, URL: a.receiver.URL(), QRDataURL: a.receiverQR, Files: a.receiver.Files()}
}

func loadAndNormalizeSheetImage(path string, paper domain.PaperSize) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("无法读取试卷文件：%w", err)
	}
	if strings.EqualFold(filepath.Ext(path), ".pdf") {
		jpegs, err := pdf.ExtractEmbeddedJPEGs(raw)
		if err != nil {
			return nil, errors.New("该 PDF 不含可直接提取的扫描照片，请先导出为图片后再试。")
		}
		raw = jpegs[0]
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("不支持的图像格式，请使用 JPEG 或 PNG。")
	}
	corrected, _, err := vision.CorrectPhoto(img, paper, 2000)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, corrected, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func detectLANIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "127.0.0.1"
	}
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet.IP.IsLoopback() {
			continue
		}
		if v4 := ipNet.IP.To4(); v4 != nil && v4.IsPrivate() {
			return v4.String()
		}
	}
	return "127.0.0.1"
}
