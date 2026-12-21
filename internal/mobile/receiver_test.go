package mobile

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestReceiverSecurityAndUpload(t *testing.T) {
	dir := t.TempDir()
	r, err := Start("127.0.0.1", dir)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = r.Close(ctx)
	}()

	// 错误路径必须返回 404。
	badURL := r.URL()[:strings.LastIndex(r.URL(), "/")+1] + "wrong-token"
	resp, err := http.Get(badURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on wrong route, got %d", resp.StatusCode)
	}

	// GET 上传页应带 no-store 与 no-referrer。
	pageResp, err := http.Get(r.URL())
	if err != nil {
		t.Fatal(err)
	}
	pageResp.Body.Close()
	if pageResp.StatusCode != http.StatusOK || pageResp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected GET response: status=%d cache=%q", pageResp.StatusCode, pageResp.Header.Get("Cache-Control"))
	}

	// 非图像数据必须被拒绝（400）。
	badImgResp, err := http.Post(r.URL(), "image/png", bytes.NewReader([]byte("not an image")))
	if err != nil {
		t.Fatal(err)
	}
	badImgResp.Body.Close()
	if badImgResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid image, got %d", badImgResp.StatusCode)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("invalid upload should not leave temp files: entries=%v err=%v", entries, err)
	}

	// 合法 PNG 应保存并计数。
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.SetRGBA(0, 0, color.RGBA{255, 0, 0, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	okResp, err := http.Post(r.URL(), "image/png", bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	countRaw, _ := io.ReadAll(okResp.Body)
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK || string(countRaw) != "1" {
		t.Fatalf("expected 200 and count '1', got status=%d body=%q", okResp.StatusCode, string(countRaw))
	}
	if len(r.Files()) != 1 {
		t.Fatalf("expected 1 saved file, got %d", len(r.Files()))
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("expected only the committed upload file, entries=%v err=%v", entries, err)
	}

	// 二维码生成应返回有效 PNG Data URL。
	qr, err := QRCodeDataURL(r.URL(), 200)
	if err != nil || !strings.HasPrefix(qr, "data:image/png;base64,") {
		t.Fatalf("unexpected QR data URL: %q err=%v", qr, err)
	}
}
