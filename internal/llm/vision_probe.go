package llm

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
)

// VisionProbeResult 描述对模型连通性与真实图像理解能力的探测结果。
type VisionProbeResult struct {
	Connected       bool   `json:"connected"`
	VisionSupported bool   `json:"vision_supported"`
	Model           string `json:"model"`
	Reply           string `json:"reply,omitempty"`
	ElapsedMS       int64  `json:"elapsed_ms"`
	Message         string `json:"message"`
}

// IsKnownTextOnlyModel 根据内置目录与常见命名规则判断模型是否明确为纯文本模型（无视觉输入）。
func IsKnownTextOnlyModel(modelID string) bool {
	id := strings.ToLower(strings.TrimSpace(modelID))
	if id == "" {
		return false
	}
	for _, p := range Providers() {
		for _, m := range p.Models {
			if strings.ToLower(m.ID) == id && !m.Vision {
				return true
			}
		}
	}
	// 兜底识别常见纯文本模型家族
	for _, token := range []string{"deepseek-v3", "deepseek-v4-pro", "deepseek-r1", "deepseek-chat", "deepseek-reasoner"} {
		if strings.Contains(id, token) {
			return true
		}
	}
	return false
}

// BuildVisionProbePNG 在内存中生成一张极小的纯红色 64×64 PNG 测试图（无需外部资源文件）。
func BuildVisionProbePNG() ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	red := color.RGBA{R: 230, G: 30, B: 30, A: 255}
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetRGBA(x, y, red)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ProbeVision 向 OpenAI 兼容端点发送纯红测试图片，真实检测模型是否支持并正确理解视觉输入。
func (c *Client) ProbeVision(ctx context.Context, req ChatRequest, apiKey string) (VisionProbeResult, error) {
	probePNG, err := BuildVisionProbePNG()
	if err != nil {
		return VisionProbeResult{}, err
	}
	probeReq := ChatRequest{
		Provider:        req.Provider,
		BaseURL:         req.BaseURL,
		Model:           req.Model,
		AllowEmptyKey:   req.AllowEmptyKey,
		Prompt:          "请只识别这张图片的主色调，从【红、蓝、绿】中只回复一个字。",
		Images:          []ImageInput{{Tag: "vision-probe", MIME: "image/png", Data: probePNG}},
		MaxOutputTokens: 20,
	}
	resp, callErr := c.CallOpenAI(ctx, probeReq, apiKey)
	if callErr != nil {
		msg := callErr.Error()
		if looksLikeImageRejected(msg) {
			return VisionProbeResult{
				Connected:       true,
				VisionSupported: false,
				Model:           req.Model,
				ElapsedMS:       resp.ElapsedMS,
				Message:         "接口已连通，但该模型拒绝接收图片，不支持视觉识别。",
			}, nil
		}
		return VisionProbeResult{}, callErr
	}

	reply := strings.TrimSpace(resp.Output)
	lower := strings.ToLower(reply)
	refused := strings.Contains(lower, "无法") ||
		strings.Contains(lower, "不能") ||
		strings.Contains(lower, "看不") ||
		strings.Contains(lower, "cannot") ||
		strings.Contains(lower, "unable") ||
		strings.Contains(lower, "no image")
	matchedRed := strings.Contains(reply, "红") || strings.Contains(lower, "red")

	if matchedRed && !refused {
		return VisionProbeResult{
			Connected:       true,
			VisionSupported: true,
			Model:           resp.Model,
			Reply:           reply,
			ElapsedMS:       resp.ElapsedMS,
			Message:         fmt.Sprintf("已通过视觉检测：%s 成功识别测试图（耗时 %d ms）", resp.Model, resp.ElapsedMS),
		}, nil
	}
	return VisionProbeResult{
		Connected:       true,
		VisionSupported: false,
		Model:           resp.Model,
		Reply:           reply,
		ElapsedMS:       resp.ElapsedMS,
		Message:         fmt.Sprintf("模型已连通，但未能正确识别红色测试图（返回：%s），请确认该模型支持视觉输入。", truncate(reply, 60)),
	}, nil
}

func looksLikeImageRejected(errMsg string) bool {
	s := strings.ToLower(errMsg)
	for _, kw := range []string{"image_url", "multimodal", "vision", "does not support image", "not support image", "unknown variant", "invalid content type", "image input"} {
		if strings.Contains(s, kw) {
			return true
		}
	}
	return false
}

func truncate(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}
