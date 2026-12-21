package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestValidateEndpointURL(t *testing.T) {
	okCases := []string{
		"https://dashscope.aliyuncs.com/compatible-mode/v1",
		"http://127.0.0.1:11434/v1",
		"http://localhost:8080/v1",
	}
	for _, u := range okCases {
		if _, err := ValidateEndpointURL(u, "测试"); err != nil {
			t.Errorf("expected valid URL %q, got err: %v", u, err)
		}
	}

	badCases := []string{
		"",
		"https://",
		"http://example.com/v1",
		"https://user:pass@example.com/v1",
		"https://example.com/v1?api_key=secret",
		"https://example.com/v1#frag",
		"ftp://example.com/v1",
	}
	for _, u := range badCases {
		if _, err := ValidateEndpointURL(u, "测试"); err == nil {
			t.Errorf("expected invalid URL %q to fail", u)
		}
	}
}

func TestDeprecatedNotice(t *testing.T) {
	n, ok := CheckDeprecatedModel("deepseek-chat")
	if !ok || n.Replacement != "deepseek-v4-pro" {
		t.Fatalf("unexpected notice: %+v ok=%v", n, ok)
	}
	if _, ok := CheckDeprecatedModel("qwen3.8-flash"); ok {
		t.Fatal("active model should not trigger deprecated notice")
	}
}

func TestParseKeysAndPoolCooldown(t *testing.T) {
	keys := ParseKeys("k1, k2，k1\n k3")
	if len(keys) != 3 || keys[0] != "k1" || keys[1] != "k2" || keys[2] != "k3" {
		t.Fatalf("unexpected keys: %v", keys)
	}

	now := time.Now()
	pool := NewKeyPool(keys, 10*time.Second, 2)
	pool.now = func() time.Time { return now }

	k, ok := pool.Acquire(nil)
	if !ok || k != "k1" {
		t.Fatalf("expected k1, got %q (ok=%v)", k, ok)
	}
	// 429 立即触发冷却
	if !pool.Release(k, 429) {
		t.Fatal("expected 429 to trigger cooldown")
	}
	_, cooling := pool.Summary()
	if cooling != 1 {
		t.Fatalf("expected 1 cooling key, got %d", cooling)
	}
	// k1 冷却中应分配 k2
	next, ok := pool.Acquire(nil)
	if !ok || next != "k2" {
		t.Fatalf("expected k2 while k1 cooling, got %q", next)
	}
	pool.Release(next, 200)
	// 时间推进超过冷却期，k1 恢复
	now = now.Add(11 * time.Second)
	if _, cooling := pool.Summary(); cooling != 0 {
		t.Fatalf("expected 0 cooling after deadline, got %d", cooling)
	}
}

func TestSpendingGuardCacheDedupAndHardStop(t *testing.T) {
	var hits atomic.Int32
	g := NewSpendingGuard(GuardConfig{MaxCalls: 2, TokenStop: 500, MaxWorkers: 4})
	req := ChatRequest{
		Provider: "dashscope",
		BaseURL:  "https://dashscope.aliyuncs.com/compatible-mode/v1",
		Model:    "qwen3.8-flash",
		Prompt:   "2+2=?",
	}
	transport := func(ctx context.Context, r ChatRequest, key string) (Response, error) {
		hits.Add(1)
		time.Sleep(30 * time.Millisecond)
		return Response{
			Output:       "```json\n{\"answer\":\"4\"}\n```",
			HTTPStatus:   200,
			FinishReason: "stop",
			Usage:        Usage{TotalTokens: 100},
		}, nil
	}

	// 4 个并发相同请求应通过 singleflight + 缓存合并为 1 次真实调用。
	var wg sync.WaitGroup
	errs := make([]error, 4)
	resps := make([]Response, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			resps[idx], errs[idx] = g.Execute(context.Background(), req, transport)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("goroutine %d failed: %v", i, err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 upstream call, got %d", hits.Load())
	}

	// 第二次不同请求允许（calls=2），第三次应触发硬熔断。
	req2 := req
	req2.Prompt = "3+3=?"
	if _, err := g.Execute(context.Background(), req2, transport); err != nil {
		t.Fatalf("req2 should succeed: %v", err)
	}
	req3 := req
	req3.Prompt = "4+4=?"
	if _, err := g.Execute(context.Background(), req3, transport); !errors.Is(err, ErrSpendingStop) {
		t.Fatalf("expected ErrSpendingStop, got %v", err)
	}
}

func TestSpendingGuardKeyFailoverOn429(t *testing.T) {
	var seen []string
	g := NewSpendingGuard(GuardConfig{MaxCalls: 5, TokenStop: 1000})
	req := ChatRequest{
		Provider: "openrouter",
		BaseURL:  "https://openrouter.ai/api/v1",
		Model:    "google/gemini-3.5-flash",
		APIKeys:  "k1,k2",
		Prompt:   "hello",
	}
	resp, err := g.Execute(context.Background(), req, func(ctx context.Context, r ChatRequest, key string) (Response, error) {
		seen = append(seen, key)
		if key == "k1" {
			return Response{HTTPStatus: 429}, errors.New("rate limited")
		}
		return Response{Output: `{"ok":true}`, HTTPStatus: 200, FinishReason: "stop", Usage: Usage{TotalTokens: 10}}, nil
	})
	if err != nil {
		t.Fatalf("expected failover success, got err: %v", err)
	}
	if resp.KeyFailovers != 1 || len(seen) != 2 || seen[0] != "k1" || seen[1] != "k2" {
		t.Fatalf("unexpected failover trace: seen=%v failovers=%d", seen, resp.KeyFailovers)
	}
}

func TestImageInputPrepareReusesDataURL(t *testing.T) {
	img := ImageInput{MIME: "image/png", Data: []byte("abc")}
	img.Prepare()
	if want := "data:image/png;base64,YWJj"; img.DataURL != want {
		t.Fatalf("unexpected prepared data URL: %q", img.DataURL)
	}
	first := img.DataURL
	img.Prepare()
	if img.DataURL != first {
		t.Fatalf("Prepare should not re-encode existing DataURL")
	}
	raw, err := json.Marshal(img)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if strings.Contains(string(raw), "data:image") || strings.Contains(string(raw), "DataURL") {
		t.Fatalf("DataURL should not be serialized into image JSON: %s", raw)
	}
}

func TestClientCallOpenAIMultimodalAndRetry(t *testing.T) {
	var attempts atomic.Int32
	var gotAuth string
	var hasImage bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if msgs, ok := body["messages"].([]any); ok && len(msgs) > 0 {
			if m, ok := msgs[0].(map[string]any); ok {
				if parts, ok := m["content"].([]any); ok && len(parts) == 2 {
					hasImage = true
				}
			}
		}
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"message":"temporary boom"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"test-vl","choices":[{"finish_reason":"stop","message":{"content":"{\"ok\":true}"}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`))
	}))
	defer srv.Close()

	client := NewClient()
	resp, err := client.CallOpenAI(context.Background(), ChatRequest{
		BaseURL: srv.URL + "/v1",
		Model:   "test-vl",
		Prompt:  "识别答案",
		Images:  []ImageInput{{Tag: "q1", MIME: "image/png", Data: []byte("fake-png")}},
	}, "sk-test-123")
	if err != nil {
		t.Fatalf("CallOpenAI failed: %v", err)
	}
	if !hasImage || !strings.Contains(gotAuth, "sk-test-123") || resp.Usage.TotalTokens != 15 || attempts.Load() != 2 {
		t.Fatalf("unexpected response/trace: hasImage=%v auth=%q tokens=%d attempts=%d", hasImage, gotAuth, resp.Usage.TotalTokens, attempts.Load())
	}
}
