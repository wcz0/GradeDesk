package main

import (
	"context"
	"strings"
	"time"

	"github.com/wcz0/gradedesk/internal/llm"
	"github.com/wcz0/gradedesk/internal/store"
)

// ListAvailableModels 从 OpenAI 兼容服务商实时拉取可用模型列表（供模型中心一键选择）。
func (a *App) ListAvailableModels(baseURL, apiKeys string, allowEmptyKey bool) ([]string, error) {
	keys := llm.ParseKeys(apiKeys)
	key := ""
	if len(keys) > 0 {
		key = keys[0]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client := llm.NewClient()
	return client.FetchAvailableModels(ctx, baseURL, key, allowEmptyKey)
}

// TestStageVision 对指定工序槽位（analyze / primary / review / judge）发起视觉识图能力实测。
func (a *App) TestStageVision(stage string, cfg store.ModelConfig) (llm.VisionProbeResult, error) {
	baseURL, modelID, rawKeys := cfg.ResolveSlot(strings.TrimSpace(stage))
	if _, err := llm.ValidateEndpointURL(baseURL, "工序模型探测"); err != nil {
		return llm.VisionProbeResult{}, err
	}
	keys := llm.ParseKeys(rawKeys)
	key := ""
	if len(keys) > 0 {
		key = keys[0]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	client := llm.NewClient()
	client.MaxRetries = 0
	return client.ProbeVision(ctx, llm.ChatRequest{
		Provider:      cfg.Provider,
		BaseURL:       baseURL,
		Model:         modelID,
		AllowEmptyKey: cfg.AllowEmptyKey,
	}, key)
}
