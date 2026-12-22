package domain

import "encoding/json"

// SubjectPack 描述纯数据学科评分规则包（schema=1，不含脚本或外部指令）。
type SubjectPack struct {
	Schema  int    `json:"schema"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Rule    string `json:"rule"`
}

// PaperSize 表示纸张物理宽高（单位：毫米）。
type PaperSize struct {
	WidthMM  float64 `json:"width_mm"`
	HeightMM float64 `json:"height_mm"`
}

// NormBox 为归一化坐标框 [x0, y0, x1, y1]，取值范围 [0, 1]。
type NormBox [4]float64

// Question 描述试卷中的单道题目及其标准答案、评分要点与定位框。
type Question struct {
	ID      string `json:"id"`
	Ordinal int    `json:"ordinal"`
	Page    int    `json:"page"`
	Type    string `json:"type,omitempty"`
	Prompt  string `json:"prompt,omitempty"`
	Answer  string `json:"answer,omitempty"`
	Rubric  string `json:"rubric,omitempty"`
	// Revision 在标准答案或评分要点修改后递增，供第 4 步局部重批识别陈旧结果。
	Revision     int             `json:"revision,omitempty"`
	LayoutSource string          `json:"layout_source,omitempty"`
	BBox         *NormBox        `json:"bbox,omitempty"`
	MarkBox      *NormBox        `json:"mark_box,omitempty"`
	Confirmed    bool            `json:"confirmed,omitempty"`
	Extra        json.RawMessage `json:"-"`
}

// Student 描述班级名单中的单个学生记录。
type Student struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Number string `json:"number,omitempty"`
	Note   string `json:"note,omitempty"`
}

// Classroom 描述本地班级记录（对应 classrooms.sqlite3 的 classes 表）。
type Classroom struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Archived bool      `json:"archived"`
	Students []Student `json:"students"`
}

// ProjectVersion 为当前项目快照文件格式版本（兼容上游 v2）。
const ProjectVersion = 2

// Project 表示一份作业项目快照，兼容上游 json 字段结构。
type Project struct {
	Version     int              `json:"version"`
	Revision    int              `json:"revision"`
	Notes       string           `json:"notes"`
	SubjectPack *SubjectPack     `json:"subject_pack,omitempty"`
	Blank       []map[string]any `json:"blank"`
	Context     []map[string]any `json:"context"`
	Questions   []map[string]any `json:"questions"`
	Submissions []map[string]any `json:"submissions"`
	Runs        []map[string]any `json:"runs"`
	Records     []map[string]any `json:"records"`
	Drafts      []map[string]any `json:"drafts"`
	// Extra 保留尚未强类型化的上游扩展字段，确保往返序列化不丢数据。
	Extra map[string]json.RawMessage `json:"-"`
}

// NewProject 创建符合 v2 结构的空白项目。
func NewProject() *Project {
	return &Project{
		Version:     ProjectVersion,
		Revision:    0,
		Notes:       "",
		Blank:       []map[string]any{},
		Context:     []map[string]any{},
		Questions:   []map[string]any{},
		Submissions: []map[string]any{},
		Runs:        []map[string]any{},
		Records:     []map[string]any{},
		Drafts:      []map[string]any{},
		Extra:       map[string]json.RawMessage{},
	}
}
