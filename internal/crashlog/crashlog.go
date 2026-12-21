// Package crashlog 提供纯 Go 的本地错误日志捕获、敏感信息脱敏与 GitHub Issue 预填反馈链接生成。
package crashlog

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

const (
	MaxEntries    = 100
	MaxLogFileLen = 512 * 1024
	DefaultRepo   = "wcz0/GradeDesk"
)

// Entry 描述单条脱敏后的错误记录。
type Entry struct {
	Time    string `json:"time"`
	Source  string `json:"source"` // go-panic | go-runtime | frontend-error | frontend-rejection | react-boundary
	Message string `json:"message"`
	Stack   string `json:"stack,omitempty"`
}

// Recorder 并发安全地记录错误到内存环形缓冲区与本机日志文件。
type Recorder struct {
	path string
	mu   sync.Mutex
	logs []Entry
}

// NewRecorder 创建错误记录器，日志文件保存于 dataDir/logs/errors.log。
func NewRecorder(dataDir string) *Recorder {
	return &Recorder{
		path: filepath.Join(dataDir, "logs", "errors.log"),
		logs: make([]Entry, 0, 32),
	}
}

// Path 返回本机错误日志路径。
func (r *Recorder) Path() string {
	return r.path
}

// Record 脱敏后记录一条错误并追加写入本机日志。
func (r *Recorder) Record(source, message, stack string) Entry {
	e := Entry{
		Time:    time.Now().Format("2006-01-02 15:04:05"),
		Source:  strings.TrimSpace(source),
		Message: Redact(strings.TrimSpace(message)),
		Stack:   Redact(strings.TrimSpace(stack)),
	}
	if e.Source == "" {
		e.Source = "runtime"
	}
	if e.Message == "" {
		e.Message = "（无错误详情）"
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.logs = append(r.logs, e)
	if len(r.logs) > MaxEntries {
		r.logs = r.logs[len(r.logs)-MaxEntries:]
	}
	r.appendToFile(e)
	return e
}

// CapturePanic 捕获当前 goroutine 的 panic 并记录堆栈；建议以 defer rec.CapturePanic("main") 调用。
func (r *Recorder) CapturePanic(source string) any {
	recovered := recover()
	if recovered == nil {
		return nil
	}
	r.Record(source+"-panic", fmt.Sprint(recovered), string(debug.Stack()))
	return recovered
}

// List 返回最近的错误记录（按时间倒序，最新在前）。
func (r *Recorder) List() []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Entry, len(r.logs))
	for i := range r.logs {
		out[len(r.logs)-1-i] = r.logs[i]
	}
	return out
}

// Clear 清空内存与磁盘错误日志。
func (r *Recorder) Clear() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logs = r.logs[:0]
	if err := os.Remove(r.path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// FormatReport 生成适合粘贴或预填到 GitHub Issue 的脱敏报错摘要（Markdown）。
func (r *Recorder) FormatReport(appVersion, userNote string) string {
	entries := r.List()
	var b strings.Builder
	fmt.Fprintf(&b, "## 运行环境\n- 版本：%s\n- 系统：%s/%s\n- Go：%s\n\n", appVersion, runtime.GOOS, runtime.GOARCH, runtime.Version())
	if note := Redact(strings.TrimSpace(userNote)); note != "" {
		fmt.Fprintf(&b, "## 操作描述\n%s\n\n", note)
	}
	b.WriteString("## 错误日志（已自动脱敏）\n")
	if len(entries) == 0 {
		b.WriteString("（暂无已捕获的错误记录）\n")
		return b.String()
	}
	limit := 10
	if len(entries) < limit {
		limit = len(entries)
	}
	b.WriteString("```text\n")
	for _, e := range entries[:limit] {
		fmt.Fprintf(&b, "[%s] [%s] %s\n", e.Time, e.Source, e.Message)
		if e.Stack != "" {
			lines := strings.Split(e.Stack, "\n")
			if len(lines) > 12 {
				lines = append(lines[:12], "... (堆栈已截断)")
			}
			b.WriteString(strings.Join(lines, "\n"))
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	b.WriteString("```\n")
	return b.String()
}

// BuildIssueURL 构造带预填标题与脱敏日志的 GitHub Issue 新建链接（自动限制 URL 安全长度）。
func (r *Recorder) BuildIssueURL(repo, appVersion, userNote string) string {
	if strings.TrimSpace(repo) == "" {
		repo = DefaultRepo
	}
	entries := r.List()
	title := fmt.Sprintf("[报错反馈] GradeDesk %s 异常", appVersion)
	if len(entries) > 0 {
		short := firstLine(entries[0].Message, 60)
		title = fmt.Sprintf("[报错] %s (%s)", short, appVersion)
	}
	body := r.FormatReport(appVersion, userNote)
	// 防止浏览器 GET URL 超长被截断或拒绝。
	bodyRunes := []rune(body)
	if len(bodyRunes) > 3500 {
		body = string(bodyRunes[:3500]) + "\n...\n（日志过长已截断，完整日志请点「复制脱敏日志」后粘贴）"
	}
	q := url.Values{}
	q.Set("title", title)
	q.Set("body", body)
	q.Set("labels", "bug")
	return fmt.Sprintf("https://github.com/%s/issues/new?%s", repo, q.Encode())
}

func (r *Recorder) appendToFile(e Entry) {
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return
	}
	// 简单体积控制：超过上限时重写截断，防止日志无限膨胀。
	if info, err := os.Stat(r.path); err == nil && info.Size() > MaxLogFileLen {
		_ = os.Truncate(r.path, 0)
	}
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "[%s] [%s] %s\n", e.Time, e.Source, e.Message)
	if e.Stack != "" {
		_, _ = fmt.Fprintf(f, "%s\n", e.Stack)
	}
	_, _ = f.WriteString("---\n")
}

var (
	reSKKey     = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{8,}\b`)
	reBearer    = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._\-]{8,}`)
	reAPIKeyKV  = regexp.MustCompile(`(?i)(api[_-]?key|token|password)\s*[:=]\s*["']?[^\s,"'&]+`)
	reWinHome   = regexp.MustCompile(`(?i)([A-Z]:\\Users\\)([^\\/\s]+)`)
	reMacHome   = regexp.MustCompile(`(/Users/)([^/\s]+)`)
	reLinuxHome = regexp.MustCompile(`(/home/)([^/\s]+)`)
)

// Redact 对错误消息与堆栈中的常见密钥和本机用户名路径执行自动脱敏。
func Redact(text string) string {
	s := reSKKey.ReplaceAllString(text, "sk-***REDACTED***")
	s = reBearer.ReplaceAllString(s, "Bearer ***REDACTED***")
	s = reAPIKeyKV.ReplaceAllString(s, "$1=***REDACTED***")
	s = reWinHome.ReplaceAllString(s, "${1}<user>")
	s = reMacHome.ReplaceAllString(s, "${1}<user>")
	s = reLinuxHome.ReplaceAllString(s, "${1}<user>")
	return s
}

func firstLine(s string, maxRunes int) string {
	line := strings.SplitN(strings.TrimSpace(s), "\n", 2)[0]
	rs := []rune(line)
	if len(rs) > maxRunes {
		return string(rs[:maxRunes]) + "…"
	}
	return line
}
