package desktop

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gmeter/internal/workspace"

	"github.com/egoist/mygo/ui"
)

func (a *App) requestView(c *ui.Context, t *ui.Theme) {
	group, item := a.selected()
	switch {
	case item != nil:
		a.itemEditor(c, t, group, item)
	case group != nil:
		a.groupEditor(c, t, group)
	default:
		a.workspaceEditor(c, t)
	}
}

func (a *App) itemEditor(c *ui.Context, t *ui.Theme, group *workspace.Group, item *workspace.Item) {
	a.ensureRows(item)
	ui.Scroll(c).Grow(1).Padding(18).Children(func() {
		ui.Column(c).Gap(18).MaxWidth(880).Children(func() {
			a.itemHeader(c, t, item)
			a.requestSection(c, t, item)
			a.userSection(c, t, group, item)
			a.executionSection(c, t, group, item)
			a.copySection(c, t, group, item)
		})
	})
}

func (a *App) itemHeader(c *ui.Context, t *ui.Theme, item *workspace.Item) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		name := ui.TextInput(c.Key("item-name"), &item.Name).Label("请求名称").Grow(1)
		if name.Changed() {
			a.setDirty(true)
		}
		if a.isDirty() {
			ui.Text(c, "未保存").FontSize(12).TextColor(t.Warning)
		}
		if ui.Button(c, "删除请求").Clicked() {
			a.requestDeleteItem()
		}
	})
}

func (a *App) requestSection(c *ui.Context, t *ui.Theme, item *workspace.Item) {
	ui.Column(c).Gap(8).Children(func() {
		ui.Text(c, "请求").Bold()
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			method := item.Request.Method
			ui.Select(c, &method, []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}).
				Label("请求方法").Width(130)
			if method != item.Request.Method {
				item.Request.Method = method
				a.setDirty(true)
			}
			url := ui.TextInput(c.Key("url"), &item.Request.URL).Label("URL").Grow(1)
			if url.Changed() {
				a.setDirty(true)
			}
		})

		ui.Text(c, "请求头").FontSize(12).TextColor(t.TextMuted)
		if a.headerEditor(c, "请求头", &a.headerRows, "req", func() { a.commitRequestHeaders(item) }) {
			a.commitRequestHeaders(item)
			a.setDirty(true)
		}

		body := ui.TextArea(c.Key("body"), &item.Request.Body).Label("请求体").Height(120)
		if body.Changed() {
			a.setDirty(true)
		}
		ui.Textf(c, "请求头 %d 个 · 请求体 %d 字节", len(item.Request.Headers), len(item.Request.Body)).
			FontSize(11).TextColor(t.TextMuted)
	})
}

func (a *App) headerEditor(c *ui.Context, label string, rows *[]headerRow, prefix string, commit func()) bool {
	changed := false
	for i := 0; i < len(*rows); i++ {
		index := i
		row := &(*rows)[i]
		rowLabel := label + " " + strconv.Itoa(index+1)
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			key := ui.TextInput(c.Key(prefix+"-key-"+strconv.Itoa(index)), &row.Key).
				Label(rowLabel + " 键").Width(200).Placeholder("键")
			if key.Changed() {
				changed = true
			}
			value := ui.TextInput(c.Key(prefix+"-value-"+strconv.Itoa(index)), &row.Value).
				Label(rowLabel + " 值").Grow(1).Placeholder("值")
			if value.Changed() {
				changed = true
			}
			ui.Button(c, "✕").Label("删除"+rowLabel).Padding(2, 8).OnClick(func() {
				*rows = append((*rows)[:index], (*rows)[index+1:]...)
				commit()
				a.setDirty(true)
			})
		})
	}
	if ui.Button(c, "添加"+label).Label("添加" + label).Clicked() {
		*rows = append(*rows, headerRow{})
		commit()
		a.setDirty(true)
	}
	return changed
}

func (a *App) userSection(c *ui.Context, t *ui.Theme, group *workspace.Group, item *workspace.Item) {
	exec := a.workspace.ResolveExecution(group, item)
	ui.Column(c).Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "用户配置").Bold()
			ui.Textf(c, "%d 个用户", len(item.Users)).FontSize(12).TextColor(t.TextMuted)
		})
		if len(item.Users) > 0 && len(item.Users) < exec.Threads {
			ui.Textf(c, "用户数少于线程数（%d < %d），运行会被拒绝", len(item.Users), exec.Threads).
				FontSize(12).TextColor(t.Danger)
		}
		for i := range item.Users {
			index := i
			ui.Column(c).Gap(6).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Textf(c, "用户 %d", index+1).Bold().FontSize(13)
					ui.Button(c, "删除").Label(fmt.Sprintf("删除用户 %d", index+1)).Padding(2, 8).OnClick(func() {
						item.Users = append(item.Users[:index], item.Users[index+1:]...)
						a.userRows = append(a.userRows[:index], a.userRows[index+1:]...)
						a.setDirty(true)
					})
				})
				commit := func() {
					if index < len(item.Users) {
						item.Users[index].Headers = headersFromRows(a.userRows[index])
					}
				}
				if a.headerEditor(c, fmt.Sprintf("用户 %d 请求头", index+1), &a.userRows[index], fmt.Sprintf("user%d", index+1), commit) {
					commit()
					a.setDirty(true)
				}
			})
		}
		if ui.Button(c, "添加用户").Clicked() {
			item.Users = append(item.Users, workspace.User{Headers: map[string]string{}})
			a.userRows = append(a.userRows, []headerRow{{}})
			a.setDirty(true)
		}
	})
}

func (a *App) executionSection(c *ui.Context, t *ui.Theme, group *workspace.Group, item *workspace.Item) {
	effective := a.workspace.ResolveExecution(group, item)
	inherited := a.workspace.ResolveExecution(group, nil)
	ui.Column(c).Gap(6).Children(func() {
		ui.Text(c, "执行参数").Bold()
		ui.Textf(c, "生效值：%s · 预计请求 %d", executionSummary(effective), effective.Threads*effective.Loops).
			TextColor(t.TextMuted)
		ui.Textf(c, "工作区默认：%s", executionSummary(a.workspace.DefaultExecution)).
			FontSize(12).TextColor(t.TextMuted)
		ui.Textf(c, "分组覆盖：%s", overridesSummary(group.Execution)).
			FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, "条目覆盖").FontSize(12).TextColor(t.TextMuted)
		a.overrideFields(c, t, "条目", &item.Execution, inherited)
		ui.Text(c, "工作区默认值与分组覆盖可在左侧选择分组后编辑").
			FontSize(11).TextColor(t.TextMuted)
	})
}

func (a *App) groupEditor(c *ui.Context, t *ui.Theme, group *workspace.Group) {
	ui.Scroll(c).Grow(1).Padding(18).Children(func() {
		ui.Column(c).Gap(16).MaxWidth(880).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				name := ui.TextInput(c.Key("group-name"), &group.Name).Label("分组名称").Grow(1)
				if name.Changed() {
					a.setDirty(true)
				}
				if a.isDirty() {
					ui.Text(c, "未保存").FontSize(12).TextColor(t.Warning)
				}
				canDelete := !(a.isTopLevelGroup(group.ID) && len(a.workspace.Groups) <= 1)
				if ui.Button(c, "删除分组").Disabled(!canDelete).Clicked() {
					a.requestDeleteGroup()
				}
			})

			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "添加子分组").Clicked() {
					a.addSubgroup()
				}
				if ui.Button(c, "在分组中添加请求").Clicked() {
					a.addItem()
				}
			})

			effective := a.workspace.ResolveExecution(group, nil)
			ui.Column(c).Gap(6).Children(func() {
				ui.Text(c, "执行参数").Bold()
				ui.Textf(c, "生效值：%s · 预计请求 %d", executionSummary(effective), effective.Threads*effective.Loops).
					TextColor(t.TextMuted)
				ui.Text(c, "工作区默认").FontSize(12).TextColor(t.TextMuted)
				a.defaultExecutionFields(c, t)
				ui.Text(c, "分组覆盖").FontSize(12).TextColor(t.TextMuted)
				a.overrideFields(c, t, "分组", &group.Execution, a.workspace.DefaultExecution)
			})

			ui.Textf(c, "请求 %d 个 · 子分组 %d 个", len(group.Items), len(group.Groups)).
				FontSize(12).TextColor(t.TextMuted)
			ui.Textf(c, "开始将按顺序运行 %d 个直属请求", len(group.Items)).
				FontSize(12).TextColor(t.TextMuted)
		})
	})
}

func (a *App) workspaceEditor(c *ui.Context, t *ui.Theme) {
	ui.Scroll(c).Grow(1).Padding(18).Children(func() {
		ui.Column(c).Gap(16).MaxWidth(880).Children(func() {
			ui.Text(c, "工作区默认执行参数").FontSize(18).Bold()
			a.defaultExecutionFields(c, t)
			if ui.Button(c, "新建分组").Clicked() {
				a.addGroup()
			}
		})
	})
}

func (a *App) defaultExecutionFields(c *ui.Context, t *ui.Theme) {
	exec := &a.workspace.DefaultExecution
	ui.Row(c).Gap(12).Wrap().AlignItems(ui.End).Children(func() {
		a.directIntField(c, "默认线程", &exec.Threads, 1, 1)
		a.directIntField(c, "默认 Ramp-up", &exec.RampUpSeconds, 0, 1)
		a.directIntField(c, "默认循环", &exec.Loops, 1, 1)
		a.directIntField(c, "默认超时", &exec.RequestTimeoutMs, 100, 100)
		box := ui.Checkbox(c, &exec.DryRun, "默认 Dry-run")
		if box.Changed() {
			a.setDirty(true)
		}
	})
}

func (a *App) directIntField(c *ui.Context, label string, field *int, min, step float64) {
	value := float64(*field)
	input := ui.NumberInput(c, &value, min, 1e9, step).Label(label).Width(130)
	if input.Changed() {
		*field = int(value)
		a.setDirty(true)
	}
}

func (a *App) overrideFields(c *ui.Context, t *ui.Theme, prefix string, overrides *workspace.ExecutionOverrides, inherited workspace.ExecutionConfig) {
	ui.Row(c).Gap(12).Wrap().AlignItems(ui.End).Children(func() {
		a.intOverrideField(c, t, prefix, "线程", &overrides.Threads, inherited.Threads, 1, 1)
		a.intOverrideField(c, t, prefix, "Ramp-up", &overrides.RampUpSeconds, inherited.RampUpSeconds, 0, 1)
		a.intOverrideField(c, t, prefix, "循环", &overrides.Loops, inherited.Loops, 1, 1)
		a.intOverrideField(c, t, prefix, "超时", &overrides.RequestTimeoutMs, inherited.RequestTimeoutMs, 100, 100)
		a.boolOverrideField(c, t, prefix, "Dry-run", &overrides.DryRun, inherited.DryRun)
	})
	if overrides.HasOverrides() {
		if ui.Button(c, "清除"+prefix+"覆盖").Clicked() {
			*overrides = workspace.ExecutionOverrides{}
			a.setDirty(true)
		}
	}
}

func (a *App) intOverrideField(c *ui.Context, t *ui.Theme, prefix, name string, field **int, inherited int, min, step float64) {
	value := float64(inherited)
	if *field != nil {
		value = float64(**field)
	}
	ui.Column(c).Gap(2).Children(func() {
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, name).FontSize(12)
			if *field != nil {
				if ui.Button(c, "重置").Label("重置"+prefix+name).Padding(1, 5).Clicked() {
					*field = nil
					a.setDirty(true)
				}
				return
			}
			ui.Textf(c, "继承 %d", inherited).FontSize(11).TextColor(t.TextMuted)
		})
		input := ui.NumberInput(c, &value, min, 1e9, step).Label(prefix + name).Width(130)
		if input.Changed() {
			overridden := int(value)
			*field = &overridden
			a.setDirty(true)
		}
	})
}

func (a *App) boolOverrideField(c *ui.Context, t *ui.Theme, prefix, name string, field **bool, inherited bool) {
	value := inherited
	if *field != nil {
		value = **field
	}
	ui.Column(c).Gap(2).Children(func() {
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, name).FontSize(12)
			if *field != nil {
				if ui.Button(c, "重置").Label("重置"+prefix+name).Padding(1, 5).Clicked() {
					*field = nil
					a.setDirty(true)
				}
				return
			}
			ui.Textf(c, "继承 %v", inherited).FontSize(11).TextColor(t.TextMuted)
		})
		box := ui.Checkbox(c, &value, prefix+name)
		if box.Changed() {
			overridden := value
			*field = &overridden
			a.setDirty(true)
		}
	})
}

func (a *App) copySection(c *ui.Context, t *ui.Theme, group *workspace.Group, item *workspace.Item) {
	names := a.workspace.GroupNames()
	if len(names) == 0 {
		return
	}
	target := a.copyTarget
	if !slices.Contains(names, target) {
		target = group.Name
	}
	ui.Column(c).Gap(6).Children(func() {
		ui.Text(c, "复制请求").Bold()
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Select(c, &target, names).Label("复制目标分组").Width(220)
			a.copyTarget = target
			if ui.Button(c, "复制到选中分组").Clicked() {
				a.copyItemTo(item, a.workspace.FindGroupByName(target))
			}
		})
	})
}

func executionSummary(config workspace.ExecutionConfig) string {
	return fmt.Sprintf("线程 %d · Ramp-up %d 秒 · 循环 %d · 超时 %d ms · Dry-run %v",
		config.Threads, config.RampUpSeconds, config.Loops, config.RequestTimeoutMs, config.DryRun)
}

func overridesSummary(overrides workspace.ExecutionOverrides) string {
	if !overrides.HasOverrides() {
		return "无（全部继承）"
	}
	parts := make([]string, 0, 5)
	if overrides.Threads != nil {
		parts = append(parts, "线程 "+strconv.Itoa(*overrides.Threads))
	}
	if overrides.RampUpSeconds != nil {
		parts = append(parts, "Ramp-up "+strconv.Itoa(*overrides.RampUpSeconds))
	}
	if overrides.Loops != nil {
		parts = append(parts, "循环 "+strconv.Itoa(*overrides.Loops))
	}
	if overrides.RequestTimeoutMs != nil {
		parts = append(parts, "超时 "+strconv.Itoa(*overrides.RequestTimeoutMs))
	}
	if overrides.DryRun != nil {
		parts = append(parts, fmt.Sprintf("Dry-run %v", *overrides.DryRun))
	}
	return strings.Join(parts, " · ")
}
