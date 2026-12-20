// Package subjects 提供纯数据学科评分规则包（schema=1）的校验、预设与加载。
// 规则包仅描述评分偏好文本，禁止包含脚本、联网地址或外部操作指令。
package subjects

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/wcz0/gradedesk/desktop-go/internal/domain"
)

const (
	MaxFileBytes = 16384
	MaxRuleRunes = 1200
)

var (
	namePattern    = regexp.MustCompile(`^[\p{L}\p{N}_· -]{1,32}$`)
	versionPattern = regexp.MustCompile(`^\d{1,4}(?:\.\d{1,4}){1,2}$`)
	utf8BOM        = []byte{0xEF, 0xBB, 0xBF}
)

var (
	ErrInvalidPack = errors.New("学科包格式错误，请使用版本 1 的规则模板。")
	ErrPackTooBig  = errors.New("学科规则包不能超过 16 KB。")
)

// Preset 创建内置或测试用学科规则包。
func Preset(name, rule string) domain.SubjectPack {
	return domain.SubjectPack{
		Schema:  1,
		Name:    name,
		Version: "1.0",
		Rule:    rule,
	}
}

// Builtins 返回内置学科规则预设列表。
func Builtins() []domain.SubjectPack {
	return []domain.SubjectPack{
		Preset("英语", ""),
		Preset("通用", "按题干要求和教师标准判分，不额外要求英文拼写。"),
		Preset("语文", "区分默写与阅读理解。默写逐字核对，阅读按要点接受合理同义表达。"),
		Preset("数学", "区分结果题与过程题。接受等值表达，核对单位和题目要求，不确定等价性时交教师。"),
	}
}

// ValidateJSON 对原始 JSON 字节执行严格白名单字段与类型校验（防止 schema=true 或夹带多余字段）。
func ValidateJSON(raw []byte) (domain.SubjectPack, error) {
	if len(raw) > MaxFileBytes {
		return domain.SubjectPack{}, ErrPackTooBig
	}
	trimmed := bytes.TrimPrefix(raw, utf8BOM)
	if !utf8.Valid(trimmed) {
		return domain.SubjectPack{}, ErrInvalidPack
	}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil || obj == nil {
		return domain.SubjectPack{}, ErrInvalidPack
	}
	if len(obj) != 4 {
		return domain.SubjectPack{}, ErrInvalidPack
	}
	for _, key := range []string{"schema", "name", "version", "rule"} {
		if _, ok := obj[key]; !ok {
			return domain.SubjectPack{}, ErrInvalidPack
		}
	}

	// schema 必须为字面量整数 1（拒绝 true、1.0、"1"）。
	schemaToken := strings.TrimSpace(string(obj["schema"]))
	if schemaToken != "1" {
		return domain.SubjectPack{}, ErrInvalidPack
	}

	var name, version, rule string
	if err := json.Unmarshal(obj["name"], &name); err != nil {
		return domain.SubjectPack{}, ErrInvalidPack
	}
	if err := json.Unmarshal(obj["version"], &version); err != nil {
		return domain.SubjectPack{}, ErrInvalidPack
	}
	if err := json.Unmarshal(obj["rule"], &rule); err != nil {
		return domain.SubjectPack{}, ErrInvalidPack
	}

	pack := domain.SubjectPack{
		Schema:  1,
		Name:    name,
		Version: version,
		Rule:    rule,
	}
	return Validate(pack)
}

// Validate 校验结构体字段约束并返回副本。
func Validate(pack domain.SubjectPack) (domain.SubjectPack, error) {
	if pack.Schema != 1 {
		return domain.SubjectPack{}, ErrInvalidPack
	}
	if !namePattern.MatchString(pack.Name) || strings.TrimSpace(pack.Name) == "" {
		return domain.SubjectPack{}, ErrInvalidPack
	}
	if !versionPattern.MatchString(pack.Version) {
		return domain.SubjectPack{}, ErrInvalidPack
	}
	if utf8.RuneCountInString(pack.Rule) > MaxRuleRunes {
		return domain.SubjectPack{}, ErrInvalidPack
	}
	for _, r := range pack.Rule {
		if r < 32 && r != '\n' {
			return domain.SubjectPack{}, ErrInvalidPack
		}
	}
	return pack, nil
}

// Load 从磁盘读取并严格校验学科规则包文件（上限 16 KB）。
func Load(path string) (domain.SubjectPack, error) {
	f, err := os.Open(path)
	if err != nil {
		return domain.SubjectPack{}, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return domain.SubjectPack{}, err
	}
	if len(data) > MaxFileBytes {
		return domain.SubjectPack{}, ErrPackTooBig
	}
	return ValidateJSON(data)
}

// Hint 返回用于追加到判分提示词后的学科规则文本；旧项目无规则包或规则为空时返回空字符串。
func Hint(pack *domain.SubjectPack) (string, error) {
	if pack == nil {
		return "", nil
	}
	valid, err := Validate(*pack)
	if err != nil {
		return "", err
	}
	if valid.Rule == "" {
		return "", nil
	}
	return fmt.Sprintf("\n学科规则（服从本题教师要求）：%s · %s", valid.Name, valid.Rule), nil
}

// ApplyRules 返回附带学科规则的新题目切片，不原地修改输入切片及其元素。
func ApplyRules(pack *domain.SubjectPack, questions []domain.Question) ([]domain.Question, error) {
	extra, err := Hint(pack)
	if err != nil {
		return nil, err
	}
	if extra == "" {
		out := make([]domain.Question, len(questions))
		copy(out, questions)
		return out, nil
	}
	out := make([]domain.Question, len(questions))
	for i, q := range questions {
		q.Rubric += extra
		out[i] = q
	}
	return out, nil
}

// Title 返回展示用名称与版本，例如 "数学 v1.0"。
func Title(pack domain.SubjectPack) string {
	return pack.Name + " v" + pack.Version
}
