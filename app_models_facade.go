package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wcz0/gradedesk/internal/llm"
	"github.com/wcz0/gradedesk/internal/store"
)

// ── 模型设置 ──

// GetModelConfig 返回本机保存的模型配置。
func (a *App) GetModelConfig() store.ModelConfig {
	return a.state.LoadModelConfig()
}

// SaveModelConfig 校验并保存模型配置（API Key 写入系统级加密存储，非敏感字段 0600 落盘）。
func (a *App) SaveModelConfig(cfg store.ModelConfig) (store.ModelConfig, error) {
	if _, err := llm.ValidateEndpointURL(cfg.BaseURL, "主批改模型"); err != nil {
		return store.ModelConfig{}, err
	}
	if llm.IsKnownTextOnlyModel(cfg.Model) {
		return store.ModelConfig{}, errors.New("该模型已知为纯文本模型，不支持试卷识图。请选择支持视觉的多模态模型（如 qwen3.8-flash、gemini-3.5-flash、deepseek-flash）。")
	}
	if cfg.DualEnabled && strings.TrimSpace(cfg.ReviewBaseURL) != "" {
		if _, err := llm.ValidateEndpointURL(cfg.ReviewBaseURL, "复核模型"); err != nil {
			return store.ModelConfig{}, err
		}
	}
	if cfg.MaxCalls <= 0 {
		cfg.MaxCalls = 60
	}
	if cfg.TokenStop <= 0 {
		cfg.TokenStop = 150000
	}
	if cfg.ParallelLimit <= 0 {
		cfg.ParallelLimit = 4
	}
	if err := a.state.SaveModelConfig(cfg); err != nil {
		return store.ModelConfig{}, err
	}
	return cfg, nil
}

// TestModelConnection 向当前配置的模型端点发起一次轻量连通性测试。
func (a *App) TestModelConnection(cfg store.ModelConfig) (string, error) {
	if _, err := llm.ValidateEndpointURL(cfg.BaseURL, "测试连接"); err != nil {
		return "", err
	}
	keys := llm.ParseKeys(cfg.APIKeys)
	key := ""
	if len(keys) > 0 {
		key = keys[0]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := llm.NewClient()
	client.MaxRetries = 0
	resp, err := client.CallOpenAI(ctx, llm.ChatRequest{
		Provider:        cfg.Provider,
		BaseURL:         cfg.BaseURL,
		Model:           cfg.Model,
		AllowEmptyKey:   cfg.AllowEmptyKey,
		Prompt:          `请只回复 {"ok":true}`,
		MaxOutputTokens: 20,
	}, key)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("连接成功：%s（耗时 %d ms）", resp.Model, resp.ElapsedMS), nil
}

// TestModelVision 发送一张纯红 64×64 PNG 测试图，真实检测模型是否支持并正确识别视觉输入。
func (a *App) TestModelVision(cfg store.ModelConfig) (llm.VisionProbeResult, error) {
	if _, err := llm.ValidateEndpointURL(cfg.BaseURL, "视觉检测"); err != nil {
		return llm.VisionProbeResult{}, err
	}
	if llm.IsKnownTextOnlyModel(cfg.Model) {
		return llm.VisionProbeResult{
			Connected:       false,
			VisionSupported: false,
			Model:           cfg.Model,
			Message:         "该模型已知为纯文本模型，不支持试卷识图，请换用多模态视觉模型。",
		}, nil
	}
	keys := llm.ParseKeys(cfg.APIKeys)
	key := ""
	if len(keys) > 0 {
		key = keys[0]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := llm.NewClient()
	client.MaxRetries = 0
	return client.ProbeVision(ctx, llm.ChatRequest{
		Provider:      cfg.Provider,
		BaseURL:       cfg.BaseURL,
		Model:         cfg.Model,
		AllowEmptyKey: cfg.AllowEmptyKey,
	}, key)
}

// ── 模型目录 ──

// ListLLMProviders 返回内置多厂商 AI 模型目录。
func (a *App) ListLLMProviders() []llm.ProviderSpec {
	return llm.Providers()
}

// ValidateLLMEndpoint 校验模型接口 HTTPS/回环 URL 安全规范。
func (a *App) ValidateLLMEndpoint(rawURL string) (string, error) {
	return llm.NormalizeChatCompletionsURL(rawURL)
}

// CheckDeprecatedModel 检查模型 ID 是否属于已知退役或弃用列表。
func (a *App) CheckDeprecatedModel(modelID string) DeprecatedModelCheck {
	notice, ok := llm.CheckDeprecatedModel(modelID)
	return DeprecatedModelCheck{Deprecated: ok, Notice: notice}
}
