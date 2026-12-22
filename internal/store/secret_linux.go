//go:build linux

package store

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

const linuxSecretTimeout = 10 * time.Second

func platformSecretBackend() SecretBackend {
	return newChunkedSecretBackend(linuxSecretServiceKV{}, "Secret Service")
}

type linuxSecretServiceKV struct{}

func findSecretTool() (string, error) {
	path, err := exec.LookPath("secret-tool")
	if err != nil {
		return "", errors.New("未找到 secret-tool，请安装 libsecret 工具（如 libsecret-tools / libsecret）并启用系统密钥环（GNOME Keyring / KWallet）")
	}
	return path, nil
}

func (linuxSecretServiceKV) Read(account string) (string, error) {
	bin, err := findSecretTool()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), linuxSecretTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "lookup", "service", secretServiceName, "account", account)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", errors.New("Linux Secret Service 读取超时，请检查系统密钥环是否已解锁")
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && strings.TrimSpace(stderr.String()) == "" && strings.TrimSpace(stdout.String()) == "" {
			return "", errSecretNotFound
		}
		return "", errors.New("Linux Secret Service 无法读取本机 API 密钥，请检查密钥环是否已解锁")
	}
	out := strings.TrimSpace(stdout.String())
	if out == "" {
		return "", errSecretNotFound
	}
	return out, nil
}

func (linuxSecretServiceKV) Write(account, value string) error {
	bin, err := findSecretTool()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), linuxSecretTimeout)
	defer cancel()
	// 通过 stdin 传入值，避免敏感内容出现在命令行参数或进程列表中。
	cmd := exec.CommandContext(ctx, bin, "store", "--label="+secretServiceName+" API Keys", "service", secretServiceName, "account", account)
	cmd.Stdin = strings.NewReader(value)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err = cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("Linux Secret Service 保存超时，请检查系统密钥环是否已解锁")
	}
	if err != nil {
		return errors.New("Linux Secret Service 无法保存本机 API 密钥，请检查系统密钥环是否已解锁")
	}
	return nil
}

func (linuxSecretServiceKV) Delete(account string) bool {
	bin, err := findSecretTool()
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), linuxSecretTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "clear", "service", secretServiceName, "account", account)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err = cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return false
	}
	if err == nil {
		return true
	}
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && strings.TrimSpace(stderr.String()) == ""
}
