package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"sync"
)

// PrefStore 管理本机非敏感偏好配置（并发安全、原子写入）。
// 注意：API 密钥后续阶段接入系统钥匙串 / DPAPI，不直接明文写入本文件。
type PrefStore struct {
	path string
	mu   sync.RWMutex
}

// NewPrefStore 创建偏好配置存储。
func NewPrefStore(path string) *PrefStore {
	return &PrefStore{path: path}
}

// Read 返回当前配置浅拷贝；文件不存在或损坏时返回空 map。
func (s *PrefStore) Read() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.readLocked()
}

func (s *PrefStore) readLocked() map[string]any {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return map[string]any{}
	}
	raw = bytes.TrimPrefix(raw, utf8BOM)
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil || data == nil {
		return map[string]any{}
	}
	return data
}

// Update 合并更新键值并原子写入磁盘。
func (s *PrefStore) Update(patch map[string]any) error {
	if patch == nil {
		return errors.New("更新参数为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.readLocked()
	for k, v := range patch {
		if v == nil {
			delete(cur, k)
		} else {
			cur[k] = v
		}
	}
	data, err := json.MarshalIndent(cur, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWriteFile(s.path, data)
}
