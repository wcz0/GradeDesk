package main

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/wcz0/gradedesk/internal/classroom"
	"github.com/wcz0/gradedesk/internal/domain"
)

// ── 班级与名单 ──

// ListClasses 返回本地 SQLite 中的班级列表，并按学号排序（暂无学号的学生保留在末尾）。
func (a *App) ListClasses(includeArchived bool) ([]domain.Classroom, error) {
	items, err := a.classrooms.List(includeArchived)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].Students = classroom.OrderedRosterStudents(items[i].Students)
	}
	return items, nil
}

// CreateClass 创建新班级并返回班级 ID。
func (a *App) CreateClass(name string) (string, error) {
	return a.classrooms.SaveName(name, "")
}

// SetClassArchived 归档或恢复班级。
func (a *App) SetClassArchived(classID string, archived bool) error {
	return a.classrooms.SetArchived(classID, archived)
}

// SaveClassStudents 归一化并去重学生名单后使用乐观锁写回；学号不同的同名同学分别保留，无学号学生不会被丢弃。
func (a *App) SaveClassStudents(classID string, students []domain.Student) error {
	items, err := a.classrooms.List(true)
	if err != nil {
		return err
	}
	normalized := make([]domain.Student, 0, len(students))
	for _, s := range students {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			continue
		}
		id := strings.TrimSpace(s.ID)
		if id == "" {
			id = strings.ReplaceAll(uuid.NewString(), "-", "")
		}
		normalized = append(normalized, domain.Student{
			ID:     id,
			Name:   name,
			Number: strings.TrimSpace(s.Number),
			Note:   s.Note,
		})
	}
	normalized, _ = classroom.DeduplicateStudents(normalized)
	if err := classroom.ValidateUniqueStudentNumbers(normalized); err != nil {
		return err
	}
	for _, c := range items {
		if c.ID == classID {
			return a.classrooms.ReplaceStudents(c, normalized)
		}
	}
	return errors.New("未找到对应班级。")
}

// MatchRosterHeader 根据卷头识别文本匹配班级名单中的学生候选。
func (a *App) MatchRosterHeader(classID, headerText string) (classroom.MatchResult, error) {
	items, err := a.classrooms.List(true)
	if err != nil {
		return classroom.MatchResult{}, err
	}
	for _, c := range items {
		if c.ID == classID {
			return classroom.MatchRoster(c.Students, headerText), nil
		}
	}
	return classroom.MatchResult{Status: classroom.MatchNone, Reason: "未找到对应班级"}, nil
}

// ExportGradesCSV 导出指定班级名单的成绩模板 CSV（UTF-8 BOM，兼容 Windows Excel）。
func (a *App) ExportGradesCSV(classID, filename string) (string, error) {
	items, err := a.classrooms.List(true)
	if err != nil {
		return "", err
	}
	var targetClass *domain.Classroom
	for i := range items {
		if items[i].ID == classID {
			targetClass = &items[i]
			break
		}
	}
	if targetClass == nil {
		return "", errors.New("未找到对应班级。")
	}
	rows := make([]classroom.GradeRow, len(targetClass.Students))
	for i, s := range targetClass.Students {
		rows[i] = classroom.GradeRow{Number: s.Number, Name: s.Name}
	}
	data, err := classroom.ExportGradesCSV(rows)
	if err != nil {
		return "", err
	}
	if filename == "" {
		filename = "grades-export.csv"
	}
	outPath := filepath.Join(a.dataDir, "exports", filepath.Base(filename))
	if err := classroom.WriteCSVFile(outPath, data); err != nil {
		return "", err
	}
	return outPath, nil
}
