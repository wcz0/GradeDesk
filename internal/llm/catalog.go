// Package llm 提供多厂商 AI 模型目录、URL 安全校验、多 Key 冷却池、预算硬熔断、响应去重缓存与 OpenAI 兼容客户端。
package llm

import (
	"fmt"
	"net/url"
	"strings"
)

// Stage 定义四工序分层路由槽位。
type Stage string

const (
	StageAnalyze Stage = "analyze" // 拆题与版面定位
	StagePrimary Stage = "primary" // 高速初读
	StageReview  Stage = "review"  // 交叉复核
	StageJudge   Stage = "judge"   // 疑难终审 / 主观题判分
)

// Protocol 定义上游模型接口协议类型。
type Protocol string

const (
	ProtocolOpenAI    Protocol = "openai"
	ProtocolGemini    Protocol = "gemini"
	ProtocolAnthropic Protocol = "anthropic"
)

// ModelSpec 描述单个模型的元信息与适用工序。
type ModelSpec struct {
	ID        string  `json:"id"`
	Label     string  `json:"label"`
	Vision    bool    `json:"vision"`
	Reasoning bool    `json:"reasoning"`
	Stages    []Stage `json:"stages"`
	Status    string  `json:"status"`
}

// ProviderSpec 描述厂商目录项。
type ProviderSpec struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	ShortName   string      `json:"short_name"`
	Category    string      `json:"category"` // domestic | global | local
	Protocol    Protocol    `json:"protocol"`
	DefaultURL  string      `json:"default_url"`
	RequiresKey bool        `json:"requires_key"`
	Description string      `json:"description"`
	Models      []ModelSpec `json:"models"`
}

// DeprecatedNotice 记录已知退役或弃用模型的非阻塞迁移提示。
type DeprecatedNotice struct {
	Status      string `json:"status"`
	Replacement string `json:"replacement"`
	Note        string `json:"note"`
}

var deprecatedNotices = map[string]DeprecatedNotice{
	"deepseek-chat": {
		Status:      "retired",
		Replacement: "deepseek-v4-pro",
		Note:        "DeepSeek 官方已于 2026-07-24 停用 deepseek-chat，建议改用 deepseek-v4-pro 或 deepseek-flash。",
	},
	"deepseek-reasoner": {
		Status:      "retired",
		Replacement: "deepseek-v4-pro",
		Note:        "DeepSeek 官方已于 2026-07-24 停用 deepseek-reasoner，建议改用 deepseek-v4-pro。",
	},
	"claude-sonnet-4-20250514": {
		Status:      "retired",
		Replacement: "claude-sonnet-5-5",
		Note:        "claude-sonnet-4-20250514 已于 2026-06-15 退役，建议升级至 claude-sonnet-5-5。",
	},
	"claude-3-5-haiku-latest": {
		Status:      "retired",
		Replacement: "claude-haiku-5-5",
		Note:        "Claude 3.5 Haiku 系列已退役，建议升级至 claude-haiku-5-5。",
	},
	"gemini-2.5-pro": {
		Status:      "deprecated",
		Replacement: "gemini-3.8-flash",
		Note:        "gemini-2.5-pro 已被弃用，建议显式改用 gemini-3.8-flash。",
	},
	"gemini-2.5-flash": {
		Status:      "deprecated",
		Replacement: "gemini-3.5-flash",
		Note:        "gemini-2.5-flash 已被弃用，建议显式改用 gemini-3.5-flash。",
	},
	"o4-mini": {
		Status:      "retired",
		Replacement: "gpt-5-mini",
		Note:        "OpenAI 已停用 o4-mini，建议改用 gpt-5-mini。",
	},
}

// CheckDeprecatedModel 返回已知退役/弃用模型的迁移提示。
func CheckDeprecatedModel(modelID string) (DeprecatedNotice, bool) {
	n, ok := deprecatedNotices[strings.TrimSpace(modelID)]
	return n, ok
}

// Providers 返回内置多厂商模型目录（只读副本）。
func Providers() []ProviderSpec {
	return []ProviderSpec{
		{
			ID:          "dashscope",
			Name:        "阿里百炼（通义千问 Qwen）",
			ShortName:   "百炼 Qwen",
			Category:    "domestic",
			Protocol:    ProtocolOpenAI,
			DefaultURL:  "https://dashscope.aliyuncs.com/compatible-mode/v1",
			RequiresKey: true,
			Description: "国内直连高并发主力，支持视觉初判、版面定位与多档模型自动分流。",
			Models: []ModelSpec{
				{ID: "qwen3.8-flash", Label: "Qwen 3.8 Flash（高速视觉初读推荐）", Vision: true, Stages: []Stage{StagePrimary, StageReview}, Status: "active"},
				{ID: "qwen3.7-plus", Label: "Qwen 3.7 Plus（均衡拆题与复核）", Vision: true, Reasoning: true, Stages: []Stage{StageAnalyze, StageReview, StageJudge}, Status: "active"},
				{ID: "qwen3.8-max", Label: "Qwen 3.8 Max（高精度拆题与终审）", Vision: true, Reasoning: true, Stages: []Stage{StageAnalyze, StageReview, StageJudge}, Status: "active"},
				{ID: "qwen-vl-max", Label: "Qwen-VL-Max（通用视觉旗舰）", Vision: true, Stages: []Stage{StageAnalyze, StagePrimary, StageReview, StageJudge}, Status: "active"},
			},
		},
		{
			ID:          "volcengine",
			Name:        "火山方舟（豆包 Doubao）",
			ShortName:   "火山豆包",
			Category:    "domestic",
			Protocol:    ProtocolOpenAI,
			DefaultURL:  "https://ark.cn-beijing.volces.com/api/v3",
			RequiresKey: true,
			Description: "手写体识别快，适合与百炼组成国内异构双盲复核。",
			Models: []ModelSpec{
				{ID: "doubao-seed-2-0-mini-260428", Label: "Doubao Seed 2.0 Mini", Vision: true, Reasoning: true, Stages: []Stage{StagePrimary, StageReview}, Status: "active"},
				{ID: "doubao-seed-2-0-lite-260428", Label: "Doubao Seed 2.0 Lite", Vision: true, Reasoning: true, Stages: []Stage{StageAnalyze, StagePrimary, StageReview, StageJudge}, Status: "active"},
			},
		},
		{
			ID:          "siliconflow",
			Name:        "硅基流动（SiliconFlow）",
			ShortName:   "硅基流动",
			Category:    "domestic",
			Protocol:    ProtocolOpenAI,
			DefaultURL:  "https://api.siliconflow.cn/v1",
			RequiresKey: true,
			Description: "单 Key 聚合开源视觉与推理主力。",
			Models: []ModelSpec{
				{ID: "Pro/Qwen/Qwen2.5-VL-7B-Instruct", Label: "Qwen2.5-VL-7B Pro", Vision: true, Stages: []Stage{StagePrimary}, Status: "active"},
				{ID: "Qwen/Qwen2.5-VL-72B-Instruct", Label: "Qwen2.5-VL-72B", Vision: true, Stages: []Stage{StageAnalyze, StagePrimary, StageReview, StageJudge}, Status: "active"},
				{ID: "deepseek-ai/DeepSeek-V3", Label: "DeepSeek-V3（纯文本判分）", Vision: false, Stages: []Stage{StageJudge}, Status: "active"},
			},
		},
		{
			ID:          "deepseek",
			Name:        "DeepSeek 官方",
			ShortName:   "DeepSeek",
			Category:    "domestic",
			Protocol:    ProtocolOpenAI,
			DefaultURL:  "https://api.deepseek.com/v1",
			RequiresKey: true,
			Description: "V4 Pro 适合纯文本主观题推理判分，Flash 支持多模态。",
			Models: []ModelSpec{
				{ID: "deepseek-v4-pro", Label: "DeepSeek V4 Pro", Vision: false, Reasoning: true, Stages: []Stage{StageJudge}, Status: "active"},
				{ID: "deepseek-flash", Label: "DeepSeek V4.1 Flash", Vision: true, Reasoning: true, Stages: []Stage{StageAnalyze, StagePrimary, StageReview, StageJudge}, Status: "active"},
			},
		},
		{
			ID:          "zhipu",
			Name:        "智谱开放平台（GLM-4V）",
			ShortName:   "智谱 GLM",
			Category:    "domestic",
			Protocol:    ProtocolOpenAI,
			DefaultURL:  "https://open.bigmodel.cn/api/paas/v4",
			RequiresKey: true,
			Description: "GLM 视觉系列，适合日常练习初读与交叉复核。",
			Models: []ModelSpec{
				{ID: "glm-4.6v-flash", Label: "GLM-4.6V-Flash", Vision: true, Reasoning: true, Stages: []Stage{StagePrimary, StageReview}, Status: "active"},
				{ID: "glm-4v-plus-0111", Label: "GLM-4V-Plus", Vision: true, Stages: []Stage{StageAnalyze, StageReview, StageJudge}, Status: "active"},
			},
		},
		{
			ID:          "moonshot",
			Name:        "月之暗面（Kimi 视觉）",
			ShortName:   "Kimi",
			Category:    "domestic",
			Protocol:    ProtocolOpenAI,
			DefaultURL:  "https://api.moonshot.cn/v1",
			RequiresKey: true,
			Description: "长文本阅读理解与英语题干语义把握细致。",
			Models: []ModelSpec{
				{ID: "kimi-k2.5", Label: "Kimi K2.5", Vision: true, Reasoning: true, Stages: []Stage{StageAnalyze, StagePrimary, StageReview, StageJudge}, Status: "active"},
			},
		},
		{
			ID:          "openrouter",
			Name:        "OpenRouter（全球聚合）",
			ShortName:   "OpenRouter",
			Category:    "global",
			Protocol:    ProtocolOpenAI,
			DefaultURL:  "https://openrouter.ai/api/v1",
			RequiresKey: true,
			Description: "单 Key 调用 Gemini、Claude、GPT 与 DeepSeek，便于跨家族异构复核。",
			Models: []ModelSpec{
				{ID: "google/gemini-3.5-flash", Label: "Gemini 3.5 Flash", Vision: true, Reasoning: true, Stages: []Stage{StagePrimary, StageReview}, Status: "active"},
				{ID: "google/gemini-3.8-flash", Label: "Gemini 3.8 Flash", Vision: true, Reasoning: true, Stages: []Stage{StageAnalyze, StageReview, StageJudge}, Status: "active"},
				{ID: "anthropic/claude-sonnet-5.5", Label: "Claude Sonnet 5.5", Vision: true, Reasoning: true, Stages: []Stage{StageAnalyze, StageReview, StageJudge}, Status: "active"},
				{ID: "deepseek/deepseek-v4-pro", Label: "DeepSeek V4 Pro", Vision: false, Reasoning: true, Stages: []Stage{StageJudge}, Status: "active"},
			},
		},
		{
			ID:          "gemini",
			Name:        "Google Gemini 官方",
			ShortName:   "Gemini",
			Category:    "global",
			Protocol:    ProtocolGemini,
			DefaultURL:  "https://generativelanguage.googleapis.com/v1beta",
			RequiresKey: true,
			Description: "原生多模态接口，整页题框坐标感与英文连笔识别突出。",
			Models: []ModelSpec{
				{ID: "gemini-3.5-flash", Label: "Gemini 3.5 Flash", Vision: true, Reasoning: true, Stages: []Stage{StageAnalyze, StagePrimary, StageReview, StageJudge}, Status: "active"},
				{ID: "gemini-3.8-flash", Label: "Gemini 3.8 Flash", Vision: true, Reasoning: true, Stages: []Stage{StageAnalyze, StageReview, StageJudge}, Status: "active"},
			},
		},
		{
			ID:          "ollama",
			Name:        "本机 Ollama / vLLM 兼容服务",
			ShortName:   "本机服务",
			Category:    "local",
			Protocol:    ProtocolOpenAI,
			DefaultURL:  "http://127.0.0.1:11434/v1",
			RequiresKey: false,
			Description: "完全离线本机部署，允许回环 HTTP 且无需 API Key。",
			Models:      []ModelSpec{},
		},
	}
}

// IsLoopbackHost 判断主机名是否为本机回环地址。
func IsLoopbackHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "127.0.0.1", "localhost", "::1":
		return true
	default:
		return false
	}
}

// ValidateEndpointURL 严格校验模型接口地址：
// - 禁止携带用户名、密码、查询参数或片段；
// - 仅本机回环允许 http://，其余必须 https://。
func ValidateEndpointURL(rawURL string, label string) (*url.URL, error) {
	if label == "" {
		label = "模型接口"
	}
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || trimmed == "https://" {
		return nil, fmt.Errorf("%s的接口地址不能为空。", label)
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("%s的接口地址格式无效，请填写完整的 HTTPS 地址（不含密钥或查询参数）。", label)
	}
	loopback := IsLoopbackHost(u.Hostname())
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && !(loopback && scheme == "http") {
		return nil, fmt.Errorf("%s的接口地址必须使用 https://（本机回环服务可使用 http://127.0.0.1 或 localhost）。", label)
	}
	return u, nil
}

// NormalizeChatCompletionsURL 将基础 API 地址归一化为 /chat/completions 端点。
func NormalizeChatCompletionsURL(baseURL string) (string, error) {
	u, err := ValidateEndpointURL(baseURL, "模型接口")
	if err != nil {
		return "", err
	}
	p := strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(p, "/chat/completions") {
		p += "/chat/completions"
	}
	u.Path = p
	return u.String(), nil
}
