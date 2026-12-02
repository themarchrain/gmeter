package workbenchdesktop

import (
	"os"
	"path/filepath"

	"gmeter/internal/history"
	"gmeter/internal/localcredential"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Run opens the workbench desktop application and blocks until it exits.
func Run() error {
	settingsPath, pathErr := defaultSettingsPath()
	settings := ModeSettings(NewMemoryModeSettings())
	settingsErr := pathErr
	if pathErr == nil {
		if loaded, err := OpenFileModeSettings(settingsPath); err == nil {
			settings = loaded
		} else {
			settingsErr = err
		}
	}
	historyStore, historyErr := openDefaultHistory()
	app := NewApp(Options{
		Settings:    settings,
		Credentials: localcredential.NewSystemStore(),
		History:     historyStore,
	})
	if settingsErr != nil {
		app.setStatus("本机设置不可用："+settingsErr.Error(), statusError)
	}
	if historyErr != nil {
		app.setStatus("本机历史不可用："+historyErr.Error(), statusError)
	}

	mygo.App.WhenReady(func() {
		mygo.App.SetMenu(app.menu())
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     "gmeter",
			Width:     1280,
			Height:    800,
			MinWidth:  960,
			MinHeight: 640,
			StateKey:  "gmeter-workbench",
			Content:   ui.View(app.view),
		})
		app.attach(win)
		win.OnClose(func(e *mygo.CloseEvent) {
			if app.closing {
				return
			}
			if app.needsCloseConfirmation() {
				e.PreventDefault()
				app.confirm = &confirmState{
					Action:      confirmQuit,
					Title:       "退出 gmeter",
					Message:     "仍有未保存的更改或正在运行的压测，仍要退出吗？",
					ActionLabel: "退出",
				}
				return
			}
			app.stopJobs()
		})
	})
	return mygo.App.Run()
}

func (a *App) attach(win *mygo.Window) {
	a.mu.Lock()
	a.win = win
	a.dispatch = win.Update
	a.mu.Unlock()
}

func (a *App) needsCloseConfirmation() bool {
	return a.dirty || a.draftDirty || a.planDirty || a.loadRunning()
}

func openDefaultHistory() (HistoryStore, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "gmeter", "history.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return history.OpenWithOptions(path, history.Options{})
}

func (a *App) menu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "文件", Submenu: []*mygo.MenuItem{
			{ID: "open", Label: "打开…", Accelerator: "CmdOrCtrl+O", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.OpenWorkspace()
			}},
			{ID: "save", Label: "保存", Accelerator: "CmdOrCtrl+S", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.SaveWorkspace()
			}},
			{ID: "saveAs", Label: "另存为…", Accelerator: "Shift+CmdOrCtrl+S", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.SaveWorkspaceAs()
			}},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleWindowMenu},
	})
}
