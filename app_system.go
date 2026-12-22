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
	"strings"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/wcz0/gradedesk/internal/crashlog"
	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/mobile"
	"github.com/wcz0/gradedesk/internal/pdf"
	"github.com/wcz0/gradedesk/internal/printcal"
	"github.com/wcz0/gradedesk/internal/updater"
	"github.com/wcz0/gradedesk/internal/version"
	"github.com/wcz0/gradedesk/internal/vision"
)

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
