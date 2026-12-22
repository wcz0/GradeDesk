package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

const maxModelsListBytes = 1 << 20

// FetchAvailableModels 从 OpenAI 兼容服务商的 GET /models 端点实时拉取可用模型 ID 列表（去重排序）。
func (c *Client) FetchAvailableModels(ctx context.Context, baseURL, apiKey string, allowEmptyKey bool) ([]string, error) {
	cleaned, err := ValidateEndpointURL(baseURL, "模型列表")
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(apiKey)
	if key == "" && !allowEmptyKey {
		return nil, errors.New("请先填写 API Key 再拉取可用模型列表。")
	}
	endpoint := strings.TrimRight(cleaned.String(), "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Accept", "application/json")

	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("拉取模型列表失败：%w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxModelsListBytes))
	if err != nil {
		return nil, fmt.Errorf("读取模型列表响应失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("服务商返回 HTTP %d，无法获取模型列表", resp.StatusCode)
	}

	var envelope struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, errors.New("服务商返回的模型列表格式不是标准 OpenAI JSON")
	}

	seen := make(map[string]struct{}, len(envelope.Data))
	out := make([]string, 0, len(envelope.Data))
	for _, item := range envelope.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}
