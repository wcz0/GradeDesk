package classroom

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// GradeRow 描述单个学生批次成绩导出行。
type GradeRow struct {
	Number      string
	Name        string
	Submitted   bool
	Correct     int
	Partial     int
	Incorrect   int
	Blank       int
	NeedsReview int
}

// ExportGradesCSV 生成带 UTF-8 BOM 的成绩单 CSV（兼容 Windows Excel 直接双击打开不乱码）。
func ExportGradesCSV(rows []GradeRow) ([]byte, error) {
	var buf bytes.Buffer
	buf.Write(utf8BOM)
	w := csv.NewWriter(&buf)
	header := []string{"学号", "姓名", "提交状态", "正确", "半对", "错误", "未作答", "待复核", "正确率(%)"}
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, r := range rows {
		status := "缺交"
		if r.Submitted {
			status = "已交"
		}
		total := r.Correct + r.Partial + r.Incorrect + r.Blank
		acc := ""
		if r.Submitted && total > 0 {
			acc = fmt.Sprintf("%.1f", float64(r.Correct)*100.0/float64(total))
		}
		rec := []string{
			r.Number,
			r.Name,
			status,
			strconv.Itoa(r.Correct),
			strconv.Itoa(r.Partial),
			strconv.Itoa(r.Incorrect),
			strconv.Itoa(r.Blank),
			strconv.Itoa(r.NeedsReview),
			acc,
		}
		if err := w.Write(rec); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WriteCSVFile 确保父目录存在并写出 CSV 文件。
func WriteCSVFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
