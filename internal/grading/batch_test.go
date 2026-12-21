package grading

import (
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func page(name string, blank bool) PaperPageState {
	return PaperPageState{Name: name, Blank: blank, Path: "/tmp/" + name + ".jpg"}
}

func TestSplitPapersDuplexAndBlankExclusion(t *testing.T) {
	seq := 0
	newID := func() string {
		seq++
		return "paper-" + string(rune('0'+seq))
	}
	pages := []PaperPageState{
		page("a-front", false), page("a-back", false),
		page("blank-front", true), page("blank-back", true),
		page("c-front", false),
	}
	duplex := SplitPapers(pages, true, newID)
	if len(duplex) != 3 {
		t.Fatalf("expected 3 duplex papers, got %d", len(duplex))
	}
	if duplex[0].ID != "paper-1" || duplex[0].Label != "a-front" || len(duplex[0].Pages) != 2 || duplex[0].Excluded || duplex[0].Status != PaperPending {
		t.Fatalf("unexpected first duplex paper: %+v", duplex[0])
	}
	if duplex[0].Pages[1].Name != "a-back" {
		t.Fatalf("expected back page paired, got %+v", duplex[0].Pages)
	}
	if !duplex[1].Excluded || duplex[1].ExcludeReason != "blank" || len(duplex[1].Pages) != 2 {
		t.Fatalf("expected fully blank paper auto excluded, got %+v", duplex[1])
	}
	if len(duplex[2].Pages) != 1 || duplex[2].Excluded || duplex[2].Pages[0].Name != "c-front" {
		t.Fatalf("expected trailing single page paper, got %+v", duplex[2])
	}

	single := SplitPapers(pages[:3], false, newID)
	if len(single) != 3 || len(single[0].Pages) != 1 || single[0].Excluded || !single[2].Excluded || single[2].ExcludeReason != "blank" {
		t.Fatalf("unexpected single-sided split: %+v", single)
	}
	if empty := SplitPapers(nil, true, newID); len(empty) != 0 {
		t.Fatalf("expected empty split for no pages, got %d", len(empty))
	}
}

func TestGradingModesResolveProfile(t *testing.T) {
	if mode, err := NormalizeGradingMode(""); err != nil || mode != ModeFast {
		t.Fatalf("empty mode should default to fast, got %q err=%v", mode, err)
	}
	if _, err := NormalizeGradingMode("turbo"); err == nil {
		t.Fatal("invalid mode should be rejected")
	}
	fast := ResolveModeProfile(ModeFast, 1)
	if fast.Mode != ModeFast || fast.MaxWorkers < 2 || fast.EnableDual || fast.GroupSize != 10 {
		t.Fatalf("unexpected fast profile: %+v", fast)
	}
	accurate := ResolveModeProfile(ModeAccurate, 6)
	if accurate.GroupSize != 4 || accurate.MaxWorkers != 6 || !accurate.EnableDual {
		t.Fatalf("unexpected accurate profile: %+v", accurate)
	}
	economy := ResolveModeProfile(ModeEconomy, 6)
	if economy.GroupSize != 12 || economy.MaxWorkers != 1 || economy.EnableDual {
		t.Fatalf("unexpected economy profile: %+v", economy)
	}
	capped := ResolveModeProfile(ModeAccurate, 99)
	if capped.MaxWorkers != 8 {
		t.Fatalf("parallel workers should be capped at 8, got %d", capped.MaxWorkers)
	}
}

func TestSortPapersByStudentOrder(t *testing.T) {
	students := []domain.Student{
		{ID: "s1", Name: "张三"},
		{ID: "s2", Name: "李四"},
		{ID: "s3", Name: "王五"},
	}
	papers := []PaperState{
		{ID: "p-s3", StudentID: "s3", Label: "p3"},
		{ID: "p-none", MatchStatus: "none", Label: "p-none"},
		{ID: "p-s1", StudentID: "s1", Label: "p1"},
		{ID: "p-amb", MatchStatus: "ambiguous", Label: "p-amb"},
		{ID: "p-s2", StudentID: "s2", Label: "p2"},
	}
	sorted := SortPapersByStudent(papers, students)
	want := []string{"p-s1", "p-s2", "p-s3", "p-none", "p-amb"}
	for i, id := range want {
		if sorted[i].ID != id {
			t.Fatalf("index %d: got %s want %s (full=%+v)", i, sorted[i].ID, id, sorted)
		}
	}
	// 不修改调用者传入切片顺序。
	if papers[0].ID != "p-s3" {
		t.Fatalf("SortPapersByStudent mutated input: %+v", papers)
	}
}
