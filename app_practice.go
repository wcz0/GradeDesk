package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wcz0/gradedesk/internal/pdf"
)

func (a *App) buildStudentErrorBookData(classID, studentID string) (pdf.ErrorBookData, error) {
	classes, err := a.classrooms.List(true)
	if err != nil {
		return pdf.ErrorBookData{}, err
	}
	className, studentName := "", ""
	for _, c := range classes {
		if c.ID != classID {
			continue
		}
		className = c.Name
		for _, s := range c.Students {
			if s.ID == studentID {
				studentName = s.Name
				break
			}
		}
		break
	}
	if className == "" {
		return pdf.ErrorBookData{}, errors.New("未找到对应班级。")
	}
	records, err := a.classrooms.ListStudentWrongRecords(classID, studentID)
	if err != nil {
		return pdf.ErrorBookData{}, err
	}
	if len(records) == 0 {
		return pdf.ErrorBookData{}, errors.New("该学生暂无已归档的错题记录。")
	}
	if studentName == "" {
		studentName = records[0].StudentName
	}
	ws := a.state.LoadWorkspace()
	items := make([]pdf.PracticeItem, 0, len(records))
	for _, rec := range records {
		items = append(items, pdf.PracticeItem{
			AssignmentName: rec.AssignmentName,
			Date:           rec.Date,
			Ordinal:        rec.Ordinal,
			QuestionType:   rec.QuestionType,
			Prompt:         rec.Prompt,
			Expected:       rec.Expected,
			StudentAnswer:  rec.Transcription,
			Verdict:        rec.Verdict,
			ErrorTag:       rec.ErrorTag,
		})
	}
	return pdf.ErrorBookData{
		ClassName:   className,
		StudentName: studentName,
		GeneratedAt: time.Now().Format("2006-01-02"),
		Paper:       ws.Paper,
		Items:       items,
	}, nil
}

// ExportStudentErrorBookPDF 导出指定学生的个人错题本 PDF（FlateDecode 压缩，含薄弱知识点统计）。
func (a *App) ExportStudentErrorBookPDF(classID, studentID, filename string) (string, error) {
	data, err := a.buildStudentErrorBookData(classID, studentID)
	if err != nil {
		return "", err
	}
	raw, err := pdf.WriteErrorBookPDF(data)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(filename) == "" {
		filename = fmt.Sprintf("error-book-%s.pdf", studentID)
	}
	return writePrintPDF(a.dataDir, "prints", filename, "error-book.pdf", raw)
}

// ExportStudentPracticePDF 导出指定学生的针对性回炉练习卷 PDF（可选末页附参考答案）。
func (a *App) ExportStudentPracticePDF(classID, studentID string, includeAnswers bool, filename string) (string, error) {
	data, err := a.buildStudentErrorBookData(classID, studentID)
	if err != nil {
		return "", err
	}
	raw, err := pdf.WritePracticeSheetPDF(data, includeAnswers)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(filename) == "" {
		filename = fmt.Sprintf("practice-%s.pdf", studentID)
	}
	return writePrintPDF(a.dataDir, "prints", filename, "practice.pdf", raw)
}
