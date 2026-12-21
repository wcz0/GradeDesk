package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/grading"
	"github.com/wcz0/gradedesk/internal/pdf"
	"github.com/wcz0/gradedesk/internal/printcal"
	"github.com/wcz0/gradedesk/internal/store"
)

// ── 第 5 步：打印、导出与讲评（Step5PrintView 后端绑定） ──

// PrintPageInfo 描述一张可选印原纸页的可打印状态。
type PrintPageInfo struct {
	SheetNo    int    `json:"sheet_no"`
	Label      string `json:"label"`
	Side       string `json:"side"` // front | back
	HasImage   bool   `json:"has_image"`
	Questions  int    `json:"questions"`
	Graded     int    `json:"graded"`
	SourceName string `json:"source_name,omitempty"`
}

// PrintQuestionStat 描述讲评卷与打印页中单道题的判分与正确率。
type PrintQuestionStat struct {
	QuestionID    string  `json:"question_id"`
	Ordinal       int     `json:"ordinal"`
	Page          int     `json:"page"`
	Type          string  `json:"type"`
	Prompt        string  `json:"prompt"`
	Answer        string  `json:"answer"`
	Verdict       string  `json:"verdict"`
	Transcription string  `json:"transcription"`
	Rate          float64 `json:"rate"`
	HasRate       bool    `json:"has_rate"`
}

// PrintStats 汇总当前工作区的打印与讲评统计。
type PrintStats struct {
	Total       int     `json:"total"`
	Graded      int     `json:"graded"`
	Correct     int     `json:"correct"`
	Partial     int     `json:"partial"`
	Incorrect   int     `json:"incorrect"`
	Blank       int     `json:"blank"`
	NeedsReview int     `json:"needs_review"`
	Accuracy    float64 `json:"accuracy"`
	HasAccuracy bool    `json:"has_accuracy"`
}

// PrintState 返回第 5 步打印视图所需的原纸页、题目与统计信息。
type PrintState struct {
	Title       string              `json:"title"`
	SubjectName string              `json:"subject_name"`
	Paper       domain.PaperSize    `json:"paper"`
	UpdatedAt   string              `json:"updated_at"`
	Pages       []PrintPageInfo     `json:"pages"`
	Questions   []PrintQuestionStat `json:"questions"`
	Stats       PrintStats          `json:"stats"`
}

// PrintOverlayRequest 描述按原纸编号导出套印 PDF 的请求。
// Mode: all（选中页单面输出）| front（仅正面）| back（仅背面）| duplex（正背交错双面）。
// DuplexMode: long（长边翻页）| short（短边翻页）；Reverse 仅反转正面页顺序。
type PrintOverlayRequest struct {
	Numbers    string `json:"numbers"`
	Mode       string `json:"mode"`
	DuplexMode string `json:"duplex_mode"`
	Reverse    bool   `json:"reverse"`
	Filename   string `json:"filename,omitempty"`
}

// PrintDigitalRequest 描述带原卷电子版 PDF 导出请求。
type PrintDigitalRequest struct {
	Numbers   string `json:"numbers"`
	Annotated bool   `json:"annotated"`
	Filename  string `json:"filename,omitempty"`
}

// PrintStatReportRequest 描述讲评卷 PDF 导出请求。
type PrintStatReportRequest struct {
	Answers  bool   `json:"answers"`
	Rates    bool   `json:"rates"`
	Summary  bool   `json:"summary"`
	Filename string `json:"filename,omitempty"`
}

// PrintScorecardRequest 描述班级成绩单 PDF 导出请求。
type PrintScorecardRequest struct {
	ClassID   string `json:"class_id"`
	StudentID string `json:"student_id,omitempty"`
	Title     string `json:"title,omitempty"`
	Date      string `json:"date,omitempty"`
	Filename  string `json:"filename,omitempty"`
}

// PrintExportResult 返回本次导出的文件路径、页数与原纸编号。
type PrintExportResult struct {
	Path       string `json:"path"`
	Kind       string `json:"kind"`
	Pages      int    `json:"pages"`
	Sheets     []int  `json:"sheets"`
	DuplexMode string `json:"duplex_mode,omitempty"`
}

// ArchiveLearningRequest 描述将当前工作区结果归档到班级学情库的请求。
type ArchiveLearningRequest struct {
	ClassID        string `json:"class_id"`
	StudentID      string `json:"student_id"`
	AssignmentName string `json:"assignment_name,omitempty"`
	Date           string `json:"date,omitempty"`
	BatchID        string `json:"batch_id,omitempty"`
}

// ArchiveLearningResult 返回学情归档结果摘要。
type ArchiveLearningResult struct {
	AssignmentID   string `json:"assignment_id"`
	ClassName      string `json:"class_name"`
	StudentName    string `json:"student_name"`
	AssignmentName string `json:"assignment_name"`
	Date           string `json:"date"`
	SavedRows      int    `json:"saved_rows"`
	PendingSkipped int    `json:"pending_skipped"`
}

type printPageSource struct {
	Number   int
	Sheet    store.SheetState
	HasSheet bool
}

// printAvailablePages 按第 1 步底图页顺序生成可选印原纸编号；无底图时回退为题目涉及的最大页码。
func printAvailablePages(ws store.WorkspaceState) []printPageSource {
	base := make([]store.SheetState, 0, len(ws.Sheets))
	for _, s := range ws.Sheets {
		if s.Kind == SheetKindBase {
			base = append(base, s)
		}
	}
	if len(base) == 0 {
		base = append(base, ws.Sheets...)
	}
	maxPage := 1
	for _, q := range ws.Questions {
		if q.Page > maxPage {
			maxPage = q.Page
		}
	}
	count := len(base)
	if maxPage > count {
		count = maxPage
	}
	if count == 0 {
		count = 1
	}
	pages := make([]printPageSource, 0, count)
	for i := 0; i < count; i++ {
		p := printPageSource{Number: i + 1}
		if i < len(base) {
			p.Sheet = base[i]
			p.HasSheet = true
		}
		pages = append(pages, p)
	}
	return pages
}

func findPrintPage(pages []printPageSource, sheetNo int) (printPageSource, bool) {
	for _, p := range pages {
		if p.Number == sheetNo {
			return p, true
		}
	}
	return printPageSource{}, false
}

func printAvailableNumbers(pages []printPageSource) []int {
	nums := make([]int, 0, len(pages))
	for _, p := range pages {
		nums = append(nums, p.Number)
	}
	return nums
}

func pageSide(sheetNo int) string {
	if sheetNo%2 == 0 {
		return "back"
	}
	return "front"
}

func pageSideLabel(sheetNo int) string {
	if sheetNo%2 == 0 {
		return "背面"
	}
	return "正面"
}

func resultByQuestion(ws store.WorkspaceState) map[string]grading.QuestionResult {
	out := make(map[string]grading.QuestionResult, len(ws.Results))
	for _, r := range ws.Results {
		out[r.QuestionID] = r
	}
	return out
}

func isPendingVerdict(r grading.QuestionResult) bool {
	return r.NeedsReview || r.Verdict == grading.VerdictNeedsReview
}

func buildPrintStats(ws store.WorkspaceState, results map[string]grading.QuestionResult) (PrintStats, []PrintQuestionStat) {
	stats := PrintStats{Total: len(ws.Questions)}
	items := make([]PrintQuestionStat, 0, len(ws.Questions))
	points := 0.0
	decided := 0
	for i, q := range ws.Questions {
		item := PrintQuestionStat{
			QuestionID: q.ID,
			Ordinal:    q.Ordinal,
			Page:       q.Page,
			Type:       q.Type,
			Prompt:     q.Prompt,
			Answer:     q.Answer,
		}
		if item.Ordinal <= 0 {
			item.Ordinal = i + 1
		}
		if item.Page <= 0 {
			item.Page = 1
		}
		if r, ok := results[q.ID]; ok {
			item.Verdict = string(r.Verdict)
			item.Transcription = r.Transcription
			if isPendingVerdict(r) {
				item.Verdict = string(grading.VerdictNeedsReview)
				stats.NeedsReview++
			} else {
				stats.Graded++
				decided++
				switch r.Verdict {
				case grading.VerdictCorrect:
					stats.Correct++
					points += 1.0
					item.Rate = 1
					item.HasRate = true
				case grading.VerdictPartial:
					stats.Partial++
					points += 0.5
					item.Rate = 0.5
					item.HasRate = true
				case grading.VerdictIncorrect:
					stats.Incorrect++
					item.Rate = 0
					item.HasRate = true
				case grading.VerdictBlank:
					stats.Blank++
					item.Rate = 0
					item.HasRate = true
				default:
					stats.NeedsReview++
					item.Verdict = string(grading.VerdictNeedsReview)
				}
			}
		}
		items = append(items, item)
	}
	if decided > 0 {
		stats.Accuracy = points / float64(decided) * 100.0
		stats.HasAccuracy = true
	}
	return stats, items
}

func markBoxForQuestion(q domain.Question, fallbackIdx int) domain.NormBox {
	if q.MarkBox != nil {
		return *q.MarkBox
	}
	if q.BBox != nil {
		b := *q.BBox
		cx := (b[0] + b[2]) / 2
		cy := (b[1] + b[3]) / 2
		bw := math.Max(0.035, (b[2]-b[0])*0.72)
		bh := math.Max(0.025, (b[3]-b[1])*0.72)
		return clampNormBox(domain.NormBox{cx - bw/2, cy - bh/2, cx + bw/2, cy + bh/2})
	}
	idx := fallbackIdx
	if q.Ordinal > 0 {
		idx = q.Ordinal - 1
	}
	y := 0.14 + float64(idx%8)*0.09
	return clampNormBox(domain.NormBox{0.70, y, 0.78, y + 0.04})
}

func clampNormBox(b domain.NormBox) domain.NormBox {
	for i := range b {
		if b[i] < 0 {
			b[i] = 0
		}
		if b[i] > 1 {
			b[i] = 1
		}
	}
	if b[2] < b[0] {
		b[0], b[2] = b[2], b[0]
	}
	if b[3] < b[1] {
		b[1], b[3] = b[3], b[1]
	}
	return b
}

func buildPrintMarks(ws store.WorkspaceState, results map[string]grading.QuestionResult, sheetNo int) []pdf.MarkItem {
	marks := []pdf.MarkItem{}
	for i, q := range ws.Questions {
		page := q.Page
		if page <= 0 {
			page = 1
		}
		if page != sheetNo {
			continue
		}
		r, ok := results[q.ID]
		if !ok {
			continue
		}
		verdict := string(r.Verdict)
		if isPendingVerdict(r) {
			verdict = string(grading.VerdictNeedsReview)
		}
		marks = append(marks, pdf.MarkItem{
			QuestionID: q.ID,
			Verdict:    verdict,
			MarkBox:    markBoxForQuestion(q, i),
		})
	}
	return marks
}

// GetPrintState 返回第 5 步打印视图状态：可选原纸编号、正/背面、题目统计与逐题正确率。
func (a *App) GetPrintState() PrintState {
	ws := a.state.LoadWorkspace()
	pages := printAvailablePages(ws)
	results := resultByQuestion(ws)
	stats, questions := buildPrintStats(ws, results)

	pageInfos := make([]PrintPageInfo, 0, len(pages))
	for _, p := range pages {
		info := PrintPageInfo{
			SheetNo: p.Number,
			Side:    pageSide(p.Number),
			Label:   fmt.Sprintf("第 %d 页 · %s", p.Number, pageSideLabel(p.Number)),
		}
		if p.HasSheet {
			info.SourceName = p.Sheet.Name
			info.HasImage = p.Sheet.Path != "" && fileExists(p.Sheet.Path)
		}
		for _, q := range ws.Questions {
			pg := q.Page
			if pg <= 0 {
				pg = 1
			}
			if pg != p.Number {
				continue
			}
			info.Questions++
			if r, ok := results[q.ID]; ok && !isPendingVerdict(r) {
				info.Graded++
			}
		}
		pageInfos = append(pageInfos, info)
	}
	return PrintState{
		Title:       ws.Title,
		SubjectName: ws.SubjectName,
		Paper:       ws.Paper,
		UpdatedAt:   ws.UpdatedAt,
		Pages:       pageInfos,
		Questions:   questions,
		Stats:       stats,
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func normalizeOverlayMode(mode string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "all":
		return "all", nil
	case "front", "back", "duplex":
		return strings.ToLower(strings.TrimSpace(mode)), nil
	default:
		return "", fmt.Errorf("不支持的套印输出方式：%s", mode)
	}
}

func reverseInts(items []int) {
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
}

func normalizePrintFilename(raw, fallback string) string {
	name := strings.TrimSpace(raw)
	if name == "" {
		name = fallback
	}
	replacer := strings.NewReplacer("<", "_", ">", "_", ":", "_", "\"", "_", "|", "_", "?", "_", "*", "_", "/", "_", "\\", "_")
	name = replacer.Replace(name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		name = fallback
	}
	if !strings.EqualFold(filepath.Ext(name), ".pdf") {
		name += ".pdf"
	}
	return name
}

func writePrintPDF(dataDir, subdir, filename, fallback string, data []byte) (string, error) {
	target := filepath.Join(dataDir, subdir, normalizePrintFilename(filename, fallback))
	if err := pdf.WriteFile(target, data); err != nil {
		return "", err
	}
	return target, nil
}

func countPDFPages(data []byte) int {
	return bytes.Count(data, []byte("/Type /Page /Parent"))
}

// ExportPrintOverlayPDF 按原纸编号选择导出原纸套印 PDF，支持正/背面分离与双面长短边交错输出。
func (a *App) ExportPrintOverlayPDF(req PrintOverlayRequest) (PrintExportResult, error) {
	ws := a.state.LoadWorkspace()
	if len(ws.Results) == 0 {
		return PrintExportResult{}, errors.New("当前没有可导出的批改结果，请先运行批改或离线体验。")
	}
	pages := printAvailablePages(ws)
	selected, err := printcal.SelectSheets(printAvailableNumbers(pages), req.Numbers)
	if err != nil {
		return PrintExportResult{}, err
	}
	mode, err := normalizeOverlayMode(req.Mode)
	if err != nil {
		return PrintExportResult{}, err
	}

	front := make([]int, 0, len(selected))
	back := make([]int, 0, len(selected))
	for _, n := range selected {
		if n%2 == 1 {
			front = append(front, n)
		} else {
			back = append(back, n)
		}
	}

	ordered := make([]int, 0, len(selected))
	duplex := pdf.DuplexNone
	duplexLabel := ""
	switch mode {
	case "all":
		ordered = append(ordered, selected...)
		if req.Reverse {
			reverseInts(ordered)
		}
	case "front":
		if len(front) == 0 {
			return PrintExportResult{}, errors.New("选中的原纸中没有正面页。")
		}
		ordered = append(ordered, front...)
		if req.Reverse {
			reverseInts(ordered)
		}
	case "back":
		if len(back) == 0 {
			return PrintExportResult{}, errors.New("选中的原纸中没有背面页。")
		}
		ordered = append(ordered, back...)
		if req.Reverse {
			reverseInts(ordered)
		}
	case "duplex":
		if len(front) == 0 || len(back) == 0 {
			return PrintExportResult{}, errors.New("双面套印需要同时选择正面页与背面页。")
		}
		if len(front) != len(back) {
			return PrintExportResult{}, errors.New("正背面页数不一致，无法交错双面导出；请调整为成对的原纸编号。")
		}
		if req.Reverse {
			reverseInts(front)
		}
		for i := range front {
			ordered = append(ordered, front[i], back[i])
		}
		switch strings.ToLower(strings.TrimSpace(req.DuplexMode)) {
		case "", "long":
			duplex = pdf.DuplexLong
			duplexLabel = "long"
		case "short":
			duplex = pdf.DuplexShort
			duplexLabel = "short"
		default:
			return PrintExportResult{}, fmt.Errorf("双面翻页方式须为 long 或 short，收到：%s", req.DuplexMode)
		}
	}

	results := resultByQuestion(ws)
	sheets := make([]pdf.OverlaySheet, 0, len(ordered))
	for _, n := range ordered {
		sheets = append(sheets, pdf.OverlaySheet{SheetNo: n, Marks: buildPrintMarks(ws, results, n)})
	}
	data := pdf.WriteOverlayPDF(sheets, ws.Paper, [2]float64{ws.MarkOffsetXMM, ws.MarkOffsetYMM}, ws.CalShifts, duplex)

	fallback := "overlay-" + mode + ".pdf"
	if mode == "duplex" {
		fallback = "overlay-duplex-" + duplexLabel + ".pdf"
	}
	path, err := writePrintPDF(a.dataDir, "prints", req.Filename, fallback, data)
	if err != nil {
		return PrintExportResult{}, err
	}
	return PrintExportResult{
		Path:       path,
		Kind:       "overlay",
		Pages:      len(sheets),
		Sheets:     ordered,
		DuplexMode: duplexLabel,
	}, nil
}

func decodePrintJPEGPage(path string) (pdf.JPEGPage, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return pdf.JPEGPage{}, fmt.Errorf("无法读取原卷底图：%w", err)
	}
	img, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return pdf.JPEGPage{}, errors.New("原卷底图已损坏或格式不受支持。")
	}
	out := raw
	if format != "jpeg" {
		var buf bytes.Buffer
		if err := jpegEncode(&buf, img, sheetJPEGQuality); err != nil {
			return pdf.JPEGPage{}, err
		}
		out = buf.Bytes()
	}
	b := img.Bounds()
	return pdf.JPEGPage{Data: out, Width: b.Dx(), Height: b.Dy()}, nil
}

// ExportPrintDigitalPDF 导出带原卷电子版 PDF（可叠加红笔批注，适合电脑查看或白纸重印）。
func (a *App) ExportPrintDigitalPDF(req PrintDigitalRequest) (PrintExportResult, error) {
	ws := a.state.LoadWorkspace()
	pages := printAvailablePages(ws)
	selected, err := printcal.SelectSheets(printAvailableNumbers(pages), req.Numbers)
	if err != nil {
		return PrintExportResult{}, err
	}
	if len(ws.Results) == 0 && req.Annotated {
		return PrintExportResult{}, errors.New("当前没有可叠加的批改结果，请先运行批改/离线体验，或改为导出纯原卷。")
	}
	results := resultByQuestion(ws)
	images := make([]pdf.JPEGPage, 0, len(selected))
	annotated := make([]pdf.DigitalOverlaySheet, 0, len(selected))
	for _, n := range selected {
		page, ok := findPrintPage(pages, n)
		if !ok || !page.HasSheet || strings.TrimSpace(page.Sheet.Path) == "" {
			return PrintExportResult{}, fmt.Errorf("第 %d 页没有可用的原卷底图，请先在第 1 步导入空白底图。", n)
		}
		img, err := decodePrintJPEGPage(page.Sheet.Path)
		if err != nil {
			return PrintExportResult{}, fmt.Errorf("第 %d 页：%w", n, err)
		}
		images = append(images, img)
		annotated = append(annotated, pdf.DigitalOverlaySheet{
			SheetNo: n,
			Image:   img,
			Marks:   buildPrintMarks(ws, results, n),
		})
	}

	var data []byte
	fallback := "digital-original.pdf"
	kind := "digital-original"
	if req.Annotated {
		data = pdf.WriteAnnotatedDigitalPDF(annotated, ws.Paper, [2]float64{ws.MarkOffsetXMM, ws.MarkOffsetYMM}, ws.CalShifts, pdf.DuplexNone)
		fallback = "digital-annotated.pdf"
		kind = "digital-annotated"
	} else {
		data = pdf.WriteDigitalPDF(images, ws.Paper)
	}
	path, err := writePrintPDF(a.dataDir, "exports", req.Filename, fallback, data)
	if err != nil {
		return PrintExportResult{}, err
	}
	return PrintExportResult{
		Path:   path,
		Kind:   kind,
		Pages:  len(selected),
		Sheets: selected,
	}, nil
}

// ExportPrintStatReportPDF 导出全班讲评卷 PDF（含参考答案、逐题正确率与概览，中文字体引用）。
func (a *App) ExportPrintStatReportPDF(req PrintStatReportRequest) (PrintExportResult, error) {
	ws := a.state.LoadWorkspace()
	if len(ws.Questions) == 0 {
		return PrintExportResult{}, errors.New("当前作业还没有题目，无法生成讲评卷。")
	}
	results := resultByQuestion(ws)
	stats, questionStats := buildPrintStats(ws, results)
	reportQuestions := make([]pdf.ReportQuestion, 0, len(questionStats))
	for _, q := range questionStats {
		reportQuestions = append(reportQuestions, pdf.ReportQuestion{
			QuestionID:    q.QuestionID,
			Ordinal:       q.Ordinal,
			Page:          q.Page,
			Type:          q.Type,
			Prompt:        q.Prompt,
			Answer:        q.Answer,
			Transcription: q.Transcription,
			Verdict:       q.Verdict,
			Rate:          q.Rate,
			HasRate:       q.HasRate,
		})
	}
	data, err := pdf.WriteStatReportPDF(pdf.StatReportData{
		Title:       ws.Title,
		SubjectName: ws.SubjectName,
		Paper:       ws.Paper,
		GeneratedAt: time.Now().Format("2006-01-02 15:04"),
		Stats: pdf.ReportStats{
			Total:       stats.Total,
			Graded:      stats.Graded,
			Correct:     stats.Correct,
			Partial:     stats.Partial,
			Incorrect:   stats.Incorrect,
			Blank:       stats.Blank,
			NeedsReview: stats.NeedsReview,
			Accuracy:    stats.Accuracy,
			HasAccuracy: stats.HasAccuracy,
		},
		Questions: reportQuestions,
	}, pdf.ReportOptions{Answers: req.Answers, Rates: req.Rates, Summary: req.Summary})
	if err != nil {
		return PrintExportResult{}, err
	}
	path, err := writePrintPDF(a.dataDir, "exports", req.Filename, "stat-report.pdf", data)
	if err != nil {
		return PrintExportResult{}, err
	}
	return PrintExportResult{
		Path:   path,
		Kind:   "report",
		Pages:  countPDFPages(data),
		Sheets: []int{},
	}, nil
}

func findClassroom(items []domain.Classroom, classID string) (domain.Classroom, bool) {
	for _, c := range items {
		if c.ID == classID {
			return c, true
		}
	}
	return domain.Classroom{}, false
}

func findStudent(students []domain.Student, studentID string) (domain.Student, bool) {
	for _, s := range students {
		if s.ID == studentID {
			return s, true
		}
	}
	return domain.Student{}, false
}

func learningProjectID(ws store.WorkspaceState) string {
	title := strings.TrimSpace(ws.Title)
	if title == "" {
		title = "未命名作业"
	}
	return "gradedesk-go:" + title
}

func statsFromResults(ws store.WorkspaceState) PrintStats {
	stats, _ := buildPrintStats(ws, resultByQuestion(ws))
	return stats
}

func scorecardRowsFromArchive(cls domain.Classroom, records []store.LearningRecord) []pdf.ScorecardRow {
	byStudent := map[string][]store.LearningRecord{}
	for _, rec := range records {
		byStudent[rec.StudentID] = append(byStudent[rec.StudentID], rec)
	}
	rows := make([]pdf.ScorecardRow, 0, len(cls.Students))
	for _, s := range cls.Students {
		row := pdf.ScorecardRow{Number: s.Number, Name: s.Name}
		recs := byStudent[s.ID]
		if len(recs) > 0 {
			row.Submitted = true
			points := 0.0
			decided := 0
			total := len(recs)
			for _, rec := range recs {
				if rec.Verdict == string(grading.VerdictNeedsReview) || !rec.Reviewed {
					row.NeedsReview++
					continue
				}
				decided++
				switch grading.Verdict(rec.Verdict) {
				case grading.VerdictCorrect:
					row.Correct++
					points += 1
				case grading.VerdictPartial:
					row.Partial++
					points += 0.5
				case grading.VerdictBlank:
					row.Blank++
				default:
					row.Incorrect++
				}
			}
			row.Total = total
			if decided > 0 {
				row.Accuracy = points / float64(decided) * 100.0
				row.HasAccuracy = true
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func scorecardRowsFromCurrent(ws store.WorkspaceState, cls domain.Classroom, studentID string) ([]pdf.ScorecardRow, error) {
	selected, ok := findStudent(cls.Students, studentID)
	if !ok {
		return nil, errors.New("请选择当前班级中的学生，或先归档到班级学情库。")
	}
	stats := statsFromResults(ws)
	base := pdf.ScorecardRow{
		Number:      selected.Number,
		Name:        selected.Name,
		Submitted:   len(ws.Results) > 0,
		Correct:     stats.Correct,
		Partial:     stats.Partial,
		Incorrect:   stats.Incorrect,
		Blank:       stats.Blank,
		NeedsReview: stats.NeedsReview,
		Total:       len(ws.Questions),
		Accuracy:    stats.Accuracy,
		HasAccuracy: stats.HasAccuracy,
	}
	rows := make([]pdf.ScorecardRow, 0, len(cls.Students))
	for _, s := range cls.Students {
		if s.ID == selected.ID {
			rows = append(rows, base)
			continue
		}
		rows = append(rows, pdf.ScorecardRow{Number: s.Number, Name: s.Name})
	}
	return rows, nil
}

// ExportPrintScorecardPDF 导出班级成绩单 PDF（优先读取已归档学情记录，未归档时可指定学生应用当前结果）。
func (a *App) ExportPrintScorecardPDF(req PrintScorecardRequest) (PrintExportResult, error) {
	classID := strings.TrimSpace(req.ClassID)
	if classID == "" {
		return PrintExportResult{}, errors.New("请先选择要生成成绩单的班级。")
	}
	classes, err := a.classrooms.List(true)
	if err != nil {
		return PrintExportResult{}, err
	}
	cls, ok := findClassroom(classes, classID)
	if !ok {
		return PrintExportResult{}, errors.New("未找到对应班级。")
	}
	if len(cls.Students) == 0 {
		return PrintExportResult{}, errors.New("该班级还没有学生名单，请先在班级名单页维护名单。")
	}
	ws := a.state.LoadWorkspace()
	projectID := learningProjectID(ws)
	records, err := a.classrooms.ListAssignmentRecords(projectID, classID)
	if err != nil {
		return PrintExportResult{}, err
	}
	date := strings.TrimSpace(req.Date)
	rows := []pdf.ScorecardRow{}
	if len(records) > 0 {
		rows = scorecardRowsFromArchive(cls, records)
		if date == "" && len(records[0].Date) >= 10 {
			date = records[0].Date[:10]
		}
	} else {
		studentID := strings.TrimSpace(req.StudentID)
		if studentID == "" && len(cls.Students) == 1 {
			studentID = cls.Students[0].ID
		}
		if studentID == "" {
			return PrintExportResult{}, errors.New("当前班级还没有归档记录，请先归档到班级学情库，或选择一名学生生成当前卷成绩单。")
		}
		rows, err = scorecardRowsFromCurrent(ws, cls, studentID)
		if err != nil {
			return PrintExportResult{}, err
		}
	}
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = ws.Title
	}
	data, err := pdf.WriteScorecardPDF(pdf.ScorecardData{
		ClassName: cls.Name,
		Title:     title,
		Date:      date,
		Paper:     ws.Paper,
		Rows:      rows,
	})
	if err != nil {
		return PrintExportResult{}, err
	}
	path, err := writePrintPDF(a.dataDir, "exports", req.Filename, "scorecard.pdf", data)
	if err != nil {
		return PrintExportResult{}, err
	}
	return PrintExportResult{
		Path:   path,
		Kind:   "scorecard",
		Pages:  countPDFPages(data),
		Sheets: []int{},
	}, nil
}

func learningErrorTag(q domain.Question, r grading.QuestionResult) string {
	switch r.Verdict {
	case grading.VerdictPartial:
		return "书写规范（分词/空格）"
	case grading.VerdictIncorrect, grading.VerdictBlank:
	default:
		return ""
	}
	kind := strings.Join([]string{q.Type, q.Rubric, q.Prompt}, " ")
	lower := strings.ToLower(kind)
	if r.Verdict == grading.VerdictBlank || strings.Contains(kind, "审题") || strings.Contains(kind, "书写规范") {
		return "审题遗漏与书写规范"
	}
	for _, kw := range []string{"词形", "语法", "时态", "单复数", "比较级", "最高级", "grammar", "tense"} {
		if strings.Contains(lower, kw) || strings.Contains(kind, kw) {
			return "词形变化与语法迁移错误"
		}
	}
	for _, kw := range []string{"拼写", "形近", "默写", "首字母", "spelling", "dictation"} {
		if strings.Contains(lower, kw) || strings.Contains(kind, kw) {
			return "拼写与形近疏漏"
		}
	}
	for _, kw := range []string{"选择", "判断", "阅读", "语义", "完形", "choice", "reading", "cloze"} {
		if strings.Contains(lower, kw) || strings.Contains(kind, kw) {
			return "语境语义误读"
		}
	}
	return "审题遗漏与书写规范"
}

// ArchiveToLearning 将当前工作区已核对题目记录归档到指定班级学情库（同一作业可重复归档更新）。
func (a *App) ArchiveToLearning(req ArchiveLearningRequest) (ArchiveLearningResult, error) {
	classID := strings.TrimSpace(req.ClassID)
	studentID := strings.TrimSpace(req.StudentID)
	if classID == "" {
		return ArchiveLearningResult{}, errors.New("请选择要归档的班级。")
	}
	if studentID == "" {
		return ArchiveLearningResult{}, errors.New("请选择要归档的学生。")
	}
	classes, err := a.classrooms.List(true)
	if err != nil {
		return ArchiveLearningResult{}, err
	}
	cls, ok := findClassroom(classes, classID)
	if !ok {
		return ArchiveLearningResult{}, errors.New("未找到对应班级。")
	}
	student, ok := findStudent(cls.Students, studentID)
	if !ok {
		return ArchiveLearningResult{}, errors.New("该学生不在当前班级名单中。")
	}
	ws := a.state.LoadWorkspace()
	if len(ws.Questions) == 0 {
		return ArchiveLearningResult{}, errors.New("当前作业还没有题目，无法归档。")
	}
	results := resultByQuestion(ws)
	rows := make([]store.LearningRecord, 0, len(ws.Questions))
	pending := 0
	for i, q := range ws.Questions {
		r, ok := results[q.ID]
		if !ok || isPendingVerdict(r) {
			pending++
			continue
		}
		ordinal := q.Ordinal
		if ordinal <= 0 {
			ordinal = i + 1
		}
		isBlank := r.Verdict == grading.VerdictBlank || r.Primary.IsBlank
		rows = append(rows, store.LearningRecord{
			StudentID:     student.ID,
			QuestionID:    q.ID,
			Ordinal:       ordinal,
			QuestionType:  q.Type,
			Prompt:        q.Prompt,
			Expected:      q.Answer,
			Transcription: r.Transcription,
			IsBlank:       isBlank,
			Verdict:       string(r.Verdict),
			ErrorTag:      learningErrorTag(q, r),
		})
	}
	if len(rows) == 0 {
		return ArchiveLearningResult{}, errors.New("没有可归档的已核对批改记录，请先完成待复核题目。")
	}
	name := strings.TrimSpace(req.AssignmentName)
	if name == "" {
		name = ws.Title
	}
	if strings.TrimSpace(name) == "" {
		name = "课堂作业"
	}
	date := strings.TrimSpace(req.Date)
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	batchID := strings.TrimSpace(req.BatchID)
	if batchID == "" {
		batchID = "local"
	}
	assignmentID, saved, err := a.classrooms.ArchiveLearning(store.LearningArchive{
		ClassID:        classID,
		ProjectID:      learningProjectID(ws),
		AssignmentName: name,
		Date:           date,
		BatchID:        batchID,
		TotalQuestions: len(ws.Questions),
		SourceSummary:  fmt.Sprintf("GradeDesk-go 本机工作区 · %s", ws.Title),
		Rows:           rows,
	})
	if err != nil {
		return ArchiveLearningResult{}, err
	}
	return ArchiveLearningResult{
		AssignmentID:   assignmentID,
		ClassName:      cls.Name,
		StudentName:    student.Name,
		AssignmentName: name,
		Date:           date,
		SavedRows:      saved,
		PendingSkipped: pending,
	}, nil
}
