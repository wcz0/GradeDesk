package main

import (
	"os"
	"strings"
	"testing"
)

func TestAppSubjectPresetBindings(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	list, err := app.ListSubjectPresets()
	if err != nil {
		t.Fatalf("ListSubjectPresets failed: %v", err)
	}
	if len(list) != 4 {
		t.Fatalf("expected 4 builtin presets, got %+v", list)
	}
	for _, p := range list {
		if !p.Builtin {
			t.Fatalf("expected builtin preset flagged: %+v", p)
		}
	}

	saved, err := app.SaveSubjectPreset(" 物理 ", " 1.0 ", " 计算题核对单位与有效数字。 ")
	if err != nil {
		t.Fatalf("SaveSubjectPreset failed: %v", err)
	}
	if saved.Builtin || saved.Name != "物理" || saved.Version != "1.0" || saved.Rule != "计算题核对单位与有效数字。" {
		t.Fatalf("unexpected saved preset: %+v", saved)
	}

	validJSON := `{"schema":1,"name":"英语阅读","version":"1.1","rule":"接受同义完整表达。"}`
	imported, err := app.ImportSubjectPackJSON(validJSON)
	if err != nil || imported.Builtin || imported.Name != "英语阅读" {
		t.Fatalf("ImportSubjectPackJSON failed: %+v err=%v", imported, err)
	}

	invalidInputs := []string{
		`{"schema":2,"name":"坏包","version":"1.0","rule":""}`,
		`{"schema":1,"name":"坏包","version":"1.0","rule":"x","extra":true}`,
		`{"schema":1,"name":"数学","version":"1.0","rule":"覆盖内置"}`,
		`{"schema":1,"name":"坏包","version":"1.0","rule":"x\u0001y"}`,
	}
	for _, raw := range invalidInputs {
		if _, err := app.ImportSubjectPackJSON(raw); err == nil {
			t.Fatalf("expected invalid import rejected: %s", raw)
		}
	}
	if _, err := app.SaveSubjectPreset("数学", "1.0", "覆盖内置"); err == nil {
		t.Fatal("expected builtin save rejected")
	}
	if _, err := app.SaveSubjectPreset("", "1.0", ""); err == nil {
		t.Fatal("expected empty name rejected")
	}

	list, err = app.ListSubjectPresets()
	if err != nil || len(list) != 6 {
		t.Fatalf("expected 4 builtin + 2 custom presets, got %+v (err=%v)", list, err)
	}

	pack, err := app.resolveSubjectPack("物理")
	if err != nil || pack == nil || pack.Rule != "计算题核对单位与有效数字。" {
		t.Fatalf("resolveSubjectPack custom failed: %+v err=%v", pack, err)
	}
	pack, err = app.resolveSubjectPack("通用")
	if err != nil || pack == nil || pack.Name != "通用" {
		t.Fatalf("resolveSubjectPack builtin failed: %+v err=%v", pack, err)
	}

	if err := app.classrooms.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	restarted := newAppWithDir(dir)
	t.Cleanup(func() { _ = restarted.classrooms.Close() })
	reloaded, err := restarted.ListSubjectPresets()
	if err != nil || len(reloaded) != 6 {
		t.Fatalf("expected custom presets persisted across restart, got %+v (err=%v)", reloaded, err)
	}
	var customNames []string
	for _, p := range reloaded {
		if !p.Builtin {
			customNames = append(customNames, p.Name)
		}
	}
	if strings.Join(customNames, ",") != "物理,英语阅读" {
		t.Fatalf("unexpected custom preset names after restart: %v", customNames)
	}

	if err := restarted.DeleteSubjectPreset("数学"); err == nil {
		t.Fatal("expected builtin delete rejected")
	}
	if err := restarted.DeleteSubjectPreset("不存在"); err == nil {
		t.Fatal("expected missing preset delete rejected")
	}
	if err := restarted.DeleteSubjectPreset("英语阅读"); err != nil {
		t.Fatalf("DeleteSubjectPreset failed: %v", err)
	}
	list, err = restarted.ListSubjectPresets()
	if err != nil || len(list) != 5 {
		t.Fatalf("expected one custom preset after delete, got %+v (err=%v)", list, err)
	}
}

func TestInvalidSubjectImportDoesNotCreateDatabaseFile(t *testing.T) {
	dir := t.TempDir()
	app := newAppWithDir(dir)
	t.Cleanup(func() { _ = app.classrooms.Close() })

	if _, err := app.ImportSubjectPackJSON(`{"schema":1,"name":"坏包","version":"1.0","rule":"x","extra":1}`); err == nil {
		t.Fatal("expected invalid import rejected")
	}
	if _, err := app.ListSubjectPresets(); err != nil {
		t.Fatalf("ListSubjectPresets failed: %v", err)
	}
	if _, err := os.Stat(app.classrooms.Path()); !os.IsNotExist(err) {
		t.Fatalf("invalid import should not create database, stat err=%v", err)
	}
}
