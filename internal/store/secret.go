package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
)

const (
	// secretServiceName 是 macOS Keychain 与 Linux Secret Service 使用的服务名。
	secretServiceName = "GradeDesk-go"

	// keychainInlineLimit 对齐上游 core/local_preferences.py：单条钥匙串记录的 base64 字符上限。
	keychainInlineLimit = 3000
)

var (
	// errSecretNotFound 仅在系统凭据存储明确确认记录不存在时返回。
	errSecretNotFound = errors.New("未找到本机加密保存的 API 密钥记录")

	// errSecretUnsupported 在未提供系统加密后端的平台上返回。
	errSecretUnsupported = errors.New("当前系统不支持加密保存 API 密钥（仅支持 Windows DPAPI、macOS Keychain 与 Linux Secret Service）")
)

// modelSecrets 仅保存需要系统级加密保护的敏感字段。
type modelSecrets struct {
	APIKeys        string `json:"api_keys,omitempty"`
	AnalyzeAPIKeys string `json:"analyze_api_keys,omitempty"`
	ReviewAPIKeys  string `json:"review_api_keys,omitempty"`
	JudgeAPIKeys   string `json:"judge_api_keys,omitempty"`
}

func (m modelSecrets) isEmpty() bool {
	return m.APIKeys == "" && m.AnalyzeAPIKeys == "" && m.ReviewAPIKeys == "" && m.JudgeAPIKeys == ""
}

func encodeModelSecrets(sec modelSecrets) ([]byte, error) {
	return json.Marshal(sec)
}

func decodeModelSecrets(raw []byte) (modelSecrets, error) {
	var sec modelSecrets
	if err := json.Unmarshal(raw, &sec); err != nil {
		return modelSecrets{}, err
	}
	return sec, nil
}

// SecretMeta 保存模型配置加密信封在 model-config.json 中的非敏感元数据。
// 注意：本结构绝不包含任何明文 API Key。
type SecretMeta struct {
	// DPAPI 为 Windows DPAPI 加密后的 base64 密文。
	DPAPI string `json:"secrets_dpapi,omitempty"`

	// Keychain* 为 macOS Keychain / Linux Secret Service 分片与清理追踪元数据。
	KeychainAccount       string   `json:"secrets_keychain,omitempty"`
	KeychainChunks        []string `json:"secrets_keychain_chunks,omitempty"`
	KeychainClearPending  bool     `json:"secrets_keychain_clear_pending,omitempty"`
	KeychainPendingCount  int      `json:"secrets_keychain_pending_count,omitempty"`
	KeychainPendingMaster string   `json:"secrets_keychain_pending_master,omitempty"`
}

func (m SecretMeta) hasEncryptedEnvelope() bool {
	return m.DPAPI != "" || m.KeychainAccount != ""
}

func (m SecretMeta) hasPendingCleanup() bool {
	return m.KeychainClearPending || len(m.KeychainChunks) > 0 || m.KeychainPendingMaster != ""
}

// SecretBackend 抽象跨平台系统级密钥存储后端（用于隔离平台差异与单元测试）。
// persistMeta 用于在分片写入前持久化追踪记录，确保中断/超时后仍可发现与清理残留分片。
type SecretBackend interface {
	Save(account string, plaintext []byte, meta *SecretMeta, persistMeta func(SecretMeta) error) error
	Load(account string, meta SecretMeta) ([]byte, error)
	Clear(account string, meta *SecretMeta, persistMeta func(SecretMeta) error) (warning string, err error)
}

// secretAccountID 对齐上游：基于配置文件绝对路径的 SHA-256 前 32 位十六进制字符。
func secretAccountID(configPath string) string {
	resolved := configPath
	if abs, err := filepath.Abs(configPath); err == nil {
		resolved = abs
	}
	if realPath, err := filepath.EvalSymlinks(resolved); err == nil {
		resolved = realPath
	}
	sum := sha256.Sum256([]byte(resolved))
	return hex.EncodeToString(sum[:])[:32]
}

// zeroBytes 尽量在使用完毕后清空内存中的敏感明文字节切片。
func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
