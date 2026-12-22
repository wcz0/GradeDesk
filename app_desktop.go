package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/wcz0/gradedesk/internal/store"
)

// ── 通用桌面交互与班级补齐绑定（GDESK-45） ──

// RenameClass 重命名已有班级并写入 SQLite。
func (a *App) RenameClass(classID, name string) (string, error) {
	classID = strings.TrimSpace(classID)
	if classID == "" {
		return "", errors.New("缺少班级 ID。")
	}
	return a.classrooms.SaveName(name, classID)
}

// PickSingleGradingFile 打开系统原生单文件选择对话框，用于选择待批改图片或扫描版 PDF。
func (a *App) PickSingleGradingFile() (string, error) {
	ctx := a.appContext()
	if ctx == nil {
		return "", errors.New("应用窗口尚未就绪。")
	}
	path, err := wailsruntime.OpenFileDialog(ctx, wailsruntime.OpenDialogOptions{
		Title: "选择学生试卷图片或扫描版 PDF",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "试卷图像或 PDF (*.jpg;*.jpeg;*.png;*.pdf)", Pattern: "*.jpg;*.jpeg;*.png;*.pdf"},
			{DisplayName: "所有文件 (*.*)", Pattern: "*.*"},
		},
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(path), nil
}

func validateExistingLocalPath(target string) (string, os.FileInfo, error) {
	cleaned := strings.TrimSpace(target)
	if cleaned == "" {
		return "", nil, errors.New("文件路径为空。")
	}
	if strings.ContainsAny(cleaned, "\x00\r\n") {
		return "", nil, errors.New("文件路径包含非法控制字符。")
	}
	abs, err := filepath.Abs(cleaned)
	if err != nil {
		return "", nil, fmt.Errorf("无法解析文件路径：%w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", nil, fmt.Errorf("目标文件或目录不存在：%w", err)
	}
	return abs, info, nil
}

// OpenLocalPath 使用系统默认程序打开本机已存在的文件或目录。
func (a *App) OpenLocalPath(target string) error {
	abs, _, err := validateExistingLocalPath(target)
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", abs)
	case "darwin":
		cmd = exec.Command("open", abs)
	default:
		cmd = exec.Command("xdg-open", abs)
	}
	return cmd.Start()
}

// RevealLocalFile 打开文件所在目录并在支持的平台上高亮选中该文件。
func (a *App) RevealLocalFile(target string) error {
	abs, info, err := validateExistingLocalPath(target)
	if err != nil {
		return err
	}
	dir := abs
	if !info.IsDir() {
		dir = filepath.Dir(abs)
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		if info.IsDir() {
			cmd = exec.Command("explorer", abs)
		} else {
			cmd = exec.Command("explorer", "/select,"+abs)
		}
	case "darwin":
		if info.IsDir() {
			cmd = exec.Command("open", abs)
		} else {
			cmd = exec.Command("open", "-R", abs)
		}
	default:
		cmd = exec.Command("xdg-open", dir)
	}
	return cmd.Start()
}

func isPathWithinDir(root, candidate string) bool {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	absCand, err := filepath.Abs(candidate)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absRoot, absCand)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

// ImportUploadedPhotos 将局域网手机上传目录内已接收的照片送入第 3 步整班批改队列。
func (a *App) ImportUploadedPhotos(files []string) (store.WorkspaceState, error) {
	if len(files) == 0 {
		return store.WorkspaceState{}, errors.New("当前没有可导入的手机上传照片。")
	}
	uploadsRoot := filepath.Join(a.dataDir, "uploads")
	valid := make([]string, 0, len(files))
	for _, f := range files {
		abs, info, err := validateExistingLocalPath(f)
		if err != nil || info.IsDir() {
			return store.WorkspaceState{}, errors.New("存在无效或缺失的上传照片，请刷新后重试。")
		}
		if !isPathWithinDir(uploadsRoot, abs) {
			return store.WorkspaceState{}, errors.New("仅允许导入本机手机上传目录中的照片。")
		}
		valid = append(valid, abs)
	}
	return a.ImportPaperStack(valid, false)
}
