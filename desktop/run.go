package desktop

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Run opens the desktop application and blocks until it exits.
func Run() error {
	app := NewApp()
	mygo.App.WhenReady(func() {
		mygo.App.SetMenu(app.menu())
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     "gmeter",
			Width:     1280,
			Height:    800,
			MinWidth:  960,
			MinHeight: 640,
			StateKey:  "gmeter-main",
			Content:   ui.View(app.view),
		})
		app.attach(win)
		win.OnClose(func(e *mygo.CloseEvent) {
			if app.isDirty() && !app.allowClose {
				e.PreventDefault()
				app.confirm = &confirmState{
					Action:      confirmQuit,
					Title:       "退出 gmeter",
					Message:     "未保存的更改将丢失，仍要退出吗？",
					ActionLabel: "退出",
				}
				return
			}
			app.StopRun()
		})
	})
	return mygo.App.Run()
}

func (a *App) menu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "文件", Submenu: []*mygo.MenuItem{
			{ID: "open", Label: "打开…", Accelerator: "CmdOrCtrl+O", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.requestOpen()
			}},
			{ID: "save", Label: "保存", Accelerator: "CmdOrCtrl+S", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.SaveWorkspace()
			}},
			{ID: "saveAs", Label: "另存为…", Accelerator: "Shift+CmdOrCtrl+S", Click: func(*mygo.MenuItem, *mygo.Window) {
				go a.SaveWorkspaceAs()
			}},
			mygo.Separator(),
			{ID: "export", Label: "导出报告…", Accelerator: "CmdOrCtrl+E", Click: func(*mygo.MenuItem, *mygo.Window) {
				go a.ExportReport()
			}},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: "运行", Submenu: []*mygo.MenuItem{
			{ID: "start", Label: "开始", Accelerator: "CmdOrCtrl+R", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.StartRun(false)
			}},
			{ID: "stop", Label: "停止", Accelerator: "CmdOrCtrl+.", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.StopRun()
			}},
			mygo.Separator(),
			{ID: "validate", Label: "校验配置", Accelerator: "Shift+CmdOrCtrl+R", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.StartRun(true)
			}},
		}},
		{Role: mygo.RoleWindowMenu},
	})
}
