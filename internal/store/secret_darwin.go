//go:build darwin

package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const macKeychainTimeout = 10 * time.Second

func platformSecretBackend() SecretBackend {
	return newChunkedSecretBackend(darwinKeychainKV{}, "钥匙串")
}

type darwinKeychainKV struct{}

func (darwinKeychainKV) Read(account string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), macKeychainTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", secretServiceName, "-a", account, "-w")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", errors.New("macOS 钥匙串读取超时，请检查登录钥匙串是否已解锁")
	}
	if err != nil {
		var exitErr *exec.ExitError
		stderrLower := strings.ToLower(stderr.String())
		if (errors.As(err, &exitErr) && exitErr.ExitCode() == 44) || strings.Contains(stderrLower, "could not be found") {
			return "", errSecretNotFound
		}
		return "", errors.New("macOS 钥匙串无法读取本机 API 密钥")
	}
	return strings.TrimSpace(stdout.String()), nil
}

func (darwinKeychainKV) Write(account, value string) error {
	if !isSafeKeychainToken(account) || !isSafeKeychainToken(value) {
		return errors.New("macOS 钥匙串参数包含非法字符")
	}
	ctx, cancel := context.WithTimeout(context.Background(), macKeychainTimeout)
	defer cancel()
	// 通过 stdin（-i 模式）传递密文，避免 API Key 元信息出现在进程命令行参数中。
	cmd := exec.CommandContext(ctx, "/usr/bin/security", "-i")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s %s -a %s -w %s\n", secretServiceName, account, value))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("macOS 钥匙串保存超时，请检查登录钥匙串是否已解锁")
	}
	if err != nil {
		return errors.New("macOS 钥匙串无法保存本机 API 密钥，请检查登录钥匙串是否已解锁")
	}
	return nil
}

func (darwinKeychainKV) Delete(account string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), macKeychainTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/security", "delete-generic-password", "-s", secretServiceName, "-a", account)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return false
	}
	if err == nil {
		return true
	}
	var exitErr *exec.ExitError
	stderrLower := strings.ToLower(stderr.String())
	return (errors.As(err, &exitErr) && exitErr.ExitCode() == 44) || strings.Contains(stderrLower, "could not be found")
}

func isSafeKeychainToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '+' || c == '/' || c == '=' || c == ':' || c == '-' || c == '_'
		if !ok {
			return false
		}
	}
	return true
}
