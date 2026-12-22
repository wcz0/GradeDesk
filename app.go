package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/wcz0/gradedesk/internal/crashlog"
	"github.com/wcz0/gradedesk/internal/grading"
	"github.com/wcz0/gradedesk/internal/llm"
	"github.com/wcz0/gradedesk/internal/mobile"
	"github.com/wcz0/gradedesk/internal/store"
	"github.com/wcz0/gradedesk/internal/version"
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
