package store

import (
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func TestTemplateStoreCRUD(t *testing.T) {
	s := NewTemplateStore(t.TempDir())
	saved, err := s.Save(PaperTemplate{
		Name:        "五年级英语周测模板",
		SubjectName: "英语",
		Paper:       domain.PaperSize{WidthMM: 210, HeightMM: 297},
		Questions:   []domain.Question{{ID: "q1", Ordinal: 1, Page: 1, Type: "choice", Answer: "A"}},
	})
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	got, ok := s.Get(saved.ID)
	if !ok || got.Name != "五年级英语周测模板" || len(got.Questions) != 1 {
		t.Fatalf("unexpected template: ok=%v got=%+v", ok, got)
	}
	// 同名保存应原地覆盖更新而非重复新增。
	saved.Questions = append(saved.Questions, domain.Question{ID: "q2", Ordinal: 2, Page: 1, Type: "tf", Answer: "T"})
	updated, err := s.Save(PaperTemplate{Name: saved.Name, Paper: saved.Paper, Questions: saved.Questions})
	if err != nil || updated.ID != saved.ID || len(s.List()) != 1 || len(updated.Questions) != 2 {
		t.Fatalf("expected upsert same template, got %+v list=%d err=%v", updated, len(s.List()), err)
	}
	if ok, err := s.Delete(saved.ID); err != nil || !ok || len(s.List()) != 0 {
		t.Fatalf("Delete failed: ok=%v err=%v", ok, err)
	}
}
