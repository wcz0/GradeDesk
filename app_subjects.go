package main

import (
	"errors"
	"strings"

	"github.com/wcz0/gradedesk/internal/domain"
	"github.com/wcz0/gradedesk/internal/subjects"
)

// ── 学科规则 ──

// SubjectPreset 描述可展示的学科规则预设（内置只读或自定义 SQLite 持久化）。
type SubjectPreset struct {
	Schema  int    `json:"schema"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Rule    string `json:"rule"`
	Builtin bool   `json:"builtin"`
}

// ListSubjectPresets 返回内置预设与自定义学科规则预设。
func (a *App) ListSubjectPresets() ([]SubjectPreset, error) {
	custom, err := a.classrooms.ListSubjectPresets()
	if err != nil {
		return nil, err
	}
	builtins := subjects.Builtins()
	items := make([]SubjectPreset, 0, len(builtins)+len(custom))
	for _, p := range builtins {
		items = append(items, subjectPresetFromPack(p, true))
	}
	for _, p := range custom {
		items = append(items, subjectPresetFromPack(p, false))
	}
	return items, nil
}

// ValidateSubjectPackJSON 校验上传的学科规则包 JSON 内容。
func (a *App) ValidateSubjectPackJSON(raw string) (domain.SubjectPack, error) {
	return subjects.ValidateJSON([]byte(raw))
}

// SaveSubjectPreset 通过表单字段校验并保存自定义学科规则预设到 SQLite。
func (a *App) SaveSubjectPreset(name, version, rule string) (SubjectPreset, error) {
	pack := domain.SubjectPack{
		Schema:  1,
		Name:    strings.TrimSpace(name),
		Version: strings.TrimSpace(version),
		Rule:    strings.TrimSpace(rule),
	}
	saved, err := a.classrooms.SaveSubjectPreset(pack)
	if err != nil {
		return SubjectPreset{}, err
	}
	return subjectPresetFromPack(saved, false), nil
}

// ImportSubjectPackJSON 严格校验 JSON 规则包并保存为自定义预设。
func (a *App) ImportSubjectPackJSON(raw string) (SubjectPreset, error) {
	pack, err := subjects.ValidateJSON([]byte(raw))
	if err != nil {
		return SubjectPreset{}, err
	}
	saved, err := a.classrooms.SaveSubjectPreset(pack)
	if err != nil {
		return SubjectPreset{}, err
	}
	return subjectPresetFromPack(saved, false), nil
}

// DeleteSubjectPreset 删除自定义学科预设；内置预设只读不可删。
func (a *App) DeleteSubjectPreset(name string) error {
	found, err := a.classrooms.DeleteSubjectPreset(strings.TrimSpace(name))
	if err != nil {
		return err
	}
	if !found {
		return errors.New("未找到该自定义学科预设。")
	}
	return nil
}

func subjectPresetFromPack(pack domain.SubjectPack, builtin bool) SubjectPreset {
	return SubjectPreset{
		Schema:  pack.Schema,
		Name:    pack.Name,
		Version: pack.Version,
		Rule:    pack.Rule,
		Builtin: builtin,
	}
}

func (a *App) resolveSubjectPack(name string) (*domain.SubjectPack, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	builtins := subjects.Builtins()
	for i := range builtins {
		if builtins[i].Name == name {
			copied := builtins[i]
			return &copied, nil
		}
	}
	pack, found, err := a.classrooms.GetSubjectPreset(name)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	return &pack, nil
}
