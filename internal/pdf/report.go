package pdf

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/wcz0/gradedesk/internal/domain"
)

// ReportQuestion 描述讲评卷中单道题的答案、作答与正确率。
type ReportQuestion struct {
	QuestionID    string  `json:"question_id"`
	Ordinal       int     `json:"ordinal"`
	Page          int     `json:"page"`
	Type          string  `json:"type"`
	Prompt        string  `json:"prompt"`
	Answer        string  `json:"answer"`
	Transcription string  `json:"transcription"`
	Verdict       string  `json:"verdict"`
	Rate          float64 `json:"rate"`
	HasRate       bool    `json:"has_rate"`
}

// ReportStats 汇总讲评卷顶部的班级/本卷统计信息。
type ReportStats struct {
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

// StatReportData 描述全班讲评卷的完整输入数据。
type StatReportData struct {
	Title       string           `json:"title"`
	SubjectName string           `json:"subject_name"`
	Paper       domain.PaperSize `json:"paper"`
	GeneratedAt string           `json:"generated_at"`
	Stats       ReportStats      `json:"stats"`
	Questions   []ReportQuestion `json:"questions"`
}

// ReportOptions 控制讲评卷是否打印参考答案、逐题正确率与汇总卡片。
type ReportOptions struct {
	Answers bool `json:"answers"`
	Rates   bool `json:"rates"`
	Summary bool `json:"summary"`
}

// ScorecardRow 描述成绩单中的单名学生行。
type ScorecardRow struct {
	Number      string  `json:"number"`
	Name        string  `json:"name"`
	Submitted   bool    `json:"submitted"`
	Correct     int     `json:"correct"`
	Partial     int     `json:"partial"`
	Incorrect   int     `json:"incorrect"`
	Blank       int     `json:"blank"`
	NeedsReview int     `json:"needs_review"`
	Total       int     `json:"total"`
	Accuracy    float64 `json:"accuracy"`
	HasAccuracy bool    `json:"has_accuracy"`
}

// ScorecardData 描述全班成绩单 PDF 的输入数据。
type ScorecardData struct {
	ClassName string           `json:"class_name"`
	Title     string           `json:"title"`
	Date      string           `json:"date"`
	Paper     domain.PaperSize `json:"paper"`
	Rows      []ScorecardRow   `json:"rows"`
}

var (
	reportInk     = Color{R: 0.12, G: 0.17, B: 0.23}
	reportMuted   = Color{R: 0.38, G: 0.44, B: 0.50}
	reportTeal    = Color{R: 0.05, G: 0.45, B: 0.42}
	reportRule    = Color{R: 0.80, G: 0.84, B: 0.88}
	reportBg      = Color{R: 0.95, G: 0.97, B: 0.98}
	reportHead    = Color{R: 0.91, G: 0.94, B: 0.95}
	reportCorrect = Color{R: 0.08, G: 0.45, B: 0.30}
	reportWrong   = Color{R: 0.72, G: 0.18, B: 0.18}
	reportWarn    = Color{R: 0.62, G: 0.38, B: 0.06}
	reportWhite   = Color{R: 1, G: 1, B: 1}
)

func normalizePaper(paper domain.PaperSize) domain.PaperSize {
	if paper.WidthMM <= 0 || paper.HeightMM <= 0 {
		return domain.PaperSize{WidthMM: 210, HeightMM: 297}
	}
	return paper
}

// runeWidthEm 估算中英文混排字符宽度（以字号 em 为单位），用于无字体文件时的折行排版。
func runeWidthEm(r rune) float64 {
	if r == '\t' {
		return 2.0
	}
	if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r) || r >= 0xFF00 && r <= 0xFFEF || r >= 0x3000 && r <= 0x303F {
		return 1.0
	}
	return 0.52
}

func textWidthMM(text string, fontSizePT float64) float64 {
	em := 0.0
	for _, r := range text {
		em += runeWidthEm(r)
	}
	return em * fontSizePT * 0.3527777778
}

func wrapReportText(text string, maxWidthMM, fontSizePT float64) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	lines := []string{}
	for _, para := range strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n") {
		if strings.TrimSpace(para) == "" {
			continue
		}
		runes := []rune(para)
		line := []rune{}
		lineWidth := 0.0
		flush := func() {
			if len(line) > 0 {
				lines = append(lines, strings.TrimSpace(string(line)))
				line = line[:0]
				lineWidth = 0
			}
		}
		for _, r := range runes {
			w := runeWidthEm(r) * fontSizePT * 0.3527777778
			if lineWidth+w > maxWidthMM && len(line) > 0 {
				flush()
				if unicode.IsSpace(r) {
					continue
				}
			}
			line = append(line, r)
			lineWidth += w
		}
		flush()
	}
	return lines
}

func drawCenteredTextCN(pg *PageBuilder, text string, xMM, widthMM, yCenterMM, fontSizePT float64, c Color) {
	yy := yCenterMM + fontSizePT*0.3528*0.34
	pg.TextCN(xMM, yy, fontSizePT, text, c)
}

func drawLeftTextCN(pg *PageBuilder, text string, xMM, yCenterMM, fontSizePT float64, c Color) {
	yy := yCenterMM + fontSizePT*0.3528*0.34
	pg.TextCN(xMM, yy, fontSizePT, text, c)
}

func verdictLabel(v string) string {
	switch v {
	case "correct":
		return "正确"
	case "partial":
		return "半对"
	case "incorrect":
		return "错误"
	case "blank":
		return "未作答"
	case "needs_review":
		return "待复核"
	default:
		return "未批改"
	}
}

func verdictColor(v string) Color {
	switch v {
	case "correct":
		return reportCorrect
	case "partial":
		return reportWarn
	case "incorrect", "blank":
		return reportWrong
	default:
		return reportMuted
	}
}

// WriteStatReportPDF 生成全班讲评卷 PDF（内嵌/引用标准中文字体，自动分页）。
func WriteStatReportPDF(data StatReportData, opts ReportOptions) ([]byte, error) {
	if !opts.Answers && !opts.Rates && !opts.Summary {
		return nil, errors.New("请至少勾选一项讲评卷打印内容。")
	}
	paper := normalizePaper(data.Paper)
	doc := NewDocument()
	w, h := paper.WidthMM, paper.HeightMM
	const margin = 16.0
	contentW := w - margin*2
	if contentW < 80 {
		return nil, errors.New("当前纸张过窄，请换较大纸型后再输出讲评卷。")
	}

	title := strings.TrimSpace(data.Title)
	if title == "" {
		title = "未命名作业"
	}
	subject := strings.TrimSpace(data.SubjectName)
	subtitle := "全班讲评卷"
	if subject != "" {
		subtitle = subject + " · " + subtitle
	}
	if strings.TrimSpace(data.GeneratedAt) != "" {
		subtitle += " · " + strings.TrimSpace(data.GeneratedAt)
	}

	pages := []*PageBuilder{}
	newPage := func(continued bool) (*PageBuilder, float64) {
		pg := doc.AddPage(w, h)
		pg.SetLabel(fmt.Sprintf("Report-%03d", len(pages)+1))
		pages = append(pages, pg)
		head := title
		if continued {
			head += "（续）"
		}
		pg.Rect(margin, 13, 2.6, 11, &reportTeal, nil, 0)
		pg.TextCN(margin+5, 21.5, 15, head, reportInk)
		pg.TextCN(margin+5, 28.0, 8.5, subtitle, reportMuted)
		return pg, 36.0
	}

	pg, y := newPage(false)
	bottom := h - 16.0

	if opts.Summary {
		stats := data.Stats
		line1 := fmt.Sprintf("共 %d 题 · 已批改 %d 题 · 正确 %d · 半对 %d · 错误 %d · 未作答 %d · 待复核 %d",
			stats.Total, stats.Graded, stats.Correct, stats.Partial, stats.Incorrect, stats.Blank, stats.NeedsReview)
		summaryLines := wrapReportText(line1, contentW-8, 9.2)
		if len(summaryLines) > 2 {
			summaryLines = summaryLines[:2]
		}
		accuracy := "平均正确率：—"
		if stats.HasAccuracy {
			accuracy = fmt.Sprintf("平均正确率：%.1f%%（正确 1 分，半对按 0.5 分计）", stats.Accuracy)
		}
		cardH := 24.0 + float64(len(summaryLines))*4.6
		pg.Rect(margin, y, contentW, cardH, &reportBg, &reportRule, 0.25)
		pg.TextCN(margin+4, y+6.5, 10.5, "本卷概览", reportTeal)
		yy := y + 12.8
		for _, line := range summaryLines {
			pg.TextCN(margin+4, yy, 9.2, line, reportInk)
			yy += 4.6
		}
		pg.TextCN(margin+4, yy+1.5, 9.0, accuracy, reportInk)
		y += cardH + 7.0
	}

	sectionTitle := "逐题讲评"
	pg.TextCN(margin, y+4, 11.5, sectionTitle, reportInk)
	y += 9.0

	if len(data.Questions) == 0 {
		pg.TextCN(margin, y+5, 10, "当前作业还没有题目，请先在第 2 步核对题框与答案。", reportMuted)
	}

	for idx, q := range data.Questions {
		header := fmt.Sprintf("第 %d 题 · %s · 第 %d 页", q.Ordinal, fallbackType(q.Type), maxInt(1, q.Page))
		if q.Ordinal <= 0 {
			header = fmt.Sprintf("第 %d 题 · %s · 第 %d 页", idx+1, fallbackType(q.Type), maxInt(1, q.Page))
		}
		type lineSpec struct {
			text  string
			size  float64
			color Color
		}
		lines := []lineSpec{{text: header, size: 10.0, color: reportInk}}
		addWrapped := func(label, text string, size float64, color Color) {
			if strings.TrimSpace(text) == "" {
				return
			}
			full := label + text
			for _, ln := range wrapReportText(full, contentW-12, size) {
				lines = append(lines, lineSpec{text: ln, size: size, color: color})
			}
		}
		addWrapped("题干：", q.Prompt, 9.2, reportInk)
		verdict := verdictLabel(q.Verdict)
		if q.Transcription == "" {
			addWrapped("学生作答：", "（空） · "+verdict, 9.0, verdictColor(q.Verdict))
		} else {
			addWrapped("学生作答：", q.Transcription+" · "+verdict, 9.0, verdictColor(q.Verdict))
		}
		if opts.Answers {
			ans := strings.TrimSpace(q.Answer)
			if ans == "" {
				ans = "（未填写标准答案）"
			}
			addWrapped("标准答案：", ans, 9.2, Color{R: 0.09, G: 0.27, B: 0.55})
		}
		if opts.Rates {
			rateText := "待复核"
			if q.HasRate {
				rateText = fmt.Sprintf("%.0f%%", q.Rate*100)
			}
			addWrapped("本题正确率：", rateText, 9.0, Color{R: 0.65, G: 0.15, B: 0.15})
		}

		const lineH = 4.6
		const padTop = 4.0
		const padBottom = 3.2
		cardH := padTop + float64(len(lines))*lineH + padBottom
		if y+cardH > bottom {
			pg, y = newPage(true)
			pg.TextCN(margin, y+4, 11.0, "逐题讲评（续）", reportInk)
			y += 9.0
		}
		pg.Rect(margin, y, contentW, cardH, nil, &reportRule, 0.22)
		pg.Rect(margin, y, 1.4, cardH, &reportTeal, nil, 0)
		lineY := y + padTop + 3.2
		for _, ln := range lines {
			pg.TextCN(margin+4, lineY, ln.size, ln.text, ln.color)
			lineY += lineH
		}
		y += cardH + 3.0
	}

	for i, p := range pages {
		p.Line(margin, h-11.5, w-margin, h-11.5, 0.2, reportRule)
		footer := fmt.Sprintf("纸羽 GradeDesk · 第 %d / %d 页", i+1, len(pages))
		p.TextCN(margin, h-7.0, 7.8, footer, reportMuted)
		label := "第 " + fmt.Sprintf("%d", i+1) + " 页"
		p.TextCN(w-margin-textWidthMM(label, 7.8), h-7.0, 7.8, label, reportMuted)
	}
	return doc.Bytes(), nil
}

func fallbackType(t string) string {
	t = strings.TrimSpace(t)
	if t == "" {
		return "未标题型"
	}
	return t
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// WriteScorecardPDF 生成班级成绩单 PDF（内嵌/引用标准中文字体，自动分页重复表头）。
func WriteScorecardPDF(data ScorecardData) ([]byte, error) {
	if len(data.Rows) == 0 {
		return nil, errors.New("班级名单为空，无法生成成绩单。")
	}
	paper := normalizePaper(data.Paper)
	doc := NewDocument()
	w, h := paper.WidthMM, paper.HeightMM
	const margin = 14.0
	contentW := w - margin*2
	if contentW < 110 {
		return nil, errors.New("当前纸张过窄，请换较大纸型后再输出成绩单。")
	}
	title := strings.TrimSpace(data.Title)
	if title == "" {
		title = "未命名作业"
	}
	className := strings.TrimSpace(data.ClassName)
	if className == "" {
		className = "班级"
	}

	pages := []*PageBuilder{}
	submitted, hasAccuracy, accuracySum := 0, 0, 0.0
	for _, row := range data.Rows {
		if row.Submitted {
			submitted++
		}
		if row.HasAccuracy {
			hasAccuracy++
			accuracySum += row.Accuracy
		}
	}
	avgAccuracy := "—"
	if hasAccuracy > 0 {
		avgAccuracy = fmt.Sprintf("%.1f%%", accuracySum/float64(hasAccuracy))
	}
	subtitle := fmt.Sprintf("%s · 已提交 %d / %d 人 · 平均正确率 %s", fallbackDate(data.Date), submitted, len(data.Rows), avgAccuracy)

	newPage := func(continued bool) (*PageBuilder, float64) {
		pg := doc.AddPage(w, h)
		pg.SetLabel(fmt.Sprintf("Scorecard-%03d", len(pages)+1))
		pages = append(pages, pg)
		head := className + " · " + title + " 成绩单"
		if continued {
			head += "（续）"
		}
		pg.Rect(margin, 13, 2.6, 11, &reportTeal, nil, 0)
		pg.TextCN(margin+5, 21.5, 14.5, head, reportInk)
		pg.TextCN(margin+5, 28.0, 8.5, subtitle, reportMuted)
		return pg, 36.0
	}

	columns := []struct {
		label string
		frac  float64
	}{
		{"学号", 0.10}, {"姓名", 0.19}, {"状态", 0.10}, {"正确", 0.08}, {"半对", 0.08},
		{"错误", 0.08}, {"未答", 0.08}, {"待复核", 0.09}, {"正确率", 0.20},
	}
	colX := make([]float64, len(columns))
	colW := make([]float64, len(columns))
	x := margin
	for i, col := range columns {
		colX[i] = x
		colW[i] = contentW * col.frac
		x += colW[i]
	}

	const headerH = 9.0
	const rowH = 8.4
	bottom := h - 16.0
	drawTableHeader := func(pg *PageBuilder, y float64) {
		pg.Rect(margin, y, contentW, headerH, &reportHead, &reportRule, 0.2)
		for i, col := range columns {
			drawCenteredTextCN(pg, col.label, colX[i], colW[i], y+headerH/2, 8.3, reportInk)
			if i > 0 {
				pg.Line(colX[i], y, colX[i], y+headerH, 0.18, reportRule)
			}
		}
	}

	pg, y := newPage(false)
	drawTableHeader(pg, y)
	y += headerH

	for idx, row := range data.Rows {
		if y+rowH > bottom {
			pg, y = newPage(true)
			drawTableHeader(pg, y)
			y += headerH
		}
		if idx%2 == 1 {
			pg.Rect(margin, y, contentW, rowH, &reportBg, nil, 0)
		}
		status := "未提交"
		statusColor := reportMuted
		counts := []string{"-", "-", "-", "-", "-"}
		acc := "—"
		if row.Submitted {
			status = "已提交"
			statusColor = reportCorrect
			counts = []string{
				fmt.Sprintf("%d", row.Correct),
				fmt.Sprintf("%d", row.Partial),
				fmt.Sprintf("%d", row.Incorrect),
				fmt.Sprintf("%d", row.Blank),
				fmt.Sprintf("%d", row.NeedsReview),
			}
			if row.HasAccuracy {
				acc = fmt.Sprintf("%.1f%%", row.Accuracy)
			}
		}
		drawLeftTextCN(pg, strings.TrimSpace(row.Number), colX[0]+1.6, y+rowH/2, 8.6, reportInk)
		drawLeftTextCN(pg, strings.TrimSpace(row.Name), colX[1]+1.6, y+rowH/2, 8.6, reportInk)
		drawCenteredTextCN(pg, status, colX[2], colW[2], y+rowH/2, 8.2, statusColor)
		for i, text := range counts {
			c := reportInk
			if row.Submitted && text != "0" && text != "-" {
				switch i {
				case 0:
					c = reportCorrect
				case 1:
					c = reportWarn
				case 2, 3:
					c = reportWrong
				case 4:
					c = reportMuted
				}
			}
			drawCenteredTextCN(pg, text, colX[3+i], colW[3+i], y+rowH/2, 8.6, c)
		}
		drawCenteredTextCN(pg, acc, colX[8], colW[8], y+rowH/2, 8.4, reportInk)
		pg.Line(margin, y+rowH, margin+contentW, y+rowH, 0.18, reportRule)
		y += rowH
	}

	note := "仅统计已归档或已确认的批改记录；半对按 0.5 分计入正确率，待复核题目不计入正确率。"
	pg.TextCN(margin, h-19.5, 7.6, note, reportMuted)
	for i, p := range pages {
		p.Line(margin, h-11.5, w-margin, h-11.5, 0.2, reportRule)
		footer := fmt.Sprintf("纸羽 GradeDesk · 第 %d / %d 页", i+1, len(pages))
		p.TextCN(margin, h-7.0, 7.8, footer, reportMuted)
		label := "第 " + fmt.Sprintf("%d", i+1) + " 页"
		p.TextCN(w-margin-textWidthMM(label, 7.8), h-7.0, 7.8, label, reportMuted)
	}
	return doc.Bytes(), nil
}

func fallbackDate(d string) string {
	d = strings.TrimSpace(d)
	if d == "" {
		return "日期未填写"
	}
	return d
}
