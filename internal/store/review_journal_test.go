package store

import (
	"math"
	"path/filepath"
	"testing"
)

func TestReviewJournalPersistenceAndStats(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "classrooms.sqlite3")
	reg := NewClassRegister(dbPath)
	t.Cleanup(func() { _ = reg.Close() })

	events := []ReviewJournalEvent{
		{ProjectID: "p1", PaperID: "s1", QuestionID: "q1", Action: "override", AIPrimaryVerdict: "correct", FinalVerdict: "correct", WasPending: true},
		{ProjectID: "p1", PaperID: "s1", QuestionID: "q2", Action: "override", AIPrimaryVerdict: "incorrect", AISecondaryVerdict: "correct", FinalVerdict: "correct", WasPending: true},
		{ProjectID: "p1", PaperID: "s1", QuestionID: "q2", Action: "undo"},
		{ProjectID: "p1", PaperID: "s1", QuestionID: "q2", Action: "restore"},
		{ProjectID: "p1", Action: "offset", OffsetXMM: 1.5, OffsetYMM: -0.5},
	}
	for _, ev := range events {
		if err := reg.RecordReviewEvent(ev); err != nil {
			t.Fatalf("RecordReviewEvent failed: %v", err)
		}
	}
	_ = reg.Close()

	reopened := NewClassRegister(dbPath)
	t.Cleanup(func() { _ = reopened.Close() })
	stats, err := reopened.GetReviewJournalStats(10)
	if err != nil {
		t.Fatalf("GetReviewJournalStats failed: %v", err)
	}
	if stats.TotalEvents != 5 || stats.OverrideCount != 2 || stats.UndoCount != 1 || stats.RestoreCount != 1 || stats.OffsetChangeCount != 1 {
		t.Fatalf("unexpected stats counts: %+v", stats)
	}
	if stats.PendingReviewedCount != 2 || stats.AIAgreedCount != 1 || stats.AIComparedCount != 2 || math.Abs(stats.AIAgreementRate-0.5) > 1e-6 {
		t.Fatalf("unexpected agreement stats: %+v", stats)
	}
	if len(stats.Recent) != 5 || stats.Recent[0].Action != "offset" || stats.Recent[0].OffsetXMM != 1.5 {
		t.Fatalf("unexpected recent order: %+v", stats.Recent)
	}
}
