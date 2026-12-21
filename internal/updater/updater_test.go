package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"3.0.0", "3.0.0-alpha.7-go.6", 1},
		{"3.0.0-alpha.7-go.7", "3.0.0-alpha.7-go.6", 1},
		{"3.0.0-alpha.7-go.6", "3.0.0-alpha.7-go.6", 0},
		{"v3.1.0", "3.0.9", 1},
		{"2.9.9", "3.0.0", -1},
	}
	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSelectAsset(t *testing.T) {
	assets := []ReleaseAsset{
		{Name: "GradeDesk-3.1.0-Windows-x64.exe", BrowserDownloadURL: "https://example.com/win.exe"},
		{Name: "GradeDesk-3.1.0-Windows-x64.exe.sha256", BrowserDownloadURL: "https://example.com/win.sha256"},
		{Name: "GradeDesk-3.1.0-macOS-arm64.zip", BrowserDownloadURL: "https://example.com/mac.zip"},
	}
	win := SelectAsset(assets, "windows", "amd64")
	if win == nil || win.Name != "GradeDesk-3.1.0-Windows-x64.exe" {
		t.Fatalf("unexpected windows asset: %+v", win)
	}
	mac := SelectAsset(assets, "darwin", "arm64")
	if mac == nil || mac.Name != "GradeDesk-3.1.0-macOS-arm64.zip" {
		t.Fatalf("unexpected mac asset: %+v", mac)
	}
}

func TestCheckAndDownloadWithDigestAndZip(t *testing.T) {
	entryName := "GradeDesk-go.exe"
	assetName := "GradeDesk-go-3.1.0-Windows-x64.zip"
	if runtime.GOOS == "darwin" {
		entryName = "GradeDesk-go"
		assetName = "GradeDesk-go-3.1.0-macOS-" + runtime.GOARCH + ".zip"
	} else if runtime.GOOS == "linux" {
		entryName = "GradeDesk-go"
		assetName = "GradeDesk-go-3.1.0-Linux-" + runtime.GOARCH + ".zip"
	}

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fw, err := zw.Create(entryName)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte("FAKE-NEW-BINARY"))
	_ = zw.Close()

	sum := sha256.Sum256(zipBuf.Bytes())
	digest := "sha256:" + hex.EncodeToString(sum[:])

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/wcz0/GradeDesk/releases/latest" {
			_ = json.NewEncoder(w).Encode(Release{
				TagName: "v3.1.0",
				Name:    "纸羽 3.1.0 正式版",
				Body:    "- 新增自动更新\n- 优化批改速度",
				HTMLURL: "https://github.com/wcz0/GradeDesk/releases/tag/v3.1.0",
				Assets: []ReleaseAsset{{
					Name:               assetName,
					BrowserDownloadURL: srvURL + "/download/app.zip",
					Digest:             digest,
				}},
			})
			return
		}
		if r.URL.Path == "/download/app.zip" {
			_, _ = w.Write(zipBuf.Bytes())
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	srvURL = srv.URL

	c := NewClient()
	c.APIBase = srv.URL
	res, err := c.Check(context.Background(), "3.0.0-alpha.7-go.6")
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !res.HasUpdate || res.LatestVersion != "3.1.0" || res.ReleaseName != "纸羽 3.1.0 正式版" {
		t.Fatalf("unexpected check result: %+v", res)
	}
	if res.Asset == nil {
		t.Fatal("expected asset selected")
	}
	bin, err := c.DownloadAndExtract(context.Background(), *res.Asset, true)
	if err != nil {
		t.Fatalf("DownloadAndExtract failed: %v", err)
	}
	if string(bin) != "FAKE-NEW-BINARY" {
		t.Fatalf("unexpected extracted binary: %q", string(bin))
	}

	// 错误摘要必须拒绝。
	badAsset := *res.Asset
	badAsset.Digest = "sha256:0000"
	if _, err := c.DownloadAndExtract(context.Background(), badAsset, true); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
}

func TestPendingNotesConsumeOnce(t *testing.T) {
	dir := t.TempDir()
	in := PendingNotes{Version: "3.1.0", Name: "3.1.0", Body: "修复若干问题"}
	if err := SavePendingNotes(dir, in); err != nil {
		t.Fatalf("SavePendingNotes failed: %v", err)
	}
	first := ConsumePendingNotes(dir)
	if first == nil || first.Version != "3.1.0" || first.Body != in.Body {
		t.Fatalf("unexpected first consume: %+v", first)
	}
	if second := ConsumePendingNotes(dir); second != nil {
		t.Fatalf("expected nil on second consume, got %+v", second)
	}
}
