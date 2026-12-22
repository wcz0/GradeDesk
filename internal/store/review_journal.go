package store

import (
	"errors"
	"strings"
	"time"
)

// ReviewJournalEvent 描述本机 SQLite 记录的一条教师复核或坐标微调流水（仅存本机，不自动上传）。
type ReviewJournalEvent struct {
	ID                 int64   `json:"id"`
	CreatedAt          string  `json:"created_at"`
	ProjectID          string  `json:"project_id,omitempty"`
	PaperID            string  `json:"paper_id,omitempty"`
	QuestionID         string  `json:"question_id,omitempty"`
	Action             string  `json:"action"` // override | undo | restore | offset | regrade
	AIPrimaryVerdict   string  `json:"ai_primary_verdict,omitempty"`
	AISecondaryVerdict string  `json:"ai_secondary_verdict,omitempty"`
	FinalVerdict       string  `json:"final_verdict,omitempty"`
	WasPending         bool    `json:"was_pending,omitempty"`
	OffsetXMM          float64 `json:"offset_x_mm,omitempty"`
	OffsetYMM          float64 `json:"offset_y_mm,omitempty"`
	Note               string  `json:"note,omitempty"`
}

// ReviewJournalStats 汇总本机复核统计指标（疑点复核数、初/复判与教师一致率、坐标微调次数等）。
type ReviewJournalStats struct {
	TotalEvents          int                  `json:"total_events"`
	OverrideCount        int                  `json:"override_count"`
	UndoCount            int                  `json:"undo_count"`
	RestoreCount         int                  `json:"restore_count"`
	OffsetChangeCount    int                  `json:"offset_change_count"`
	PendingReviewedCount int                  `json:"pending_reviewed_count"`
	AIAgreedCount        int                  `json:"ai_agreed_count"`
	AIComparedCount      int                  `json:"ai_compared_count"`
	AIAgreementRate      float64              `json:"ai_agreement_rate"`
	Recent               []ReviewJournalEvent `json:"recent"`
}

// RecordReviewEvent 将单条复核或偏移调整记录持久化到本机 review_journal 表。
func (r *ClassRegister) RecordReviewEvent(ev ReviewJournalEvent) error {
	action := strings.TrimSpace(ev.Action)
	if action == "" {
		return errors.New("复核事件 action 不能为空")
	}
	db, err := r.dbHandle()
	if err != nil {
		return err
	}
	ts := strings.TrimSpace(ev.CreatedAt)
	if ts == "" {
		ts = time.Now().Format("2006-01-02 15:04:05")
	}
	pending := 0
	if ev.WasPending {
		pending = 1
	}
	_, err = db.Exec(
		`INSERT INTO review_journal (
			created_at, project_id, paper_id, question_id, action,
			ai_primary_verdict, ai_secondary_verdict, final_verdict,
			was_pending, offset_x_mm, offset_y_mm, note
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ts, ev.ProjectID, ev.PaperID, ev.QuestionID, action,
		ev.AIPrimaryVerdict, ev.AISecondaryVerdict, ev.FinalVerdict,
		pending, ev.OffsetXMM, ev.OffsetYMM, ev.Note,
	)
	return err
}

// GetReviewJournalStats 统计本机复核流水并返回最近 limit 条记录（默认 50 条）。
func (r *ClassRegister) GetReviewJournalStats(limit int) (ReviewJournalStats, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	db, err := r.dbHandle()
	if err != nil {
		return ReviewJournalStats{}, err
	}
	var st ReviewJournalStats
	st.Recent = []ReviewJournalEvent{}

	rows, err := db.Query(`SELECT action, was_pending, ai_primary_verdict, final_verdict FROM review_journal`)
	if err != nil {
		return ReviewJournalStats{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var action, primary, final string
		var pending int
		if err := rows.Scan(&action, &pending, &primary, &final); err != nil {
			return ReviewJournalStats{}, err
		}
		st.TotalEvents++
		switch action {
		case "override":
			st.OverrideCount++
			if pending == 1 {
				st.PendingReviewedCount++
			}
			if primary != "" && final != "" {
				st.AIComparedCount++
				if primary == final {
					st.AIAgreedCount++
				}
			}
		case "undo":
			st.UndoCount++
		case "restore":
			st.RestoreCount++
		case "offset":
			st.OffsetChangeCount++
		}
	}
	if err := rows.Err(); err != nil {
		return ReviewJournalStats{}, err
	}
	if st.AIComparedCount > 0 {
		st.AIAgreementRate = float64(st.AIAgreedCount) / float64(st.AIComparedCount)
	}

	recentRows, err := db.Query(
		`SELECT id, created_at, project_id, paper_id, question_id, action,
			ai_primary_verdict, ai_secondary_verdict, final_verdict,
			was_pending, offset_x_mm, offset_y_mm, note
		 FROM review_journal ORDER BY id DESC LIMIT ?`,
		limit,
	)
	if err != nil {
		return ReviewJournalStats{}, err
	}
	defer recentRows.Close()
	for recentRows.Next() {
		var ev ReviewJournalEvent
		var pending int
		if err := recentRows.Scan(
			&ev.ID, &ev.CreatedAt, &ev.ProjectID, &ev.PaperID, &ev.QuestionID, &ev.Action,
			&ev.AIPrimaryVerdict, &ev.AISecondaryVerdict, &ev.FinalVerdict,
			&pending, &ev.OffsetXMM, &ev.OffsetYMM, &ev.Note,
		); err != nil {
			return ReviewJournalStats{}, err
		}
		ev.WasPending = pending == 1
		st.Recent = append(st.Recent, ev)
	}
	return st, recentRows.Err()
}
