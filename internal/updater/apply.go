package updater

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// ApplyAndScheduleRestart 将新可执行文件写入磁盘并启动独立替换/重启流程。
// 调用成功后，宿主进程应尽快调用退出（如 Wails runtime.Quit）。
func ApplyAndScheduleRestart(newBinary []byte) error {
	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("无法定位当前程序路径：%w", err)
	}
	exePath, err = filepath.EvalSymlinks(exePath)
	if err != nil {
		return fmt.Errorf("解析程序路径失败：%w", err)
	}
	if runtime.GOOS == "windows" {
		return applyWindows(exePath, newBinary)
	}
	return applyUnix(exePath, newBinary)
}

func applyUnix(exePath string, newBinary []byte) error {
	tmpPath := exePath + ".update-tmp"
	if err := os.WriteFile(tmpPath, newBinary, 0o755); err != nil {
		return fmt.Errorf("写入新版本程序失败：%w", err)
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("替换程序文件失败：%w", err)
	}
	cmd := exec.Command(exePath)
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil
	return cmd.Start()
}

func applyWindows(exePath string, newBinary []byte) error {
	newPath := exePath + ".new"
	if err := os.WriteFile(newPath, newBinary, 0o700); err != nil {
		return fmt.Errorf("写入新版本程序失败：%w", err)
	}
	pid := os.Getpid()
	scriptPath := filepath.Join(os.TempDir(), fmt.Sprintf("gradedesk-update-%d.cmd", time.Now().UnixNano()))
	script := fmt.Sprintf(`@echo off
setlocal
set "PID=%d"
set "OLD=%s"
set "NEW=%s"
for /L %%%%I in (1,1,30) do (
  tasklist /FI "PID eq %%PID%%" 2>NUL | find "%%PID%%" >NUL
  if errorlevel 1 goto swap
  timeout /t 1 /nobreak >NUL
)
:swap
move /Y "%%NEW%%" "%%OLD%%" >NUL
start "" "%%OLD%%"
del "%%~f0" >NUL 2>&1
`, pid, exePath, newPath)

	if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
		_ = os.Remove(newPath)
		return fmt.Errorf("创建更新脚本失败：%w", err)
	}
	cmd := exec.Command("cmd.exe", "/C", "start", "", "/MIN", scriptPath)
	return cmd.Start()
}
