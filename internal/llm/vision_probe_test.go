package llm

import (
	"context"
	"image/png"
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsKnownTextOnlyModel(t *testing.T) {
	if !IsKnownTextOnlyModel("deepseek-v4-pro") {
		t.Error("expected deepseek-v4-pro recognized as text-only")
	}
	if !IsKnownTextOnlyModel("deepseek-ai/DeepSeek-V3") {
		t.Error("expected DeepSeek-V3 recognized as text-only")
	}
	if IsKnownTextOnlyModel("qwen3.8-flash") {
		t.Error("qwen3.8-flash supports vision")
	}
}

func TestBuildVisionProbePNG(t *testing.T) {
	data, err := BuildVisionProbePNG()
	if err != nil {
		t.Fatalf("BuildVisionProbePNG failed: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("invalid PNG: %v", err)
	}
	if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
		t.Fatalf("unexpected bounds: %v", img.Bounds())
	}
}

func TestProbeVisionPassRejectAndWrongAnswer(t *testing.T) {
	// 1. 正确识别红色 -> VisionSupported=true
	srvPass := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"vl-ok","choices":[{"finish_reason":"stop","message":{"content":"红"}}]}`))
	}))
	defer srvPass.Close()

	c := NewClient()
	c.MaxRetries = 0
	res, err := c.ProbeVision(context.Background(), ChatRequest{BaseURL: srvPass.URL + "/v1", Model: "vl-ok"}, "sk-test")
	if err != nil || !res.Connected || !res.VisionSupported {
		t.Fatalf("expected vision pass, got %+v err=%v", res, err)
	}

	// 2. 接口拒绝 image_url -> Connected=true, VisionSupported=false
	srvReject := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"model does not support image_url input"}}`))
	}))
	defer srvReject.Close()

	res, err = c.ProbeVision(context.Background(), ChatRequest{BaseURL: srvReject.URL + "/v1", Model: "text-only"}, "sk-test")
	if err != nil || !res.Connected || res.VisionSupported {
		t.Fatalf("expected vision rejected cleanly, got %+v err=%v", res, err)
	}

	// 3. 连通但未能识别红色 -> VisionSupported=false
	srvBlind := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"blind","choices":[{"finish_reason":"stop","message":{"content":"我无法查看图片"}}]}`))
	}))
	defer srvBlind.Close()

	res, err = c.ProbeVision(context.Background(), ChatRequest{BaseURL: srvBlind.URL + "/v1", Model: "blind"}, "sk-test")
	if err != nil || !res.Connected || res.VisionSupported {
		t.Fatalf("expected vision unsupported on refusal, got %+v err=%v", res, err)
	}
}
