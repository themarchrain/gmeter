package desktop

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"gmeter/internal/engine"
	"gmeter/internal/reporter"
	"gmeter/internal/workspace"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var errNoReport = errors.New("还没有可导出的运行报告")

func jsonFilter() []mygo.FileFilter {
	return []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}}
}

func (a *App) confirmView(c *ui.Context) {
	if a.confirm == nil {
		return
	}
	confirm := a.confirm
	open := true
	choice := ui.AlertDialogWith(c, &open, confirm.Title, confirm.Message,
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: confirm.ActionLabel, Destructive: true},
	)
	switch {
	case choice == 1:
		a.applyConfirm()
	case !open:
		a.confirm = nil
	}
}

// pickOpenWorkspace asks for a workspace file and loads it. It blocks on the
// native dialog, so callers run it off the main thread.
func (a *App) pickOpenWorkspace() {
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
		a.rowsItemID = ""
		a.path = path
		a.setDirty(false)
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
	a.setDirty(false)
	a.setStatus("已保存 "+filepath.Base(a.path), statusSuccess)
}

// SaveWorkspaceAs asks for a path and saves the workspace there. It blocks on
// the native dialog, so callers run it off the main thread.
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
		a.setDirty(false)
		a.setStatus("已保存 "+filepath.Base(path), statusSuccess)
	})
}

func (a *App) reportSnapshot() (*engine.RunResult, *groupRun) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lastResult, a.lastGroup
}

func (a *App) exportAvailable() bool {
	single, group := a.reportSnapshot()
	if group != nil {
		return len(group.Items) > 0
	}
	return single != nil
}

func (a *App) writeReport(path string) error {
	single, group := a.reportSnapshot()
	if group != nil {
		if len(group.Items) == 0 {
			return errNoReport
		}
		data, err := json.MarshalIndent(buildGroupReport(group), "", "  ")
		if err != nil {
			return err
		}
		return os.WriteFile(path, data, 0644)
	}
	if single == nil {
		return errNoReport
	}
	return reporter.Write(single.Report, path)
}

// ExportReport writes the last run's report as JSON.
func (a *App) ExportReport() {
	if !a.exportAvailable() {
		a.setStatus(errNoReport.Error(), statusError)
		return
	}
	_, group := a.reportSnapshot()
	defaultPath := "report.json"
	if group != nil {
		defaultPath = "group-report.json"
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "导出报告",
		DefaultPath: defaultPath,
		Filters:     jsonFilter(),
	})
	if err != nil {
		a.setStatus("导出失败："+err.Error(), statusError)
		return
	}
	if path == "" {
		return
	}
	if err := a.writeReport(path); err != nil {
		a.setStatus("导出失败："+err.Error(), statusError)
		return
	}
	a.setStatus("报告已导出 "+filepath.Base(path), statusSuccess)
}
