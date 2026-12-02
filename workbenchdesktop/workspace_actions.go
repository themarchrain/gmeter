package workbenchdesktop

import (
	"path/filepath"
	"strings"

	"gmeter/internal/history"
	"gmeter/internal/workbench"
)

// OpenWorkspace asks for a workspace file and loads it.
func (a *App) OpenWorkspace() {
	if a.dirty || a.draftDirty {
		a.confirm = &confirmState{
			Action:      confirmOpenWorkspace,
			Title:       "打开工作区",
			Message:     "未保存的更改将丢失，是否继续？",
			ActionLabel: "继续",
		}
		return
	}
	a.beginOpen()
}

func (a *App) beginOpen() {
	a.startJob(func() {
		path, err := a.dialogs.OpenWorkspace()
		if err != nil {
			a.post(func() { a.setStatus("打开失败："+err.Error(), statusError) })
			return
		}
		if path == "" {
			return
		}
		opened, err := workbench.Open(path)
		if err != nil {
			a.post(func() { a.setStatus("打开失败："+err.Error(), statusError) })
			return
		}
		a.post(func() { a.adoptOpened(opened) })
	})
}

func (a *App) adoptOpened(opened workbench.OpenedWorkspace) {
	a.workspace = opened.Workspace
	a.opened = opened
	a.dirty = false
	a.envVarText = make(map[string]string)
	a.resetDraft()
	if opened.RequiresSaveAs {
		a.setStatus("已打开旧版工作区，旧版文件只读，请另存为", statusNeutral)
		return
	}
	a.setStatus("已打开 "+filepath.Base(opened.Path), statusSuccess)
}

// SaveWorkspace writes to the current path, asking for a new one when needed.
func (a *App) SaveWorkspace() {
	if a.opened.RequiresSaveAs || a.opened.Path == "" {
		a.SaveWorkspaceAs()
		return
	}
	opened := a.opened
	a.startJob(func() {
		err := workbench.Save(opened)
		a.post(func() {
			if err != nil {
				a.setStatus("保存失败："+err.Error(), statusError)
				return
			}
			a.dirty = false
			a.setStatus("已保存 "+filepath.Base(opened.Path), statusSuccess)
		})
	})
}

// SaveWorkspaceAs asks for a destination and writes the workspace there.
func (a *App) SaveWorkspaceAs() {
	defaultPath := a.opened.Path
	if defaultPath == "" {
		defaultPath = "workspace.json"
	}
	opened := a.opened
	a.startJob(func() {
		path, err := a.dialogs.SaveWorkspace(defaultPath)
		if err != nil {
			a.post(func() { a.setStatus("另存失败："+err.Error(), statusError) })
			return
		}
		if path == "" {
			a.post(func() { a.setStatus("已取消另存", statusNeutral) })
			return
		}
		if err := workbench.SaveAs(opened, path); err != nil {
			a.post(func() { a.setStatus("另存失败："+err.Error(), statusError) })
			return
		}
		a.post(func() {
			opened.Path = path
			opened.Format = workbench.FormatV3
			opened.RequiresSaveAs = false
			a.opened = opened
			a.dirty = false
			a.setStatus("已另存为 "+filepath.Base(path), statusSuccess)
		})
	})
}

func (a *App) newDraft() {
	a.draft = workbench.Request{ID: workbench.NewID(), Name: "新建请求", Method: "GET"}
	a.savedID = ""
	a.draftDirty = false
	a.debugResult = nil
	a.importOpen = false
}

func (a *App) selectRequest(id string) {
	request := a.workspace.FindRequest(id)
	if request == nil {
		return
	}
	a.draft = request.Clone()
	a.savedID = request.ID
	a.draftDirty = false
	a.debugResult = nil
}

func (a *App) saveDraft() {
	if strings.TrimSpace(a.draft.Name) == "" {
		a.draft.Name = "未命名请求"
	}
	if a.draft.ID == "" {
		a.draft.ID = workbench.NewID()
	}
	clone := a.draft.Clone()
	replaced := false
	for i := range a.workspace.Requests {
		if a.workspace.Requests[i].ID == clone.ID {
			a.workspace.Requests[i] = clone
			replaced = true
			break
		}
	}
	if !replaced {
		a.workspace.Requests = append(a.workspace.Requests, clone)
	}
	a.savedID = clone.ID
	a.draftDirty = false
	a.dirty = true
	a.setStatus("请求已保存到工作区", statusSuccess)
}

func (a *App) requestDeleteDraft() {
	name := a.draft.Name
	if name == "" {
		name = "未命名请求"
	}
	a.confirm = &confirmState{
		Action:      confirmDeleteRequest,
		Title:       "删除请求",
		Message:     "确定删除“" + name + "”吗？引用它的压测方案将无法运行。",
		ActionLabel: "删除",
	}
}

func (a *App) deleteDraft() {
	if a.savedID == "" {
		a.newDraft()
		return
	}
	if a.workspace.DeleteRequest(a.savedID) {
		a.dirty = true
		a.newDraft()
		a.setStatus("请求已删除", statusNeutral)
	}
}

func (a *App) requestCreatePlan() {
	if a.savedID == "" || a.draftDirty {
		a.confirm = &confirmState{
			Action:      confirmCreatePlan,
			Title:       "保存请求并创建压测方案",
			Message:     "当前请求有未保存的修改，创建方案前会先保存请求。",
			ActionLabel: "保存并创建",
		}
		return
	}
	a.createLoadPlan()
}

func (a *App) createLoadPlan() {
	a.saveDraft()
	requestID := a.draft.ID
	plan := workbench.LoadPlan{
		ID:        workbench.NewID(),
		Name:      a.draft.Name + " 方案",
		RequestID: requestID,
	}
	a.workspace.LoadPlans = append(a.workspace.LoadPlans, plan)
	a.dirty = true
	a.selectPlan(plan.ID)
	a.setStatus("已创建压测方案", statusSuccess)
	a.setMode(ModeLoad)
}

func (a *App) applyConfirm() {
	if a.confirm == nil {
		return
	}
	confirm := a.confirm
	a.confirm = nil
	switch confirm.Action {
	case confirmCreatePlan:
		a.createLoadPlan()
	case confirmOpenWorkspace:
		a.beginOpen()
	case confirmDeleteRequest:
		a.deleteDraft()
	case confirmDeletePlan:
		a.deleteLoadPlan()
	case confirmClearHistoryBodies:
		a.clearHistory(history.ClearBodies)
	case confirmClearHistoryAll:
		a.clearHistory(history.ClearAll)
	case confirmQuit:
		a.allowClose()
	}
}

func (a *App) allowClose() {
	a.closing = true
	a.mu.Lock()
	win := a.win
	a.mu.Unlock()
	if win != nil {
		win.Close()
	}
}
