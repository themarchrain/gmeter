package desktop

import (
	"slices"
	"sort"
	"strconv"

	"gmeter/internal/workspace"

	"github.com/egoist/mygo/ui"
)

var (
	outcomeOptions = []string{"全部", "成功", "失败"}
	latencyOptions = []string{"全部", "快 ≤100ms", "正常 101-300ms", "慢 >300ms"}
	sortOptions    = []string{"最新", "延迟降序", "延迟升序", "状态升序"}
)

func (a *App) resultsView(c *ui.Context, t *ui.Theme, traces []workspace.Trace) {
	filtered := a.queryTraces(traces)
	a.clampSelection(filtered)
	ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			a.filterBar(c, t, traces, filtered)
			ui.Divider(c)
			a.resultsTable(c, t, filtered)
		})
		ui.Column(c).Width(380).Shrink(0).FillHeight().Children(func() {
			ui.Row(c).PaddingX(12).Children(func() {
				ui.Tabs(c, &a.resultsPanel, "详情", "诊断")
			})
			ui.Divider(c)
			if a.resultsPanel == 1 {
				a.diagnosticsView(c, t, traces)
				return
			}
			a.detailView(c, t, filtered)
		})
	})
}

func (a *App) filterBar(c *ui.Context, t *ui.Theme, all, filtered []workspace.Trace) {
	outcome := a.resultsOutcome
	if !slices.Contains(outcomeOptions, outcome) {
		outcome = "全部"
	}
	latency := a.resultsLatency
	if !slices.Contains(latencyOptions, latency) {
		latency = "全部"
	}
	sortOrder := a.resultsSort
	if !slices.Contains(sortOptions, sortOrder) {
		sortOrder = "最新"
	}
	statuses := traceStatusOptions(all)
	if !slices.Contains(statuses, a.resultsStatus) {
		a.resultsStatus = "全部"
		a.resultsSelected = -1
	}

	ui.Row(c).Padding(8, 12).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
		if ui.Select(c, &outcome, outcomeOptions).Label("结果过滤").Width(100).Changed() {
			a.resultsSelected = -1
		}
		a.resultsOutcome = outcome

		if ui.Select(c, &a.resultsStatus, statuses).Label("状态过滤").Width(110).Changed() {
			a.resultsSelected = -1
		}

		if ui.Select(c, &latency, latencyOptions).Label("延迟过滤").Width(140).Changed() {
			a.resultsSelected = -1
		}
		a.resultsLatency = latency

		if ui.Select(c, &sortOrder, sortOptions).Label("排序").Width(130).Changed() {
			a.resultsSelected = -1
		}
		a.resultsSort = sortOrder

		search := ui.TextInput(c.Key("results-search"), &a.resultsSearch).
			Label("搜索").Placeholder("搜索 URL 或错误").Width(220)
		if search.Changed() {
			a.resultsSelected = -1
		}

		ui.Textf(c, "%d / %d 条", len(filtered), len(all)).FontSize(12).TextColor(t.TextMuted)
		if ui.Button(c, "导出报告").Disabled(!a.exportAvailable()).Clicked() {
			go a.ExportReport()
		}
	})
}

func (a *App) resultsTable(c *ui.Context, t *ui.Theme, traces []workspace.Trace) {
	if len(traces) == 0 {
		ui.Column(c).Grow(1).Center().Children(func() {
			ui.Text(c, "没有匹配的结果").TextColor(t.TextMuted)
		})
		return
	}
	columns := []ui.TableColumn{
		{Title: "线程", Width: 52},
		{Title: "循环", Width: 52},
		{Title: "条目", Width: 110},
		{Title: "方法", Width: 68},
		{Title: "URL"},
		{Title: "状态", Width: 60, Align: ui.End},
		{Title: "延迟", Width: 80, Align: ui.End},
		{Title: "结果", Width: 60},
		{Title: "错误"},
	}
	a.resultsList.Selected = &a.resultsSelected
	ui.Table(c, &a.resultsList, columns, len(traces), func(row, col int) {
		trace := traces[row]
		switch col {
		case 0:
			ui.Textf(c, "%d", trace.ThreadID).SingleLine()
		case 1:
			ui.Textf(c, "%d", trace.LoopIndex).SingleLine()
		case 2:
			ui.Text(c, trace.ItemName).SingleLine()
		case 3:
			ui.Text(c, trace.Method).SingleLine()
		case 4:
			ui.Text(c, trace.URL).SingleLine()
		case 5:
			ui.Text(c, traceStatusLabel(trace)).SingleLine()
		case 6:
			ui.Textf(c, "%d ms", trace.ResponseTimeMs).SingleLine()
		case 7:
			if trace.Success {
				ui.Text(c, "成功").TextColor(t.Success)
			} else {
				ui.Text(c, "失败").TextColor(t.Danger)
			}
		case 8:
			ui.Text(c, trace.Error).SingleLine()
		}
	}).Grow(1)
}

func (a *App) detailView(c *ui.Context, t *ui.Theme, traces []workspace.Trace) {
	if a.resultsSelected < 0 || a.resultsSelected >= len(traces) {
		ui.Column(c).Grow(1).Center().Children(func() {
			ui.Text(c, "选择一条记录查看详情").TextColor(t.TextMuted)
		})
		return
	}
	trace := traces[a.resultsSelected]
	ui.Scroll(c).Grow(1).Padding(12).Children(func() {
		ui.Column(c).Gap(10).Children(func() {
			ui.Textf(c, "线程 %d · 循环 %d · 请求 %d", trace.ThreadID, trace.LoopIndex, trace.RequestIndex).
				FontSize(12).TextColor(t.TextMuted)
			if trace.GroupName != "" || trace.ItemName != "" {
				ui.Textf(c, "分组 %s · 条目 %s", trace.GroupName, trace.ItemName).
					FontSize(12).TextColor(t.TextMuted)
			}
			ui.Textf(c, "%s %s", trace.Method, trace.URL).SingleLine()
			status, color := "成功", t.Success
			if !trace.Success {
				status, color = "失败", t.Danger
			}
			ui.Textf(c, "HTTP %d · %d ms · %s", trace.ResponseStatus, trace.ResponseTimeMs, status).
				TextColor(color)
			if trace.Error != "" {
				ui.Text(c, trace.Error).FontSize(12).TextColor(t.Danger)
			}
			a.detailHeaders(c, t, "请求头", trace.RequestHeaders)
			a.detailBody(c, t, "请求体", trace.RequestBody)
			a.detailHeaders(c, t, "响应头", trace.ResponseHeaders)
			a.detailBody(c, t, "响应体", trace.ResponseBody)
		})
	})
}

func (a *App) detailHeaders(c *ui.Context, t *ui.Theme, label string, headers map[string]string) {
	ui.Text(c, label).Bold().FontSize(13)
	if len(headers) == 0 {
		ui.Text(c, "（空）").FontSize(12).TextColor(t.TextMuted)
		return
	}
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		ui.Textf(c, "%s: %s", key, headers[key]).FontSize(12).SingleLine()
	}
}

func (a *App) detailBody(c *ui.Context, t *ui.Theme, label, body string) {
	ui.Text(c, label).Bold().FontSize(13)
	if body == "" {
		ui.Text(c, "（空）").FontSize(12).TextColor(t.TextMuted)
		return
	}
	ui.Text(c, truncate(body, 4000)).FontSize(12)
}

func (a *App) diagnosticsView(c *ui.Context, t *ui.Theme, traces []workspace.Trace) {
	stats := workspace.BuildResultStats(traces)
	ui.Scroll(c).Grow(1).Padding(12).Children(func() {
		ui.Column(c).Gap(12).Children(func() {
			ui.Text(c, "诊断").Bold()
			ui.Textf(c, "总计 %d · 成功 %d · 失败 %d · 平均 %.0f ms",
				stats.Total, stats.Success, stats.Failed, stats.AvgLatencyMs).
				FontSize(12).TextColor(t.TextMuted)
			a.diagnosticGroups(c, t, "失败分组", stats.ErrorGroups)
			a.diagnosticGroups(c, t, "状态分布", stats.StatusGroups)

			ui.Text(c, "延迟分布").Bold().FontSize(13)
			for _, bucket := range stats.LatencyBuckets {
				ui.Textf(c, "%s · %d · %.0f%%", bucket.Label, bucket.Count, bucket.Percent).FontSize(12)
			}

			ui.Text(c, "最慢请求").Bold().FontSize(13)
			if len(stats.SlowestTraces) == 0 {
				ui.Text(c, "（空）").FontSize(12).TextColor(t.TextMuted)
			}
			for _, trace := range stats.SlowestTraces {
				ui.Textf(c, "%d ms · %s %s", trace.ResponseTimeMs, trace.Method, trace.URL).
					FontSize(12).SingleLine()
			}
		})
	})
}

func (a *App) diagnosticGroups(c *ui.Context, t *ui.Theme, label string, groups []workspace.ResultGroup) {
	ui.Text(c, label).Bold().FontSize(13)
	if len(groups) == 0 {
		ui.Text(c, "（空）").FontSize(12).TextColor(t.TextMuted)
		return
	}
	for _, group := range groups {
		ui.Textf(c, "%s · %d · %.0f%%", group.Label, group.Count, group.Percent).FontSize(12).SingleLine()
	}
}

func (a *App) queryTraces(traces []workspace.Trace) []workspace.Trace {
	status := a.resultsStatus
	if status == "全部" {
		status = "all"
	}
	return workspace.QueryTraces(traces, workspace.TraceQuery{
		LatencyRange: latencyFilterValue(a.resultsLatency),
		Search:       a.resultsSearch,
		Sort:         sortValue(a.resultsSort),
		Status:       status,
		TraceFilter:  outcomeValue(a.resultsOutcome),
	})
}

func (a *App) clampSelection(traces []workspace.Trace) {
	if a.resultsSelected < -1 || a.resultsSelected >= len(traces) {
		a.resultsSelected = -1
	}
}

func traceStatusOptions(traces []workspace.Trace) []string {
	seen := map[string]bool{}
	statuses := []string{"全部"}
	for _, trace := range traces {
		label := traceStatusLabel(trace)
		if !seen[label] {
			seen[label] = true
			statuses = append(statuses, label)
		}
	}
	sort.Strings(statuses[1:])
	return statuses
}

func traceStatusLabel(trace workspace.Trace) string {
	if trace.ResponseStatus == 0 {
		return "ERR"
	}
	return strconv.Itoa(trace.ResponseStatus)
}

func outcomeValue(value string) workspace.TraceFilter {
	switch value {
	case "成功":
		return workspace.TraceFilterSuccess
	case "失败":
		return workspace.TraceFilterFailed
	default:
		return workspace.TraceFilterAll
	}
}

func latencyFilterValue(value string) workspace.LatencyRangeFilter {
	switch value {
	case "快 ≤100ms":
		return workspace.LatencyRangeFast
	case "正常 101-300ms":
		return workspace.LatencyRangeNormal
	case "慢 >300ms":
		return workspace.LatencyRangeSlow
	default:
		return workspace.LatencyRangeAll
	}
}

func sortValue(value string) workspace.TraceSort {
	switch value {
	case "延迟降序":
		return workspace.TraceSortLatencyDesc
	case "延迟升序":
		return workspace.TraceSortLatencyAsc
	case "状态升序":
		return workspace.TraceSortStatusAsc
	default:
		return workspace.TraceSortLatest
	}
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}
