package main

import (
	"encoding/base64"
	"errors"

	"github.com/wcz0/gradedesk/internal/store"
)

// memSecretBackend 供主包集成测试隔离真实系统钥匙串（macOS/Linux CI 无交互式密钥环）。
type memSecretBackend struct {
	data map[string]string
}

func newMemSecretBackend() *memSecretBackend {
	return &memSecretBackend{data: map[string]string{}}
}

func (m *memSecretBackend) Save(account string, plaintext []byte, meta *store.SecretMeta, persistMeta func(store.SecretMeta) error) error {
	m.data[account] = base64.StdEncoding.EncodeToString(plaintext)
	meta.KeychainAccount = account
	if persistMeta != nil {
		return persistMeta(*meta)
	}
	return nil
}

func (m *memSecretBackend) Load(account string, meta store.SecretMeta) ([]byte, error) {
	key := meta.KeychainAccount
	if key == "" {
		key = account
	}
	raw, ok := m.data[key]
	if !ok {
		return nil, errors.New("secret not found")
	}
	return base64.StdEncoding.DecodeString(raw)
}

func (m *memSecretBackend) Clear(account string, meta *store.SecretMeta, persistMeta func(store.SecretMeta) error) (string, error) {
	delete(m.data, account)
	delete(m.data, meta.KeychainAccount)
	meta.KeychainAccount = ""
	if persistMeta != nil {
		return "", persistMeta(*meta)
	}
	return "", nil
}
