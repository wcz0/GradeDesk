package classroom

import (
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/wcz0/gradedesk/internal/domain"
)

// 名单导入允许识别的表头（已做 NFKC 归一化、去空白并转小写）。
var rosterNameHeaders = map[string]bool{
	"姓名": true, "学生姓名": true, "名字": true, "name": true, "studentname": true,
}

var rosterNumberHeaders = map[string]bool{
	"学号": true, "学生学号": true, "学生编号": true, "编号": true, "序号": true, "座号": true,
	"studentid": true, "number": true,
}

// RosterSheet 描述从 Excel/CSV 中读出的单个可见工作表（CSV 仅一个工作表，名为文件名去扩展名）。
type RosterSheet struct {
	Name string
	Rows [][]string
}

// RosterParseSummary 汇总一次名单解析结果：学生（仅姓名与学号）、自动去重人数与姓名列标签。
type RosterParseSummary struct {
	Students          []domain.Student `json:"students"`
	DuplicatesRemoved int              `json:"duplicates_removed"`
	SourceColumns     []string         `json:"source_columns"`
}

// RosterConflict 描述导入学号与现有学生姓名不一致（继续导入可能导致历史成绩归档错配）。
type RosterConflict struct {
	Number       string `json:"number"`
	PreviousName string `json:"previous_name"`
	IncomingName string `json:"incoming_name"`
}

// NormalizeStudentName 归一化姓名（NFKC、去空白、忽略大小写），用于去重与重名判定。
func NormalizeStudentName(value string) string {
	normalized := norm.NFKC.String(value)
	return strings.ToLower(strings.Join(strings.Fields(normalized), ""))
}

func normalizeNumberKey(value string) string {
	return strings.ToLower(strings.TrimSpace(norm.NFKC.String(value)))
}

func cleanHeader(value string) string {
	normalized := norm.NFKC.String(cellText(value))
	return strings.ToLower(strings.Join(strings.Fields(normalized), ""))
}

func cellText(value string) string {
	// 兼容 Excel 数字经格式化后可能带出的全角/普通空格。
	return strings.TrimSpace(value)
}

// DeduplicateStudents 合并同名且学号相同或一方缺失的学生，保留学号不同的同名同学；
// 返回去重后的名单与被移除的重复项数量。
func DeduplicateStudents(students []domain.Student) ([]domain.Student, int) {
	result := make([]domain.Student, 0, len(students))
	positions := map[string][]int{}
	removed := 0
	for _, source := range students {
		student := source
		student.Number = strings.TrimSpace(source.Number)
		student.Name = strings.TrimSpace(source.Name)
		key := NormalizeStudentName(student.Name)
		if key == "" {
			continue
		}
		matches := positions[key]
		duplicate := -1
		studentNumberKey := normalizeNumberKey(student.Number)
		for _, idx := range matches {
			existing := result[idx]
			if existing.Number == "" || student.Number == "" || normalizeNumberKey(existing.Number) == studentNumberKey {
				duplicate = idx
				break
			}
		}
		if duplicate < 0 {
			positions[key] = append(matches, len(result))
			result = append(result, student)
			continue
		}
		if result[duplicate].Number == "" && student.Number != "" {
			result[duplicate].Number = student.Number
			if result[duplicate].ID == "" && student.ID != "" {
				result[duplicate].ID = student.ID
			}
		}
		removed++
	}
	return result, removed
}

// ValidateUniqueStudentNumbers 校验名单内学号（NFKC 归一化后）不重复。
func ValidateUniqueStudentNumbers(students []domain.Student) error {
	seen := map[string]bool{}
	for _, student := range students {
		number := strings.TrimSpace(student.Number)
		if number == "" {
			continue
		}
		key := normalizeNumberKey(number)
		if seen[key] {
			return fmt.Errorf("学号重复：%s", number)
		}
		seen[key] = true
	}
	return nil
}

// RosterNumberConflicts 找出导入学号在现有名单中已属于其他姓名的记录。
func RosterNumberConflicts(previous []domain.Student, incoming []domain.Student) []RosterConflict {
	byNumber := map[string]string{}
	for _, student := range previous {
		if number := strings.TrimSpace(student.Number); number != "" {
			byNumber[normalizeNumberKey(number)] = student.Name
		}
	}
	conflicts := make([]RosterConflict, 0)
	for _, student := range incoming {
		number := strings.TrimSpace(student.Number)
		if number == "" {
			continue
		}
		if oldName, ok := byNumber[normalizeNumberKey(number)]; ok && oldName != student.Name {
			conflicts = append(conflicts, RosterConflict{
				Number:       number,
				PreviousName: oldName,
				IncomingName: student.Name,
			})
		}
	}
	return conflicts
}

// ReconcileStudents 合并新旧名单：按学号保留原学生 ID，唯一无学号学生按姓名保留 ID，其余生成新 ID。
func ReconcileStudents(previous []domain.Student, incoming []domain.Student) []domain.Student {
	numbered := map[string]string{}
	previousByName := map[string][]domain.Student{}
	incomingByName := map[string][]domain.Student{}
	for _, student := range previous {
		if number := strings.TrimSpace(student.Number); number != "" {
			numbered[normalizeNumberKey(number)] = student.ID
		}
		previousByName[student.Name] = append(previousByName[student.Name], student)
	}
	for _, student := range incoming {
		incomingByName[student.Name] = append(incomingByName[student.Name], student)
	}
	result := make([]domain.Student, 0, len(incoming))
	for _, student := range incoming {
		name := strings.TrimSpace(student.Name)
		number := strings.TrimSpace(student.Number)
		sid := ""
		if number != "" {
			sid = numbered[normalizeNumberKey(number)]
		}
		if number == "" {
			prior := previousByName[name]
			if len(prior) == 1 && strings.TrimSpace(prior[0].Number) == "" && len(incomingByName[name]) == 1 {
				sid = prior[0].ID
			}
		}
		if sid == "" {
			sid = strings.ReplaceAll(uuid.NewString(), "-", "")
		}
		result = append(result, domain.Student{ID: sid, Number: number, Name: name})
	}
	return result
}

// OrderedRosterStudents 按学号排序已编号学生，并把暂无学号的学生排在后面（保留可见）。
func OrderedRosterStudents(students []domain.Student) []domain.Student {
	numbered := make([]domain.Student, 0, len(students))
	unnumbered := make([]domain.Student, 0)
	for _, student := range students {
		if strings.TrimSpace(student.Number) != "" {
			numbered = append(numbered, student)
		} else {
			unnumbered = append(unnumbered, student)
		}
	}
	sort.SliceStable(numbered, func(i, j int) bool {
		a, b := numbered[i], numbered[j]
		if c := compareNumberKeys(normalizeNumberKey(a.Number), normalizeNumberKey(b.Number)); c != 0 {
			return c < 0
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	sort.SliceStable(unnumbered, func(i, j int) bool {
		a, b := unnumbered[i], unnumbered[j]
		an, bn := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if an != bn {
			return an < bn
		}
		return a.ID < b.ID
	})
	return append(numbered, unnumbered...)
}

// splitNumberSegments 与上游 re.split(r'(\d+)', key) 对齐：偶数段为文本、奇数段为数字。
func splitNumberSegments(value string) []string {
	segs := make([]string, 0, 5)
	start := 0
	for i := 0; i < len(value); {
		r, size := utf8.DecodeRuneInString(value[i:])
		if !unicode.IsDigit(r) {
			i += size
			continue
		}
		segs = append(segs, value[start:i])
		j := i
		for j < len(value) {
			r2, sz2 := utf8.DecodeRuneInString(value[j:])
			if !unicode.IsDigit(r2) {
				break
			}
			j += sz2
		}
		segs = append(segs, value[i:j])
		start = j
		i = j
	}
	segs = append(segs, value[start:])
	return segs
}

func compareDecimalStrings(a, b string) int {
	trim := func(s string) string {
		s = strings.TrimLeft(s, "0")
		if s == "" {
			return "0"
		}
		return s
	}
	ta, tb := trim(a), trim(b)
	if len(ta) != len(tb) {
		if len(ta) < len(tb) {
			return -1
		}
		return 1
	}
	return strings.Compare(ta, tb)
}

func compareNumberKeys(a, b string) int {
	segsA, segsB := splitNumberSegments(a), splitNumberSegments(b)
	for i := 0; i < len(segsA) && i < len(segsB); i++ {
		if i%2 == 1 {
			if c := compareDecimalStrings(segsA[i], segsB[i]); c != 0 {
				return c
			}
			continue
		}
		if c := strings.Compare(segsA[i], segsB[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(segsA) < len(segsB):
		return -1
	case len(segsA) > len(segsB):
		return 1
	}
	return 0
}

// excelColumnName 将 0 起始的列号转换为 Excel 列标签（A、B、…、AA）。
func excelColumnName(index int) string {
	label := ""
	index++
	for index > 0 {
		index--
		label = string(rune('A'+index%26)) + label
		index /= 26
	}
	return label
}

func locateRosterHeader(rows [][]string) (int, []int, []int, bool) {
	limit := len(rows)
	if limit > 20 {
		limit = 20
	}
	for index := 0; index < limit; index++ {
		labels := make([]string, len(rows[index]))
		for i, value := range rows[index] {
			labels[i] = cleanHeader(value)
		}
		var nameCols, numberCols []int
		for i, label := range labels {
			if rosterNameHeaders[label] {
				nameCols = append(nameCols, i)
			}
			if rosterNumberHeaders[label] {
				numberCols = append(numberCols, i)
			}
		}
		if len(nameCols) > 0 {
			return index, nameCols, numberCols, true
		}
	}
	return -1, nil, nil, false
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// numberColumnsForNames 按表头顺序配对姓名列与学号列（兼容学号在姓名左侧、右侧与并排多组表头）。
func numberColumnsForNames(nameCols, numberCols []int) map[int]int {
	result := map[int]int{}
	if len(nameCols) == len(numberCols) {
		ordered := true
		for k := 0; k+1 < len(nameCols); k++ {
			maxA := nameCols[k]
			if numberCols[k] > maxA {
				maxA = numberCols[k]
			}
			minB := nameCols[k+1]
			if numberCols[k+1] < minB {
				minB = numberCols[k+1]
			}
			if maxA >= minB {
				ordered = false
				break
			}
		}
		if ordered {
			for k, nameCol := range nameCols {
				result[nameCol] = numberCols[k]
			}
			return result
		}
	}
	// 存在仅姓名或仅学号的列组：先取距离最近，再按「学号在姓名左侧」的惯例。
	for _, numberCol := range numberCols {
		best := -1
		bestDist := 0
		bestBefore := false
		for _, nameCol := range nameCols {
			dist := absInt(nameCol - numberCol)
			before := nameCol < numberCol
			if best < 0 || dist < bestDist || (dist == bestDist && !before && bestBefore) {
				best = nameCol
				bestDist = dist
				bestBefore = before
			}
		}
		if current, exists := result[best]; exists {
			if absInt(best-numberCol) < absInt(best-current) {
				result[best] = numberCol
			}
			continue
		}
		result[best] = numberCol
	}
	return result
}

// ParseRosterRows 解析名单表格（表头可在任意标题行之后），合并多个姓名列并去重、保留无学号学生。
func ParseRosterRows(rows [][]string) (RosterParseSummary, error) {
	headerIndex, nameCols, numberCols, ok := locateRosterHeader(rows)
	if !ok {
		return RosterParseSummary{}, errors.New("没有找到「姓名」列。请选正确的工作表或用导入模板。")
	}

	numberForName := numberColumnsForNames(nameCols, numberCols)

	type owner struct {
		nameKey string
		line    int
	}
	numberOwners := map[string]owner{}
	incoming := make([]domain.Student, 0)
	duplicatesRemoved := 0
	for _, nameCol := range nameCols {
		columnStudents := make([]domain.Student, 0)
		for r := headerIndex + 1; r < len(rows); r++ {
			line := r + 1
			row := rows[r]
			name := ""
			if nameCol < len(row) {
				name = cellText(row[nameCol])
			}
			number := ""
			if numberCol, ok := numberForName[nameCol]; ok && numberCol < len(row) {
				number = cellText(row[numberCol])
			}
			if name == "" && number == "" {
				continue
			}
			if name == "" {
				return RosterParseSummary{}, fmt.Errorf("第 %d 行有学号但缺少姓名。", line)
			}
			if strings.HasPrefix(name, "=") || strings.HasPrefix(number, "=") {
				return RosterParseSummary{}, fmt.Errorf("第 %d 行为公式。请把姓名和学号粘贴为值。", line)
			}
			if number != "" {
				numberKey := normalizeNumberKey(number)
				nameKey := NormalizeStudentName(name)
				if existing, exists := numberOwners[numberKey]; exists && existing.nameKey != nameKey {
					return RosterParseSummary{}, fmt.Errorf("学号重复：%s（第 %d 行与第 %d 行）", number, existing.line, line)
				}
				if _, exists := numberOwners[numberKey]; !exists {
					numberOwners[numberKey] = owner{nameKey: nameKey, line: line}
				}
			}
			columnStudents = append(columnStudents, domain.Student{Number: number, Name: name})
		}
		deduped, removedInColumn := DeduplicateStudents(columnStudents)
		duplicatesRemoved += removedInColumn
		incoming = append(incoming, deduped...)
	}

	students, removedAcrossColumns := DeduplicateStudents(incoming)
	duplicatesRemoved += removedAcrossColumns
	if len(students) == 0 {
		return RosterParseSummary{}, errors.New("没有找到学生。请填写姓名后重新导入。")
	}
	sourceColumns := make([]string, len(nameCols))
	for i, col := range nameCols {
		sourceColumns[i] = excelColumnName(col)
	}
	return RosterParseSummary{
		Students:          students,
		DuplicatesRemoved: duplicatesRemoved,
		SourceColumns:     sourceColumns,
	}, nil
}

func decodeRosterCSV(raw []byte) (string, error) {
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		raw = raw[3:]
	}
	if utf8.Valid(raw) {
		return string(raw), nil
	}
	decoded, _, err := transform.Bytes(simplifiedchinese.GB18030.NewDecoder(), raw)
	if err != nil || !utf8.Valid(decoded) {
		return "", errors.New("无法识别 CSV 编码。请另存为 CSV UTF-8。")
	}
	return string(decoded), nil
}

func readExcelRosterSheet(f *excelize.File, sheet string) ([][]string, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if len(rows[i]) > 64 {
			rows[i] = rows[i][:64]
		}
	}
	// 公式单元格不按值静默导入：把姓名/学号列上的公式还原为 "=..." 以便解析阶段拦截。
	if headerIndex, nameCols, numberCols, ok := locateRosterHeader(rows); ok {
		cols := make([]int, 0, len(nameCols)+len(numberCols))
		cols = append(cols, nameCols...)
		cols = append(cols, numberCols...)
		for r := headerIndex + 1; r < len(rows); r++ {
			for _, c := range cols {
				if c >= len(rows[r]) {
					continue
				}
				cell, err := excelize.CoordinatesToCellName(c+1, r+1)
				if err != nil {
					continue
				}
				formula, err := f.GetCellFormula(sheet, cell)
				if err == nil && strings.TrimSpace(formula) != "" {
					rows[r][c] = "=" + formula
				}
			}
		}
	}
	return rows, nil
}

// ReadRosterSheets 读取 Excel（仅可见工作表）或 CSV 名单文件，保留文本格式学号与零填充数字格式。
func ReadRosterSheets(path string) ([]RosterSheet, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".csv" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		text, err := decodeRosterCSV(raw)
		if err != nil {
			return nil, err
		}
		reader := csv.NewReader(strings.NewReader(text))
		reader.FieldsPerRecord = -1
		reader.LazyQuotes = true
		rows, err := reader.ReadAll()
		if err != nil {
			return nil, fmt.Errorf("读取 CSV 失败：%w", err)
		}
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		return []RosterSheet{{Name: name, Rows: rows}}, nil
	}

	f, err := excelize.OpenFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取 Excel 失败：%w", err)
	}
	defer f.Close()
	sheets := make([]RosterSheet, 0)
	for _, sheet := range f.GetSheetList() {
		visible, err := f.GetSheetVisible(sheet)
		if err != nil || !visible {
			continue
		}
		rows, err := readExcelRosterSheet(f, sheet)
		if err != nil {
			return nil, fmt.Errorf("读取工作表「%s」失败：%w", sheet, err)
		}
		sheets = append(sheets, RosterSheet{Name: sheet, Rows: rows})
	}
	return sheets, nil
}
