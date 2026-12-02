package desktop

import (
	"fmt"
	"strconv"

	"gmeter/internal/workspace"

	"github.com/egoist/mygo/ui"
)

func (a *App) toolbar(c *ui.Context, t *ui.Theme, running bool, status string, kind statusKind) {
	ui.Row(c).Padding(10, 14).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "gmeter").FontSize(16).Bold()
		ui.Spacer(c)
		ui.Text(c, status).TextColor(statusColor(t, kind))
		if ui.Button(c, "校验").Disabled(running).Tooltip("只校验配置，不发送请求").Clicked() {
			a.StartRun(true)
		}
		if running {
			if ui.Button(c, "停止").Clicked() {
				a.StopRun()
			}
			return
		}
		if ui.PrimaryButton(c, "开始").Clicked() {
			a.StartRun(false)
		}
	})
}

func (a *App) summaryRow(c *ui.Context, t *ui.Theme, stats workspace.ResultStats) {
	ui.Row(c).Padding(8, 14).Gap(22).AlignItems(ui.Center).Children(func() {
		stat := func(label, value string, color ui.Color) {
			ui.Column(c).Gap(1).Children(func() {
				ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
				ui.Text(c, value).FontSize(14).TextColor(color)
			})
		}
		stat("请求", strconv.Itoa(stats.Total), t.Text)
		stat("成功", strconv.Itoa(stats.Success), t.Success)
		stat("失败", strconv.Itoa(stats.Failed), t.Danger)
		stat("平均延迟", fmt.Sprintf("%.0f ms", stats.AvgLatencyMs), t.Text)
		stat("P90", fmt.Sprintf("%d ms", stats.P90LatencyMs), t.Text)
		stat("P99", fmt.Sprintf("%d ms", stats.P99LatencyMs), t.Text)
	})
}

func statusColor(t *ui.Theme, kind statusKind) ui.Color {
	switch kind {
	case statusSuccess:
		return t.Success
	case statusError:
		return t.Danger
	default:
		return t.TextMuted
	}
}
