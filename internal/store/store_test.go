package store

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/subjects"
)

func TestDefaultDataDirUsesGradeDeskGo(t *testing.T) {
	dir, err := DefaultDataDir()
	if err != nil {
		t.Fatalf("DefaultDataDir failed: %v", err)
	}
	if filepath.Base(dir) != "GradeDesk-go" {
		t.Fatalf("expected data dir base GradeDesk-go, got %q", dir)
	}
	if runtime.GOOS == "windows" {
		loc := t.TempDir()
		t.Setenv("LOCALAPPDATA", loc)
		dir, err = DefaultDataDir()
		if err != nil {
			t.Fatalf("DefaultDataDir failed: %v", err)
		}
		if want := filepath.Join(loc, "GradeDesk-go"); dir != want {
			t.Fatalf("expected %q, got %q", want, dir)
		}
	}
}

func TestClassRegisterCRUDAndOptimisticLock(t *testing.T) {
	reg := NewClassRegister(filepath.Join(t.TempDir(), "classrooms.sqlite3"))
	t.Cleanup(func() { _ = reg.Close() })

	items, err := reg.List(false)
	if err != nil || len(items) != 0 {
		t.Fatalf("expected empty list before DB exists, got %v (err=%v)", items, err)
	}

	id, err := reg.SaveName(" 四年级一班 ", "")
	if err != nil {
		t.Fatalf("SaveName failed: %v", err)
	}
	if _, err := reg.SaveName("四年级一班", ""); err == nil {
		t.Fatal("expected duplicate class name error")
	}

	items, err = reg.List(false)
	if err != nil || len(items) != 1 || items[0].ID != id || items[0].Name != "四年级一班" {
		t.Fatalf("unexpected classes: %+v (err=%v)", items, err)
	}

	// 更新名单成功，旧快照再次更新应触发乐观锁失败。
	next := []domain.Student{{ID: "s1", Name: "张三", Number: "01"}}
	if err := reg.ReplaceStudents(items[0], next); err != nil {
		t.Fatalf("ReplaceStudents failed: %v", err)
	}
	if err := reg.ReplaceStudents(items[0], []domain.Student{{ID: "s2", Name: "李四"}}); err == nil {
		t.Fatal("expected optimistic lock conflict")
	}

	// 归档后默认列表不再出现，但 includeArchived=true 可见。
	if err := reg.SetArchived(id, true); err != nil {
		t.Fatalf("SetArchived failed: %v", err)
	}
	active, _ := reg.List(false)
	all, _ := reg.List(true)
	if len(active) != 0 || len(all) != 1 || !all[0].Archived {
		t.Fatalf("archive check failed: active=%d all=%+v", len(active), all)
	}
}

func TestClassRegisterReusesHandleAndReopens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "classrooms.sqlite3")
	reg := NewClassRegister(path)
	if _, err := reg.SaveName("三年级二班", ""); err != nil {
		t.Fatalf("SaveName failed: %v", err)
	}
	db1, err := reg.dbHandle()
	if err != nil {
		t.Fatalf("dbHandle failed: %v", err)
	}
	db2, err := reg.dbHandle()
	if err != nil || db1 != db2 {
		t.Fatalf("expected persistent db handle reuse, got err=%v same=%v", err, db1 == db2)
	}
	if err := reg.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	reopened := NewClassRegister(path)
	t.Cleanup(func() { _ = reopened.Close() })
	items, err := reopened.List(false)
	if err != nil || len(items) != 1 || items[0].Name != "三年级二班" {
		t.Fatalf("expected persisted class after reopen, got %+v (err=%v)", items, err)
	}
}

func TestProjectSaveLoadPreservesExtraFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.gradedesk")
	p := domain.NewProject()
	p.Notes = "单元测试项目"
	p.Revision = 3
	pack := subjects.Preset("数学", "接受等值分数")
	p.SubjectPack = &pack
	p.Extra["history_ref"] = json.RawMessage(`"history/v1.json"`)

	if err := SaveProject(path, p); err != nil {
		t.Fatalf("SaveProject failed: %v", err)
	}
	loaded, err := LoadProject(path)
	if err != nil {
		t.Fatalf("LoadProject failed: %v", err)
	}
	if loaded.Notes != p.Notes || loaded.Revision != 3 || loaded.SubjectPack == nil || loaded.SubjectPack.Name != "数学" {
		t.Fatalf("loaded project mismatch: %+v", loaded)
	}
	if string(loaded.Extra["history_ref"]) != `"history/v1.json"` {
		t.Fatalf("expected extra field preserved, got %q", string(loaded.Extra["history_ref"]))
	}
}

func TestSubjectPresetPersistenceAndValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "classrooms.sqlite3")
	reg := NewClassRegister(path)
	t.Cleanup(func() { _ = reg.Close() })

	if items, err := reg.ListSubjectPresets(); err != nil || len(items) != 0 {
		t.Fatalf("expected empty custom presets before DB creation, got %+v (err=%v)", items, err)
	}

	created, err := reg.SaveSubjectPreset(subjects.Preset("科学实验", "按实验步骤与结论要点判分。"))
	if err != nil {
		t.Fatalf("SaveSubjectPreset failed: %v", err)
	}
	if created.Name != "科学实验" || created.Version != "1.0" {
		t.Fatalf("unexpected saved preset: %+v", created)
	}

	updated := domain.SubjectPack{Schema: 1, Name: "科学实验", Version: "1.2", Rule: "更新后的实验规则。"}
	if _, err := reg.SaveSubjectPreset(updated); err != nil {
		t.Fatalf("upsert updated preset failed: %v", err)
	}

	if _, err := reg.SaveSubjectPreset(subjects.Preset("数学", "不能覆盖内置预设。")); err == nil {
		t.Fatal("expected builtin preset name rejected")
	}
	if _, err := reg.SaveSubjectPreset(domain.SubjectPack{Schema: 2, Name: "坏预设", Version: "1.0", Rule: ""}); err == nil {
		t.Fatal("expected invalid schema rejected")
	}
	if _, err := reg.SaveSubjectPreset(domain.SubjectPack{Schema: 1, Name: "坏预设", Version: "1.0", Rule: "a\x01b"}); err == nil {
		t.Fatal("expected control character rejected")
	}

	if err := reg.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	reopened := NewClassRegister(path)
	t.Cleanup(func() { _ = reopened.Close() })
	items, err := reopened.ListSubjectPresets()
	if err != nil || len(items) != 1 {
		t.Fatalf("expected one persisted custom preset after reopen, got %+v (err=%v)", items, err)
	}
	if items[0].Version != "1.2" || items[0].Rule != "更新后的实验规则。" {
		t.Fatalf("unexpected persisted preset: %+v", items[0])
	}
	got, found, err := reopened.GetSubjectPreset("科学实验")
	if err != nil || !found || got.Version != "1.2" {
		t.Fatalf("GetSubjectPreset failed: got=%+v found=%v err=%v", got, found, err)
	}
	if _, found, err := reopened.GetSubjectPreset("不存在"); err != nil || found {
		t.Fatalf("expected missing preset, found=%v err=%v", found, err)
	}
	if deleted, err := reopened.DeleteSubjectPreset("数学"); err == nil || deleted {
		t.Fatalf("expected builtin delete rejected, deleted=%v err=%v", deleted, err)
	}
	if deleted, err := reopened.DeleteSubjectPreset("科学实验"); err != nil || !deleted {
		t.Fatalf("expected custom preset deleted, deleted=%v err=%v", deleted, err)
	}
	if deleted, err := reopened.DeleteSubjectPreset("科学实验"); err != nil || deleted {
		t.Fatalf("expected second delete no-op, deleted=%v err=%v", deleted, err)
	}
	if items, err := reopened.ListSubjectPresets(); err != nil || len(items) != 0 {
		t.Fatalf("expected no presets after delete, got %+v (err=%v)", items, err)
	}
}

func TestPrefStoreAtomicUpdate(t *testing.T) {
	s := NewPrefStore(filepath.Join(t.TempDir(), "prefs.json"))
	if err := s.Update(map[string]any{"default_subject": "英语 v1.0", "paper": "A4"}); err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	got := s.Read()
	if got["default_subject"] != "英语 v1.0" || got["paper"] != "A4" {
		t.Fatalf("unexpected prefs: %+v", got)
	}
	if err := s.Update(map[string]any{"paper": nil}); err != nil {
		t.Fatalf("delete key failed: %v", err)
	}
	if _, exists := s.Read()["paper"]; exists {
		t.Fatal("expected paper key deleted")
	}
}
