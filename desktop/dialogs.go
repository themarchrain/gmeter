package desktop

import (
	"path/filepath"

	"gmeter/internal/reporter"
	"gmeter/internal/workspace"

	"github.com/egoist/mygo"
)

func jsonFilter() []mygo.FileFilter {
	return []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}}
}

// OpenWorkspace asks for a workspace file and loads it.
func (a *App) OpenWorkspace() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   "打开工作区",
		Filters: jsonFilter(),
	})
	if err != nil {
		a.setStatus("打开失败："+err.Error(), statusError)
		return
	}
	if len(paths) == 0 {
		return
	}
	path := paths[0]
	loaded, err := workspace.Load(path)
	if err != nil {
		a.setStatus("打开失败："+err.Error(), statusError)
		return
	}
	a.post(func() {
		a.workspace = loaded
		a.selection = loaded.InitialSelection()
		a.closedGroups = map[string]bool{}
		a.path = path
		a.dirty = false
		a.setStatus("已打开 "+filepath.Base(path), statusSuccess)
	})
}

// SaveWorkspace saves to the current path, asking for one when the workspace
// has none.
func (a *App) SaveWorkspace() {
	if a.path == "" {
		go a.SaveWorkspaceAs()
		return
	}
	if err := workspace.Save(a.path, a.workspace); err != nil {
		a.setStatus("保存失败："+err.Error(), statusError)
		return
	}
	a.dirty = false
	a.setStatus("已保存 "+filepath.Base(a.path), statusSuccess)
}

// SaveWorkspaceAs asks for a path and saves the workspace there.
func (a *App) SaveWorkspaceAs() {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "保存工作区",
		DefaultPath: "workspace.json",
		Filters:     jsonFilter(),
	})
	if err != nil {
		a.setStatus("保存失败："+err.Error(), statusError)
		return
	}
	if path == "" {
		return
	}
	a.post(func() {
		if err := workspace.Save(path, a.workspace); err != nil {
			a.setStatus("保存失败："+err.Error(), statusError)
			return
		}
		a.path = path
		a.dirty = false
		a.setStatus("已保存 "+filepath.Base(path), statusSuccess)
	})
}

// ExportReport writes the last run's report as JSON.
func (a *App) ExportReport() {
	a.mu.Lock()
	result := a.lastResult
	a.mu.Unlock()
	if result == nil {
		a.setStatus("还没有可导出的运行报告", statusError)
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "导出报告",
		DefaultPath: "report.json",
		Filters:     jsonFilter(),
	})
	if err != nil {
		a.setStatus("导出失败："+err.Error(), statusError)
		return
	}
	if path == "" {
		return
	}
	if err := reporter.Write(result.Report, path); err != nil {
		a.setStatus("导出失败："+err.Error(), statusError)
		return
	}
	a.setStatus("报告已导出 "+filepath.Base(path), statusSuccess)
}
