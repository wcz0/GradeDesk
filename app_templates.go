package main

import (
	"errors"
	"strings"

	"github.com/wcz0/gradedesk/internal/store"
)

func (a *App) templateStore() *store.TemplateStore {
	return store.NewTemplateStore(a.dataDir)
}

// ListPaperTemplates 返回所有已保存的可复用试卷模板。
func (a *App) ListPaperTemplates() []store.PaperTemplate {
	return a.templateStore().List()
}

// SaveCurrentAsTemplate 将当前作业的纸型、学科与题框答案保存为可复用模板。
func (a *App) SaveCurrentAsTemplate(name string) (store.PaperTemplate, error) {
	ws := a.state.LoadWorkspace()
	if len(ws.Questions) == 0 {
		return store.PaperTemplate{}, errors.New("当前作业还没有题目，无法保存为模板。")
	}
	return a.templateStore().Save(store.PaperTemplate{
		Name:        strings.TrimSpace(name),
		SubjectName: ws.SubjectName,
		Paper:       ws.Paper,
		Questions:   ws.Questions,
	})
}

// ApplyPaperTemplate 将已保存模板套用到当前作业工作区（清空旧批改结果，保留已导入底图）。
func (a *App) ApplyPaperTemplate(templateID string) (store.WorkspaceState, error) {
	tpl, ok := a.templateStore().Get(strings.TrimSpace(templateID))
	if !ok {
		return store.WorkspaceState{}, errors.New("未找到对应的试卷模板。")
	}
	a.papersMu.Lock()
	defer a.papersMu.Unlock()
	ws := a.state.LoadWorkspace()
	ws.Paper = tpl.Paper
	if tpl.SubjectName != "" {
		ws.SubjectName = tpl.SubjectName
	}
	ws.Questions = tpl.Questions
	ws.Results = nil
	ws.LastRunMode = ""
	ws.UpdatedAt = nowStamp()
	if err := a.saveWorkspace(ws); err != nil {
		return store.WorkspaceState{}, err
	}
	return ws, nil
}

// DeletePaperTemplate 删除指定 ID 的试卷模板。
func (a *App) DeletePaperTemplate(templateID string) error {
	_, err := a.templateStore().Delete(strings.TrimSpace(templateID))
	return err
}
