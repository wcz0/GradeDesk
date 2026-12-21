package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/wcz0/gradedesk/internal/classroom"
	"github.com/wcz0/gradedesk/internal/domain"
)

// RosterSheetPreview 描述单个工作表的导入预览：识别到的姓名列、人数、去重数量与学号冲突。
type RosterSheetPreview struct {
	Name              string                     `json:"name"`
	Count             int                        `json:"count"`
	Samples           []string                   `json:"samples"`
	SourceColumns     []string                   `json:"source_columns"`
	DuplicatesRemoved int                        `json:"duplicates_removed"`
	Conflicts         []classroom.RosterConflict `json:"conflicts"`
	Error             string                     `json:"error,omitempty"`
}

// RosterPreviewResponse 汇总一次名单文件的预览结果（Excel 可能包含多个工作表）。
type RosterPreviewResponse struct {
	ClassID   string               `json:"class_id"`
	ClassName string               `json:"class_name"`
	Sheets    []RosterSheetPreview `json:"sheets"`
}

// RosterImportResult 描述一次成功导入的结果（保留原学生 ID，返回排序后的最新花名册）。
type RosterImportResult struct {
	ID                string                     `json:"id"`
	Sheet             string                     `json:"sheet"`
	Sheets            []string                   `json:"sheets"`
	Count             int                        `json:"count"`
	DuplicatesRemoved int                        `json:"duplicates_removed"`
	SourceColumns     []string                   `json:"source_columns"`
	Conflicts         []classroom.RosterConflict `json:"conflicts"`
	Students          []domain.Student           `json:"students"`
}

// PickRosterFile 打开系统原生文件选择对话框，选择名单 Excel 或 CSV 文件。
func (a *App) PickRosterFile() (string, error) {
	ctx := a.appContext()
	if ctx == nil {
		return "", errors.New("窗口尚未就绪，暂时无法打开名单文件选择对话框。")
	}
	path, err := wailsruntime.OpenFileDialog(ctx, wailsruntime.OpenDialogOptions{
		Title: "选择名单 Excel 或 CSV",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Excel / CSV 名单 (*.xlsx;*.xlsm;*.csv)", Pattern: "*.xlsx;*.xlsm;*.csv"},
		},
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(path), nil
}

// editableClass 查找可导入名单的未归档班级。
func (a *App) editableClass(classID string) (domain.Classroom, bool, error) {
	items, err := a.classrooms.List(false)
	if err != nil {
		return domain.Classroom{}, false, err
	}
	for _, c := range items {
		if c.ID == classID {
			return c, true, nil
		}
	}
	return domain.Classroom{}, false, nil
}

// PreviewRosterImport 解析名单文件并返回各可见工作表的预览（不写库）。
func (a *App) PreviewRosterImport(classID, path string) (RosterPreviewResponse, error) {
	target := strings.TrimSpace(path)
	if target == "" {
		return RosterPreviewResponse{}, errors.New("未选择名单文件。")
	}
	if st, err := os.Stat(target); err != nil || st.IsDir() {
		return RosterPreviewResponse{}, fmt.Errorf("找不到名单文件：%s", target)
	}
	sheets, err := classroom.ReadRosterSheets(target)
	if err != nil {
		return RosterPreviewResponse{}, err
	}
	if len(sheets) == 0 {
		return RosterPreviewResponse{}, errors.New("文件中没有可读取的工作表。")
	}
	targetClass, found, err := a.editableClass(classID)
	if err != nil {
		return RosterPreviewResponse{}, err
	}
	if !found {
		return RosterPreviewResponse{}, errors.New("找不到可导入名单的班级（或该班级已归档）。")
	}

	summaries := make([]RosterSheetPreview, 0, len(sheets))
	for _, sheet := range sheets {
		parsed, parseErr := classroom.ParseRosterRows(sheet.Rows)
		if parseErr != nil {
			summaries = append(summaries, RosterSheetPreview{
				Name:          sheet.Name,
				Samples:       []string{},
				SourceColumns: []string{},
				Conflicts:     []classroom.RosterConflict{},
				Error:         parseErr.Error(),
			})
			continue
		}
		conflicts := classroom.RosterNumberConflicts(targetClass.Students, parsed.Students)
		samples := make([]string, 0, 3)
		for _, s := range parsed.Students {
			if len(samples) >= 3 {
				break
			}
			samples = append(samples, s.Name)
		}
		summaries = append(summaries, RosterSheetPreview{
			Name:              sheet.Name,
			Count:             len(parsed.Students),
			Samples:           samples,
			SourceColumns:     parsed.SourceColumns,
			DuplicatesRemoved: parsed.DuplicatesRemoved,
			Conflicts:         conflicts,
		})
	}
	return RosterPreviewResponse{ClassID: classID, ClassName: targetClass.Name, Sheets: summaries}, nil
}

// ImportRoster 将选定工作表的名单合并进班级花名册；存在学号归属冲突时需 allowConflicts 才允许覆盖。
func (a *App) ImportRoster(classID, path, sheetName string, allowConflicts bool) (RosterImportResult, error) {
	target := strings.TrimSpace(path)
	if target == "" {
		return RosterImportResult{}, errors.New("未选择名单文件。")
	}
	if st, err := os.Stat(target); err != nil || st.IsDir() {
		return RosterImportResult{}, fmt.Errorf("找不到名单文件：%s", target)
	}
	sheets, err := classroom.ReadRosterSheets(target)
	if err != nil {
		return RosterImportResult{}, err
	}
	if len(sheets) == 0 {
		return RosterImportResult{}, errors.New("文件中没有可读取的工作表。")
	}
	sheetNames := make([]string, len(sheets))
	for i, s := range sheets {
		sheetNames[i] = s.Name
	}
	chosenIndex := -1
	sheetName = strings.TrimSpace(sheetName)
	if sheetName != "" {
		for i, s := range sheets {
			if s.Name == sheetName {
				chosenIndex = i
				break
			}
		}
		if chosenIndex < 0 {
			return RosterImportResult{}, fmt.Errorf("找不到工作表「%s」，可选工作表：%s。", sheetName, strings.Join(sheetNames, ", "))
		}
	} else if len(sheets) == 1 {
		chosenIndex = 0
	} else {
		return RosterImportResult{}, fmt.Errorf("该文件包含多个工作表（%s），请先选择与本班对应的工作表后再导入。", strings.Join(sheetNames, ", "))
	}

	details, err := classroom.ParseRosterRows(sheets[chosenIndex].Rows)
	if err != nil {
		return RosterImportResult{}, err
	}
	targetClass, found, err := a.editableClass(classID)
	if err != nil {
		return RosterImportResult{}, err
	}
	if !found {
		return RosterImportResult{}, errors.New("找不到可导入名单的班级（或该班级已归档）。")
	}
	conflicts := classroom.RosterNumberConflicts(targetClass.Students, details.Students)
	if len(conflicts) > 0 && !allowConflicts {
		limit := len(conflicts)
		if limit > 4 {
			limit = 4
		}
		sample := make([]string, 0, limit)
		for _, c := range conflicts[:limit] {
			sample = append(sample, fmt.Sprintf("%s号（原：%s → 新：%s）", c.Number, c.PreviousName, c.IncomingName))
		}
		extra := ""
		if len(conflicts) > 4 {
			extra = fmt.Sprintf(" 等共 %d 处", len(conflicts))
		}
		return RosterImportResult{}, fmt.Errorf("工作表「%s」与「%s」现有学号存在冲突：%s%s。已阻止导入以防止成绩归档错配，请核对工作表与班级是否对应。",
			sheets[chosenIndex].Name, targetClass.Name, strings.Join(sample, "、"), extra)
	}

	merged := classroom.ReconcileStudents(targetClass.Students, details.Students)
	if err := a.classrooms.ReplaceStudents(targetClass, merged); err != nil {
		return RosterImportResult{}, err
	}
	return RosterImportResult{
		ID:                classID,
		Sheet:             sheets[chosenIndex].Name,
		Sheets:            sheetNames,
		Count:             len(merged),
		DuplicatesRemoved: details.DuplicatesRemoved,
		SourceColumns:     details.SourceColumns,
		Conflicts:         conflicts,
		Students:          classroom.OrderedRosterStudents(merged),
	}, nil
}
