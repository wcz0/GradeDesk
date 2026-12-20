package llm

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var keySplitPattern = regexp.MustCompile(`[^,\s，]+`)

// ParseKeys 从包含逗号、中文逗号或空白符的字符串中解析去重后的 API Key 列表。
func ParseKeys(raw string) []string {
	matches := keySplitPattern.FindAllString(raw, -1)
	seen := make(map[string]bool, len(matches))
	out := make([]string, 0, len(matches))
	for _, k := range matches {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

// ParseParallelLimit 解析并发上限配置（支持 "auto" / "自动" / "0" 表示自动）。
func ParseParallelLimit(raw string) int {
	t := strings.TrimSpace(raw)
	switch strings.ToLower(t) {
	case "", "0", "自动", "auto":
		return 0
	}
	v, err := strconv.Atoi(t)
	if err != nil || v <= 0 {
		return 0
	}
	return v
}

// Concurrency 计算推荐并发度（上限 64）。
func Concurrency(keyCount, override int) int {
	if keyCount < 1 {
		keyCount = 1
	}
	n := override
	if n <= 0 {
		n = 8 * keyCount
	}
	if n < 1 {
		return 1
	}
	if n > 64 {
		return 64
	}
	return n
}

// BatchBudget 计算单批次基础请求次数预算。
func BatchBudget(papers, questions int) int {
	v := int(math.Ceil(float64(papers*questions) * 2.5))
	if v < 1 {
		return 1
	}
	return v
}

// RouteBatchBudget 根据批改模式与多模型路由配置计算请求次数预算。
func RouteBatchBudget(papers, questions int, mode string, hasReviewer, hasTieBreaker, disableReview bool) int {
	if papers < 1 {
		papers = 1
	}
	if questions < 1 {
		questions = 1
	}
	perPaper := int(math.Ceil(float64(questions)*1.6)) + 1
	if perPaper < 3 {
		perPaper = 3
	}
	if !disableReview {
		if mode == "precise" {
			if hasReviewer {
				extra := int(math.Ceil(float64(questions)*1.6)) + 1
				if extra < 3 {
					extra = 3
				}
				perPaper += extra
			}
			if hasTieBreaker {
				extra := int(math.Ceil(float64(questions)*1.1)) + 1
				if extra < 2 {
					extra = 2
				}
				perPaper += extra
			}
			if perPaper < 10 {
				perPaper = 10
			}
		} else {
			extra := int(math.Ceil(float64(questions)*1.1)) + 1
			if extra < 2 {
				extra = 2
			}
			perPaper += extra
		}
	}
	baseline := BatchBudget(papers, questions)
	if disableReview {
		alt := int(math.Ceil(float64(papers*questions) * 1.6))
		if alt < 2*papers {
			alt = 2 * papers
		}
		baseline = alt
	}
	if papers*perPaper > baseline {
		return papers * perPaper
	}
	return baseline
}

// KeyPool 在同一端点下跨多个 API Key 轮询分发并发请求，并对 429 / 连续 5xx 自动冷却。
type KeyPool struct {
	keys        []string
	cooldown    time.Duration
	limitPerKey int
	now         func() time.Time

	mu       sync.Mutex
	active   map[string]int
	until    map[string]time.Time
	failures map[string]int
	cursor   int
}

// NewKeyPool 创建多 Key 并发池。
func NewKeyPool(keys []string, cooldown time.Duration, limitPerKey int) *KeyPool {
	dedup := ParseKeys(strings.Join(keys, ","))
	if cooldown <= 0 {
		cooldown = 10 * time.Second
	}
	if limitPerKey <= 0 {
		limitPerKey = 8
	}
	return &KeyPool{
		keys:        dedup,
		cooldown:    cooldown,
		limitPerKey: limitPerKey,
		now:         time.Now,
		active:      make(map[string]int, len(dedup)),
		until:       make(map[string]time.Time, len(dedup)),
		failures:    make(map[string]int, len(dedup)),
	}
}

// Acquire 选择一个当前健康且并发数最低的 Key；excluded 中的 Key 会被跳过。
func (p *KeyPool) Acquire(excluded map[string]bool) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.keys) == 0 {
		return "", false
	}
	now := p.now()
	best := ""
	bestIdx := -1
	bestActive := math.MaxInt
	for offset := 0; offset < len(p.keys); offset++ {
		idx := (p.cursor + offset) % len(p.keys)
		k := p.keys[idx]
		if excluded[k] {
			continue
		}
		if until, ok := p.until[k]; ok && now.Before(until) {
			continue
		}
		if p.active[k] >= p.limitPerKey {
			continue
		}
		if p.active[k] < bestActive {
			best = k
			bestIdx = idx
			bestActive = p.active[k]
		}
	}
	if best == "" {
		return "", false
	}
	p.active[best]++
	p.cursor = (bestIdx + 1) % len(p.keys)
	return best, true
}

// Release 归还 Key 并根据 HTTP 状态码更新健康与冷却状态；返回是否触发了冷却（应切换 Key 重试）。
func (p *KeyPool) Release(key string, httpStatus int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active[key] > 0 {
		p.active[key]--
	}
	if httpStatus >= 500 && httpStatus <= 599 {
		p.failures[key]++
	} else {
		p.failures[key] = 0
	}
	unhealthy := httpStatus == 429 || p.failures[key] >= 2
	if unhealthy {
		p.until[key] = p.now().Add(p.cooldown)
		p.failures[key] = 0
	}
	return unhealthy
}

// Summary 返回当前活跃请求数与处于冷却中的 Key 数。
func (p *KeyPool) Summary() (activeCount int, coolingCount int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	for _, k := range p.keys {
		activeCount += p.active[k]
		if until, ok := p.until[k]; ok && now.Before(until) {
			coolingCount++
		}
	}
	return activeCount, coolingCount
}
