package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDownloadAndExtractWithProgressAndCancel(t *testing.T) {
	payload := bytes.Repeat([]byte("GDESK-UPDATE-"), 6000)
	sum := sha256.Sum256(payload)
	digest := "sha256:" + hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	t.Cleanup(srv.Close)

	c := NewClient()
	var events []DownloadProgress
	got, err := c.DownloadAndExtractWithProgress(context.Background(), ReleaseAsset{
		Name:               "GradeDesk-go.exe",
		BrowserDownloadURL: srv.URL + "/GradeDesk-go.exe",
		Size:               int64(len(payload)),
		Digest:             digest,
	}, true, func(p DownloadProgress) {
		events = append(events, p)
	})
	if err != nil {
		t.Fatalf("DownloadAndExtractWithProgress failed: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("downloaded payload mismatch")
	}
	if len(events) == 0 || events[len(events)-1].Percent != 100 {
		t.Fatalf("expected progress events reaching 100%%, got %+v", events)
	}

	// 取消上下文时应立即中止并返回错误。
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.DownloadAndExtractWithProgress(ctx, ReleaseAsset{
		Name:               "GradeDesk-go.exe",
		BrowserDownloadURL: srv.URL + "/GradeDesk-go.exe",
	}, true, nil); err == nil {
		t.Fatal("expected cancelled download error")
	}
}
