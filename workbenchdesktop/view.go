package workbenchdesktop

import (
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

func (a *App) view(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Background(t.Background).Children(func() {
		a.toolbar(c, t)
		ui.Divider(c)
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			a.sidebar(c, t)
			ui.Divider(c)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				a.modeBar(c, t)
				ui.Divider(c)
				if a.historyKind != "" {
					a.historyView(c, t)
					return
				}
				if a.mode == ModeLoad {
					a.loadView(c, t)
					return
				}
				a.debugView(c, t)
			})
		})
		ui.Divider(c)
		a.statusBar(c, t)
	})
	a.confirmView(c)
}

func (a *App) toolbar(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Padding(10, 14).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "gmeter").Bold().FontSize(16)
		ui.Text(c, a.workspaceTitle()).FontSize(12).TextColor(t.TextMuted)
		if a.dirty || a.draftDirty {
			ui.Text(c, "未保存").FontSize(12).TextColor(t.Warning)
		}
		if a.opened.RequiresSaveAs {
			ui.Text(c, "旧版文件只读，请另存为").FontSize(12).TextColor(t.Warning)
		}
		ui.Spacer(c)
		if ui.Button(c, "打开工作区").Clicked() {
			a.OpenWorkspace()
		}
		if ui.Button(c, "保存工作区").Clicked() {
			a.SaveWorkspace()
		}
		if ui.Button(c, "另存为").Clicked() {
			a.SaveWorkspaceAs()
		}
	})
}

func (a *App) workspaceTitle() string {
	if a.opened.Path == "" {
		return "未保存的工作区"
	}
	return filepath.Base(a.opened.Path)
}

func (a *App) modeBar(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Padding(8, 14).Gap(6).AlignItems(ui.Center).Children(func() {
		api := ui.Button(c, "API 调试")
		if a.mode == ModeAPI {
			api.Background(t.Accent).TextColor(t.AccentText)
		}
		if api.Clicked() {
			a.setMode(ModeAPI)
		}
		load := ui.Button(c, "压测工作台")
		if a.mode == ModeLoad {
			load.Background(t.Accent).TextColor(t.AccentText)
		}
		if load.Clicked() {
			a.setMode(ModeLoad)
		}
		ui.Spacer(c)
		if a.loadRunning() {
			if ui.Button(c, "停止压测").Clicked() {
				a.stopLoad()
			}
			ui.Text(c, "压测会话").FontSize(12).TextColor(t.Warning)
		} else if a.loadResultSnapshot() != nil || a.liveSummarySnapshot().TotalRequests > 0 {
			ui.Text(c, "压测会话").FontSize(12).TextColor(t.TextMuted)
		}
	})
}

func (a *App) sidebar(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Width(260).Shrink(0).FillHeight().Background(t.Surface).Children(func() {
		if a.mode == ModeLoad {
			a.loadSidebar(c, t)
			return
		}
		ui.Row(c).Padding(10, 14).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "请求列表").Bold().Grow(1)
			if ui.Button(c, "新建请求").Label("新建请求").Padding(1, 6).Clicked() {
				a.newDraft()
			}
		})
		ui.Divider(c)
		ui.Scroll(c).Grow(1).Padding(6).Children(func() {
			ui.Column(c).Gap(4).Children(func() {
				if len(a.workspace.Requests) == 0 {
					ui.Text(c, "还没有请求").FontSize(12).TextColor(t.TextMuted)
				}
				for i := range a.workspace.Requests {
					request := &a.workspace.Requests[i]
					name := request.Name
					if name == "" {
						name = "未命名请求"
					}
					button := ui.Button(c, name).Label(name)
					if request.ID == a.savedID {
						button.Background(t.SurfacePressed)
					}
					if button.Clicked() {
						a.selectRequest(request.ID)
					}
				}
			})
		})
		a.historyButtons(c, t)
	})
}

func (a *App) statusBar(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Padding(6, 14).AlignItems(ui.Center).Children(func() {
		color := t.TextMuted
		switch a.statusKind {
		case statusSuccess:
			color = t.Success
		case statusError:
			color = t.Danger
		}
		ui.Text(c, a.status).FontSize(12).TextColor(color)
	})
}

func (a *App) confirmView(c *ui.Context) {
	if a.confirm == nil {
		return
	}
	confirm := a.confirm
	open := true
	choice := ui.AlertDialogWith(c, &open, confirm.Title, confirm.Message,
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: confirm.ActionLabel},
	)
	switch {
	case choice == 1:
		a.applyConfirm()
	case !open:
		a.confirm = nil
	}
}
