package grading

import (
	"math"
	"strings"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func TestNormalizeQuestionTypeAliases(t *testing.T) {
	cases := map[string]string{
		"choice":        "choice",
		"single_choice": "choice",
		"选择题":           "choice",
		"true_false":    "tf",
		"判断":            "tf",
		"spelling":      "spelling",
		"blank":         "fill",
		"essay":         "essay",
		"unknown_type":  "short",
		"":              "short",
	}
	for in, want := range cases {
		if got := NormalizeQuestionType(in); got != want {
			t.Errorf("NormalizeQuestionType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeNormBox(t *testing.T) {
	// 端点顺序颠倒时自动纠正。
	got, ok := NormalizeNormBox(domain.NormBox{0.8, 0.6, 0.2, 0.1})
	if !ok || got != (domain.NormBox{0.2, 0.1, 0.8, 0.6}) {
		t.Fatalf("reversed box not corrected: %+v ok=%v", got, ok)
	}
	// 百分比坐标自动换算为 0~1。
	got, ok = NormalizeNormBox(domain.NormBox{10, 20, 90, 50})
	if !ok || math.Abs(got[0]-0.1) > 1e-9 || math.Abs(got[2]-0.9) > 1e-9 || math.Abs(got[3]-0.5) > 1e-9 {
		t.Fatalf("percent box not normalized: %+v ok=%v", got, ok)
	}
	// 轻微越界的归一化坐标裁剪到 [0,1]，不误判为百分比。
	got, ok = NormalizeNormBox(domain.NormBox{-0.2, 0.1, 0.5, 1.2})
	if !ok || got != (domain.NormBox{0, 0.1, 0.5, 1}) {
		t.Fatalf("clamped box unexpected: %+v ok=%v", got, ok)
	}
	// 过小或非有限数值的框应被拒绝。
	if _, ok := NormalizeNormBox(domain.NormBox{0.1, 0.1, 0.101, 0.5}); ok {
		t.Fatal("expected too-small box rejected")
	}
	if _, ok := NormalizeNormBox(domain.NormBox{math.NaN(), 0.1, 0.5, 0.5}); ok {
		t.Fatal("expected NaN box rejected")
	}
}

func TestDecodeDraftJSONTolerant(t *testing.T) {
	raw := strings.Join([]string{
		"```json",
		`说明文字：{"items":[`,
		`{"type":"single_choice","prompt":" 1+1=? ","answer":"B","rubric":"选对得分","bbox":[0.1,0.2,0.9,0.35],"mark_box":[85,22,95,27]},`,
		`{"type":"tf","prompt":"判断","answer":"T","bbox":[0.2,0.4,0.6,0.5],"mark_box":[0.5]},`,
		`{"type":"spelling","answer":"library","bbox":[0.1,0.2]},`,
		`{"type":"fill","answer":"x","bbox":[0.5,0.5,0.501,0.9]},`,
		`"garbage",`,
		`{"type":"","answer":"` + strings.Repeat("长", 400) + `","bbox":[0.1,0.7,0.4,0.8]}`,
		`]} 尾部说明`,
		"```",
	}, "\n")

	got, err := DecodeDraftJSON(raw, 2)
	if err != nil {
		t.Fatalf("DecodeDraftJSON failed: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 valid drafts, got %d: %+v", len(got), got)
	}
	if got[0].ID != "draft-1" || got[0].Ordinal != 1 || got[0].Page != 2 || got[0].Type != "choice" || got[0].Prompt != "1+1=?" {
		t.Fatalf("unexpected first draft: %+v", got[0])
	}
	if got[0].BBox == nil || *got[0].BBox != (domain.NormBox{0.1, 0.2, 0.9, 0.35}) {
		t.Fatalf("unexpected bbox: %+v", got[0].BBox)
	}
	if got[0].MarkBox == nil || math.Abs(got[0].MarkBox[0]-0.85) > 1e-9 || math.Abs(got[0].MarkBox[3]-0.27) > 1e-9 {
		t.Fatalf("percent mark_box not convert to 0~1: %+v", got[0].MarkBox)
	}
	if got[1].MarkBox != nil || got[1].Type != "tf" || got[1].ID != "draft-2" {
		t.Fatalf("invalid mark_box should be ignored without dropping item: %+v", got[1])
	}
	if got[2].Type != "short" || got[2].ID != "draft-3" || len([]rune(got[2].Answer)) != 200 {
		t.Fatalf("fallback type/clip failed: %+v (answer runes=%d)", got[2], len([]rune(got[2].Answer)))
	}

	if _, err := DecodeDraftJSON("不是 JSON", 1); err == nil {
		t.Fatal("expected parse error for non-JSON output")
	}
	empty, err := DecodeDraftJSON(`{"items":[]}`, 1)
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected empty drafts for empty items, got %v err=%v", empty, err)
	}
}

func TestBuildDraftPrompt(t *testing.T) {
	p := BuildDraftPrompt(3)
	for _, want := range []string{"第 3 页", "items", "bbox", "mark_box", "0~1"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt missing %q: %s", want, p)
		}
	}
}
