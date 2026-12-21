package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ImageInput 表示随多模态请求发送的单张图像。
// DataURL 可由 EncodeImageDataURL/Prepare 预先编码并跨并发请求复用；不会参与 JSON 编码。
type ImageInput struct {
	Tag     string `json:"tag,omitempty"`
	MIME    string `json:"mime"`
	Data    []byte `json:"data"`
	DataURL string `json:"-"`
}

// EncodeImageDataURL 将图像字节编码为 OpenAI 兼容的 data URL。
func EncodeImageDataURL(mime string, data []byte) string {
	mime = strings.TrimSpace(mime)
	if mime == "" {
		mime = "image/jpeg"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// Prepare 预先编码 DataURL；多次调用或已设置 DataURL 时不会重复编码。
func (img *ImageInput) Prepare() {
	if img == nil || img.DataURL != "" {
		return
	}
	img.DataURL = EncodeImageDataURL(img.MIME, img.Data)
}

// ChatRequest 定义统一的对话/视觉模型调用请求。
type ChatRequest struct {
	Provider        string       `json:"provider"`
	BaseURL         string       `json:"base_url"`
	Model           string       `json:"model"`
	APIKeys         string       `json:"api_keys"`
	AllowEmptyKey   bool         `json:"allow_empty_key"`
	System          string       `json:"system,omitempty"`
	Prompt          string       `json:"prompt"`
	Images          []ImageInput `json:"images,omitempty"`
	Temperature     *float64     `json:"temperature,omitempty"`
	MaxOutputTokens int          `json:"max_output_tokens,omitempty"`
	ParallelPerKey  int          `json:"parallel_per_key,omitempty"`
	PlainText       bool         `json:"plain_text,omitempty"`
}

// Client 为 OpenAI 兼容协议 HTTP 客户端（支持文本 + 多模态图像与瞬态重试）。
type Client struct {
	HTTPClient *http.Client
	MaxRetries int
}

// NewClient 创建默认超时 90s、瞬态重试 2 次的客户端。
func NewClient() *Client {
	return &Client{
		HTTPClient: &http.Client{Timeout: 90 * time.Second},
		MaxRetries: 2,
	}
}

type openAIContentPart struct {
	Type     string          `json:"type"`
	Text     string          `json:"text,omitempty"`
	ImageURL *openAIImageURL `json:"image_url,omitempty"`
}

type openAIImageURL struct {
	URL string `json:"url"`
}

type openAIMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type openAIRequest struct {
	Model       string          `json:"model"`
	Messages    []openAIMessage `json:"messages"`
	Temperature *float64        `json:"temperature,omitempty"`
	MaxTokens   int             `json:"max_tokens,omitempty"`
}

type openAIResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage Usage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// CallOpenAI 执行 OpenAI 兼容 /chat/completions 调用。
func (c *Client) CallOpenAI(ctx context.Context, req ChatRequest, apiKey string) (Response, error) {
	endpoint, err := NormalizeChatCompletionsURL(req.BaseURL)
	if err != nil {
		return Response{}, err
	}
	if strings.TrimSpace(req.Model) == "" {
		return Response{}, errors.New("模型 ID 不能为空。")
	}
	if strings.TrimSpace(apiKey) == "" && !(req.AllowEmptyKey && IsLoopbackHost(mustHostname(endpoint))) {
		return Response{}, errors.New("API Key 不能为空。")
	}

	messages := make([]openAIMessage, 0, 2)
	if strings.TrimSpace(req.System) != "" {
		messages = append(messages, openAIMessage{Role: "system", Content: req.System})
	}
	if len(req.Images) == 0 {
		messages = append(messages, openAIMessage{Role: "user", Content: req.Prompt})
	} else {
		parts := make([]openAIContentPart, 0, len(req.Images)+1)
		parts = append(parts, openAIContentPart{Type: "text", Text: req.Prompt})
		for _, img := range req.Images {
			dataURL := img.DataURL
			if dataURL == "" {
				dataURL = EncodeImageDataURL(img.MIME, img.Data)
			}
			parts = append(parts, openAIContentPart{
				Type:     "image_url",
				ImageURL: &openAIImageURL{URL: dataURL},
			})
		}
		messages = append(messages, openAIMessage{Role: "user", Content: parts})
	}

	bodyBytes, err := json.Marshal(openAIRequest{
		Model:       strings.TrimSpace(req.Model),
		Messages:    messages,
		Temperature: req.Temperature,
		MaxTokens:   req.MaxOutputTokens,
	})
	if err != nil {
		return Response{}, err
	}

	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	attempts := c.MaxRetries + 1
	if attempts < 1 {
		attempts = 1
	}

	var lastResp Response
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		start := time.Now()
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
		if err != nil {
			return Response{}, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		if strings.TrimSpace(apiKey) != "" {
			httpReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
		}

		res, err := httpClient.Do(httpReq)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil || attempt == attempts-1 {
				return Response{}, err
			}
			sleepBackoff(ctx, attempt)
			continue
		}
		rawBody, readErr := io.ReadAll(io.LimitReader(res.Body, 16*1024*1024))
		res.Body.Close()
		elapsed := time.Since(start).Milliseconds()

		lastResp = Response{HTTPStatus: res.StatusCode, ElapsedMS: elapsed, Model: req.Model}
		if readErr != nil {
			lastErr = readErr
			if attempt == attempts-1 {
				return lastResp, readErr
			}
			sleepBackoff(ctx, attempt)
			continue
		}

		var parsed openAIResponse
		_ = json.Unmarshal(rawBody, &parsed)
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			msg := strings.TrimSpace(string(rawBody))
			if parsed.Error != nil && parsed.Error.Message != "" {
				msg = parsed.Error.Message
			}
			if len(msg) > 240 {
				msg = msg[:240]
			}
			lastErr = fmt.Errorf("模型接口返回 HTTP %d: %s", res.StatusCode, msg)
			if res.StatusCode >= 500 && res.StatusCode <= 599 && attempt < attempts-1 {
				sleepBackoff(ctx, attempt)
				continue
			}
			return lastResp, lastErr
		}

		if len(parsed.Choices) == 0 {
			return lastResp, errors.New("模型未返回候选内容。")
		}
		lastResp.Output = parsed.Choices[0].Message.Content
		lastResp.FinishReason = parsed.Choices[0].FinishReason
		if parsed.Model != "" {
			lastResp.Model = parsed.Model
		}
		lastResp.Usage = parsed.Usage
		return lastResp, nil
	}
	return lastResp, lastErr
}

func sleepBackoff(ctx context.Context, attempt int) {
	delay := time.Duration(1<<attempt) * 200 * time.Millisecond
	t := time.NewTimer(delay)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}

func mustHostname(raw string) string {
	u, err := ValidateEndpointURL(raw, "")
	if err != nil {
		return ""
	}
	return u.Hostname()
}
