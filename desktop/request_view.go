package desktop

import (
	"github.com/egoist/mygo/ui"
)

func (a *App) requestView(c *ui.Context, t *ui.Theme) {
	group, item := a.selected()
	if item == nil {
		ui.Column(c).Grow(1).Center().Children(func() {
			ui.Text(c, "从左侧选择一个请求条目").TextColor(t.TextMuted)
		})
		return
	}

	config := a.workspace.ResolveExecution(group, item)
	ui.Scroll(c).Grow(1).Padding(18).Children(func() {
		ui.Column(c).Gap(16).MaxWidth(820).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, item.Name).FontSize(18).Bold()
				if a.dirty {
					ui.Text(c, "未保存").FontSize(12).TextColor(t.Warning)
				}
			})

			ui.Column(c).Gap(8).Children(func() {
				ui.Text(c, "请求").Bold()
				ui.Row(c).Gap(10).Children(func() {
					method := ui.TextInput(c.Key("method"), &item.Request.Method).Label("方法").Width(120)
					if method.Changed() {
						a.dirty = true
					}
					url := ui.TextInput(c.Key("url"), &item.Request.URL).Label("URL").Grow(1)
					if url.Changed() {
						a.dirty = true
					}
				})
				ui.Textf(c, "请求头 %d 个 · 请求体 %d 字节", len(item.Request.Headers), len(item.Request.Body)).
					FontSize(12).TextColor(t.TextMuted)
			})

			ui.Column(c).Gap(6).Children(func() {
				ui.Text(c, "执行参数").Bold()
				ui.Textf(c, "线程 %d · Ramp-up %d 秒 · 循环 %d · 超时 %d ms · Dry-run %v",
					config.Threads, config.RampUpSeconds, config.Loops, config.RequestTimeoutMs, config.DryRun).
					TextColor(t.TextMuted)
				ui.Text(c, "继承自工作区默认值与直属分组，条目覆盖在后续版本提供").FontSize(12).TextColor(t.TextMuted)
			})

			ui.Column(c).Gap(6).Children(func() {
				ui.Text(c, "用户配置").Bold()
				ui.Textf(c, "用户 %d 个", len(item.Users)).TextColor(t.TextMuted)
				if len(item.Users) > 0 && len(item.Users) < config.Threads {
					ui.Textf(c, "用户数少于线程数（%d < %d），运行会被拒绝", len(item.Users), config.Threads).
						FontSize(12).TextColor(t.Danger)
				}
			})
		})
	})
}
