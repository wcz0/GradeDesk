// batch.go 提供第 3 步整班批改的数据模型、整叠扫描件拆分、名单排序与批改模式解析（纯数据，不执行任何外部指令）。
package grading

import (
	"errors"
	"sort"
	"strings"

	"github.com/wcz0/gradedesk/internal/domain"
)

// 第 3 步批改模式：快速（高并发大题组）、精准（双模型复核小学生的题组）、经济（单并发大题组）。
const (
	ModeFast     = "fast"
	ModeAccurate = "accurate"
	ModeEconomy  = "economy"
)

// 单份学生试卷的批改状态。
const (
	PaperPending   = "pending"
	PaperRunning   = "running"
	PaperDone      = "done"
	PaperFailed    = "failed"
	PaperCancelled = "cancelled"
)

// PaperPageState 描述一份学生试卷的一面扫描页（正面或背面）。
type PaperPageState struct {
	Path        string  `json:"path"`
	Name        string  `json:"name"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	Bytes       int64   `json:"bytes"`
	InkCoverage float64 `json:"ink_coverage"`
	Blank       bool    `json:"blank"`
}

// PaperState 描述第 3 步整班批改中的一位学生试卷（可含正背两面）。
type PaperState struct {
	ID              string           `json:"id"`
	Label           string           `json:"label"`
	StudentID       string           `json:"student_id,omitempty"`
	StudentName     string           `json:"student_name,omitempty"`
	StudentNo       string           `json:"student_no,omitempty"`
	HeaderText      string           `json:"header_text,omitempty"`
	MatchStatus     string           `json:"match_status,omitempty"` // exact | fuzzy | ambiguous | none | manual
	MatchScore      float64          `json:"match_score,omitempty"`
	MatchReason     string           `json:"match_reason,omitempty"`
	MatchCandidates []string         `json:"match_candidates,omitempty"`
	Pages           []PaperPageState `json:"pages"`
	Excluded        bool             `json:"excluded"`
	ExcludeReason   string           `json:"exclude_reason,omitempty"` // blank | void
	// Late 标记通过「追加补交卷」进入已有批次的试卷：仅对补交部分执行配对与批改，原批次结果与打印记录保持不变。
	Late      bool             `json:"late_submission,omitempty"`
	Status    string           `json:"status"`
	Error     string           `json:"error,omitempty"`
	Summary   *BatchSummary    `json:"summary,omitempty"`
	Results   []QuestionResult `json:"results,omitempty"`
	UpdatedAt string           `json:"updated_at,omitempty"`
}

// SplitPapers 按扫描顺序将一叠页面拆分为学生试卷。
// duplex=true 时每两页为同一学生的正面与背面（最后落单的一页单独成卷）；duplex=false 时每页一份试卷。
// 整份试卷的所有页面都判定为空白时自动标记排除（blank）。
func SplitPapers(pages []PaperPageState, duplex bool, newID func() string) []PaperState {
	if len(pages) == 0 {
		return []PaperState{}
	}
	step := 1
	if duplex {
		step = 2
	}
	papers := make([]PaperState, 0, (len(pages)+step-1)/step)
	for i := 0; i < len(pages); i += step {
		end := i + step
		if end > len(pages) {
			end = len(pages)
		}
		chunk := make([]PaperPageState, end-i)
		copy(chunk, pages[i:end])
		allBlank := true
		for _, p := range chunk {
			if !p.Blank {
				allBlank = false
				break
			}
		}
		id := ""
		if newID != nil {
			id = newID()
		}
		paper := PaperState{
			ID:     id,
			Label:  paperLabel(chunk),
			Pages:  chunk,
			Status: PaperPending,
		}
		if allBlank {
			paper.Excluded = true
			paper.ExcludeReason = "blank"
		}
		papers = append(papers, paper)
	}
	return papers
}

func paperLabel(pages []PaperPageState) string {
	if len(pages) == 0 {
		return "未命名试卷"
	}
	name := strings.TrimSpace(pages[0].Name)
	if name == "" {
		return "未命名试卷"
	}
	if runes := []rune(name); len(runes) > 120 {
		name = string(runes[:120])
	}
	return name
}

// ModeProfile 描述批改模式映射后的题组大小、并发度与是否启用双模型复核。
type ModeProfile struct {
	Mode       string `json:"mode"`
	GroupSize  int    `json:"group_size"`
	MaxWorkers int    `json:"max_workers"`
	EnableDual bool   `json:"enable_dual"`
}

// NormalizeGradingMode 校验并规范化批改模式；空值默认回到快速模式。
func NormalizeGradingMode(mode string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", ModeFast:
		return ModeFast, nil
	case ModeAccurate:
		return ModeAccurate, nil
	case ModeEconomy:
		return ModeEconomy, nil
	default:
		return "", errors.New("不支持的批改模式：" + strings.TrimSpace(mode))
	}
}

// ResolveModeProfile 将批改模式映射为流水线参数：
// 快速模式提高并发并合并题组；精准模式启用双模型独立复核并缩小题组；经济模式单份并发并加大题组以降低调用次数。
func ResolveModeProfile(mode string, cfgParallel int) ModeProfile {
	normalized, err := NormalizeGradingMode(mode)
	if err != nil {
		normalized = ModeFast
	}
	if cfgParallel <= 0 {
		cfgParallel = 4
	}
	if cfgParallel > 8 {
		cfgParallel = 8
	}
	switch normalized {
	case ModeAccurate:
		return ModeProfile{Mode: ModeAccurate, GroupSize: 4, MaxWorkers: cfgParallel, EnableDual: true}
	case ModeEconomy:
		return ModeProfile{Mode: ModeEconomy, GroupSize: 12, MaxWorkers: 1, EnableDual: false}
	default:
		workers := cfgParallel
		if workers < 2 {
			workers = 2
		}
		return ModeProfile{Mode: ModeFast, GroupSize: 10, MaxWorkers: workers, EnableDual: false}
	}
}

// SortPapersByStudent 按班级名单顺序重排试卷（同一学生保持原有相对顺序），未配对成功的试卷稳定排在末尾。
func SortPapersByStudent(papers []PaperState, students []domain.Student) []PaperState {
	out := make([]PaperState, len(papers))
	copy(out, papers)
	if len(out) <= 1 || len(students) == 0 {
		return out
	}
	order := make(map[string]int, len(students))
	for i, s := range students {
		order[s.ID] = i
	}
	rank := func(p PaperState) int {
		if p.StudentID != "" {
			if idx, ok := order[p.StudentID]; ok {
				return idx
			}
		}
		return len(students)
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	return out
}
