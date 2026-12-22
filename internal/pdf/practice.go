package pdf

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/wcz0/gradedesk/internal/domain"
)

// PracticeItem 描述错题本或回炉练习卷中的一道错题。
type PracticeItem struct {
	AssignmentName string `json:"assignment_name,omitempty"`
	Date           string `json:"date,omitempty"`
	Ordinal        int    `json:"ordinal"`
	QuestionType   string `json:"question_type,omitempty"`
	Prompt         string `json:"prompt,omitempty"`
	Expected       string `json:"expected,omitempty"`
	StudentAnswer  string `json:"student_answer,omitempty"`
	Verdict        string `json:"verdict,omitempty"`
	ErrorTag       string `json:"error_tag,omitempty"`
}

// WeakTagCount 汇总学生某类题型或错误标签的错题数量。
type WeakTagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// ErrorBookData 描述个人错题本或针对性回炉练习卷的完整数据。
type ErrorBookData struct {
	ClassName   string           `json:"class_name"`
	StudentName string           `json:"student_name"`
	GeneratedAt string           `json:"generated_at,omitempty"`
	Paper       domain.PaperSize `json:"paper"`
	Items       []PracticeItem   `json:"items"`
}

// SummarizeWeakTags 按错误标签（缺失时回退题型）统计薄弱知识点分布并按错题数降序返回。
func SummarizeWeakTags(items []PracticeItem) []WeakTagCount {
	counts := make(map[string]int)
	for _, it := range items {
		tag := strings.TrimSpace(it.ErrorTag)
		if tag == "" {
			tag = fallbackType(it.QuestionType)
		}
		counts[tag]++
	}
	out := make([]WeakTagCount, 0, len(counts))
	for k, v := range counts {
		out = append(out, WeakTagCount{Tag: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Tag < out[j].Tag
	})
	return out
}

// WriteErrorBookPDF 导出个人错题本 PDF（含薄弱知识点统计、学生原错答与标准答案）。
func WriteErrorBookPDF(data ErrorBookData) ([]byte, error) {
	if len(data.Items) == 0 {
		return nil, errors.New("该学生暂无已归档的错题记录。")
	}
	paper := normalizePaper(data.Paper)
	doc := NewDocument()
	w, h := paper.WidthMM, paper.HeightMM
	const margin = 16.0
	contentW := w - margin*2
	bottom := h - 16.0

	student := strings.TrimSpace(data.StudentName)
	if student == "" {
		student = "学生"
	}
	title := student + " · 个人错题本"
	subtitle := strings.TrimSpace(data.ClassName)
	if subtitle != "" {
		subtitle += " · "
	}
	subtitle += fmt.Sprintf("共 %d 道错题", len(data.Items))
	if strings.TrimSpace(data.GeneratedAt) != "" {
		subtitle += " · " + strings.TrimSpace(data.GeneratedAt)
	}

	pages := []*PageBuilder{}
	newPage := func(continued bool) (*PageBuilder, float64) {
		pg := doc.AddPage(w, h)
		pg.SetLabel(fmt.Sprintf("ErrorBook-%03d", len(pages)+1))
		pages = append(pages, pg)
		head := title
		if continued {
			head += "（续）"
		}
		pg.Rect(margin, 13, 2.6, 11, &reportWrong, nil, 0)
		pg.TextCN(margin+5, 21.5, 14.5, head, reportInk)
		pg.TextCN(margin+5, 28.0, 8.5, subtitle, reportMuted)
		return pg, 36.0
	}

	pg, y := newPage(false)
	weak := SummarizeWeakTags(data.Items)
	parts := make([]string, 0, minInt(len(weak), 6))
	for _, wt := range weak[:minInt(len(weak), 6)] {
		parts = append(parts, fmt.Sprintf("%s（%d 题）", wt.Tag, wt.Count))
	}
	pg.Rect(margin, y, contentW, 18.0, &reportBg, &reportRule, 0.25)
	pg.TextCN(margin+4, y+6.5, 10.0, "薄弱知识点分布", reportWrong)
	pg.TextCN(margin+4, y+13.0, 8.8, strings.Join(parts, "  ·  "), reportInk)
	y += 24.0

	for idx, it := range data.Items {
		header := fmt.Sprintf("%d. %s · 第 %d 题 · %s", idx+1, fallbackType(it.QuestionType), maxInt(1, it.Ordinal), verdictLabel(it.Verdict))
		if strings.TrimSpace(it.AssignmentName) != "" {
			header += " · " + strings.TrimSpace(it.AssignmentName)
		}
		lines := []string{header}
		for _, ln := range wrapReportText("题干："+it.Prompt, contentW-10, 9.2) {
			lines = append(lines, ln)
		}
		ansText := strings.TrimSpace(it.StudentAnswer)
		if ansText == "" {
			ansText = "（空）"
		}
		for _, ln := range wrapReportText("原答："+ansText, contentW-10, 9.0) {
			lines = append(lines, ln)
		}
		if strings.TrimSpace(it.Expected) != "" {
			for _, ln := range wrapReportText("正解："+it.Expected, contentW-10, 9.0) {
				lines = append(lines, ln)
			}
		}
		cardH := 7.0 + float64(len(lines))*4.6
		if y+cardH > bottom {
			pg, y = newPage(true)
		}
		pg.Rect(margin, y, contentW, cardH, nil, &reportRule, 0.22)
		pg.Rect(margin, y, 1.4, cardH, &reportWrong, nil, 0)
		ly := y + 6.5
		for li, ln := range lines {
			col := reportInk
			if li == 0 {
				col = reportTeal
			}
			pg.TextCN(margin+4, ly, 9.0, ln, col)
			ly += 4.6
		}
		y += cardH + 3.0
	}

	for i, p := range pages {
		p.Line(margin, h-11.5, w-margin, h-11.5, 0.2, reportRule)
		p.TextCN(margin, h-7.0, 7.8, fmt.Sprintf("纸羽 GradeDesk · 个人错题本 · 第 %d / %d 页", i+1, len(pages)), reportMuted)
	}
	return doc.Bytes(), nil
}

// WritePracticeSheetPDF 导出针对性回炉练习卷 PDF（预留手写答题横线，可选末页附参考答案）。
func WritePracticeSheetPDF(data ErrorBookData, includeAnswers bool) ([]byte, error) {
	if len(data.Items) == 0 {
		return nil, errors.New("该学生暂无可用于回炉练习的错题。")
	}
	paper := normalizePaper(data.Paper)
	doc := NewDocument()
	w, h := paper.WidthMM, paper.HeightMM
	const margin = 16.0
	contentW := w - margin*2
	bottom := h - 16.0

	student := strings.TrimSpace(data.StudentName)
	if student == "" {
		student = "学生"
	}
	title := student + " · 针对性回炉练习卷"
	subtitle := fmt.Sprintf("%s · 共 %d 题 · 姓名：________  日期：________", strings.TrimSpace(data.ClassName), len(data.Items))

	pages := []*PageBuilder{}
	newPage := func(label string, head string) (*PageBuilder, float64) {
		pg := doc.AddPage(w, h)
		pg.SetLabel(label)
		pages = append(pages, pg)
		pg.Rect(margin, 13, 2.6, 11, &reportTeal, nil, 0)
		pg.TextCN(margin+5, 21.5, 14.5, head, reportInk)
		pg.TextCN(margin+5, 28.0, 8.5, subtitle, reportMuted)
		return pg, 36.0
	}

	pg, y := newPage("Practice-001", title)
	for idx, it := range data.Items {
		qHead := fmt.Sprintf("%d. [%s] %s", idx+1, fallbackType(it.QuestionType), strings.TrimSpace(it.Prompt))
		qLines := wrapReportText(qHead, contentW-4, 9.8)
		if len(qLines) == 0 {
			qLines = []string{fmt.Sprintf("%d. [%s] （见原卷第 %d 题）", idx+1, fallbackType(it.QuestionType), maxInt(1, it.Ordinal))}
		}
		blockH := float64(len(qLines))*5.0 + 18.0
		if y+blockH > bottom {
			pg, y = newPage(fmt.Sprintf("Practice-%03d", len(pages)+1), title+"（续）")
		}
		for _, ln := range qLines {
			pg.TextCN(margin, y+4.0, 9.8, ln, reportInk)
			y += 5.0
		}
		y += 2.0
		pg.TextCN(margin, y+4.0, 8.5, "作答：", reportMuted)
		pg.Line(margin+12, y+5.0, margin+contentW, y+5.0, 0.25, reportRule)
		pg.Line(margin, y+12.0, margin+contentW, y+12.0, 0.25, reportRule)
		y += 17.5
	}

	if includeAnswers {
		pg, y = newPage(fmt.Sprintf("Practice-%03d", len(pages)+1), student+" · 参考答案")
		for idx, it := range data.Items {
			ans := strings.TrimSpace(it.Expected)
			if ans == "" {
				ans = "（无标准答案）"
			}
			line := fmt.Sprintf("%d. %s", idx+1, ans)
			if y+7.0 > bottom {
				pg, y = newPage(fmt.Sprintf("Practice-%03d", len(pages)+1), student+" · 参考答案（续）")
			}
			pg.TextCN(margin, y+4.0, 9.4, line, reportInk)
			y += 6.2
		}
	}

	for i, p := range pages {
		p.Line(margin, h-11.5, w-margin, h-11.5, 0.2, reportRule)
		p.TextCN(margin, h-7.0, 7.8, fmt.Sprintf("纸羽 GradeDesk · 回炉练习 · 第 %d / %d 页", i+1, len(pages)), reportMuted)
	}
	return doc.Bytes(), nil
}
