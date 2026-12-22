package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/wcz0/gradedesk/internal/domain"
)

// PaperTemplate 描述可跨批次复用的试卷题框与标准答案模板。
type PaperTemplate struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	SubjectName string            `json:"subject_name,omitempty"`
	Paper       domain.PaperSize  `json:"paper"`
	Questions   []domain.Question `json:"questions"`
	UpdatedAt   string            `json:"updated_at"`
}

// TemplateStore 将试卷模板持久化到本机 JSON 文件（原子写入、并发安全）。
type TemplateStore struct {
	path string
	mu   sync.RWMutex
}

// NewTemplateStore 创建试卷模板存储（位于应用数据目录 templates.json）。
func NewTemplateStore(dataDir string) *TemplateStore {
	return &TemplateStore{path: filepath.Join(dataDir, "templates.json")}
}

func (s *TemplateStore) loadLocked() []PaperTemplate {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return []PaperTemplate{}
	}
	var items []PaperTemplate
	if err := json.Unmarshal(raw, &items); err != nil || items == nil {
		return []PaperTemplate{}
	}
	return items
}

func (s *TemplateStore) saveLocked(items []PaperTemplate) error {
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWriteFile(s.path, data)
}

// List 返回所有已保存模板（按更新时间倒序）。
func (s *TemplateStore) List() []PaperTemplate {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := s.loadLocked()
	sort.Slice(items, func(i, j int) bool { return items[i].UpdatedAt > items[j].UpdatedAt })
	return items
}

// Save 保存或按名称更新一个试卷模板。
func (s *TemplateStore) Save(tpl PaperTemplate) (PaperTemplate, error) {
	tpl.Name = strings.TrimSpace(tpl.Name)
	if tpl.Name == "" {
		return PaperTemplate{}, errors.New("模板名称不能为空。")
	}
	if len(tpl.Questions) == 0 {
		return PaperTemplate{}, errors.New("模板至少包含一道题目。")
	}
	if tpl.Paper.WidthMM <= 0 || tpl.Paper.HeightMM <= 0 {
		tpl.Paper = domain.PaperSize{WidthMM: 210, HeightMM: 297}
	}
	tpl.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")

	s.mu.Lock()
	defer s.mu.Unlock()
	items := s.loadLocked()
	if tpl.ID == "" {
		for _, old := range items {
			if strings.EqualFold(old.Name, tpl.Name) {
				tpl.ID = old.ID
				break
			}
		}
	}
	if tpl.ID == "" {
		tpl.ID = uuid.NewString()
	}
	replaced := false
	for i := range items {
		if items[i].ID == tpl.ID {
			items[i] = tpl
			replaced = true
			break
		}
	}
	if !replaced {
		items = append(items, tpl)
	}
	if err := s.saveLocked(items); err != nil {
		return PaperTemplate{}, err
	}
	return tpl, nil
}

// Get 按 ID 读取模板。
func (s *TemplateStore) Get(id string) (PaperTemplate, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, it := range s.loadLocked() {
		if it.ID == id {
			return it, true
		}
	}
	return PaperTemplate{}, false
}

// Delete 按 ID 删除模板。
func (s *TemplateStore) Delete(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := s.loadLocked()
	next := make([]PaperTemplate, 0, len(items))
	removed := false
	for _, it := range items {
		if it.ID == id {
			removed = true
			continue
		}
		next = append(next, it)
	}
	if !removed {
		return false, nil
	}
	if err := s.saveLocked(next); err != nil {
		return false, err
	}
	return true, nil
}
