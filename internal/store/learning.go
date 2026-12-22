package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wcz0/gradedesk/internal/domain"
)

// LearningArchive 描述一次写入班级学情库的作业归档批次。
type LearningArchive struct {
	ClassID        string
	ProjectID      string
	AssignmentName string
	Date           string
	BatchID        string
	TotalQuestions int
	SourceSummary  string
	Rows           []LearningRecord
}

// LearningRecord 描述归档到 student_records 表单道题的做题记录。
type LearningRecord struct {
	AssignmentID   string `json:"assignment_id"`
	AssignmentName string `json:"assignment_name,omitempty"`
	ClassID        string `json:"class_id,omitempty"`
	StudentID      string `json:"student_id"`
	StudentName    string `json:"student_name"`
	BatchID        string `json:"batch_id"`
	QuestionID     string `json:"question_id"`
	Ordinal        int    `json:"ordinal"`
	QuestionType   string `json:"question_type"`
	Prompt         string `json:"prompt"`
	Expected       string `json:"expected"`
	Transcription  string `json:"transcription"`
	IsBlank        bool   `json:"is_blank"`
	Verdict        string `json:"verdict"`
	ErrorTag       string `json:"error_tag"`
	Reviewed       bool   `json:"reviewed"`
	ManualTag      bool   `json:"manual_tag"`
	Date           string `json:"date,omitempty"`
}

// assignmentIDFor 返回与上游一致的“项目 + 班级”稳定作业 ID。
func assignmentIDFor(projectID, classID string) string {
	sum := sha256.Sum256([]byte(projectID + ":" + classID))
	return hex.EncodeToString(sum[:])
}

// ArchiveLearning 将以“项目 + 班级”为键的已核对题目记录写入班级学情库。
// 同一作业重复归档时替换本批次快照，并保留当前班级名单内的学生校验。
func (r *ClassRegister) ArchiveLearning(input LearningArchive) (string, int, error) {
	classID := strings.TrimSpace(input.ClassID)
	if classID == "" {
		return "", 0, errors.New("请选择要归档的班级。")
	}
	projectID := strings.TrimSpace(input.ProjectID)
	if projectID == "" {
		return "", 0, errors.New("缺少作业项目标识，无法归档。")
	}
	name := strings.TrimSpace(input.AssignmentName)
	if name == "" {
		return "", 0, errors.New("请输入作业名称。")
	}
	day := strings.TrimSpace(input.Date)
	if day == "" {
		day = time.Now().Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return "", 0, errors.New("请按 年-月-日 输入有效日期。")
	}
	batchID := strings.TrimSpace(input.BatchID)
	if batchID == "" {
		batchID = "local"
	}
	rows := input.Rows
	if len(rows) == 0 {
		return "", 0, errors.New("没有可归档的已核对批改记录。")
	}

	db, err := r.dbHandle()
	if err != nil {
		return "", 0, err
	}

	tx, err := db.Begin()
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var rawStudents string
	if err := tx.QueryRow("SELECT students FROM classes WHERE id=?", classID).Scan(&rawStudents); err != nil {
		return "", 0, errors.New("未找到对应班级，请先创建班级。")
	}
	roster := []domain.Student{}
	if rawStudents != "" {
		if err := json.Unmarshal([]byte(rawStudents), &roster); err != nil {
			return "", 0, fmt.Errorf("解析班级名单失败: %w", err)
		}
	}
	rosterByID := make(map[string]domain.Student, len(roster))
	for _, s := range roster {
		rosterByID[s.ID] = s
	}
	for _, row := range rows {
		if _, ok := rosterByID[strings.TrimSpace(row.StudentID)]; !ok {
			return "", 0, errors.New("有学生已不在当前名单，请核对配对后再归档。")
		}
	}

	assignmentID := assignmentIDFor(projectID, classID)

	// 同一学生不能在相同作业的另一个批次里重复归档。
	conflictRows, err := tx.Query("SELECT DISTINCT student_id FROM student_records WHERE assignment_id=? AND batch_id<>?", assignmentID, batchID)
	if err != nil {
		return "", 0, err
	}
	elsewhere := map[string]bool{}
	for conflictRows.Next() {
		var sid string
		if err := conflictRows.Scan(&sid); err != nil {
			conflictRows.Close()
			return "", 0, err
		}
		elsewhere[sid] = true
	}
	if err := conflictRows.Err(); err != nil {
		conflictRows.Close()
		return "", 0, err
	}
	conflictRows.Close()
	for _, row := range rows {
		if elsewhere[strings.TrimSpace(row.StudentID)] {
			return "", 0, errors.New("有学生已在同一作业的另一批次归档，请先核对并更新原批次配对。")
		}
	}

	if _, err := tx.Exec(
		`INSERT INTO assignments(assignment_id, class_id, project_id, name, date, total_questions, source_summary)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(assignment_id) DO UPDATE SET name=excluded.name, date=excluded.date,
		   total_questions=excluded.total_questions, source_summary=excluded.source_summary`,
		assignmentID, classID, projectID, name, day, input.TotalQuestions, strings.TrimSpace(input.SourceSummary),
	); err != nil {
		return "", 0, err
	}
	if _, err := tx.Exec("DELETE FROM student_records WHERE assignment_id=? AND batch_id=?", assignmentID, batchID); err != nil {
		return "", 0, err
	}

	stmt, err := tx.Prepare(`INSERT INTO student_records(
		assignment_id, student_id, student_name, batch_id, question_id, ordinal,
		question_type, prompt, expected, transcription, is_blank, verdict,
		error_tag, reviewed, manual_tag
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 0)`)
	if err != nil {
		return "", 0, err
	}
	defer stmt.Close()

	for _, row := range rows {
		student := rosterByID[strings.TrimSpace(row.StudentID)]
		blank := 0
		if row.IsBlank {
			blank = 1
		}
		if _, err := stmt.Exec(
			assignmentID, student.ID, student.Name, batchID,
			strings.TrimSpace(row.QuestionID), row.Ordinal,
			strings.TrimSpace(row.QuestionType), row.Prompt, row.Expected,
			row.Transcription, blank, strings.TrimSpace(row.Verdict),
			strings.TrimSpace(row.ErrorTag),
		); err != nil {
			return "", 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", 0, err
	}
	return assignmentID, len(rows), nil
}

// ListAssignmentRecords 返回指定班级与项目（作业）已归档的做题记录，按日期、姓名与题号排序。
func (r *ClassRegister) ListAssignmentRecords(projectID, classID string) ([]LearningRecord, error) {
	projectID = strings.TrimSpace(projectID)
	classID = strings.TrimSpace(classID)
	if projectID == "" || classID == "" {
		return []LearningRecord{}, nil
	}
	db, err := r.dbHandle()
	if err != nil {
		return nil, err
	}
	assignmentID := assignmentIDFor(projectID, classID)
	rows, err := db.Query(`SELECT r.assignment_id, a.name, a.class_id, r.student_id, r.student_name,
		r.batch_id, r.question_id, r.ordinal, r.question_type, r.prompt, r.expected,
		r.transcription, r.is_blank, r.verdict, r.error_tag, r.reviewed, r.manual_tag, a.date
		FROM student_records r JOIN assignments a ON a.assignment_id=r.assignment_id
		WHERE r.assignment_id=? ORDER BY a.date, a.name, r.student_name, r.ordinal`, assignmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []LearningRecord{}
	for rows.Next() {
		var rec LearningRecord
		var blank, reviewed, manual int
		if err := rows.Scan(
			&rec.AssignmentID, &rec.AssignmentName, &rec.ClassID, &rec.StudentID, &rec.StudentName,
			&rec.BatchID, &rec.QuestionID, &rec.Ordinal, &rec.QuestionType, &rec.Prompt, &rec.Expected,
			&rec.Transcription, &blank, &rec.Verdict, &rec.ErrorTag, &reviewed, &manual, &rec.Date,
		); err != nil {
			return nil, err
		}
		rec.IsBlank = blank != 0
		rec.Reviewed = reviewed != 0
		rec.ManualTag = manual != 0
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ListStudentWrongRecords 查询指定班级某名学生的全部历史错题/半对/未作答记录（供个人错题本与回炉练习卷导出）。
func (r *ClassRegister) ListStudentWrongRecords(classID, studentID string) ([]LearningRecord, error) {
	classID = strings.TrimSpace(classID)
	studentID = strings.TrimSpace(studentID)
	if classID == "" || studentID == "" {
		return nil, errors.New("缺少班级 ID 或学生 ID。")
	}
	db, err := r.dbHandle()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`
		SELECT r.assignment_id, a.name, a.class_id, r.student_id, r.student_name, r.batch_id,
		       r.question_id, r.ordinal, r.question_type, r.prompt, r.expected, r.transcription,
		       r.is_blank, r.verdict, r.error_tag, r.reviewed, r.manual_tag, a.date
		FROM student_records r
		JOIN assignments a ON a.assignment_id = r.assignment_id
		WHERE a.class_id = ? AND r.student_id = ? AND r.verdict IN ('incorrect', 'partial', 'blank')
		ORDER BY a.date DESC, r.ordinal ASC`,
		classID, studentID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LearningRecord{}
	for rows.Next() {
		var rec LearningRecord
		var isBlank, reviewed, manualTag int
		if err := rows.Scan(
			&rec.AssignmentID, &rec.AssignmentName, &rec.ClassID, &rec.StudentID, &rec.StudentName, &rec.BatchID,
			&rec.QuestionID, &rec.Ordinal, &rec.QuestionType, &rec.Prompt, &rec.Expected, &rec.Transcription,
			&isBlank, &rec.Verdict, &rec.ErrorTag, &reviewed, &manualTag, &rec.Date,
		); err != nil {
			return nil, err
		}
		rec.IsBlank = isBlank != 0
		rec.Reviewed = reviewed != 0
		rec.ManualTag = manualTag != 0
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
