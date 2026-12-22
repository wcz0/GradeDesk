package store

import (
	"bytes"
	"compress/zlib"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

const (
	chunkHeaderPrefixV2 = "GDCHUNK2:"
	chunkHeaderPrefixV1 = "GDCHUNK:"
	zlibPayloadPrefix   = "GDZ1"
)

// secretKV 定义底层单条字符串凭据的读写删原语（由 macOS Keychain / Linux Secret Service 实现）。
// 实现需保证单次操作带超时控制，并在确认记录不存在时返回 errSecretNotFound。
type secretKV interface {
	Read(account string) (string, error)
	Write(account string, value string) error
	Delete(account string) bool
}

// chunkedSecretBackend 为不支持超大单条凭据的系统钥匙串提供：
// zlib 压缩、分片存储、写后回读校验、超时状态探测与残留分片追踪清理。
type chunkedSecretBackend struct {
	kv          secretKV
	inlineLimit int
	label       string
}

func newChunkedSecretBackend(kv secretKV, label string) *chunkedSecretBackend {
	return &chunkedSecretBackend{
		kv:          kv,
		inlineLimit: keychainInlineLimit,
		label:       label,
	}
}

func (b *chunkedSecretBackend) Save(account string, plaintext []byte, meta *SecretMeta, persistMeta func(SecretMeta) error) error {
	if b.kv == nil {
		return errSecretUnsupported
	}
	if meta == nil {
		return errors.New("密钥元数据为空")
	}
	if persistMeta == nil {
		persistMeta = func(SecretMeta) error { return nil }
	}

	limit := b.inlineLimit
	if limit <= 0 {
		limit = keychainInlineLimit
	}

	hadPrior := meta.KeychainAccount != ""
	oldChunks := dedupeStrings(append(b.existingChunkAccounts(account), meta.KeychainChunks...))

	payload := base64.StdEncoding.EncodeToString(plaintext)
	if len(payload) > limit {
		compressed, err := compressPayload(plaintext)
		if err != nil {
			return fmt.Errorf("%s压缩配置失败: %w", b.label, err)
		}
		payload = base64.StdEncoding.EncodeToString(compressed)
	}

	// 短配置直接内联写入主记录。
	if len(payload) <= limit {
		meta.DPAPI = ""
		meta.KeychainAccount = account
		meta.KeychainChunks = cloneStrings(oldChunks)
		if err := persistMeta(*meta); err != nil {
			return err
		}
		if err := b.kv.Write(account, payload); err != nil {
			// 写入超时/失败时回读一次主记录，确认是否实际已落盘。
			liveVal, probeErr := b.kv.Read(account)
			if errors.Is(probeErr, errSecretNotFound) {
				if !hadPrior {
					meta.KeychainAccount = ""
					_ = persistMeta(*meta)
				}
				return err
			}
			if probeErr != nil || liveVal != payload {
				return err
			}
			// 回读与预期一致，说明写入在超时前已提交。
		}
		uncleaned := b.deleteAccounts(oldChunks)
		meta.KeychainAccount = account
		meta.KeychainPendingMaster = ""
		applyCleanupState(meta, nil, uncleaned)
		return persistMeta(*meta)
	}

	// 长配置分片写入，并用独立代号避免覆盖旧一代分片。
	gen := randomGenID(account, oldChunks)
	chunks := splitChunks(payload, limit)
	newChunkAccounts := make([]string, len(chunks))
	for i := range chunks {
		newChunkAccounts[i] = fmt.Sprintf("%s:g%s:%d", account, gen, i)
	}

	// 在写入 chunk 0 前预先登记全部候选分片名，防止中途超时产生不可追踪孤儿。
	if !hadPrior {
		meta.KeychainAccount = ""
	}
	meta.DPAPI = ""
	meta.KeychainChunks = dedupeStrings(append(cloneStrings(oldChunks), newChunkAccounts...))
	if err := persistMeta(*meta); err != nil {
		return err
	}

	attempted := make([]string, 0, len(newChunkAccounts))
	masterAttempted := false
	var writeErr error

	for i, acct := range newChunkAccounts {
		attempted = append(attempted, acct)
		if err := b.kv.Write(acct, chunks[i]); err != nil {
			writeErr = err
			break
		}
		readback, err := b.kv.Read(acct)
		if err != nil || readback != chunks[i] {
			writeErr = fmt.Errorf("%s分片写入校验未通过", b.label)
			break
		}
	}

	if writeErr == nil {
		meta.KeychainAccount = account
		meta.KeychainChunks = dedupeStrings(append(cloneStrings(oldChunks), newChunkAccounts...))
		if err := persistMeta(*meta); err != nil {
			return err
		}
		header := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("%s%s:%d", chunkHeaderPrefixV2, gen, len(chunks))))
		masterAttempted = true
		writeErr = b.kv.Write(account, header)
	}

	if writeErr != nil {
		if !masterAttempted {
			uncleaned := b.deleteAccounts(attempted)
			if !hadPrior {
				meta.KeychainAccount = ""
			}
			meta.KeychainChunks = dedupeStrings(append(cloneStrings(oldChunks), uncleaned...))
			_ = persistMeta(*meta)
			return writeErr
		}
		// 主指针写入失败/超时：先探测当前线上主指针，绝不误删正在被引用的分片。
		probeState, liveChunks := b.probeMasterChunkAccounts(account)
		if probeState == probeOK && equalStringSets(liveChunks, newChunkAccounts) {
			// 主指针实际上已提交成功，继续清理旧分片。
		} else if probeState == probeOK || probeState == probeMissing {
			var toDelete []string
			for _, acct := range attempted {
				if !slices.Contains(liveChunks, acct) {
					toDelete = append(toDelete, acct)
				}
			}
			uncleaned := b.deleteAccounts(toDelete)
			if hadPrior || probeState == probeOK {
				meta.KeychainAccount = account
			} else {
				meta.KeychainAccount = ""
			}
			meta.KeychainChunks = dedupeStrings(append(cloneStrings(oldChunks), uncleaned...))
			_ = persistMeta(*meta)
			return writeErr
		} else {
			// 连续写入+回读超时（状态未知）：保留全部追踪记录等待下次覆盖或清理。
			return writeErr
		}
	}

	var stale []string
	for _, acct := range oldChunks {
		if !slices.Contains(newChunkAccounts, acct) {
			stale = append(stale, acct)
		}
	}
	uncleanedOld := b.deleteAccounts(stale)
	meta.KeychainAccount = account
	meta.KeychainPendingMaster = ""
	applyCleanupState(meta, newChunkAccounts, uncleanedOld)
	return persistMeta(*meta)
}

func (b *chunkedSecretBackend) Load(account string, meta SecretMeta) ([]byte, error) {
	if b.kv == nil {
		return nil, errSecretUnsupported
	}
	target := meta.KeychainAccount
	if target == "" {
		target = account
	}
	rawB64, err := b.kv.Read(target)
	if err != nil {
		return nil, err
	}
	raw, err := decodeStrictBase64(rawB64)
	if err != nil {
		return nil, fmt.Errorf("%s数据格式损坏: %w", b.label, err)
	}
	chunkAccounts, err := parseChunkAccounts(raw, target)
	if err != nil {
		return nil, fmt.Errorf("%s分片头损坏: %w", b.label, err)
	}
	if len(chunkAccounts) > 0 {
		var joined strings.Builder
		for _, acct := range chunkAccounts {
			part, err := b.kv.Read(acct)
			if err != nil {
				return nil, err
			}
			joined.WriteString(part)
		}
		raw, err = decodeStrictBase64(joined.String())
		if err != nil {
			return nil, fmt.Errorf("%s分片数据损坏: %w", b.label, err)
		}
	}
	if bytes.HasPrefix(raw, []byte(zlibPayloadPrefix)) {
		out, err := decompressPayload(raw[len(zlibPayloadPrefix):])
		if err != nil {
			return nil, fmt.Errorf("%s配置解压失败，请重新保存: %w", b.label, err)
		}
		return out, nil
	}
	return raw, nil
}

func (b *chunkedSecretBackend) Clear(account string, meta *SecretMeta, persistMeta func(SecretMeta) error) (string, error) {
	if b.kv == nil {
		return "", errSecretUnsupported
	}
	if meta == nil {
		return "", errors.New("密钥元数据为空")
	}
	if persistMeta == nil {
		persistMeta = func(SecretMeta) error { return nil }
	}

	hadTarget := meta.KeychainAccount != "" || meta.KeychainPendingMaster != ""
	target := meta.KeychainAccount
	if target == "" {
		target = meta.KeychainPendingMaster
	}
	if target == "" {
		target = account
	}

	targets := dedupeStrings(append(b.existingChunkAccounts(target), meta.KeychainChunks...))
	uncleanedChunks := b.deleteAccounts(targets)
	masterDeleted := b.kv.Delete(target)

	meta.KeychainAccount = ""
	meta.KeychainChunks = uncleanedChunks
	if !masterDeleted && hadTarget {
		meta.KeychainPendingMaster = target
	} else {
		meta.KeychainPendingMaster = ""
	}

	allDeleted := len(uncleanedChunks) == 0 && (masterDeleted || !hadTarget)
	if !allDeleted {
		remaining := len(uncleanedChunks)
		if !masterDeleted && hadTarget {
			remaining++
		}
		meta.KeychainClearPending = true
		meta.KeychainPendingCount = remaining
		_ = persistMeta(*meta)
		return fmt.Sprintf("部分本机%s记录清除未完成（剩余 %d 项），已保留追踪记录，可稍后重新保存或再次清除。", b.label, remaining), nil
	}

	meta.KeychainClearPending = false
	meta.KeychainPendingCount = 0
	return "", persistMeta(*meta)
}

type probeStatus int

const (
	probeOK probeStatus = iota
	probeMissing
	probeUnknown
)

func (b *chunkedSecretBackend) probeMasterChunkAccounts(account string) (probeStatus, []string) {
	rawB64, err := b.kv.Read(account)
	if err != nil {
		if errors.Is(err, errSecretNotFound) {
			return probeMissing, nil
		}
		return probeUnknown, nil
	}
	raw, err := decodeStrictBase64(rawB64)
	if err != nil {
		return probeUnknown, nil
	}
	chunks, err := parseChunkAccounts(raw, account)
	if err != nil {
		return probeUnknown, nil
	}
	return probeOK, chunks
}

func (b *chunkedSecretBackend) existingChunkAccounts(account string) []string {
	_, chunks := b.probeMasterChunkAccounts(account)
	return chunks
}

func (b *chunkedSecretBackend) deleteAccounts(accounts []string) []string {
	var uncleaned []string
	for _, acct := range accounts {
		if !b.kv.Delete(acct) {
			uncleaned = append(uncleaned, acct)
		}
	}
	return uncleaned
}

func applyCleanupState(meta *SecretMeta, activeChunks, uncleanedOld []string) {
	if len(uncleanedOld) > 0 {
		meta.KeychainClearPending = true
		meta.KeychainPendingCount = len(uncleanedOld)
	} else {
		meta.KeychainClearPending = false
		meta.KeychainPendingCount = 0
	}
	combined := dedupeStrings(append(cloneStrings(activeChunks), uncleanedOld...))
	if len(combined) > 0 {
		meta.KeychainChunks = combined
	} else {
		meta.KeychainChunks = nil
	}
}

func parseChunkAccounts(rawHeader []byte, account string) ([]string, error) {
	if bytes.HasPrefix(rawHeader, []byte(chunkHeaderPrefixV2)) {
		parts := strings.Split(string(rawHeader), ":")
		if len(parts) != 3 || parts[1] == "" {
			return nil, errors.New("GDCHUNK2 头格式无效")
		}
		count, err := strconv.Atoi(parts[2])
		if err != nil || count < 0 || count > 10000 {
			return nil, errors.New("GDCHUNK2 分片数量无效")
		}
		out := make([]string, count)
		for i := range count {
			out[i] = fmt.Sprintf("%s:g%s:%d", account, parts[1], i)
		}
		return out, nil
	}
	if bytes.HasPrefix(rawHeader, []byte(chunkHeaderPrefixV1)) {
		countStr := strings.TrimPrefix(string(rawHeader), chunkHeaderPrefixV1)
		count, err := strconv.Atoi(countStr)
		if err != nil || count < 0 || count > 10000 {
			return nil, errors.New("GDCHUNK 分片数量无效")
		}
		out := make([]string, count)
		for i := range count {
			out[i] = fmt.Sprintf("%s:%d", account, i)
		}
		return out, nil
	}
	return nil, nil
}

func compressPayload(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(zlibPayloadPrefix)
	w, err := zlib.NewWriterLevel(&buf, zlib.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(data); err != nil {
		_ = w.Close()
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decompressPayload(data []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	// 防止恶意/损坏数据解压膨胀（模型配置不会超过 4 MiB）。
	const maxDecompressed = 4 << 20
	out, err := io.ReadAll(io.LimitReader(r, maxDecompressed+1))
	if err != nil {
		return nil, err
	}
	if len(out) > maxDecompressed {
		return nil, errors.New("解压内容超出上限")
	}
	return out, nil
}

func decodeStrictBase64(s string) ([]byte, error) {
	cleaned := strings.TrimSpace(s)
	return base64.StdEncoding.Strict().DecodeString(cleaned)
}

func splitChunks(s string, size int) []string {
	var out []string
	for len(s) > size {
		out = append(out, s[:size])
		s = s[size:]
	}
	if len(s) > 0 {
		out = append(out, s)
	}
	return out
}

func randomGenID(account string, oldChunks []string) string {
	var raw [4]byte
	for {
		_, _ = rand.Read(raw[:])
		gen := hex.EncodeToString(raw[:])
		probe := fmt.Sprintf("%s:g%s:0", account, gen)
		if !slices.Contains(oldChunks, probe) {
			return gen
		}
	}
}

func dedupeStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	var out []string
	for _, item := range items {
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

func cloneStrings(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, len(items))
	copy(out, items)
	return out
}

func equalStringSets(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := make(map[string]struct{}, len(a))
	for _, v := range a {
		set[v] = struct{}{}
	}
	for _, v := range b {
		if _, ok := set[v]; !ok {
			return false
		}
	}
	return true
}
