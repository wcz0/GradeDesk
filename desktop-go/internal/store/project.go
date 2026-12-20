package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wcz0/gradedesk/desktop-go/internal/domain"
)

var (
	utf8BOM               = []byte{0xEF, 0xBB, 0xBF}
	ErrUnsupportedProject = errors.New("不是支持的项目文件")
)

var knownProjectKeys = map[string]bool{
	"version":      true,
	"revision":     true,
	"notes":        true,
	"subject_pack": true,
	"blank":        true,
	"context":      true,
	"questions":    true,
	"submissions":  true,
	"runs":         true,
	"records":      true,
	"drafts":       true,
}

// AtomicWriteFile 使用同目录临时文件 + Rename 实现原子落盘，避免崩溃损坏原文件。
func AtomicWriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".gradedesk-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// SaveProject 原子保存项目快照（兼容上游 v2 JSON 字段并保留未知扩展字段）。
func SaveProject(path string, p *domain.Project) error {
	if p == nil {
		return errors.New("项目对象为空")
	}
	p.Version = domain.ProjectVersion
	out := map[string]any{
		"version":     p.Version,
		"revision":    p.Revision,
		"notes":       p.Notes,
		"blank":       nonNilSlice(p.Blank),
		"context":     nonNilSlice(p.Context),
		"questions":   nonNilSlice(p.Questions),
		"submissions": nonNilSlice(p.Submissions),
		"runs":        nonNilSlice(p.Runs),
		"records":     nonNilSlice(p.Records),
		"drafts":      nonNilSlice(p.Drafts),
	}
	if p.SubjectPack != nil {
		out["subject_pack"] = p.SubjectPack
	}
	for k, v := range p.Extra {
		if !knownProjectKeys[k] {
			out[k] = v
		}
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWriteFile(path, data)
}

// LoadProject 读取上游 v1/v2 项目快照并保留所有扩展字段。
func LoadProject(path string) (*domain.Project, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	raw = bytes.TrimPrefix(raw, utf8BOM)

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, ErrUnsupportedProject
	}

	var ver int
	if v, ok := fields["version"]; !ok || json.Unmarshal(v, &ver) != nil || (ver != 1 && ver != domain.ProjectVersion) {
		return nil, ErrUnsupportedProject
	}

	p := domain.NewProject()
	p.Version = ver
	if err := json.Unmarshal(raw, p); err != nil {
		return nil, fmt.Errorf("解析项目文件失败: %w", err)
	}
	p.Blank = nonNilSlice(p.Blank)
	p.Context = nonNilSlice(p.Context)
	p.Questions = nonNilSlice(p.Questions)
	p.Submissions = nonNilSlice(p.Submissions)
	p.Runs = nonNilSlice(p.Runs)
	p.Records = nonNilSlice(p.Records)
	p.Drafts = nonNilSlice(p.Drafts)
	p.Extra = map[string]json.RawMessage{}
	for k, v := range fields {
		if !knownProjectKeys[k] {
			p.Extra[k] = v
		}
	}
	return p, nil
}

func nonNilSlice(s []map[string]any) []map[string]any {
	if s == nil {
		return []map[string]any{}
	}
	return s
}
