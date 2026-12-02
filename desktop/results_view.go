package desktop

import (
	"gmeter/internal/workspace"

	"github.com/egoist/mygo/ui"
)

func (a *App) resultsView(c *ui.Context, t *ui.Theme, traces []workspace.Trace) {
	ui.Column(c).Grow(1).Center().Gap(8).Children(func() {
		ui.Text(c, "结果工作台").FontSize(16).Bold()
		if len(traces) == 0 {
			ui.Text(c, "运行后在这里查看请求明细").TextColor(t.TextMuted)
			return
		}
		ui.Textf(c, "已记录 %d 条请求，表格、筛选与详情在后续版本提供", len(traces)).TextColor(t.TextMuted)
	})
}
