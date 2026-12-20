package llm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// ErrSpendingStop 表示已触发本次任务的请求次数上限或 Token 停止线。
var ErrSpendingStop = errors.New("已达到预算上限，停止新的付费调用")

// Usage 记录单次模型调用消耗的 Token。
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// Response 表示归一化后的模型调用结果。
type Response struct {
	Output        string `json:"output"`
	Model         string `json:"model"`
	FinishReason  string `json:"finish_reason,omitempty"`
	HTTPStatus    int    `json:"http_status"`
	Usage         Usage  `json:"usage"`
	Cached        bool   `json:"cached"`
	CacheKey      string `json:"cache_key,omitempty"`
	RequestNumber int    `json:"request_number"`
	TaskTokens    int    `json:"task_tokens"`
	KeyFailovers  int    `json:"key_failovers"`
	ElapsedMS     int64  `json:"elapsed_ms"`
}

// CacheEntry 是可持久化的缓存记录。
type CacheEntry struct {
	Output   string   `json:"output"`
	Response Response `json:"response"`
}

// GuardConfig 配置单次任务的调用上限、并发度与可选缓存落盘回调。
type GuardConfig struct {
	MaxCalls   int
	TokenStop  int
	MaxWorkers int
	Namespace  string
	OnCachePut func(key string, entry CacheEntry)
}

type flight struct {
	done chan struct{}
}

// SpendingGuard 实现精确请求去重缓存、并发 singleflight 合流、多 Key 故障转移与硬性预算熔断。
type SpendingGuard struct {
	cfg   GuardConfig
	sem   chan struct{}
	mu    sync.Mutex
	calls int
	toks  int
	stop  string
	cache map[string]CacheEntry
	inflt map[string]*flight
	pools map[string]*KeyPool
}

// NewSpendingGuard 创建预算与缓存守卫。
func NewSpendingGuard(cfg GuardConfig) *SpendingGuard {
	if cfg.MaxCalls <= 0 {
		cfg.MaxCalls = 20
	}
	if cfg.TokenStop <= 0 {
		cfg.TokenStop = 100000
	}
	if cfg.MaxWorkers <= 0 {
		cfg.MaxWorkers = 6
	}
	if cfg.MaxWorkers > 64 {
		cfg.MaxWorkers = 64
	}
	return &SpendingGuard{
		cfg:   cfg,
		sem:   make(chan struct{}, cfg.MaxWorkers),
		cache: make(map[string]CacheEntry),
		inflt: make(map[string]*flight),
		pools: make(map[string]*KeyPool),
	}
}

// Stats 返回当前已发起请求数、累计 Token 与熔断原因（空串表示未熔断）。
func (g *SpendingGuard) Stats() (calls, tokens int, stopReason string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls, g.toks, g.stop
}

// SignatureKey 根据影响模型输出的请求参数（不含密钥与预算）计算稳定 SHA-256 缓存键。
func SignatureKey(namespace string, req ChatRequest) string {
	imgHashes := make([]string, len(req.Images))
	for i, img := range req.Images {
		sum := sha256.Sum256(img.Data)
		imgHashes[i] = img.Tag + ":" + img.MIME + ":" + hex.EncodeToString(sum[:])
	}
	payload := struct {
		Version   int      `json:"v"`
		Namespace string   `json:"ns,omitempty"`
		Provider  string   `json:"provider"`
		URL       string   `json:"url"`
		Model     string   `json:"model"`
		System    string   `json:"system,omitempty"`
		Prompt    string   `json:"prompt"`
		Images    []string `json:"images,omitempty"`
		Temp      *float64 `json:"temp,omitempty"`
		MaxTokens int      `json:"max_tokens,omitempty"`
	}{
		Version:   2,
		Namespace: namespace,
		Provider:  req.Provider,
		URL:       strings.TrimRight(req.BaseURL, "/"),
		Model:     req.Model,
		System:    req.System,
		Prompt:    req.Prompt,
		Images:    imgHashes,
		Temp:      req.Temperature,
		MaxTokens: req.MaxOutputTokens,
	}
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// TransportFunc 执行实际单次网络调用。
type TransportFunc func(ctx context.Context, req ChatRequest, apiKey string) (Response, error)

// Execute 在缓存去重、并发控制、Key 故障转移与预算硬熔断保护下执行模型请求。
func (g *SpendingGuard) Execute(ctx context.Context, req ChatRequest, transport TransportFunc) (Response, error) {
	key := SignatureKey(g.cfg.Namespace, req)

	for {
		g.mu.Lock()
		if saved, ok := g.cache[key]; ok {
			resp := saved.Response
			resp.Cached = true
			resp.CacheKey = key
			resp.Usage = Usage{}
			resp.ElapsedMS = 0
			resp.RequestNumber = g.calls
			resp.TaskTokens = g.toks
			g.mu.Unlock()
			return resp, nil
		}
		if fl, ok := g.inflt[key]; ok {
			g.mu.Unlock()
			select {
			case <-fl.done:
				continue
			case <-ctx.Done():
				return Response{}, ctx.Err()
			}
		}
		fl := &flight{done: make(chan struct{})}
		g.inflt[key] = fl
		g.mu.Unlock()

		defer func() {
			g.mu.Lock()
			delete(g.inflt, key)
			close(fl.done)
			g.mu.Unlock()
		}()
		break
	}

	// 并发槽位限制
	select {
	case g.sem <- struct{}{}:
		defer func() { <-g.sem }()
	case <-ctx.Done():
		return Response{}, ctx.Err()
	}

	resp, err := g.executeWithPool(ctx, req, transport)
	resp.CacheKey = key
	if err == nil && isCacheable(resp, req.PlainText) {
		entry := CacheEntry{Output: resp.Output, Response: resp}
		g.mu.Lock()
		g.cache[key] = entry
		g.mu.Unlock()
		if g.cfg.OnCachePut != nil {
			g.cfg.OnCachePut(key, entry)
		}
	}
	return resp, err
}

func (g *SpendingGuard) executeWithPool(ctx context.Context, req ChatRequest, transport TransportFunc) (Response, error) {
	keys := ParseKeys(req.APIKeys)
	var pool *KeyPool
	if len(keys) > 0 {
		identity := strings.TrimRight(req.BaseURL, "/") + "|" + strings.Join(keys, ",")
		g.mu.Lock()
		if existing, ok := g.pools[identity]; ok {
			pool = existing
		} else {
			pool = NewKeyPool(keys, 10*time.Second, req.ParallelPerKey)
			g.pools[identity] = pool
		}
		g.mu.Unlock()
	}

	attempted := map[string]bool{}
	var lastResp Response
	var lastErr error

	for {
		credential := ""
		if pool != nil {
			k, ok := pool.Acquire(attempted)
			if !ok {
				if lastErr != nil {
					return lastResp, lastErr
				}
				return lastResp, errors.New("当前没有可用的 API Key（全部冷却中或已尝试）")
			}
			credential = k
		}

		// 预算硬检查
		g.mu.Lock()
		if g.calls >= g.cfg.MaxCalls || g.toks >= g.cfg.TokenStop {
			limit := "累计 token 停止线"
			if g.calls >= g.cfg.MaxCalls {
				limit = "请求次数上限"
			}
			g.stop = fmt.Sprintf("达到本次%s，已停止新的付费调用。已完成请求可复用缓存。", limit)
			reason := g.stop
			g.mu.Unlock()
			if pool != nil {
				pool.Release(credential, 0)
			}
			return Response{}, fmt.Errorf("%w: %s", ErrSpendingStop, reason)
		}
		g.calls++
		reqNo := g.calls
		g.mu.Unlock()

		resp, err := transport(ctx, req, credential)
		status := resp.HTTPStatus
		shouldSwitch := false
		if pool != nil {
			shouldSwitch = pool.Release(credential, status)
		}

		g.mu.Lock()
		g.toks += resp.Usage.TotalTokens
		resp.RequestNumber = reqNo
		resp.TaskTokens = g.toks
		resp.KeyFailovers = len(attempted)
		g.mu.Unlock()

		lastResp = resp
		lastErr = err
		if !shouldSwitch || pool == nil {
			return resp, err
		}
		attempted[credential] = true
		if len(attempted) >= len(keys) {
			return resp, err
		}
	}
}

func isCacheable(resp Response, plainText bool) bool {
	if resp.FinishReason != "" && resp.FinishReason != "stop" {
		return false
	}
	body := StripMarkdownFence(resp.Output)
	if body == "" {
		return false
	}
	if plainText {
		return true
	}
	return json.Valid([]byte(body))
}

// StripMarkdownFence 剥离模型输出外层可选的 ```json ... ``` 代码块围栏。
func StripMarkdownFence(raw string) string {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	lines := strings.Split(s, "\n")
	if len(lines) < 3 {
		return s
	}
	if strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
		return strings.TrimSpace(strings.Join(lines[1:len(lines)-1], "\n"))
	}
	return s
}
