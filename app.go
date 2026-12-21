package main

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"sync"
	"time"

	"github.com/wcz0/gradedesk/internal/classroom"
	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/llm"
	"github.com/wcz0/gradedesk/internal/mobile"
	"github.com/wcz0/gradedesk/internal/pdf"
	"github.com/wcz0/gradedesk/internal/printcal"
	"github.com/wcz0/gradedesk/internal/store"
	"github.com/wcz0/gradedesk/internal/subjects"
	"github.com/wcz0/gradedesk/internal/version"
)

// App 是暴露给 Wails 前端的统一薄门面，所有业务逻辑均位于 internal/ 包中。
type App struct {
	ctx        context.Context
	dataDir    string
	classrooms *store.ClassRegister
	prefs      *store.PrefStore

	mobileMu sync.Mutex
	receiver *mobile.Receiver
}

// SystemInfo 返回当前 Go + Wails 运行时信息。
type SystemInfo struct {
	Version      string `json:"version"`
	UpstreamBase string `json:"upstream_base"`
	DisplayName  string `json:"display_name"`
	DataDir      string `json:"data_dir"`
	Mode         string `json:"mode"`
}

// MobileUploadStatus 描述局域网手机临时上传服务状态。
type MobileUploadStatus struct {
	Running bool     `json:"running"`
	URL     string   `json:"url"`
	Files   []string `json:"files"`
}

// DeprecatedModelCheck 返回模型退役检查结果。
type DeprecatedModelCheck struct {
	Deprecated bool                 `json:"deprecated"`
	Notice     llm.DeprecatedNotice `json:"notice"`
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
		dataDir:    dir,
		classrooms: store.NewClassRegister(filepath.Join(dir, "classrooms.sqlite3")),
		prefs:      store.NewPrefStore(filepath.Join(dir, "preferences.json")),
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) shutdown(_ context.Context) {
	_ = a.StopMobileUpload()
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

// SetClassArchived 归档或恢复班级。
func (a *App) SetClassArchived(classID string, archived bool) error {
	return a.classrooms.SetArchived(classID, archived)
}

// SaveClassStudents 使用乐观锁更新指定班级学生名单。
func (a *App) SaveClassStudents(classID string, students []domain.Student) error {
	items, err := a.classrooms.List(true)
	if err != nil {
		return err
	}
	for _, c := range items {
		if c.ID == classID {
			return a.classrooms.ReplaceStudents(c, students)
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

// StartMobileUpload 启动临时随机路由局域网上传服务（自动探测局域网 IPv4，回退 127.0.0.1）。
func (a *App) StartMobileUpload() (MobileUploadStatus, error) {
	a.mobileMu.Lock()
	defer a.mobileMu.Unlock()
	if a.receiver != nil {
		return MobileUploadStatus{Running: true, URL: a.receiver.URL(), Files: a.receiver.Files()}, nil
	}
	host := detectLANIP()
	folder := filepath.Join(a.dataDir, "uploads", time.Now().Format("20060102-150405"))
	r, err := mobile.Start(host, folder)
	if err != nil {
		return MobileUploadStatus{}, err
	}
	a.receiver = r
	return MobileUploadStatus{Running: true, URL: r.URL(), Files: r.Files()}, nil
}

// StopMobileUpload 停止局域网临时上传服务。
func (a *App) StopMobileUpload() error {
	a.mobileMu.Lock()
	r := a.receiver
	a.receiver = nil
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
	return MobileUploadStatus{Running: true, URL: a.receiver.URL(), Files: a.receiver.Files()}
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
