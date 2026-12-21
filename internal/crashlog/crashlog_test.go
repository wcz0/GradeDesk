package crashlog

import (
	"os"
	"strings"
	"testing"
)

func TestRedactRemovesSecretsAndUserPaths(t *testing.T) {
	raw := `request failed: Bearer eyJhbGciOiJIUzI1NiJ9.xxx with sk-1234567890abcdef at C:\Users\Alice\Desktop\a.jpg and api_key=mysecret123 /Users/bob/docs /home/carol/test`
	got := Redact(raw)
	for _, leak := range []string{"sk-1234567890abcdef", "eyJhbGciOiJIUzI1NiJ9", "Alice", "mysecret123", "/Users/bob", "/home/carol"} {
		if strings.Contains(got, leak) {
			t.Errorf("secret/path leaked after redact: %q in %q", leak, got)
		}
	}
	for _, must := range []string{"***REDACTED***", "<user>"} {
		if !strings.Contains(got, must) {
			t.Errorf("expected placeholder %q in %q", must, got)
		}
	}
}

func TestRecordListBuildIssueURLAndClear(t *testing.T) {
	dir := t.TempDir()
	rec := NewRecorder(dir)

	rec.Record("go-runtime", "open C:\\Users\\Tom\\exam.png failed with sk-abcdef123456", "goroutine 1 [running]:\nmain.main()")
	entries := rec.List()
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if strings.Contains(entries[0].Message, "Tom") || strings.Contains(entries[0].Message, "sk-abcdef") {
		t.Fatalf("entry was not redacted: %+v", entries[0])
	}
	if _, err := os.Stat(rec.Path()); err != nil {
		t.Fatalf("expected log file persisted: %v", err)
	}

	issueURL := rec.BuildIssueURL("wcz0/GradeDesk", "3.0.0-alpha.7-go.9", "点击批改时报错")
	if !strings.HasPrefix(issueURL, "https://github.com/wcz0/GradeDesk/issues/new?") {
		t.Fatalf("unexpected issue URL: %s", issueURL)
	}
	if !strings.Contains(issueURL, "labels=bug") {
		t.Fatalf("expected bug label in URL: %s", issueURL)
	}

	if err := rec.Clear(); err != nil {
		t.Fatalf("Clear failed: %v", err)
	}
	if len(rec.List()) != 0 {
		t.Fatal("expected empty logs after Clear")
	}
}

func TestCapturePanic(t *testing.T) {
	rec := NewRecorder(t.TempDir())
	func() {
		defer rec.CapturePanic("worker")
		panic("boom with sk-secretkey999")
	}()
	entries := rec.List()
	if len(entries) != 1 || entries[0].Source != "worker-panic" {
		t.Fatalf("unexpected panic capture: %+v", entries)
	}
	if strings.Contains(entries[0].Message, "sk-secretkey999") {
		t.Fatalf("panic secret leaked: %+v", entries[0])
	}
}
