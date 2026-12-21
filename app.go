package main

import (
	"context"
	"path/filepath"

	"github.com/wcz0/gradedesk/internal/classroom"
	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/llm"
	"github.com/wcz0/gradedesk/internal/pdf"
	"github.com/wcz0/gradedesk/internal/printcal"
	"github.com/wcz0/gradedesk/internal/store"
	"github.com/wcz0/gradedesk/internal/subjects"
	"github.com/wcz0/gradedesk/internal/version"
)

// App 是暴露给 Wails 前端的统一薄门面，核心业务均位于 internal/ 包中。
type App struct {
	ctx        context.Context
	dataDir    string
	classrooms *store.ClassRegister
	prefs      *store.PrefStore
}

// SystemInfo 返回当前 Go + Wails 运行时信息。
type SystemInfo struct {
	Version      string `json:"version"`
	UpstreamBase string `json:"upstream_base"`
	DisplayName  string `json:"display_name"`
	DataDir      string `json:"data_dir"`
	Mode         string `json:"mode"`
}

// NewApp 初始化本地数据目录与核心存储服务（零 Python Sidecar）。
func NewApp() *App {
	dir, err := store.DefaultDataDir()
	if err != nil {
		dir = ".gradedesk-data"
	}
	return &App{
		dataDir:    dir,
		classrooms: store.NewClassRegister(filepath.Join(dir, "classrooms.sqlite3")),
		prefs:      store.NewPrefStore(filepath.Join(dir, "preferences.json")),
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

// GetSystemInfo 返回应用版本、基准提交与本机数据目录。
func (a *App) GetSystemInfo() SystemInfo {
	return SystemInfo{
		Version:      version.AppVersion,
		UpstreamBase: version.UpstreamBase,
		DisplayName:  version.AppDisplayName,
		DataDir:      a.dataDir,
		Mode:         "go-wails-native",
	}
}

// ListSubjectPresets 返回内置纯数据学科规则包列表。
func (a *App) ListSubjectPresets() []domain.SubjectPack {
	return subjects.Builtins()
}

// ValidateSubjectPackJSON 校验上传的学科规则包 JSON 内容。
func (a *App) ValidateSubjectPackJSON(raw string) (domain.SubjectPack, error) {
	return subjects.ValidateJSON([]byte(raw))
}

// ListClasses 返回本地 SQLite 中的班级列表。
func (a *App) ListClasses(includeArchived bool) ([]domain.Classroom, error) {
	return a.classrooms.List(includeArchived)
}

// CreateClass 创建新班级并返回班级 ID。
func (a *App) CreateClass(name string) (string, error) {
	return a.classrooms.SaveName(name, "")
}

// ComputeCalibrationPoint 根据 4/6 参数打印校准偏移计算套印目标指令坐标（毫米）。
func (a *App) ComputeCalibrationPoint(x, y float64, paper domain.PaperSize, shifts []float64) (printcal.Point, error) {
	valid, err := printcal.ValidateProfile(shifts, paper)
	if err != nil {
		return printcal.Point{}, err
	}
	return printcal.CommandPoint(x, y, paper, valid), nil
}

// ListLLMProviders 返回内置多厂商 AI 模型目录。
func (a *App) ListLLMProviders() []llm.ProviderSpec {
	return llm.Providers()
}

// ValidateLLMEndpoint 校验模型接口 HTTPS/回环 URL 安全规范。
func (a *App) ValidateLLMEndpoint(rawURL string) (string, error) {
	return llm.NormalizeChatCompletionsURL(rawURL)
}

// ExportCalibrationSheetPDF 生成五点统一校准测试纸 PDF 并写入指定路径（默认数据目录下）。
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
