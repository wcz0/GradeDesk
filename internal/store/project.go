package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/wcz0/gradedesk/internal/domain"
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

const (
	maxRecentProjects = 10
	workspaceExtraKey = "workspace"
)

// RecentProject 描述最近打开或保存的项目文件。
type RecentProject struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	UpdatedAt string `json:"updated_at"`
}

// ProjectSession 持久化当前项目关联、未保存草稿标记与最近项目列表。
type ProjectSession struct {
	ActivePath     string          `json:"active_path"`
	Dirty          bool            `json:"dirty"`
	DraftUpdatedAt string          `json:"draft_updated_at,omitempty"`
	Recent         []RecentProject `json:"recent"`
}

// ProjectSessionStore 负责项目会话与最近项目列表的原子落盘。
type ProjectSessionStore struct {
	path string
	mu   sync.RWMutex
}

// NewProjectSessionStore 创建项目会话存储。
func NewProjectSessionStore(dataDir string) *ProjectSessionStore {
	return &ProjectSessionStore{path: filepath.Join(dataDir, "project-session.json")}
}

// Load 读取项目会话；文件不存在或损坏时返回 false。
func (s *ProjectSessionStore) Load() (ProjectSession, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return ProjectSession{}, false
	}
	raw = bytes.TrimPrefix(raw, utf8BOM)
	var sess ProjectSession
	if err := json.Unmarshal(raw, &sess); err != nil {
		return ProjectSession{}, false
	}
	if sess.Recent == nil {
		sess.Recent = []RecentProject{}
	}
	return sess, true
}

// Save 原子保存项目会话（权限 0600）并限制最近项目数量。
func (s *ProjectSessionStore) Save(sess ProjectSession) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess.Recent == nil {
		sess.Recent = []RecentProject{}
	}
	if len(sess.Recent) > maxRecentProjects {
		sess.Recent = sess.Recent[:maxRecentProjects]
	}
	data, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteWithMode(s.path, data, 0o600)
}

// UpsertRecentProject 将项目置顶到最近列表，按规范化路径去重并截断至上限。
func UpsertRecentProject(recent []RecentProject, item RecentProject) []RecentProject {
	key := strings.ToLower(filepath.Clean(item.Path))
	out := make([]RecentProject, 0, len(recent)+1)
	out = append(out, item)
	seen := map[string]bool{key: true}
	for _, r := range recent {
		if strings.TrimSpace(r.Path) == "" {
			continue
		}
		k := strings.ToLower(filepath.Clean(r.Path))
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, r)
		if len(out) >= maxRecentProjects {
			break
		}
	}
	return out
}

// ProjectFromWorkspace 将当前工作区编码为兼容上游 v2 的项目快照，并保留已有文件中的未知扩展字段。
func ProjectFromWorkspace(ws WorkspaceState, pack *domain.SubjectPack, existing *domain.Project) (*domain.Project, error) {
	p := domain.NewProject()
	p.Revision = 1
	if existing != nil {
		p.Revision = existing.Revision + 1
		p.Blank = nonNilSlice(existing.Blank)
		p.Context = nonNilSlice(existing.Context)
		p.Submissions = nonNilSlice(existing.Submissions)
		p.Runs = nonNilSlice(existing.Runs)
		p.Records = nonNilSlice(existing.Records)
		p.Drafts = nonNilSlice(existing.Drafts)
		for k, v := range existing.Extra {
			if k == workspaceExtraKey {
				continue
			}
			p.Extra[k] = append(json.RawMessage(nil), v...)
		}
	}
	p.Notes = ws.Title
	switch {
	case pack != nil:
		copied := *pack
		p.SubjectPack = &copied
	case existing != nil && existing.SubjectPack != nil && strings.TrimSpace(ws.SubjectName) == existing.SubjectPack.Name:
		copied := *existing.SubjectPack
		p.SubjectPack = &copied
	default:
		p.SubjectPack = nil
	}
	questions := make([]map[string]any, 0, len(ws.Questions))
	for _, q := range ws.Questions {
		raw, err := json.Marshal(q)
		if err != nil {
			return nil, fmt.Errorf("编码题目失败: %w", err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, fmt.Errorf("编码题目失败: %w", err)
		}
		questions = append(questions, m)
	}
	p.Questions = questions
	wsRaw, err := json.Marshal(ws)
	if err != nil {
		return nil, fmt.Errorf("编码工作区失败: %w", err)
	}
	p.Extra[workspaceExtraKey] = wsRaw
	return p, nil
}

// WorkspaceFromProject 从项目快照恢复工作区；优先读取工作区扩展字段，并兼容仅含上游标准字段的 v1/v2 文件。
func WorkspaceFromProject(p *domain.Project, fallbackTitle string) (WorkspaceState, error) {
	if p == nil {
		return DefaultWorkspace(), errors.New("项目对象为空")
	}
	if raw, ok := p.Extra[workspaceExtraKey]; ok && len(bytes.TrimSpace(raw)) > 0 {
		ws := DefaultWorkspace()
		if err := json.Unmarshal(raw, &ws); err != nil {
			return DefaultWorkspace(), fmt.Errorf("解析项目工作区失败: %w", err)
		}
		ws = normalizeWorkspace(ws)
		if strings.TrimSpace(fallbackTitle) != "" && strings.TrimSpace(ws.Title) == "" {
			ws.Title = fallbackTitle
		}
		return ws, nil
	}
	ws := DefaultWorkspace()
	if title := strings.TrimSpace(p.Notes); title != "" {
		ws.Title = title
	} else if title := strings.TrimSpace(fallbackTitle); title != "" {
		ws.Title = title
	}
	if p.SubjectPack != nil {
		ws.SubjectName = p.SubjectPack.Name
	}
	questions := make([]domain.Question, 0, len(p.Questions))
	for _, m := range p.Questions {
		raw, err := json.Marshal(m)
		if err != nil {
			continue
		}
		var q domain.Question
		if err := json.Unmarshal(raw, &q); err != nil || strings.TrimSpace(q.ID) == "" {
			continue
		}
		if q.Ordinal <= 0 {
			q.Ordinal = len(questions) + 1
		}
		if q.Page <= 0 {
			q.Page = 1
		}
		questions = append(questions, q)
	}
	if len(questions) > 0 {
		ws.Questions = questions
	}
	return normalizeWorkspace(ws), nil
}
func nonNilSlice(s []map[string]any) []map[string]any {
	if s == nil {
		return []map[string]any{}
	}
	return s
}
