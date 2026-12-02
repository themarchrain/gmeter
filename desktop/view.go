package desktop

import (
	"github.com/egoist/mygo/ui"
)

func (a *App) view(c *ui.Context) {
	t := c.Theme()
	running, status, kind, traces := a.runState()
	totals := a.totals(traces)

	ui.Column(c).Fill().Background(t.Background).Children(func() {
		a.toolbar(c, t, running, status, kind)
		ui.Divider(c)
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			a.sidebar(c, t)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				a.summaryRow(c, t, totals)
				ui.Divider(c)
				ui.Row(c).PaddingX(14).Children(func() {
					selected := int(a.tab)
					ui.Tabs(c, &selected, "配置", "结果")
					a.tab = tab(selected)
				})
				if a.tab == tabResults {
					a.resultsView(c, t, traces)
					return
				}
				a.requestView(c, t)
			})
		})
	})
	a.confirmView(c)
}
