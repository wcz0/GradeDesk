package store

import (
	"path/filepath"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
)

func TestArchiveLearningReplacesBatchAndPersistsRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "classrooms.sqlite3")
	reg := NewClassRegister(path)
	t.Cleanup(func() { _ = reg.Close() })

	classID, err := reg.SaveName("四年级二班", "")
	if err != nil {
		t.Fatalf("SaveName failed: %v", err)
	}
	items, err := reg.List(true)
	if err != nil || len(items) != 1 {
		t.Fatalf("List failed: %+v err=%v", items, err)
	}
	students := []domain.Student{{ID: "s1", Number: "01", Name: "张三"}, {ID: "s2", Number: "02", Name: "李四"}}
	if err := reg.ReplaceStudents(items[0], students); err != nil {
		t.Fatalf("ReplaceStudents failed: %v", err)
	}

	projectID := "gradedesk-go:四年级英语"
	baseRows := []LearningRecord{
		{StudentID: "s1", QuestionID: "q1", Ordinal: 1, QuestionType: "选择", Prompt: "1+1", Expected: "2", Transcription: "2", Verdict: "correct", ErrorTag: ""},
		{StudentID: "s1", QuestionID: "q2", Ordinal: 2, QuestionType: "拼写", Prompt: "写单词", Expected: "book", Transcription: "buk", Verdict: "incorrect", ErrorTag: "拼写与形近疏漏"},
	}
	assignmentID, saved, err := reg.ArchiveLearning(LearningArchive{
		ClassID: classID, ProjectID: projectID, AssignmentName: "Unit 1", Date: "2026-12-21",
		TotalQuestions: 2, SourceSummary: "test", Rows: baseRows,
	})
	if err != nil || saved != 2 || assignmentID == "" {
		t.Fatalf("ArchiveLearning failed: id=%s saved=%d err=%v", assignmentID, saved, err)
	}

	records, err := reg.ListAssignmentRecords(projectID, classID)
	if err != nil || len(records) != 2 || records[0].StudentName != "张三" || records[1].Verdict != "incorrect" {
		t.Fatalf("ListAssignmentRecords unexpected: %+v err=%v", records, err)
	}

	// 同一批次重复归档应替换快照而非累积记录。
	baseRows[1].Verdict = "partial"
	_, saved, err = reg.ArchiveLearning(LearningArchive{
		ClassID: classID, ProjectID: projectID, AssignmentName: "Unit 1", Date: "2026-12-22",
		TotalQuestions: 2, SourceSummary: "test", Rows: baseRows,
	})
	if err != nil || saved != 2 {
		t.Fatalf("re-archive failed: saved=%d err=%v", saved, err)
	}
	records, err = reg.ListAssignmentRecords(projectID, classID)
	if err != nil || len(records) != 2 || records[1].Verdict != "partial" || records[0].Date != "2026-12-22" {
		t.Fatalf("expected replaced snapshot, got %+v err=%v", records, err)
	}

	// 名单外的学生被拒绝。
	if _, _, err := reg.ArchiveLearning(LearningArchive{
		ClassID: classID, ProjectID: projectID, AssignmentName: "Unit 1", Date: "2026-12-22",
		TotalQuestions: 1, Rows: []LearningRecord{{StudentID: "ghost", QuestionID: "q1", Verdict: "correct"}},
	}); err == nil {
		t.Fatal("expected unknown student rejected")
	}

	// 同一学生不能在同一作业的另一批次归档。
	if _, _, err := reg.ArchiveLearning(LearningArchive{
		ClassID: classID, ProjectID: projectID, AssignmentName: "Unit 1", Date: "2026-12-22",
		BatchID: "other", TotalQuestions: 1, Rows: []LearningRecord{{StudentID: "s1", QuestionID: "q1", Verdict: "correct"}},
	}); err == nil {
		t.Fatal("expected cross-batch duplicate student rejected")
	}

	if err := reg.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	reopened := NewClassRegister(path)
	t.Cleanup(func() { _ = reopened.Close() })
	persisted, err := reopened.ListAssignmentRecords(projectID, classID)
	if err != nil || len(persisted) != 2 || persisted[0].AssignmentName != "Unit 1" {
		t.Fatalf("expected persisted records after reopen, got %+v err=%v", persisted, err)
	}
}
