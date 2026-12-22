// Package updater 提供基于 GitHub Releases 的检查更新、安全下载、跨平台自替换重启与更新后变更日志展示。
package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultOwner     = "wcz0"
	DefaultRepo      = "GradeDesk"
	MaxDownloadBytes = 150 * 1024 * 1024
)

// ReleaseAsset 描述 GitHub Release 中的单个附件。
type ReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest,omitempty"` // 例如 "sha256:abcdef..."
}

// Release 描述 GitHub Releases API 返回的版本信息。
type Release struct {
	TagName     string         `json:"tag_name"`
	Name        string         `json:"name"`
	Body        string         `json:"body"`
	HTMLURL     string         `json:"html_url"`
	PublishedAt string         `json:"published_at"`
	Prerelease  bool           `json:"prerelease"`
	Draft       bool           `json:"draft"`
	Assets      []ReleaseAsset `json:"assets"`
}

// CheckResult 为返回给前端的检查更新结果。
type CheckResult struct {
	CurrentVersion string        `json:"current_version"`
	LatestVersion  string        `json:"latest_version"`
	HasUpdate      bool          `json:"has_update"`
	CanAutoUpdate  bool          `json:"can_auto_update"`
	ReleaseName    string        `json:"release_name"`
	ReleaseNotes   string        `json:"release_notes"`
	HTMLURL        string        `json:"html_url"`
	PublishedAt    string        `json:"published_at"`
	Asset          *ReleaseAsset `json:"asset,omitempty"`
}

// PendingNotes 保存在本机数据目录中，更新重启打开时读取一次并展示更新内容。
type PendingNotes struct {
	Version   string `json:"version"`
	Name      string `json:"name"`
	Body      string `json:"body"`
	HTMLURL   string `json:"html_url"`
	UpdatedAt string `json:"updated_at"`
}

// Client 封装 GitHub Releases 更新检查与下载逻辑。
type Client struct {
	Owner      string
	Repo       string
	APIBase    string // 默认 https://api.github.com，便于单元测试替换
	HTTPClient *http.Client
}

// NewClient 创建默认指向 wcz0/GradeDesk 的更新客户端。
func NewClient() *Client {
	return &Client{
		Owner:      DefaultOwner,
		Repo:       DefaultRepo,
		APIBase:    "https://api.github.com",
		HTTPClient: &http.Client{Timeout: 60 * time.Second},
	}
}

// Check 查询 GitHub 最新正式发布并与当前版本对比。
func (c *Client) Check(ctx context.Context, currentVersion string) (CheckResult, error) {
	base := strings.TrimRight(c.APIBase, "/")
	if base == "" {
		base = "https://api.github.com"
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/releases/latest", base, c.Owner, c.Repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return CheckResult{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "GradeDesk/"+currentVersion)

	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return CheckResult{}, fmt.Errorf("检查更新失败：%w", err)
	}
	defer res.Body.Close()

	if res.StatusCode == http.StatusNotFound {
		return CheckResult{
			CurrentVersion: currentVersion,
			LatestVersion:  currentVersion,
			HasUpdate:      false,
		}, nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return CheckResult{}, fmt.Errorf("GitHub 发布页返回 HTTP %d，请稍后再试。", res.StatusCode)
	}

	var rel Release
	if err := json.NewDecoder(io.LimitReader(res.Body, 4*1024*1024)).Decode(&rel); err != nil {
		return CheckResult{}, fmt.Errorf("解析版本信息失败：%w", err)
	}

	latest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	hasUpdate := CompareVersions(latest, currentVersion) > 0
	asset := SelectAsset(rel.Assets, runtime.GOOS, runtime.GOARCH)
	name := strings.TrimSpace(rel.Name)
	if name == "" {
		name = rel.TagName
	}

	return CheckResult{
		CurrentVersion: currentVersion,
		LatestVersion:  latest,
		HasUpdate:      hasUpdate,
		CanAutoUpdate:  hasUpdate && asset != nil,
		ReleaseName:    name,
		ReleaseNotes:   strings.TrimSpace(rel.Body),
		HTMLURL:        rel.HTMLURL,
		PublishedAt:    rel.PublishedAt,
		Asset:          asset,
	}, nil
}

// SelectAsset 按目标系统与架构挑选最合适的安装包附件（优先直跑二进制，其次 zip 压缩包）。
func SelectAsset(assets []ReleaseAsset, goos, goarch string) *ReleaseAsset {
	var best *ReleaseAsset
	bestScore := -1

	osTokens := []string{strings.ToLower(goos)}
	switch strings.ToLower(goos) {
	case "windows":
		osTokens = append(osTokens, "win")
	case "darwin":
		osTokens = append(osTokens, "mac", "macos")
	}
	archTokens := []string{strings.ToLower(goarch)}
	switch strings.ToLower(goarch) {
	case "amd64":
		archTokens = append(archTokens, "x64", "x86_64")
	case "arm64":
		archTokens = append(archTokens, "aarch64")
	}

	for i := range assets {
		a := &assets[i]
		name := strings.ToLower(a.Name)
		if strings.HasSuffix(name, ".sha256") || strings.Contains(name, "checksum") || strings.HasSuffix(name, ".txt") {
			continue
		}
		if a.BrowserDownloadURL == "" {
			continue
		}
		isExe := strings.HasSuffix(name, ".exe")
		isZip := strings.HasSuffix(name, ".zip")
		if goos == "windows" && !isExe && !isZip {
			continue
		}

		osHit := false
		for _, t := range osTokens {
			if strings.Contains(name, t) {
				osHit = true
				break
			}
		}
		if goos == "windows" && isExe {
			osHit = true
		}
		if !osHit {
			continue
		}

		score := 10
		for _, t := range archTokens {
			if strings.Contains(name, t) {
				score += 20
				break
			}
		}
		if isExe && goos == "windows" {
			score += 15
		} else if isZip {
			score += 5
		}
		if score > bestScore {
			bestScore = score
			best = a
		}
	}
	return best
}

// DownloadProgress 描述流式更新下载的实时字节数与百分比进度。
type DownloadProgress struct {
	Downloaded int64 `json:"downloaded"`
	Total      int64 `json:"total"`
	Percent    int   `json:"percent"`
}

// DownloadAndExtract 下载附件、校验可选 SHA-256 摘要，并提取可执行文件字节。
func (c *Client) DownloadAndExtract(ctx context.Context, asset ReleaseAsset, allowHTTP bool) ([]byte, error) {
	return c.DownloadAndExtractWithProgress(ctx, asset, allowHTTP, nil)
}

// DownloadAndExtractWithProgress 流式下载附件到临时文件，边下边算 SHA-256 并通过回调上报进度，
// 支持通过 ctx 随时取消并自动清理未完成的临时文件。
func (c *Client) DownloadAndExtractWithProgress(ctx context.Context, asset ReleaseAsset, allowHTTP bool, onProgress func(DownloadProgress)) ([]byte, error) {
	urlStr := strings.TrimSpace(asset.BrowserDownloadURL)
	if !strings.HasPrefix(strings.ToLower(urlStr), "https://") && !allowHTTP {
		return nil, errors.New("出于安全考虑，仅允许从 HTTPS 地址下载更新包。")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GradeDesk-Updater")

	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载更新失败：%w", err)
	}
	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("下载更新返回 HTTP %d。", res.StatusCode)
	}

	tmp, err := os.CreateTemp("", "gradedesk-update-*")
	if err != nil {
		return nil, fmt.Errorf("创建临时更新文件失败：%w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()

	total := res.ContentLength
	if total <= 0 && asset.Size > 0 {
		total = asset.Size
	}

	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	var downloaded int64
	lastPct := -1
	for {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("已取消更新下载：%w", err)
		}
		n, readErr := res.Body.Read(buf)
		if n > 0 {
			downloaded += int64(n)
			if downloaded > MaxDownloadBytes {
				return nil, errors.New("更新包体积超出安全上限。")
			}
			chunk := buf[:n]
			if _, werr := tmp.Write(chunk); werr != nil {
				return nil, fmt.Errorf("写入临时更新文件失败：%w", werr)
			}
			hasher.Write(chunk)
			if onProgress != nil {
				pct := 0
				if total > 0 {
					pct = int(downloaded * 100 / total)
					if pct > 100 {
						pct = 100
					}
				}
				if pct != lastPct || readErr == io.EOF {
					lastPct = pct
					onProgress(DownloadProgress{Downloaded: downloaded, Total: total, Percent: pct})
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, fmt.Errorf("读取更新包失败：%w", readErr)
		}
	}
	_ = tmp.Close()

	if err := verifySHA256Hex(hex.EncodeToString(hasher.Sum(nil)), asset.Digest); err != nil {
		return nil, err
	}

	raw, err := os.ReadFile(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("读取临时更新文件失败：%w", err)
	}
	if strings.HasSuffix(strings.ToLower(asset.Name), ".zip") {
		return extractBinaryFromZip(raw, runtime.GOOS)
	}
	return raw, nil
}

func verifySHA256Hex(actualHex, digest string) error {
	want := strings.TrimSpace(digest)
	if want == "" {
		return nil
	}
	want = strings.TrimPrefix(strings.ToLower(want), "sha256:")
	if actualHex != want {
		return errors.New("更新包 SHA-256 校验未通过，已放弃安装。")
	}
	return nil
}

func verifySHA256(data []byte, digest string) error {
	d := strings.TrimSpace(strings.ToLower(digest))
	if d == "" {
		return nil
	}
	d = strings.TrimPrefix(d, "sha256:")
	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])
	if got != d {
		return fmt.Errorf("更新包 SHA-256 校验失败（期望 %s，实际 %s）。", d, got)
	}
	return nil
}

func extractBinaryFromZip(zipData []byte, goos string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return nil, fmt.Errorf("解压更新包失败：%w", err)
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := strings.ToLower(filepath.Base(f.Name))
		matched := false
		if goos == "windows" && strings.HasSuffix(base, ".exe") && strings.Contains(base, "gradedesk") {
			matched = true
		} else if goos != "windows" && (base == "gradedesk" || strings.HasPrefix(base, "gradedesk-")) {
			matched = true
		}
		if !matched {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		bin, err := io.ReadAll(io.LimitReader(rc, MaxDownloadBytes+1))
		rc.Close()
		if err != nil {
			return nil, err
		}
		if int64(len(bin)) > MaxDownloadBytes {
			return nil, errors.New("解压后的程序超出安全上限。")
		}
		return bin, nil
	}
	return nil, errors.New("更新压缩包中未找到 GradeDesk 主程序。")
}

// SavePendingNotes 将刚安装的新版本更新说明写入数据目录，供重启后首次打开时展示。
func SavePendingNotes(dataDir string, notes PendingNotes) error {
	path := filepath.Join(dataDir, "pending-update-notes.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(notes, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// ConsumePendingNotes 读取并清除待展示的更新说明；无记录时返回 nil。
func ConsumePendingNotes(dataDir string) *PendingNotes {
	path := filepath.Join(dataDir, "pending-update-notes.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	_ = os.Remove(path)
	var notes PendingNotes
	if err := json.Unmarshal(raw, &notes); err != nil || notes.Version == "" {
		return nil
	}
	return &notes
}

var semverPattern = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?`)

// CompareVersions 比较语义化版本号（含预发布后缀，例如 3.0.0-alpha.7-go.6 < 3.0.0）。
// 返回 1 表示 a > b，-1 表示 a < b，0 表示相等。
func CompareVersions(a, b string) int {
	ma, okA := parseSemver(a)
	mb, okB := parseSemver(b)
	if !okA || !okB {
		return strings.Compare(strings.TrimPrefix(strings.TrimSpace(a), "v"), strings.TrimPrefix(strings.TrimSpace(b), "v"))
	}
	for i := 0; i < 3; i++ {
		if ma.core[i] != mb.core[i] {
			if ma.core[i] > mb.core[i] {
				return 1
			}
			return -1
		}
	}
	// 正式版 > 预发布版
	if ma.pre == "" && mb.pre != "" {
		return 1
	}
	if ma.pre != "" && mb.pre == "" {
		return -1
	}
	if ma.pre == mb.pre {
		return 0
	}
	pa := strings.Split(ma.pre, ".")
	pb := strings.Split(mb.pre, ".")
	n := len(pa)
	if len(pb) < n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, errA := strconv.Atoi(pa[i])
		nb, errB := strconv.Atoi(pb[i])
		if errA == nil && errB == nil {
			if na > nb {
				return 1
			}
			return -1
		}
		if errA == nil {
			return -1
		}
		if errB == nil {
			return 1
		}
		return strings.Compare(pa[i], pb[i])
	}
	if len(pa) > len(pb) {
		return 1
	}
	if len(pa) < len(pb) {
		return -1
	}
	return 0
}

type parsedSemver struct {
	core [3]int
	pre  string
}

func parseSemver(raw string) (parsedSemver, bool) {
	m := semverPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return parsedSemver{}, false
	}
	maj, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	pat, _ := strconv.Atoi(m[3])
	return parsedSemver{core: [3]int{maj, min, pat}, pre: m[4]}, true
}
