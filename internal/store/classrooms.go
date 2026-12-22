// Package store 提供纯 Go（免 CGO）的本地持久化：班级 SQLite、项目原子快照与本机偏好配置。
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/subjects"
)

// ErrBuiltinPresetReadOnly 表示尝试覆盖或删除内置学科规则预设。
var ErrBuiltinPresetReadOnly = errors.New("内置学科预设为只读，不能覆盖或删除。")

// DefaultDataDir 返回跨平台本机数据目录（Windows %LOCALAPPDATA%\GradeDesk-go，macOS/Linux 标准配置目录）。
// 使用 GradeDesk-go 与旧版原项目的数据目录隔离，避免互相覆盖。
func DefaultDataDir() (string, error) {
	if runtime.GOOS == "windows" {
		if loc := os.Getenv("LOCALAPPDATA"); loc != "" {
			return filepath.Join(loc, "GradeDesk-go"), nil
		}
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfgDir, "GradeDesk-go"), nil
}

// ClassRegister 管理本地 classrooms.sqlite3，表结构与上游 core/classrooms.py 完全兼容。
type ClassRegister struct {
	path string

	mu sync.Mutex
	db *sql.DB
}

// NewClassRegister 创建班级存储实例。
func NewClassRegister(path string) *ClassRegister {
	return &ClassRegister{path: path}
}

// Path 返回数据库文件路径。
func (r *ClassRegister) Path() string {
	return r.path
}

const classroomSchemaSQL = `
CREATE TABLE IF NOT EXISTS classes (
    id TEXT PRIMARY KEY,
    name TEXT COLLATE NOCASE UNIQUE NOT NULL,
    archived INTEGER NOT NULL DEFAULT 0,
    students TEXT NOT NULL DEFAULT '[]'
);
CREATE TABLE IF NOT EXISTS assignments (
    assignment_id TEXT PRIMARY KEY,
    class_id TEXT NOT NULL REFERENCES classes(id),
    project_id TEXT NOT NULL,
    name TEXT NOT NULL,
    date TEXT NOT NULL,
    total_questions INTEGER NOT NULL,
    source_summary TEXT NOT NULL,
    UNIQUE(project_id, class_id)
);
CREATE TABLE IF NOT EXISTS student_records (
    assignment_id TEXT NOT NULL REFERENCES assignments(assignment_id) ON DELETE CASCADE,
    student_id TEXT NOT NULL,
    student_name TEXT NOT NULL,
    batch_id TEXT NOT NULL,
    question_id TEXT NOT NULL,
    ordinal INTEGER NOT NULL,
    question_type TEXT NOT NULL,
    prompt TEXT NOT NULL,
    expected TEXT NOT NULL,
    transcription TEXT NOT NULL,
    is_blank INTEGER NOT NULL,
    verdict TEXT NOT NULL,
    error_tag TEXT NOT NULL,
    reviewed INTEGER NOT NULL,
    manual_tag INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(assignment_id, student_id, question_id)
);
CREATE INDEX IF NOT EXISTS records_batch ON student_records(assignment_id, batch_id);
CREATE TABLE IF NOT EXISTS student_atom_records (
    id INTEGER PRIMARY KEY,
    class_id TEXT NOT NULL REFERENCES classes(id),
    student_id TEXT NOT NULL,
    assignment_id TEXT NOT NULL REFERENCES assignments(assignment_id) ON DELETE CASCADE,
    batch_id TEXT NOT NULL,
    question_id TEXT NOT NULL,
    grade_band TEXT NOT NULL,
    competency TEXT NOT NULL,
    skill_domain TEXT NOT NULL,
    sub_skill TEXT NOT NULL,
    cognitive_level TEXT NOT NULL,
    theme TEXT NOT NULL,
    atom_type TEXT NOT NULL,
    atom_key TEXT NOT NULL,
    atom_label TEXT NOT NULL,
    expected TEXT NOT NULL,
    actual TEXT NOT NULL,
    is_correct INTEGER NOT NULL,
    error_subtype TEXT NOT NULL,
    recorded_at TEXT NOT NULL,
    target_word TEXT NOT NULL,
    dictation_hint TEXT NOT NULL,
    UNIQUE(assignment_id, batch_id, student_id, question_id, atom_key)
);
CREATE INDEX IF NOT EXISTS atoms_class ON student_atom_records(class_id, student_id);
CREATE INDEX IF NOT EXISTS atoms_batch ON student_atom_records(assignment_id, batch_id);
CREATE TABLE IF NOT EXISTS subject_presets (
    name TEXT PRIMARY KEY,
    version TEXT NOT NULL,
    rule TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS review_journal (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at TEXT NOT NULL,
    project_id TEXT NOT NULL DEFAULT '',
    paper_id TEXT NOT NULL DEFAULT '',
    question_id TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    ai_primary_verdict TEXT NOT NULL DEFAULT '',
    ai_secondary_verdict TEXT NOT NULL DEFAULT '',
    final_verdict TEXT NOT NULL DEFAULT '',
    was_pending INTEGER NOT NULL DEFAULT 0,
    offset_x_mm REAL NOT NULL DEFAULT 0,
    offset_y_mm REAL NOT NULL DEFAULT 0,
    note TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_review_journal_created ON review_journal(created_at DESC);
`

// dbHandle 懒加载并复用同一个 SQLite 连接池，避免每次操作重复打开数据库与建表。
func (r *ClassRegister) dbHandle() (*sql.DB, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.db != nil {
		return r.db, nil
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", r.path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	if _, err := db.Exec("PRAGMA foreign_keys = ON; PRAGMA busy_timeout = 5000; PRAGMA journal_mode = WAL; PRAGMA synchronous = NORMAL;"); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.Exec(classroomSchemaSQL); err != nil {
		_ = db.Close()
		return nil, err
	}
	r.db = db
	return db, nil
}

// Close 关闭已打开的数据库连接；之后再次操作会按需重新打开。
func (r *ClassRegister) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.db == nil {
		return nil
	}
	err := r.db.Close()
	r.db = nil
	return err
}

// List 返回班级列表；数据库尚未创建时返回空切片。
func (r *ClassRegister) List(includeArchived bool) ([]domain.Classroom, error) {
	if _, err := os.Stat(r.path); errors.Is(err, os.ErrNotExist) {
		return []domain.Classroom{}, nil
	}
	db, err := r.dbHandle()
	if err != nil {
		return nil, err
	}

	query := "SELECT id, name, archived, students FROM classes WHERE archived=0 ORDER BY archived, name"
	if includeArchived {
		query = "SELECT id, name, archived, students FROM classes ORDER BY archived, name"
	}
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.Classroom{}
	for rows.Next() {
		var (
			c           domain.Classroom
			archivedInt int
			rawStudents string
		)
		if err := rows.Scan(&c.ID, &c.Name, &archivedInt, &rawStudents); err != nil {
			return nil, err
		}
		c.Archived = archivedInt != 0
		c.Students = []domain.Student{}
		if rawStudents != "" {
			if err := json.Unmarshal([]byte(rawStudents), &c.Students); err != nil {
				return nil, fmt.Errorf("解析班级 %q 名单失败: %w", c.Name, err)
			}
		}
		items = append(items, c)
	}
	return items, rows.Err()
}

// SaveName 新增或重命名班级；classID 为空时新建并返回新 ID。
func (r *ClassRegister) SaveName(name string, classID string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", errors.New("请输入班级名称。")
	}
	db, err := r.dbHandle()
	if err != nil {
		return "", err
	}

	if classID == "" {
		classID = strings.ReplaceAll(uuid.NewString(), "-", "")
		_, err = db.Exec("INSERT INTO classes(id, name) VALUES (?, ?)", classID, trimmed)
	} else {
		_, err = db.Exec("UPDATE classes SET name=? WHERE id=?", trimmed, classID)
	}
	if err != nil {
		if strings.Contains(strings.ToUpper(err.Error()), "UNIQUE") {
			return "", errors.New("已有同名班级（包括已归档班级）。")
		}
		return "", err
	}
	return classID, nil
}

// SetArchived 归档或恢复班级。
func (r *ClassRegister) SetArchived(classID string, archived bool) error {
	db, err := r.dbHandle()
	if err != nil {
		return err
	}
	flag := 0
	if archived {
		flag = 1
	}
	_, err = db.Exec("UPDATE classes SET archived=? WHERE id=?", flag, classID)
	return err
}

// ListSubjectPresets 返回已保存的自定义学科规则预设；数据库尚未创建时返回空切片。
func (r *ClassRegister) ListSubjectPresets() ([]domain.SubjectPack, error) {
	items := []domain.SubjectPack{}
	if _, err := os.Stat(r.path); errors.Is(err, os.ErrNotExist) {
		return items, nil
	}
	db, err := r.dbHandle()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query("SELECT name, version, rule FROM subject_presets ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p domain.SubjectPack
		p.Schema = 1
		if err := rows.Scan(&p.Name, &p.Version, &p.Rule); err != nil {
			return nil, err
		}
		valid, err := subjects.Validate(p)
		if err != nil {
			return nil, fmt.Errorf("自定义学科预设 %q 校验失败: %w", p.Name, err)
		}
		items = append(items, valid)
	}
	return items, rows.Err()
}

// GetSubjectPreset 按名称读取自定义学科预设；不存在时返回 found=false。
func (r *ClassRegister) GetSubjectPreset(name string) (domain.SubjectPack, bool, error) {
	if _, err := os.Stat(r.path); errors.Is(err, os.ErrNotExist) {
		return domain.SubjectPack{}, false, nil
	}
	db, err := r.dbHandle()
	if err != nil {
		return domain.SubjectPack{}, false, err
	}
	p := domain.SubjectPack{Schema: 1, Name: name}
	err = db.QueryRow("SELECT version, rule FROM subject_presets WHERE name=?", name).Scan(&p.Version, &p.Rule)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.SubjectPack{}, false, nil
	}
	if err != nil {
		return domain.SubjectPack{}, false, err
	}
	valid, err := subjects.Validate(p)
	if err != nil {
		return domain.SubjectPack{}, false, fmt.Errorf("自定义学科预设 %q 校验失败: %w", name, err)
	}
	return valid, true, nil
}

// SaveSubjectPreset 校验并新增/更新自定义学科预设；同名内置预设不可覆盖。
func (r *ClassRegister) SaveSubjectPreset(pack domain.SubjectPack) (domain.SubjectPack, error) {
	valid, err := subjects.Validate(pack)
	if err != nil {
		return domain.SubjectPack{}, err
	}
	if isBuiltinSubjectName(valid.Name) {
		return domain.SubjectPack{}, ErrBuiltinPresetReadOnly
	}
	db, err := r.dbHandle()
	if err != nil {
		return domain.SubjectPack{}, err
	}
	_, err = db.Exec(
		`INSERT INTO subject_presets(name, version, rule) VALUES (?, ?, ?)
		 ON CONFLICT(name) DO UPDATE SET version=excluded.version, rule=excluded.rule`,
		valid.Name, valid.Version, valid.Rule,
	)
	if err != nil {
		return domain.SubjectPack{}, err
	}
	return valid, nil
}

// DeleteSubjectPreset 删除自定义学科预设；返回是否存在被删除的记录。
func (r *ClassRegister) DeleteSubjectPreset(name string) (bool, error) {
	if isBuiltinSubjectName(name) {
		return false, ErrBuiltinPresetReadOnly
	}
	if _, err := os.Stat(r.path); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	db, err := r.dbHandle()
	if err != nil {
		return false, err
	}
	res, err := db.Exec("DELETE FROM subject_presets WHERE name=?", name)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func isBuiltinSubjectName(name string) bool {
	for _, p := range subjects.Builtins() {
		if p.Name == name {
			return true
		}
	}
	return false
}

// ReplaceStudents 使用乐观锁更新班级名单，避免多窗口覆盖。
func (r *ClassRegister) ReplaceStudents(current domain.Classroom, next []domain.Student) error {
	if next == nil {
		next = []domain.Student{}
	}
	prev := current.Students
	if prev == nil {
		prev = []domain.Student{}
	}
	prevRaw, err := json.Marshal(prev)
	if err != nil {
		return err
	}
	nextRaw, err := json.Marshal(next)
	if err != nil {
		return err
	}

	db, err := r.dbHandle()
	if err != nil {
		return err
	}

	res, err := db.Exec(
		"UPDATE classes SET students=? WHERE id=? AND archived=0 AND students=?",
		string(nextRaw), current.ID, string(prevRaw),
	)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return errors.New("班级名单已在其他窗口更新。请刷新后重试。")
	}
	return nil
}
