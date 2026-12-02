package workbenchdesktop

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"gmeter/internal/history"
	"gmeter/internal/workbench"

	"github.com/egoist/mygo/ui"
)

func (a *App) loadView(c *ui.Context, t *ui.Theme) {
	ui.Scroll(c).Grow(1).Padding(18).Children(func() {
		ui.Column(c).Gap(12).MaxWidth(960).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "负载方案").FontSize(18).Bold().Grow(1)
				if ui.Button(c, "新建方案").Clicked() {
					a.newLoadPlan()
				}
				if ui.Button(c, "保存方案").Clicked() {
					a.saveLoadPlan()
				}
				if ui.Button(c, "删除方案").Clicked() {
					a.requestDeletePlan()
				}
			})
			if a.planDraft.ID == "" {
				ui.Text(c, "从空工作区开始：点击“新建方案”，填写请求目标后保存并运行。").
					TextColor(t.TextMuted)
				return
			}
			a.loadPlanEditor(c, t)
			a.loadRunControls(c, t)
			a.loadResults(c, t)
		})
	})
}

func (a *App) loadSidebar(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Width(260).Shrink(0).FillHeight().Background(t.Surface).Children(func() {
		ui.Row(c).Padding(10, 14).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "压测方案").Bold().Grow(1)
			if ui.Button(c, "新建方案").Label("新建方案").Padding(1, 6).Clicked() {
				a.newLoadPlan()
			}
			if ui.Button(c, "新建分组").Label("新建分组").Padding(1, 6).Clicked() {
				a.newLoadGroup()
			}
		})
		ui.Divider(c)
		ui.Scroll(c).Grow(1).Padding(6).Children(func() {
			ui.Column(c).Gap(4).Children(func() {
				if len(a.workspace.LoadPlans) == 0 {
					ui.Text(c, "还没有方案").FontSize(12).TextColor(t.TextMuted)
				}
				for i := range a.workspace.LoadPlans {
					plan := &a.workspace.LoadPlans[i]
					name := plan.Name
					if name == "" {
						name = "未命名方案"
					}
					button := ui.Button(c, name).Label(name)
					if plan.ID == a.planDraft.ID {
						button.Background(t.SurfacePressed)
					}
					if button.Clicked() {
						a.selectPlan(plan.ID)
					}
				}
				if len(a.workspace.LoadGroups) > 0 {
					ui.Divider(c)
					ui.Text(c, "压测组").FontSize(12).TextColor(t.TextMuted)
					a.loadGroupButtons(c, t, a.workspace.LoadGroups)
				}
			})
		})
		a.historyButtons(c, t)
	})
}

func (a *App) loadGroupButtons(c *ui.Context, t *ui.Theme, groups []workbench.LoadGroup) {
	for i := range groups {
		group := &groups[i]
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, group.Name).FontSize(12).Grow(1)
			ui.Button(c, "运行组").Label("运行组 "+group.Name).Padding(1, 5).OnClick(func() {
				a.startGroupLoad(group.ID, group.Name)
			})
		})
		a.loadGroupButtons(c, t, group.Groups)
	}
}

func (a *App) historyButtons(c *ui.Context, t *ui.Theme) {
	ui.Divider(c)
	ui.Column(c).Padding(8, 12).Gap(4).Children(func() {
		ui.Text(c, "本机历史").FontSize(12).TextColor(t.TextMuted)
		ui.Row(c).Gap(6).Children(func() {
			if ui.Button(c, "调试历史").Clicked() {
				a.showHistory(history.KindDebug)
			}
			if ui.Button(c, "压测历史").Clicked() {
				a.showHistory(history.KindLoad)
			}
		})
	})
}

func (a *App) loadPlanEditor(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			name := ui.TextInput(c, &a.planDraft.Name).Label("方案名称").Grow(1)
			if name.Changed() {
				a.markPlanDirty()
			}
			if a.planDirty || !a.planSaved {
				ui.Text(c, "方案未保存").FontSize(12).TextColor(t.Warning)
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			requestName := ui.TextInput(c, &a.planRequest.Name).Label("请求名称").Width(240)
			if requestName.Changed() {
				a.markPlanDirty()
			}
			method := a.planRequest.Method
			if method == "" {
				method = "GET"
				a.planRequest.Method = method
			}
			ui.Select(c, &method, requestMethods).Label("请求方法").Width(120)
			if method != a.planRequest.Method {
				a.planRequest.Method = strings.ToUpper(method)
				a.markPlanDirty()
			}
			url := ui.TextInput(c, &a.planRequest.URL).Label("请求 URL").Grow(1)
			if url.Changed() {
				a.markPlanDirty()
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			names, selected := a.planEnvironmentChoices()
			ui.Select(c, &selected, names).Label("方案环境").Width(240)
			if selected != a.planEnvironmentName() {
				a.planDraft.EnvironmentID = a.environmentIDByName(selected)
				a.markPlanDirty()
			}
			groupNames, groupSelected := a.planGroupChoices()
			ui.Select(c, &groupSelected, groupNames).Label("所属压测组").Width(220)
			if groupSelected != a.planGroupName() {
				a.setPlanGroup(a.loadGroupIDByName(groupSelected))
			}
			if a.planRequestMissing {
				ui.Text(c, "关联请求不存在，保存前请选择或新建请求").FontSize(12).TextColor(t.Danger)
			}
		})
		body := ui.TextArea(c, &a.planRequest.Body).Label("请求体").Height(80)
		if body.Changed() {
			a.markPlanDirty()
		}
		a.loadProfileEditor(c, t)
		a.loadGroupDefaultsEditor(c, t)
		a.loadConditionEditor(c, t)
	})
}

func (a *App) planEnvironmentChoices() ([]string, string) {
	names := []string{"不使用环境"}
	selected := "不使用环境"
	for i := range a.workspace.Environments {
		env := &a.workspace.Environments[i]
		name := env.Name
		if name == "" {
			name = "环境 " + strconv.Itoa(i+1)
		}
		names = append(names, name)
		if env.ID == a.planDraft.EnvironmentID {
			selected = name
		}
	}
	return names, selected
}

func (a *App) planEnvironmentName() string {
	for i := range a.workspace.Environments {
		env := &a.workspace.Environments[i]
		if env.ID != a.planDraft.EnvironmentID {
			continue
		}
		if env.Name == "" {
			return "环境 " + strconv.Itoa(i+1)
		}
		return env.Name
	}
	return "不使用环境"
}

func (a *App) markPlanDirty() {
	a.planDirty = true
	a.loadPreview = ""
	a.loadPreviewErr = ""
}

func (a *App) newLoadGroup() {
	a.workspace.LoadGroups = append(a.workspace.LoadGroups, workbench.LoadGroup{
		ID:   workbench.NewID(),
		Name: "新压测组",
	})
	a.dirty = true
	a.setStatus("已新建压测组", statusNeutral)
}

func (a *App) planGroupChoices() ([]string, string) {
	names := []string{"不分组"}
	selected := a.planGroupName()
	for _, name := range a.loadGroupNames(a.workspace.LoadGroups) {
		names = append(names, name)
	}
	return names, selected
}

func (a *App) loadGroupNames(groups []workbench.LoadGroup) []string {
	var names []string
	for i := range groups {
		names = append(names, groups[i].Name)
		names = append(names, a.loadGroupNames(groups[i].Groups)...)
	}
	return names
}

func (a *App) planGroupName() string {
	group := findPlanLoadGroup(a.workspace.LoadGroups, a.planDraft.ID)
	if group == nil {
		return "不分组"
	}
	return group.Name
}

func (a *App) loadGroupIDByName(name string) string {
	if name == "不分组" {
		return ""
	}
	var walk func(groups []workbench.LoadGroup) string
	walk = func(groups []workbench.LoadGroup) string {
		for i := range groups {
			if groups[i].Name == name {
				return groups[i].ID
			}
			if found := walk(groups[i].Groups); found != "" {
				return found
			}
		}
		return ""
	}
	return walk(a.workspace.LoadGroups)
}

func (a *App) setPlanGroup(groupID string) {
	removePlanFromLoadGroups(a.workspace.LoadGroups, a.planDraft.ID)
	if groupID != "" {
		if group := findLoadGroupByID(a.workspace.LoadGroups, groupID); group != nil {
			group.PlanIDs = append(group.PlanIDs, a.planDraft.ID)
		}
	}
	a.dirty = true
	a.markPlanDirty()
}

func findLoadGroupByID(groups []workbench.LoadGroup, id string) *workbench.LoadGroup {
	for i := range groups {
		if groups[i].ID == id {
			return &groups[i]
		}
		if found := findLoadGroupByID(groups[i].Groups, id); found != nil {
			return found
		}
	}
	return nil
}

func (a *App) loadGroupDefaultsEditor(c *ui.Context, t *ui.Theme) {
	group := findPlanLoadGroup(a.workspace.LoadGroups, a.planDraft.ID)
	if group == nil {
		return
	}
	cfg := group.Defaults.Apply(a.workspace.LoadDefaults)
	ui.Column(c).Gap(4).Children(func() {
		ui.Textf(c, "压测组默认值：%s", group.Name).FontSize(12).TextColor(t.TextMuted)
		ui.Row(c).Gap(10).Wrap().AlignItems(ui.End).Children(func() {
			name := ui.TextInput(c, &group.Name).Label("组名称").Width(200)
			if name.Changed() {
				a.dirty = true
			}
			threads := float64(cfg.Threads)
			if ui.NumberInput(c, &threads, 1, 1e6, 1).Label("组线程").Width(120).Changed() {
				value := int(threads)
				group.Defaults.Threads = &value
				a.dirty = true
				a.loadPreview = ""
			}
			ramp := float64(cfg.RampUpSeconds)
			if ui.NumberInput(c, &ramp, 0, 1e6, 1).Label("组 Ramp-up 秒").Width(130).Changed() {
				value := int(ramp)
				group.Defaults.RampUpSeconds = &value
				a.dirty = true
				a.loadPreview = ""
			}
			loops := float64(cfg.Loops)
			if ui.NumberInput(c, &loops, 1, 1e9, 1).Label("组循环").Width(120).Changed() {
				value := int(loops)
				group.Defaults.Loops = &value
				a.dirty = true
				a.loadPreview = ""
			}
			timeout := float64(cfg.RequestTimeoutMs)
			if ui.NumberInput(c, &timeout, 0, 1e9, 100).Label("组超时 ms").Width(130).Changed() {
				value := int(timeout)
				group.Defaults.RequestTimeoutMs = &value
				a.dirty = true
				a.loadPreview = ""
			}
			dry := cfg.DryRun
			if ui.Checkbox(c, &dry, "组 Dry-run").Changed() {
				value := dry
				group.Defaults.DryRun = &value
				a.dirty = true
			}
			if group.Defaults != (workbench.ExecutionOverrides{}) {
				if ui.Button(c, "清除组覆盖").Clicked() {
					group.Defaults = workbench.ExecutionOverrides{}
					a.dirty = true
					a.loadPreview = ""
				}
			}
		})
	})
}

func (a *App) newLoadPlan() {
	a.discardUnsavedPlan()
	request := workbench.Request{ID: workbench.NewID(), Name: "新请求", Method: "GET"}
	a.planDraft = workbench.LoadPlan{
		ID:        workbench.NewID(),
		Name:      "新压测方案",
		RequestID: request.ID,
	}
	a.planRequest = request
	a.planSaved = false
	a.planDirty = true
	a.planRequestMissing = false
	a.loadPreview = ""
	a.loadPreviewErr = ""
	a.setStatus("已新建方案草稿，保存后才能开始压测", statusNeutral)
}

func (a *App) saveLoadPlan() {
	if a.planDraft.ID == "" {
		a.newLoadPlan()
		return
	}
	if strings.TrimSpace(a.planDraft.Name) == "" {
		a.planDraft.Name = "未命名压测方案"
	}
	if a.planRequest.ID == "" {
		a.planRequest.ID = workbench.NewID()
	}
	if strings.TrimSpace(a.planRequest.Name) == "" {
		a.planRequest.Name = "未命名请求"
	}
	a.planDraft.RequestID = a.planRequest.ID

	request := a.planRequest.Clone()
	replaced := false
	for i := range a.workspace.Requests {
		if a.workspace.Requests[i].ID == request.ID {
			a.workspace.Requests[i] = request
			replaced = true
			break
		}
	}
	if !replaced {
		a.workspace.Requests = append(a.workspace.Requests, request)
	}

	plan := cloneLoadPlan(a.planDraft)
	replaced = false
	for i := range a.workspace.LoadPlans {
		if a.workspace.LoadPlans[i].ID == plan.ID {
			a.workspace.LoadPlans[i] = plan
			replaced = true
			break
		}
	}
	if !replaced {
		a.workspace.LoadPlans = append(a.workspace.LoadPlans, plan)
	}
	a.planDraft = plan
	a.planSaved = true
	a.planDirty = false
	a.planRequestMissing = false
	a.dirty = true
	a.setStatus("方案已保存到工作区", statusSuccess)
}

func (a *App) requestDeletePlan() {
	if a.planDraft.ID == "" {
		return
	}
	a.confirm = &confirmState{
		Action:      confirmDeletePlan,
		Title:       "删除压测方案",
		Message:     "确定删除“" + a.planDraft.Name + "”吗？共享请求会保留。",
		ActionLabel: "删除",
	}
}

func (a *App) deleteLoadPlan() {
	id := a.planDraft.ID
	if id == "" {
		return
	}
	kept := make([]workbench.LoadPlan, 0, len(a.workspace.LoadPlans))
	for _, plan := range a.workspace.LoadPlans {
		if plan.ID != id {
			kept = append(kept, plan)
		}
	}
	a.workspace.LoadPlans = kept
	removePlanFromLoadGroups(a.workspace.LoadGroups, id)
	a.dirty = true
	a.resetLoadDraft()
	a.setStatus("方案已删除", statusNeutral)
}

func removePlanFromLoadGroups(groups []workbench.LoadGroup, planID string) {
	for i := range groups {
		kept := groups[i].PlanIDs[:0]
		for _, id := range groups[i].PlanIDs {
			if id != planID {
				kept = append(kept, id)
			}
		}
		groups[i].PlanIDs = kept
		removePlanFromLoadGroups(groups[i].Groups, planID)
	}
}

func (a *App) effectivePlanProfile() workbench.ExecutionProfile {
	cfg := a.workspace.LoadDefaults
	if group := findPlanLoadGroup(a.workspace.LoadGroups, a.planDraft.ID); group != nil {
		cfg = group.Defaults.Apply(cfg)
	}
	cfg = a.planDraft.Overrides.Apply(cfg)
	return cfg.Profile()
}

func findPlanLoadGroup(groups []workbench.LoadGroup, planID string) *workbench.LoadGroup {
	for i := range groups {
		for _, id := range groups[i].PlanIDs {
			if id == planID {
				return &groups[i]
			}
		}
	}
	for i := range groups {
		if found := findPlanLoadGroup(groups[i].Groups, planID); found != nil {
			return found
		}
	}
	return nil
}

func (a *App) loadProfileEditor(c *ui.Context, t *ui.Theme) {
	profile := a.effectivePlanProfile()
	ui.Column(c).Gap(4).Children(func() {
		ui.Textf(c, "生效负载：线程 %d · Ramp-up %d 秒 · 循环 %d · 超时 %d ms · Dry-run %v",
			profile.Threads, profile.RampUpSeconds, profile.Loops, profile.RequestTimeoutMs, profile.DryRun).
			FontSize(12).TextColor(t.TextMuted)
		ui.Row(c).Gap(10).Wrap().AlignItems(ui.End).Children(func() {
			threads := float64(profile.Threads)
			if ui.NumberInput(c, &threads, 1, 1e6, 1).Label("线程数").Width(130).Changed() {
				value := int(threads)
				a.planDraft.Overrides.Threads = &value
				a.markPlanDirty()
			}
			ramp := float64(profile.RampUpSeconds)
			if ui.NumberInput(c, &ramp, 0, 1e6, 1).Label("Ramp-up 秒").Width(140).Changed() {
				value := int(ramp)
				a.planDraft.Overrides.RampUpSeconds = &value
				a.markPlanDirty()
			}
			loops := float64(profile.Loops)
			if ui.NumberInput(c, &loops, 1, 1e9, 1).Label("循环次数").Width(130).Changed() {
				value := int(loops)
				a.planDraft.Overrides.Loops = &value
				a.markPlanDirty()
			}
			timeout := float64(profile.RequestTimeoutMs)
			if ui.NumberInput(c, &timeout, 0, 1e9, 100).Label("超时 ms").Width(140).Changed() {
				value := int(timeout)
				a.planDraft.Overrides.RequestTimeoutMs = &value
				a.markPlanDirty()
			}
			dry := profile.DryRun
			if ui.Checkbox(c, &dry, "Dry-run").Changed() {
				value := dry
				a.planDraft.Overrides.DryRun = &value
				a.markPlanDirty()
			}
		})
		if a.planDraft.Overrides != (workbench.ExecutionOverrides{}) {
			if ui.Button(c, "清除方案覆盖").Clicked() {
				a.planDraft.Overrides = workbench.ExecutionOverrides{}
				a.markPlanDirty()
			}
		}
		records := a.planDraft.Details.RecordAllFailures
		if ui.Checkbox(c, &records, "逐条记录失败").Changed() {
			a.planDraft.Details.RecordAllFailures = records
			a.markPlanDirty()
		}
	})
}

func (a *App) loadConditionEditor(c *ui.Context, t *ui.Theme) {
	field := ""
	valueText := ""
	if a.planDraft.Condition != nil {
		field = a.planDraft.Condition.Field
		valueText = conditionValueText(a.planDraft.Condition.Value)
	}
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, "业务条件（可选）").FontSize(12).TextColor(t.TextMuted)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			fieldInput := ui.TextInput(c, &field).Label("条件字段").Width(220)
			valueInput := ui.TextInput(c, &valueText).Label("条件值").Width(220)
			if fieldInput.Changed() || valueInput.Changed() {
				if strings.TrimSpace(field) == "" && strings.TrimSpace(valueText) == "" {
					a.planDraft.Condition = nil
				} else {
					a.planDraft.Condition = &workbench.BusinessCondition{
						Field: strings.TrimSpace(field),
						Value: parseConditionValue(valueText),
					}
				}
				a.markPlanDirty()
			}
			if a.planDraft.Condition != nil {
				if ui.Button(c, "清除条件").Clicked() {
					a.planDraft.Condition = nil
					a.markPlanDirty()
				}
			}
		})
	})
}

func conditionValueText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	default:
		return fmt.Sprint(typed)
	}
}

func parseConditionValue(text string) any {
	trimmed := strings.TrimSpace(text)
	switch trimmed {
	case "true":
		return true
	case "false":
		return false
	case "null":
		return nil
	}
	if number, err := strconv.ParseFloat(trimmed, 64); err == nil {
		return number
	}
	return text
}

func (a *App) loadRunControls(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "预览目标").Clicked() {
				a.previewLoad()
			}
			if ui.Button(c, "开始压测").Clicked() {
				a.startSelectedLoad()
			}
			if a.loadRunning() {
				if ui.Button(c, "停止压测").Clicked() {
					a.stopLoad()
				}
				ui.Text(c, "压测会话运行中").FontSize(12).TextColor(t.Warning)
			}
			if a.loadPreviewErr != "" {
				ui.Text(c, "预览失败："+a.loadPreviewErr).FontSize(12).TextColor(t.Danger)
			} else if a.loadPreview != "" {
				ui.Text(c, "实际目标："+a.loadPreview).FontSize(12).TextColor(t.Success)
			}
		})
	})
}

func (a *App) previewLoad() {
	env := a.workspace.FindEnvironment(a.planDraft.EnvironmentID)
	resolved, err := workbench.ResolveRequest(context.Background(), a.planRequest, env, a.opts.Credentials)
	if err != nil {
		a.loadPreview = ""
		a.loadPreviewErr = err.Error()
		return
	}
	a.loadPreviewErr = ""
	a.loadPreview = resolved.URL
}

func (a *App) loadResults(c *ui.Context, t *ui.Theme) {
	result := a.loadResultSnapshot()
	summary := a.liveSummarySnapshot()
	status := a.liveStatusSnapshot()
	if result != nil {
		summary = result.Summary
		status = result.Status
	}
	ui.Column(c).Gap(8).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "运行结果").Bold()
			if status != "" {
				ui.Text(c, statusLabel(status)).FontSize(12).TextColor(t.TextMuted)
			}
			ui.Textf(c, "总请求 %d · 成功 %d · 失败 %d · P90 %d ms · P99 %d ms",
				summary.TotalRequests, summary.SuccessCount, summary.FailureCount, summary.P90Ms, summary.P99Ms).
				FontSize(12).TextColor(t.TextMuted)
		})
		ui.Row(c).Gap(10).Wrap().Children(func() {
			ui.Textf(c, "平均 %.1f ms · 最小 %d ms · 最大 %d ms · 成功率 %.1f%%",
				summary.AvgMs, summary.MinMs, summary.MaxMs, summary.SuccessRate).
				FontSize(12).TextColor(t.TextMuted)
		})
		if len(summary.FailureCategories) > 0 || len(summary.FailureReasons) > 0 {
			ui.Text(c, failureSummaryText(summary)).FontSize(12).TextColor(t.TextMuted)
		}
		if result == nil {
			return
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			include := a.exportDetails
			if ui.Checkbox(c, &include, "导出包含失败明细").Changed() {
				a.exportDetails = include
			}
			scope := "仅摘要"
			if a.exportDetails {
				scope = "已记录明细"
			}
			if len(result.Details) == 0 && result.DetailSummary.FailureCount > 0 {
				scope = "仅摘要（明细不可用）"
			}
			ui.Text(c, "导出范围："+scope).FontSize(12).TextColor(t.TextMuted)
			if ui.Button(c, "导出当前压测报告").Clicked() {
				a.exportCurrentLoad()
			}
		})
		if result.DetailSummary.FailureCount > 0 {
			ui.Textf(c, "失败明细：已记录 %d 条，未记录 %d 条",
				result.DetailSummary.Recorded, result.DetailSummary.NotRecorded).
				FontSize(12).TextColor(t.TextMuted)
		}
		if len(result.Details) > 0 {
			ui.Text(c, "失败明细").Bold()
			for i := range result.Details {
				detail := &result.Details[i]
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Textf(c, "#%d %s %s · HTTP %d · %d ms",
						i+1, detail.Method, detail.URL, detail.StatusCode, detail.DurationMs).
						FontSize(12).TextColor(t.TextMuted).Grow(1)
					viewLabel := "查看报文"
					if i > 0 {
						viewLabel = fmt.Sprintf("查看报文 %d", i+1)
					}
					if ui.Button(c, "查看报文").Label(viewLabel).Padding(1, 6).Clicked() {
						a.failureDetailIndex = i
					}
					label := "在调试中打开"
					if i > 0 {
						label = fmt.Sprintf("在调试中打开 %d", i+1)
					}
					if ui.Button(c, "在调试中打开").Label(label).Padding(1, 6).Clicked() {
						a.openFailureDraft(*detail)
					}
				})
			}
			if a.failureDetailIndex >= 0 && a.failureDetailIndex < len(result.Details) {
				a.failureDetailView(c, t, result.Details[a.failureDetailIndex])
			}
		}
		if result.DetailSummary.NotRecorded > 0 {
			ui.Text(c, "部分失败报文未留存，无法从这些记录恢复请求信息").
				FontSize(12).TextColor(t.Warning)
		}
	})
}

func (a *App) failureDetailView(c *ui.Context, t *ui.Theme, detail workbench.FailureDetail) {
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, "样本报文").Bold()
		if len(detail.MissingFields) > 0 {
			ui.Text(c, "缺少字段："+strings.Join(detail.MissingFields, "、")).
				FontSize(12).TextColor(t.Warning)
		}
		ui.Textf(c, "请求：%s %s", detail.Method, detail.URL).FontSize(12)
		if headers := formatHeaderLines(detail.RequestHeaders); headers != "" {
			ui.Text(c, "请求头：\n"+headers).FontSize(12).TextColor(t.TextMuted)
		}
		if detail.RequestBodyTruncated {
			ui.Text(c, "请求体已截断").FontSize(12).TextColor(t.Warning)
		} else if len(detail.RequestBody) > 0 {
			ui.Text(c, "请求体：\n"+string(detail.RequestBody)).FontSize(12)
		}
		if headers := formatHeaderLines(detail.ResponseHeaders); headers != "" {
			ui.Text(c, "响应头：\n"+headers).FontSize(12).TextColor(t.TextMuted)
		}
		if detail.ResponseBodyTruncated {
			ui.Text(c, "响应体已截断").FontSize(12).TextColor(t.Warning)
		}
		if len(detail.ResponseBody) > 0 {
			ui.Text(c, "响应体：\n"+string(detail.ResponseBody)).FontSize(12)
		}
	})
}

func formatHeaderLines(headers []workbench.Header) string {
	lines := make([]string, 0, len(headers))
	for _, header := range headers {
		value := header.Value
		if header.Protected || localSensitiveHeader(header.Name) {
			value = "[REDACTED]"
		}
		lines = append(lines, header.Name+": "+value)
	}
	return strings.Join(lines, "\n")
}

func (a *App) openFailureDraft(detail workbench.FailureDetail) {
	draft, err := workbench.DraftFromFailure(detail)
	if err != nil {
		a.setStatus("无法打开失败草稿："+err.Error(), statusError)
		return
	}
	a.draft = draft
	a.savedID = ""
	a.draftDirty = true
	a.debugResult = nil
	a.importOpen = false
	a.setMode(ModeAPI)
	a.setStatus("已打开失败草稿，尚未发送", statusNeutral)
}

func failureSummaryText(summary workbench.LoadSummary) string {
	parts := make([]string, 0, len(summary.FailureCategories))
	for category, count := range summary.FailureCategories {
		parts = append(parts, fmt.Sprintf("%s %d", category, count))
	}
	if len(parts) == 0 {
		for reason, count := range summary.FailureReasons {
			parts = append(parts, fmt.Sprintf("%s %d", reason, count))
		}
	}
	return "失败分类：" + strings.Join(parts, " · ")
}

func (a *App) showHistory(kind history.Kind) {
	a.historyKind = kind
	a.historySelected = ""
	a.historyRecord = nil
	a.refreshHistory()
}

func (a *App) refreshHistory() {
	if a.opts.History == nil {
		a.historySummaries = nil
		a.historyRecord = nil
		a.historyError = "历史存储不可用"
		return
	}
	summaries, err := a.opts.History.List(a.workspace.ID, a.historyKind)
	if err != nil {
		a.historyError = "读取历史失败：" + err.Error()
		return
	}
	a.historyError = ""
	a.historySummaries = summaries
	if a.historySelected != "" {
		found := false
		for _, summary := range summaries {
			if summary.ID == a.historySelected {
				found = true
				break
			}
		}
		if !found {
			a.historySelected = ""
			a.historyRecord = nil
		}
	}
}
