package store

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type fakeSecretKV struct {
	data             map[string]string
	writeErr         func(account, value string) error
	readErr          func(account string) error
	deleteOK         func(account string) bool
	writeBeforeError bool
}

func newFakeSecretKV() *fakeSecretKV {
	return &fakeSecretKV{data: map[string]string{}}
}

func (f *fakeSecretKV) Read(account string) (string, error) {
	if f.readErr != nil {
		if err := f.readErr(account); err != nil {
			return "", err
		}
	}
	v, ok := f.data[account]
	if !ok {
		return "", errSecretNotFound
	}
	return v, nil
}

func (f *fakeSecretKV) Write(account, value string) error {
	if f.writeErr != nil {
		if err := f.writeErr(account, value); err != nil {
			if f.writeBeforeError {
				f.data[account] = value
			}
			return err
		}
	}
	f.data[account] = value
	return nil
}

func (f *fakeSecretKV) Delete(account string) bool {
	if f.deleteOK != nil && !f.deleteOK(account) {
		return false
	}
	delete(f.data, account)
	return true
}

func TestPlatformSecretStoreRoundTripAndMigration(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows DPAPI round-trip runs natively on Windows")
	}
	dir := t.TempDir()
	s := NewLocalStateStore(dir)

	cfg := DefaultModelConfig()
	cfg.Provider = "openrouter"
	cfg.BaseURL = "https://openrouter.ai/api/v1"
	cfg.Model = "google/gemini-3.5-flash"
	cfg.APIKeys = "sk-main-secret-123456\nsk-backup-secret-7890"
	cfg.DualEnabled = true
	cfg.ReviewAPIKeys = "sk-review-secret-abcd"
	if err := s.SaveModelConfig(cfg); err != nil {
		t.Fatalf("SaveModelConfig failed: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "model-config.json"))
	if err != nil {
		t.Fatalf("read model-config.json: %v", err)
	}
	rawStr := string(raw)
	if strings.Contains(rawStr, "sk-main-secret") || strings.Contains(rawStr, "sk-backup-secret") || strings.Contains(rawStr, "sk-review-secret") {
		t.Fatalf("plaintext API key leaked into model-config.json: %s", rawStr)
	}
	if !strings.Contains(rawStr, `"secrets_dpapi"`) {
		t.Fatalf("expected secrets_dpapi field in model-config.json: %s", rawStr)
	}

	got, err := s.LoadModelConfigErr()
	if err != nil {
		t.Fatalf("LoadModelConfigErr failed: %v", err)
	}
	if got.APIKeys != cfg.APIKeys || got.ReviewAPIKeys != cfg.ReviewAPIKeys {
		t.Fatalf("decrypted keys mismatch: got=%q/%q", got.APIKeys, got.ReviewAPIKeys)
	}

	// 清空密钥后应同时移除密文信封。
	got.APIKeys = ""
	got.ReviewAPIKeys = ""
	if err := s.SaveModelConfig(got); err != nil {
		t.Fatalf("clear keys SaveModelConfig failed: %v", err)
	}
	rawCleared, _ := os.ReadFile(filepath.Join(dir, "model-config.json"))
	if strings.Contains(string(rawCleared), `"secrets_dpapi"`) {
		t.Fatalf("expected secrets_dpapi removed after clearing keys: %s", string(rawCleared))
	}

	// 历史明文文件读取时应自动迁移为 DPAPI 密文且不丢失密钥。
	legacyDir := t.TempDir()
	legacyJSON := `{"provider":"deepseek","base_url":"https://api.deepseek.com/v1","model":"deepseek-flash","api_keys":"sk-legacy-plain","review_api_keys":"sk-legacy-review"}`
	if err := os.WriteFile(filepath.Join(legacyDir, "model-config.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatalf("write legacy model-config.json: %v", err)
	}
	ls := NewLocalStateStore(legacyDir)
	migrated, err := ls.LoadModelConfigErr()
	if err != nil {
		t.Fatalf("LoadModelConfigErr on legacy failed: %v", err)
	}
	if migrated.APIKeys != "sk-legacy-plain" || migrated.ReviewAPIKeys != "sk-legacy-review" {
		t.Fatalf("legacy keys lost: %+v", migrated)
	}
	rawMigrated, _ := os.ReadFile(filepath.Join(legacyDir, "model-config.json"))
	if strings.Contains(string(rawMigrated), "sk-legacy-plain") || !strings.Contains(string(rawMigrated), `"secrets_dpapi"`) {
		t.Fatalf("expected legacy plaintext migrated to DPAPI: %s", string(rawMigrated))
	}

	// 损坏密文应返回显式错误，同时保留非敏感字段。
	corruptDir := t.TempDir()
	corruptJSON := `{"provider":"deepseek","base_url":"https://api.deepseek.com/v1","model":"deepseek-flash","secrets_dpapi":"bm90LWEtdmFsaWQtZHBhcGktYmxvYg=="}`
	if err := os.WriteFile(filepath.Join(corruptDir, "model-config.json"), []byte(corruptJSON), 0o600); err != nil {
		t.Fatalf("write corrupt model-config.json: %v", err)
	}
	cs := NewLocalStateStore(corruptDir)
	gotCorrupt, err := cs.LoadModelConfigErr()
	if err == nil {
		t.Fatal("expected error for corrupted DPAPI blob")
	}
	if gotCorrupt.Model != "deepseek-flash" || gotCorrupt.APIKeys != "" {
		t.Fatalf("expected non-secret fields preserved with empty keys, got %+v", gotCorrupt)
	}
}

func TestChunkedSecretBackendInlineCompressAndChunking(t *testing.T) {
	kv := newFakeSecretKV()
	backend := newChunkedSecretBackend(kv, "钥匙串")
	account := "acct0123456789abcdef0123456789ab"
	var meta SecretMeta
	persist := func(m SecretMeta) error { meta = m; return nil }

	// 1. 短配置内联保存与读取。
	short := []byte(`{"api_keys":"sk-short"}`)
	if err := backend.Save(account, short, &meta, persist); err != nil {
		t.Fatalf("inline save failed: %v", err)
	}
	if len(meta.KeychainChunks) != 0 {
		t.Fatalf("expected no chunks for short config, got %v", meta.KeychainChunks)
	}
	got, err := backend.Load(account, meta)
	if err != nil || !bytes.Equal(got, short) {
		t.Fatalf("inline load mismatch: got=%q err=%v", got, err)
	}

	// 2. 可压缩长配置（原始 > 3000 base64，zlib 压缩后 <= 3000）。
	compressible := []byte(`{"api_keys":"` + strings.Repeat("A", 5000) + `"}`)
	if err := backend.Save(account, compressible, &meta, persist); err != nil {
		t.Fatalf("compressed save failed: %v", err)
	}
	if len(meta.KeychainChunks) != 0 {
		t.Fatalf("expected compressed config inline, got %v", meta.KeychainChunks)
	}
	got, err = backend.Load(account, meta)
	if err != nil || !bytes.Equal(got, compressible) {
		t.Fatalf("compressed load mismatch: len=%d err=%v", len(got), err)
	}

	// 3. 不可压缩长配置（强制触发 GDCHUNK2 多分片）。
	entropy := make([]byte, 4800)
	if _, err := rand.Read(entropy); err != nil {
		t.Fatalf("rand.Read failed: %v", err)
	}
	incompressible := []byte(`{"api_keys":"` + hex.EncodeToString(entropy) + `"}`)
	if err := backend.Save(account, incompressible, &meta, persist); err != nil {
		t.Fatalf("chunked save failed: %v", err)
	}
	if len(meta.KeychainChunks) < 2 {
		t.Fatalf("expected multiple chunks, got %v", meta.KeychainChunks)
	}
	got, err = backend.Load(account, meta)
	if err != nil || !bytes.Equal(got, incompressible) {
		t.Fatalf("chunked load mismatch: len=%d err=%v", len(got), err)
	}
	firstGenChunks := append([]string(nil), meta.KeychainChunks...)

	// 4. 覆盖为新短配置后，旧分片应被彻底清理。
	if err := backend.Save(account, short, &meta, persist); err != nil {
		t.Fatalf("overwrite inline failed: %v", err)
	}
	if len(meta.KeychainChunks) != 0 || meta.KeychainClearPending {
		t.Fatalf("expected old chunks cleaned, got meta=%+v", meta)
	}
	for _, old := range firstGenChunks {
		if _, exists := kv.data[old]; exists {
			t.Fatalf("stale chunk %s still exists", old)
		}
	}

	// 5. 兼容读取旧版 GDCHUNK:<count> 分片头。
	legacyB64 := base64.StdEncoding.EncodeToString([]byte(`{"api_keys":"sk-legacy-chunk"}`))
	mid := len(legacyB64) / 2
	legacyAcct := "legacyacct"
	kv.data[legacyAcct] = base64.StdEncoding.EncodeToString([]byte("GDCHUNK:2"))
	kv.data[legacyAcct+":0"] = legacyB64[:mid]
	kv.data[legacyAcct+":1"] = legacyB64[mid:]
	gotLegacy, err := backend.Load(legacyAcct, SecretMeta{KeychainAccount: legacyAcct})
	if err != nil || string(gotLegacy) != `{"api_keys":"sk-legacy-chunk"}` {
		t.Fatalf("legacy chunk load failed: got=%q err=%v", gotLegacy, err)
	}
}

func TestChunkedSecretBackendTimeoutRecoveryAndPendingCleanup(t *testing.T) {
	account := "accttimeout0123456789abcdef01234"

	// 场景 A：内联写入报超时，但回读证实已实际落盘 → 视为成功。
	kvA := newFakeSecretKV()
	kvA.writeBeforeError = true
	kvA.writeErr = func(_, _ string) error { return errors.New("timeout") }
	bA := newChunkedSecretBackend(kvA, "钥匙串")
	var metaA SecretMeta
	if err := bA.Save(account, []byte(`{"api_keys":"sk-ok"}`), &metaA, func(m SecretMeta) error { metaA = m; return nil }); err != nil {
		t.Fatalf("expected committed timeout write to recover, got %v", err)
	}
	if metaA.KeychainAccount != account {
		t.Fatalf("expected account set after recovery, got %+v", metaA)
	}

	// 场景 B：首次内联写入失败且回读确认不存在 → 清除悬挂 account。
	kvB := newFakeSecretKV()
	kvB.writeErr = func(_, _ string) error { return errors.New("timeout") }
	bB := newChunkedSecretBackend(kvB, "钥匙串")
	var metaB SecretMeta
	if err := bB.Save(account, []byte(`{"api_keys":"sk-fail"}`), &metaB, func(m SecretMeta) error { metaB = m; return nil }); err == nil {
		t.Fatal("expected save error when write truly failed")
	}
	if metaB.KeychainAccount != "" {
		t.Fatalf("expected account cleared on first-save failure, got %+v", metaB)
	}

	// 场景 C：分片写入第 2 块失败 → 回滚删除已写的第 1 块。
	kvC := newFakeSecretKV()
	backendC := newChunkedSecretBackend(kvC, "钥匙串")
	backendC.inlineLimit = 32
	writes := 0
	kvC.writeErr = func(_, _ string) error {
		writes++
		if writes == 2 {
			return errors.New("chunk write failed")
		}
		return nil
	}
	var metaC SecretMeta
	bigPayload := []byte(`{"api_keys":"` + strings.Repeat("x1y2z3", 40) + `"}`)
	if err := backendC.Save(account, bigPayload, &metaC, func(m SecretMeta) error { metaC = m; return nil }); err == nil {
		t.Fatal("expected chunk write failure")
	}
	if len(kvC.data) != 0 {
		t.Fatalf("expected attempted chunks rolled back, left=%v", kvC.data)
	}

	// 场景 D：删除旧记录失败时保留追踪元数据，恢复后 Clear 可彻底清除。
	kvD := newFakeSecretKV()
	backendD := newChunkedSecretBackend(kvD, "钥匙串")
	var metaD SecretMeta
	if err := backendD.Save(account, []byte(`{"api_keys":"sk-del"}`), &metaD, func(m SecretMeta) error { metaD = m; return nil }); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	kvD.deleteOK = func(string) bool { return false }
	warn, err := backendD.Clear(account, &metaD, func(m SecretMeta) error { metaD = m; return nil })
	if err != nil || warn == "" || !metaD.KeychainClearPending || metaD.KeychainPendingMaster != account {
		t.Fatalf("expected pending cleanup state, warn=%q err=%v meta=%+v", warn, err, metaD)
	}
	kvD.deleteOK = nil
	warn, err = backendD.Clear(account, &metaD, func(m SecretMeta) error { metaD = m; return nil })
	if err != nil || warn != "" || metaD.KeychainClearPending || metaD.KeychainPendingMaster != "" {
		t.Fatalf("expected cleanup succeeded, warn=%q err=%v meta=%+v", warn, err, metaD)
	}
	if len(kvD.data) != 0 {
		t.Fatalf("expected kv empty after clear, got %v", kvD.data)
	}
}

func TestLocalStateStoreChunkedBackendNeverWritesPlaintext(t *testing.T) {
	dir := t.TempDir()
	s := NewLocalStateStore(dir)
	kv := newFakeSecretKV()
	s.SetSecretBackend(newChunkedSecretBackend(kv, "钥匙串"))

	cfg := DefaultModelConfig()
	cfg.APIKeys = "sk-never-plaintext"
	cfg.ReviewAPIKeys = "sk-review-never-plaintext"
	if err := s.SaveModelConfig(cfg); err != nil {
		t.Fatalf("SaveModelConfig failed: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "model-config.json"))
	if strings.Contains(string(raw), "sk-never-plaintext") || strings.Contains(string(raw), "sk-review-never-plaintext") {
		t.Fatalf("plaintext key found on disk: %s", string(raw))
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if _, ok := parsed["secrets_keychain"]; !ok {
		t.Fatalf("expected secrets_keychain metadata, got %v", parsed)
	}
	got, err := s.LoadModelConfigErr()
	if err != nil || got.APIKeys != cfg.APIKeys || got.ReviewAPIKeys != cfg.ReviewAPIKeys {
		t.Fatalf("round-trip failed: got=%+v err=%v", got, err)
	}
}
