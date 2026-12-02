package workbenchdesktop

import (
	"github.com/egoist/mygo/ui"
)

func (a *App) loadView(c *ui.Context, t *ui.Theme) {
	ui.Scroll(c).Grow(1).Padding(18).Children(func() {
		ui.Column(c).Gap(10).MaxWidth(920).Children(func() {
			ui.Text(c, "负载方案").FontSize(18).Bold()
			ui.Text(c, "压测工作台将在下一步接入方案编辑、运行与结果查看。").
				FontSize(12).TextColor(t.TextMuted)
		})
	})
}

func (a *App) loadSidebar(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Padding(10, 14).Gap(6).Children(func() {
		ui.Text(c, "压测方案").Bold()
		ui.Text(c, "从 API 调试创建方案后在这里运行。").
			FontSize(12).TextColor(t.TextMuted)
	})
}

func (a *App) loadRunning() bool {
	return false
}
