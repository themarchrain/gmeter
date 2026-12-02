package desktop

import (
	"gmeter/internal/workspace"

	"github.com/egoist/mygo/ui"
)

func (a *App) sidebar(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Width(260).Shrink(0).FillHeight().Background(t.Surface).Children(func() {
		ui.Row(c).Padding(10, 14).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "工作区").Bold().Grow(1)
			if ui.Button(c, "+ 组").Label("新建分组").Padding(1, 6).Clicked() {
				a.addGroup()
			}
			if ui.Button(c, "+ 请求").Label("新建请求").Padding(1, 6).Clicked() {
				a.addItem()
			}
		})
		ui.Divider(c)
		ui.Scroll(c).Grow(1).Padding(6).Children(func() {
			ui.Tree(c, func() {
				for i := range a.workspace.Groups {
					a.groupNode(c, &a.workspace.Groups[i])
				}
			})
		})
	})
}

func (a *App) groupNode(c *ui.Context, group *workspace.Group) {
	var open *bool
	value := a.groupOpen(group.ID)
	if len(group.Items) > 0 || len(group.Groups) > 0 {
		open = &value
	}
	node := ui.TreeItem(c.Key(group.ID), group.Name, open, func() {
		for i := range group.Items {
			a.itemNode(c, group, &group.Items[i])
		}
		for i := range group.Groups {
			a.groupNode(c, &group.Groups[i])
		}
	})
	if open != nil {
		a.setGroupOpen(group.ID, value)
	}
	node.Selected(a.selection.Type == workspace.SelectionGroup && a.selection.GroupID == group.ID)
	if node.Clicked() {
		a.selection = workspace.Selection{Type: workspace.SelectionGroup, GroupID: group.ID}
	}
}

func (a *App) itemNode(c *ui.Context, group *workspace.Group, item *workspace.Item) {
	node := ui.TreeItem(c.Key(item.ID), item.Name, nil, nil)
	node.Selected(a.selection.Type == workspace.SelectionItem && a.selection.ItemID == item.ID)
	if node.Clicked() {
		a.selection = workspace.Selection{Type: workspace.SelectionItem, GroupID: group.ID, ItemID: item.ID}
	}
}
