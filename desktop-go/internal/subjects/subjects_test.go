package subjects

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wcz0/gradedesk/desktop-go/internal/domain"
)

func TestHintLegacyAndEmpty(t *testing.T) {
	h, err := Hint(nil)
	if err != nil || h != "" {
		t.Fatalf("expected empty hint for nil pack, got %q (err=%v)", h, err)
	}
	empty := Preset("英语", "")
	h, err = Hint(&empty)
	if err != nil || h != "" {
		t.Fatalf("expected empty hint for blank rule, got %q (err=%v)", h, err)
	}
}

func TestApplyRulesDoesNotMutateInput(t *testing.T) {
	orig := []domain.Question{{ID: "q1", Answer: "0.5", Rubric: "只看结果"}}
	pack := Preset("数学", "允许等价分数")
	out, err := ApplyRules(&pack, orig)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out[0].Rubric, "允许等价分数") {
		t.Fatalf("expected rule appended, got %q", out[0].Rubric)
	}
	if orig[0].Rubric != "只看结果" {
		t.Fatalf("input question rubric was mutated: %q", orig[0].Rubric)
	}
	if out[0].Answer != "0.5" {
		t.Fatalf("expected answer preserved, got %q", out[0].Answer)
	}
}

func TestLoadValidAndTooLarge(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.gradedesk-subject.json")
	pack := Preset("语文", "按要点")
	raw, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	// 带 UTF-8 BOM 也应正常加载。
	withBOM := append([]byte{0xEF, 0xBB, 0xBF}, raw...)
	if err := os.WriteFile(path, withBOM, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	if loaded != pack {
		t.Fatalf("loaded mismatch: got %+v, want %+v", loaded, pack)
	}

	if err := os.WriteFile(path, bytes.Repeat([]byte(" "), MaxFileBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected error for oversized pack")
	}
}

func TestValidateJSONRejectsInvalid(t *testing.T) {
	cases := []string{
		`{"schema":1,"name":"英语","version":"1.0","rule":"","code":"a"}`,
		`{"schema":true,"name":"英语","version":"1.0","rule":""}`,
		`{"schema":1.0,"name":"英语","version":"1.0","rule":""}`,
		`{"schema":"1","name":"英语","version":"1.0","rule":""}`,
		`{"schema":1,"name":"英语","version":"../a","rule":""}`,
		`{"schema":1,"name":"   ","version":"1.0","rule":""}`,
		`{"schema":1,"name":"英语","version":"1.0","rule":"` + strings.Repeat("x", MaxRuleRunes+1) + `"}`,
		`{"schema":1,"name":"英语","version":"1.0","rule":"bad\u0007control"}`,
		`{"schema":1,"name":"英语","version":"1.0"}`,
	}
	for i, tc := range cases {
		if _, err := ValidateJSON([]byte(tc)); err == nil {
			t.Errorf("case %d should fail validation: %s", i, tc)
		}
	}
}

func TestBuiltinsValid(t *testing.T) {
	list := Builtins()
	if len(list) == 0 {
		t.Fatal("expected builtin packs")
	}
	for _, p := range list {
		if _, err := Validate(p); err != nil {
			t.Errorf("builtin pack %q invalid: %v", p.Name, err)
		}
	}
}
