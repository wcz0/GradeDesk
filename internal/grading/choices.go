package grading

import (
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/wcz0/gradedesk/internal/domain"
)

var (
	reChoiceKind     = regexp.MustCompile(`(?i)选择|单选|判断|正误|对错|词汇匹配|字母匹配|multiple[ -]choice|^choice$|true\s*(?:/|or|and)\s*false|^tf$`)
	reChoiceMulti    = regexp.MustCompile(`(?i)多选|不定项|多项|选出所有|选择所有|可多选|select all|multiple answers`)
	reChoiceDoubt    = regexp.MustCompile(`(?i)无法辨认|无法确认字母|看不清|辨不清|难以辨认|不确定是|还是|多个|两[个种]|两个答案|并列|illegib|ambiguous|multiple|unclear`)
	reChoiceCorr     = regexp.MustCompile(`(?:划掉|划去|划除|擦掉|擦去|涂掉).{0,50}(?:另|未划|最终|保留)`)
	reChoiceActiveM  = regexp.MustCompile(`(?:多个|两[个种]).{0,12}(?:未划|未擦|保留|都写)|(?:未划|未擦).{0,12}(?:多个|两[个种])`)
	reChoiceAlt      = regexp.MustCompile(`(?i)[a-zA-Z]\s*(?:[/／、,，]|还是|或|和|与|or)\s*[a-zA-Z](?:$|[^a-zA-Z])`)
	reTFInstruction  = regexp.MustCompile(`(?i)(?:^|[^A-Za-z])T\s*[/／、或和]\s*F(?:$|[^A-Za-z])|true\s*(?:/|or|and)\s*false|判断.*(?:对错|正误|正确|错误)`)
	reSingleParenLet = regexp.MustCompile(`^\(\s*([A-Za-z])\s*\)$`)
	reSingleDotLet   = regexp.MustCompile(`^([A-Za-z])[.。．]?$`)
)

// SingleLetter 执行 NFKC 归一化并提取单个 ASCII 字母（A-Z）；多字母或含混杂字符时返回空串。
func SingleLetter(raw string) string {
	s := strings.TrimSpace(norm.NFKC.String(raw))
	if m := reSingleDotLet.FindStringSubmatch(s); m != nil {
		return strings.ToUpper(m[1])
	}
	if m := reSingleParenLet.FindStringSubmatch(s); m != nil {
		return strings.ToUpper(m[1])
	}
	return ""
}

// ChoiceKey 判断题目是否为单字母选择/判断任务并返回标准答案字母；多选或开放题返回空串。
func ChoiceKey(q domain.Question) string {
	combined := q.Type + " " + q.Prompt + " " + q.Rubric
	if reChoiceMulti.MatchString(combined) {
		return ""
	}
	key := SingleLetter(q.Answer)
	if key == "" {
		return ""
	}
	if reChoiceKind.MatchString(q.Type) {
		return key
	}
	rubric := strings.TrimSpace(q.Rubric)
	if strings.Contains(rubric, "选对字母得满分") && !strings.Contains(rubric, "也可") && !strings.Contains(rubric, "说明理由") {
		return key
	}
	return ""
}

// ChoiceLetters 返回该选择题允许出现的字母集合（T/F、ABCD、ABCDE 或 ABCDEF）。
func ChoiceLetters(q domain.Question) []string {
	if IsTFQuestion(q) {
		return []string{"T", "F"}
	}
	key := ChoiceKey(q)
	if key == "T" {
		return []string{"T", "F"}
	}
	if key == "F" {
		return []string{"A", "B", "C", "D", "E", "F"}
	}
	if key == "E" {
		return []string{"A", "B", "C", "D", "E"}
	}
	return []string{"A", "B", "C", "D"}
}

// IsTFQuestion 识别题目是否为 T/F 判断题。
func IsTFQuestion(q domain.Question) bool {
	t := strings.ToLower(strings.TrimSpace(q.Type))
	if t == "tf" || t == "true_false" || strings.Contains(t, "判断") || strings.Contains(t, "正误") || strings.Contains(t, "对错") {
		return true
	}
	ans := NormalizeTF(q.Answer)
	if ans == "T" || ans == "F" {
		if reTFInstruction.MatchString(q.Prompt + " " + q.Rubric) {
			return true
		}
	}
	return false
}

// HasChoiceConflict 检测识别文本或备注中是否存在多选冲突/歧义表述；
// 明确写出「划掉旧字另写新字」且未声称多个保留时，不算冲突。
func HasChoiceConflict(raw string) bool {
	text := strings.TrimSpace(norm.NFKC.String(raw))
	if text == "" {
		return false
	}
	if reChoiceActiveM.MatchString(text) || reChoiceAlt.MatchString(text) {
		return true
	}
	if reChoiceDoubt.MatchString(text) && !reChoiceCorr.MatchString(text) {
		return true
	}
	return false
}

// EvaluateChoiceLocal 执行严格不扣书写风格的本地选择题判分。
func EvaluateChoiceLocal(q domain.Question, r ReadingItem) (Verdict, bool, string) {
	if HasChoiceConflict(r.Transcription) || HasChoiceConflict(r.Reason) {
		return VerdictNeedsReview, true, "选项存在冲突或歧义表述"
	}
	want := NormalizeChoice(q.Answer)
	got := NormalizeChoice(r.Transcription)
	if want == "" || got == "" {
		return VerdictNeedsReview, true, "选项不明确"
	}
	if got == want {
		return VerdictCorrect, false, ""
	}
	return VerdictIncorrect, false, ""
}
