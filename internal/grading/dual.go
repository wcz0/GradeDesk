package grading

import "github.com/wcz0/gradedesk/internal/domain"

// Arbitrate 执行双模型独立复核仲裁（继承上游 core/dual_review.py 关键规则）：
// 1. 复判缺失/失败 -> missing，保留待复核；
// 2. 任一方不确定或有划改痕迹 -> uncertain，交教师快刷；
// 3. 初判、复判都明确判错 -> agreed（即使转录字符略有差异也按错题结算）；
// 4. 双方判定完全一致 -> agreed；
// 5. 初判失败/不确定而复判明确 -> resolved；
// 6. 双方结论矛盾 -> conflict，强制交教师确认。
func Arbitrate(q domain.Question, first, second ReadingItem, hasSecond bool) DualReviewRecord {
	rec := DualReviewRecord{
		Primary:   first,
		Secondary: second,
	}
	v1, review1, _ := EvaluateLocal(q, first)
	if !hasSecond || second.RequestFailed {
		rec.Status = DualMissing
		rec.FinalVerdict = VerdictNeedsReview
		rec.Note = "未取得有效复判结果"
		return rec
	}
	v2, review2, _ := EvaluateLocal(q, second)

	// 初判请求失败而复判明确有效时，允许由复判直接解决。
	if first.RequestFailed && !review2 && isDecided(v2) {
		rec.Status = DualResolved
		rec.FinalVerdict = v2
		rec.Note = "初判请求失败，已采用明确复判结论"
		return rec
	}

	if second.Uncertain || hasRevision(first) || hasRevision(second) {
		rec.Status = DualUncertain
		rec.FinalVerdict = VerdictNeedsReview
		rec.Note = "复判不确定或存在划改痕迹"
		return rec
	}

	if first.Uncertain && !review2 && isDecided(v2) {
		rec.Status = DualResolved
		rec.FinalVerdict = v2
		rec.Note = "初判不确定，已采用明确复判结论"
		return rec
	}

	// 封闭拼写题双审独立读法仅因空格/分词不同但字母与参考词组完全一致时，优先豁免空格差异定案为正确。
	if SpacingAgreement(first, second, q) {
		rec.Status = DualAgreed
		rec.FinalVerdict = VerdictCorrect
		rec.Note = "两次读法仅存在词间空格差异，字母与参考拼写完全一致"
		return rec
	}

	// 上游 Beta 27 核心不变量：初判、复判都明确判错时，即使转录不同也按错题结算。
	if v1 == VerdictIncorrect && v2 == VerdictIncorrect && !review1 && !review2 {
		rec.Status = DualAgreed
		rec.BothWrong = true
		rec.FinalVerdict = VerdictIncorrect
		if NormalizeText(first.Transcription) != NormalizeText(second.Transcription) {
			rec.Note = "两次转录不同但均明确判错，按错题结算"
		}
		return rec
	}

	if v1 == v2 && isDecided(v1) && !review1 && !review2 {
		rec.Status = DualAgreed
		rec.FinalVerdict = v1
		return rec
	}

	if review1 && !review2 && isDecided(v2) {
		rec.Status = DualResolved
		rec.FinalVerdict = v2
		rec.Note = "初判存在疑点，复判明确"
		return rec
	}

	rec.Status = DualConflict
	rec.FinalVerdict = VerdictNeedsReview
	rec.Note = "两模型判定分歧，请教师确认"
	return rec
}

func isDecided(v Verdict) bool {
	return v == VerdictCorrect || v == VerdictIncorrect || v == VerdictPartial || v == VerdictBlank
}

func hasRevision(r ReadingItem) bool {
	return r.RevisionState != "" && r.RevisionState != "none"
}
