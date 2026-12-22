package grading

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/wcz0/gradedesk/internal/domain"
)

var (
	reSpellOpen      = regexp.MustCompile(`(?i)翻译|作文|写作|开放|简答|问答|造句|仿写|释义|改写|同义|translation|open.ended|essay|free.response`)
	reSpellFixed     = regexp.MustCompile(`(?i)选词填空|词库填空|完形填空|单词拼写|拼写|词汇默写|单词默写|短语默写|首字母|单词填空|词形|用所给词|适当形式|比较级|最高级|spell(?:ing)?|word[ -]bank|word form|cloze`)
	reSpellTaskCue   = regexp.MustCompile(`(?i)选词填空|词库填空|用所给词|用括号内|适当形式|正确形式|首字母填空|根据首字母|按.*拼写|^\s*spell the words?\b|\b(?:from the word bank|correct form of the word)\b`)
	reSpellSemantic  = regexp.MustCompile(`(?i)意思对即可|意思正确即可|语义正确即可|表达合理即可|同义表达.{0,5}(?:得分|给分|可接受|均可)|(?:接受|允许).{0,6}同义表达|不扣拼写|拼写不扣|拼写不作要求|忽略拼写|错拼不扣|不要求拼写|ignore spelling`)
	reSpellSensitive = regexp.MustCompile(`(?i)区分大小写|大小写必须|\bcase.sensitive`)
	reSpellKeySplit  = regexp.MustCompile(`\s*(?:/|；|;|、|或)\s*`)
	reSpellWord      = regexp.MustCompile(`^[A-Za-z]+(?:['-][A-Za-z]+)*(?: [A-Za-z]+(?:['-][A-Za-z]+)*){0,3}$`)
	reAlphaWord      = regexp.MustCompile(`^[A-Za-z]+$`)
	reTwoAlphaWords  = regexp.MustCompile(`^[A-Za-z]+ [A-Za-z]+$`)
	reAlphaSpaces    = regexp.MustCompile(`^[A-Za-z]+(?: [A-Za-z]+)*$`)
)

// SpellingSpec 描述一道封闭拼写/单词填空题的字面比对规则。
type SpellingSpec struct {
	Keys          []string
	CaseSensitive bool
}

func cleanSpelling(text string) string {
	s := norm.NFKC.String(text)
	s = strings.ReplaceAll(s, "’", "'")
	s = strings.ReplaceAll(s, "‘", "'")
	return strings.Join(strings.Fields(s), " ")
}

func trimOuterPunct(s string) string {
	return strings.TrimSpace(strings.Trim(s, `.,;:'"`))
}

func foldASCII(s string, sensitive bool) string {
	if sensitive {
		return s
	}
	return strings.ToLower(s)
}

func isNegatedCaseSensitive(rubric string) bool {
	return strings.Contains(rubric, "不区分大小写") || strings.Contains(rubric, "无需区分大小写")
}

// ParseSpellingSpec 依据题型、题干和评分要点判断是否为封闭拼写题（排除开放题与语义给分题）。
func ParseSpellingSpec(q domain.Question) (SpellingSpec, bool) {
	if ChoiceKey(q) != "" {
		return SpellingSpec{}, false
	}
	if reSpellOpen.MatchString(q.Type) || reSpellSemantic.MatchString(q.Rubric) {
		return SpellingSpec{}, false
	}
	isTask := reSpellFixed.MatchString(q.Type) || reSpellTaskCue.MatchString(q.Prompt) || reSpellFixed.MatchString(q.Rubric)
	if !isTask {
		return SpellingSpec{}, false
	}
	rawAns := cleanSpelling(q.Answer)
	if rawAns == "" {
		return SpellingSpec{}, false
	}
	parts := reSpellKeySplit.Split(rawAns, -1)
	keys := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if len(p) >= 2 && ((p[0] == '\'' && p[len(p)-1] == '\'') || (p[0] == '"' && p[len(p)-1] == '"')) {
			p = strings.TrimSpace(p[1 : len(p)-1])
		}
		if !reSpellWord.MatchString(p) {
			return SpellingSpec{}, false
		}
		keys = append(keys, p)
	}
	if len(keys) == 0 {
		return SpellingSpec{}, false
	}
	sensitive := reSpellSensitive.MatchString(q.Rubric) && !isNegatedCaseSensitive(q.Rubric)
	return SpellingSpec{Keys: keys, CaseSensitive: sensitive}, true
}

// SpellingSimilarity 计算识别结果与多个参考拼写中的最高归一化 Levenshtein 相似度（0..1）。
func SpellingSimilarity(raw string, keys []string) float64 {
	cleaned := strings.ToLower(strings.ReplaceAll(cleanSpelling(raw), " ", ""))
	if cleaned == "" || len(keys) == 0 {
		return 0
	}
	best := 0.0
	a := []rune(cleaned)
	for _, k := range keys {
		b := []rune(strings.ToLower(strings.ReplaceAll(cleanSpelling(k), " ", "")))
		dist := levenshteinRunes(a, b)
		denom := max(len(a), len(b), 1)
		sim := 1.0 - float64(dist)/float64(denom)
		if sim > best {
			best = sim
		}
	}
	return best
}

func levenshteinRunes(a, b []rune) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	cur := make([]int, len(b)+1)
	for i, ra := range a {
		cur[0] = i + 1
		for j, rb := range b {
			cost := 0
			if ra != rb {
				cost = 1
			}
			cur[j+1] = min(prev[j+1]+1, cur[j]+1, prev[j]+cost)
		}
		copy(prev, cur)
	}
	return prev[len(b)]
}

// certainlyWrong 判断在存在个别不确定字迹（如 ? 或 _）的情况下，已读清的字母是否已排除全部参考拼写。
func certainlyWrongSpelling(r ReadingItem, keys []string, sensitive bool) bool {
	if len(keys) == 0 {
		return false
	}
	raw := cleanSpelling(r.Transcription)
	if len(r.LiteralChars) > 0 {
		raw = cleanSpelling(strings.Join(r.LiteralChars, ""))
	}
	if raw == "" {
		return false
	}
	// 仅保留已明确识别的 ASCII 字母；与每个参考答案长度一致且逐位匹配通配时，视为仍有可能正确。
	runes := []rune(raw)
	clearCount := 0
	for _, ch := range runes {
		if (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') {
			clearCount++
		}
	}
	if clearCount == 0 {
		return false
	}
	for _, key := range keys {
		refRunes := []rune(foldASCII(cleanSpelling(key), sensitive))
		if len(refRunes) != len(runes) {
			continue
		}
		possible := true
		for i, ch := range runes {
			if ch == '?' || ch == '？' || ch == '_' || ch == '*' {
				continue
			}
			if !sensitive {
				ch = unicode.ToLower(ch)
			}
			if ch != refRunes[i] {
				possible = false
				break
			}
		}
		if possible {
			return false
		}
	}
	return true
}

// EvaluateSpellingLocal 按封闭拼写规则从字面手写判分（不做自动纠错）。
// 返回 (verdict, needsReview, reason)。
func EvaluateSpellingLocal(q domain.Question, r ReadingItem, spec SpellingSpec) (Verdict, bool, string) {
	if r.IsBlank && cleanSpelling(r.Transcription) == "" && len(r.LiteralChars) == 0 {
		return VerdictBlank, false, "本题未作答"
	}
	raw := cleanSpelling(r.Transcription)
	allSingleWord := len(spec.Keys) > 0
	maxWords := 1
	for _, k := range spec.Keys {
		if !reAlphaWord.MatchString(k) {
			allSingleWord = false
		}
		if wc := len(strings.Fields(k)); wc > maxWords {
			maxWords = wc
		}
	}
	if allSingleWord {
		raw = trimOuterPunct(raw)
	}
	if len(r.LiteralChars) > 0 {
		joined := cleanSpelling(strings.Join(r.LiteralChars, ""))
		if allSingleWord {
			joined = trimOuterPunct(joined)
		}
		if joined != "" && raw != "" && foldASCII(joined, spec.CaseSensitive) != foldASCII(raw, spec.CaseSensitive) {
			return VerdictNeedsReview, true, "逐字读法与转录文本不一致，请核对原字迹"
		}
	}

	// 单词内部断开（如 "sun flower" vs "sunflower"）判半对，提示书写不规范。
	if !r.Uncertain && allSingleWord && strings.Count(raw, " ") == 1 && reTwoAlphaWords.MatchString(raw) {
		compact := foldASCII(strings.ReplaceAll(raw, " ", ""), spec.CaseSensitive)
		for _, k := range spec.Keys {
			if compact == foldASCII(k, spec.CaseSensitive) {
				return VerdictPartial, true, "单词内部断开，书写不规范，按半对扣一半"
			}
		}
	}

	if len(spec.Keys) > 0 && len(strings.Fields(raw)) > maxWords {
		return VerdictNeedsReview, true, "读到的笔迹片段多于本题要求，请确认是否含旧答案残片或另一处作答"
	}
	if r.Uncertain && certainlyWrongSpelling(r, spec.Keys, spec.CaseSensitive) {
		return VerdictIncorrect, false, "虽有个别笔迹不清，但已读清的部分排除了本题所有参考拼写"
	}
	if r.Uncertain || raw == "" {
		return VerdictNeedsReview, true, "有字母无法辨认或存在多个未划掉的答案，请看原字迹"
	}

	got := foldASCII(raw, spec.CaseSensitive)
	for _, k := range spec.Keys {
		if got == foldASCII(k, spec.CaseSensitive) {
			return VerdictCorrect, false, ""
		}
	}
	if !spec.CaseSensitive && utf8.RuneCountInString(raw) > 0 {
		if sim := SpellingSimilarity(raw, spec.Keys); sim >= 0.8 && sim < 1.0 {
			return VerdictIncorrect, false, "拼写接近参考答案但存在错字母"
		}
	}
	return VerdictIncorrect, false, "拼写与标准答案不符"
}

// SpacingAgreement 在双审复核中判断两次读法是否仅因分词/空格差异而与同一参考词组完全一致。
func SpacingAgreement(first, second ReadingItem, q domain.Question) bool {
	spec, ok := ParseSpellingSpec(q)
	if !ok {
		return false
	}
	letters := func(s string) string {
		cleaned := cleanSpelling(s)
		if !reAlphaSpaces.MatchString(cleaned) {
			return ""
		}
		return foldASCII(strings.ReplaceAll(cleaned, " ", ""), spec.CaseSensitive)
	}
	if first.Uncertain || second.Uncertain || first.RequestFailed || second.RequestFailed {
		return false
	}
	if hasRevision(first) || hasRevision(second) {
		return false
	}
	v1 := letters(first.Transcription)
	v2 := letters(second.Transcription)
	if v1 == "" || v1 != v2 {
		return false
	}
	for _, k := range spec.Keys {
		if v1 == letters(k) {
			return true
		}
	}
	return false
}

// SplitDenseSpellingLines 将同页纵向紧密排列的拼写题按垂直中心聚合成行组，
// 防止密集默写/拼写行在批量请求时跨行串联。
func SplitDenseSpellingLines(questions []domain.Question) [][]domain.Question {
	if len(questions) == 0 {
		return nil
	}
	type item struct {
		q  domain.Question
		cy float64
		h  float64
	}
	byPage := make(map[int][]item)
	var pages []int
	for _, q := range questions {
		p := q.Page
		if p <= 0 {
			p = 1
		}
		if _, exists := byPage[p]; !exists {
			pages = append(pages, p)
		}
		cy, h := 0.0, 0.04
		if q.BBox != nil && ValidNormBox(*q.BBox) {
			cy = ((*q.BBox)[1] + (*q.BBox)[3]) / 2
			h = (*q.BBox)[3] - (*q.BBox)[1]
		}
		byPage[p] = append(byPage[p], item{q: q, cy: cy, h: h})
	}
	sort.Ints(pages)
	var lines [][]domain.Question
	for _, p := range pages {
		row := byPage[p]
		sort.SliceStable(row, func(i, j int) bool {
			return row[i].cy < row[j].cy
		})
		var cur []domain.Question
		curY, curH := 0.0, 0.04
		for _, it := range row {
			if len(cur) == 0 {
				cur = append(cur, it.q)
				curY, curH = it.cy, it.h
				continue
			}
			tol := max(0.012, curH*0.55)
			if it.cy-curY <= tol {
				cur = append(cur, it.q)
			} else {
				lines = append(lines, cur)
				cur = []domain.Question{it.q}
				curY, curH = it.cy, it.h
			}
		}
		if len(cur) > 0 {
			lines = append(lines, cur)
		}
	}
	return lines
}
