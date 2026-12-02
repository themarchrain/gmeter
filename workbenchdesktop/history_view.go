package workbenchdesktop

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gmeter/internal/history"
	"gmeter/internal/workbench"

	"github.com/egoist/mygo/ui"
)

type debugHistoryPayload struct {
	Method          string             `json:"method"`
	URL             string             `json:"url"`
	FinalURL        string             `json:"finalUrl,omitempty"`
	StatusCode      int                `json:"statusCode"`
	StatusText      string             `json:"statusText,omitempty"`
	RequestHeaders  []workbench.Header `json:"requestHeaders,omitempty"`
	RequestBody     string             `json:"requestBody,omitempty"`
	ResponseHeaders []workbench.Header `json:"responseHeaders,omitempty"`
	ResponseBody    string             `json:"responseBody,omitempty"`
	BodyTruncated   bool               `json:"bodyTruncated,omitempty"`
	Error           string             `json:"error,omitempty"`
}

func (a *App) historyView(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Grow(1).MinWidth(0).Children(func() {
		ui.Row(c).Padding(10, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			title := "调试历史"
			if a.historyKind == history.KindLoad {
				title = "压测历史"
			}
			ui.Text(c, title).FontSize(16).Bold().Grow(1)
			bodies := a.historyBodies
			if ui.Checkbox(c, &bodies, "保存历史报文").Changed() {
				a.historyBodies = bodies
			}
			if ui.Button(c, "刷新历史").Clicked() {
				a.refreshHistory()
			}
			if ui.Button(c, "清除历史报文").Clicked() {
				a.confirm = &confirmState{
					Action:      confirmClearHistoryBodies,
					Title:       "清除历史报文",
					Message:     "将删除本工作区历史中保存的请求和响应报文，统计摘要会保留。",
					ActionLabel: "清除报文",
				}
			}
			if ui.Button(c, "清除全部历史").Clicked() {
				a.confirm = &confirmState{
					Action:      confirmClearHistoryAll,
					Title:       "清除全部历史",
					Message:     "将删除本工作区的全部调试和压测历史，此操作无法撤销。",
					ActionLabel: "清除全部",
				}
			}
			if ui.Button(c, "关闭历史").Clicked() {
				a.historyKind = ""
				a.historySelected = ""
				a.historyRecord = nil
			}
		})
		ui.Divider(c)
		ui.Scroll(c).Grow(1).Padding(10, 14).Children(func() {
			ui.Column(c).Gap(6).MaxWidth(980).Children(func() {
				if a.historyError != "" {
					ui.Text(c, a.historyError).TextColor(t.Danger)
				}
				if len(a.historySummaries) == 0 {
					ui.Text(c, "没有历史记录").TextColor(t.TextMuted)
					return
				}
				kindLabel := "调试记录"
				if a.historyKind == history.KindLoad {
					kindLabel = "压测记录"
				}
				for i := range a.historySummaries {
					summary := &a.historySummaries[i]
					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						label := fmt.Sprintf("%s %d", kindLabel, i+1)
						button := ui.Button(c, label).Label(label).Width(110)
						if summary.ID == a.historySelected {
							button.Background(t.SurfacePressed)
						}
						if button.Clicked() {
							a.selectHistory(summary.ID)
						}
						ui.Text(c, summary.Target).FontSize(12).Grow(1)
						ui.Textf(c, "%s · %s · %d ms",
							summary.CreatedAt.Local().Format("01-02 15:04"), historySummaryStatus(*summary), summary.DurationMs).
							FontSize(12).TextColor(t.TextMuted)
					})
				}
				if a.historyRecord != nil {
					ui.Divider(c)
					a.historyDetail(c, t)
				}
			})
		})
	})
}

func historySummaryStatus(summary history.Summary) string {
	if summary.FailureCount > 0 {
		return fmt.Sprintf("%d 成功 / %d 失败", summary.SuccessCount, summary.FailureCount)
	}
	if summary.TotalRequests > 0 {
		return fmt.Sprintf("%d 请求", summary.TotalRequests)
	}
	if summary.Status != "" {
		return summary.Status
	}
	return "已记录"
}

func (a *App) selectHistory(id string) {
	if a.opts.History == nil {
		a.historyError = "历史存储不可用"
		return
	}
	record, err := a.opts.History.Get(a.workspace.ID, id)
	if err != nil {
		a.historyError = "读取历史失败：" + err.Error()
		return
	}
	a.historyError = ""
	a.historySelected = id
	a.historyRecord = &record
}

func (a *App) historyDetail(c *ui.Context, t *ui.Theme) {
	record := a.historyRecord
	summary := record.Summary
	ui.Column(c).Gap(8).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, summary.Target).Bold()
			ui.Text(c, summary.CreatedAt.Local().Format(time.RFC3339)).FontSize(12).TextColor(t.TextMuted)
		})
		if summary.Kind == history.KindDebug {
			if summary.RequestID == "" {
				ui.Text(c, "未保存请求").FontSize(12).TextColor(t.Warning)
			}
			a.debugHistoryDetail(c, t, *record)
			return
		}
		ui.Textf(c, "总请求 %d · 成功 %d · 失败 %d · 成功率 %.1f%%",
			summary.TotalRequests, summary.SuccessCount, summary.FailureCount, summary.SuccessRate).
			FontSize(12).TextColor(t.TextMuted)
		ui.Textf(c, "P50 %d ms · P90 %d ms · P99 %d ms · 平均 %.1f ms",
			summary.P50Ms, summary.P90Ms, summary.P99Ms, summary.AvgMs).
			FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, bodyStateText(summary.BodyState)).TextColor(bodyStateColor(summary.BodyState, t))
		if summary.DetailCleared > 0 {
			ui.Textf(c, "已清理失败明细 %d 条", summary.DetailCleared).FontSize(12).TextColor(t.Warning)
		}
		for _, missing := range record.MissingAttachments {
			ui.Textf(c, "缺失 %s：%s", missing.Kind, bodyStateText(history.BodyState(missing.Reason))).
				FontSize(12).TextColor(t.Warning)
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
			if len(record.Attachments) == 0 && summary.FailureCount > 0 {
				scope = "仅摘要（明细不可用）"
			}
			ui.Text(c, "导出范围："+scope).FontSize(12).TextColor(t.TextMuted)
			if ui.Button(c, "导出此记录").Clicked() {
				a.exportSelectedHistory()
			}
		})
	})
}

func (a *App) debugHistoryDetail(c *ui.Context, t *ui.Theme, record history.Record) {
	ui.Text(c, bodyStateText(record.BodyState)).TextColor(bodyStateColor(record.BodyState, t))
	for _, missing := range record.MissingAttachments {
		ui.Textf(c, "缺失 %s：%s", missing.Kind, bodyStateText(history.BodyState(missing.Reason))).
			FontSize(12).TextColor(t.Warning)
	}
	for _, attachment := range record.Attachments {
		if attachment.Kind != "debug_exchange" {
			continue
		}
		var payload debugHistoryPayload
		if err := json.Unmarshal(attachment.Data, &payload); err != nil {
			ui.Text(c, "报文无法解析").TextColor(t.Danger)
			continue
		}
		ui.Textf(c, "%s %s · %s", payload.Method, payload.URL, historyDebugStatus(payload)).
			FontSize(12).TextColor(t.TextMuted)
		if payload.RequestBody != "" {
			ui.Textf(c, "请求体：%s", payload.RequestBody).FontSize(12)
		}
		if payload.ResponseBody != "" {
			ui.Textf(c, "响应体：%s", payload.ResponseBody).FontSize(12)
		}
		if payload.BodyTruncated {
			ui.Text(c, "报文已截断").FontSize(12).TextColor(t.Warning)
		}
	}
}

func historyDebugStatus(payload debugHistoryPayload) string {
	if payload.Error != "" {
		return "错误：" + payload.Error
	}
	if payload.StatusText != "" {
		return payload.StatusText
	}
	return fmt.Sprintf("HTTP %d", payload.StatusCode)
}

func bodyStateText(state history.BodyState) string {
	switch state {
	case history.BodiesAvailable:
		return "报文可查看"
	case history.BodiesCleared:
		return "报文已清理，无法恢复"
	case history.BodiesNotRetained:
		return "报文未留存（仅统计）"
	default:
		return "无可用报文"
	}
}

func bodyStateColor(state history.BodyState, t *ui.Theme) ui.Color {
	switch state {
	case history.BodiesAvailable:
		return t.Success
	case history.BodiesCleared, history.BodiesNotRetained:
		return t.Warning
	default:
		return t.TextMuted
	}
}

func (a *App) clearHistory(scope history.ClearScope) {
	if a.opts.History == nil {
		a.setStatus("历史存储不可用", statusError)
		return
	}
	if err := a.opts.History.Clear(a.workspace.ID, scope); err != nil {
		a.setStatus("清除历史失败："+err.Error(), statusError)
		return
	}
	a.refreshHistory()
	if scope == history.ClearAll {
		a.historySelected = ""
		a.historyRecord = nil
	} else if a.historySelected != "" {
		a.selectHistory(a.historySelected)
	}
	a.setStatus("历史已清除", statusNeutral)
}

func (a *App) exportSelectedHistory() {
	if a.historyRecord == nil || a.historyRecord.Summary.Kind != history.KindLoad {
		a.setStatus("请选择压测历史记录", statusError)
		return
	}
	a.exportLoadResult(historyLoadResult(*a.historyRecord), a.exportDetails && len(a.historyRecord.Attachments) > 0)
}

func (a *App) exportCurrentLoad() {
	result := a.loadResultSnapshot()
	if result == nil {
		a.setStatus("还没有可导出的压测结果", statusError)
		return
	}
	a.exportLoadResult(*result, a.exportDetails)
}

func (a *App) exportLoadResult(result workbench.LoadResult, includeDetails bool) {
	dialogs := a.dialogs
	a.startJob(func() {
		path, err := dialogs.ExportLoad("load-report.json")
		if err != nil {
			a.post(func() { a.setStatus("导出失败："+err.Error(), statusError) })
			return
		}
		if path == "" {
			return
		}
		file, err := os.Create(path)
		if err != nil {
			a.post(func() { a.setStatus("导出失败："+err.Error(), statusError) })
			return
		}
		exportErr := workbench.ExportLoad(file, result, includeDetails)
		closeErr := file.Close()
		if exportErr != nil {
			a.post(func() { a.setStatus("导出失败："+exportErr.Error(), statusError) })
			return
		}
		if closeErr != nil {
			a.post(func() { a.setStatus("导出失败："+closeErr.Error(), statusError) })
			return
		}
		a.post(func() { a.setStatus("已导出 "+filepath.Base(path), statusSuccess) })
	})
}

func historyLoadResult(record history.Record) workbench.LoadResult {
	summary := record.Summary
	status := workbench.RunStatus(summary.Status)
	if status == "" {
		status = workbench.RunStatusCompleted
	}
	startedAt := summary.StartedAt
	if startedAt.IsZero() {
		startedAt = summary.CreatedAt
	}
	result := workbench.LoadResult{
		Snapshot:   workbench.RunSnapshot{WorkspaceID: summary.WorkspaceID},
		StartedAt:  startedAt,
		FinishedAt: summary.FinishedAt,
		Duration:   time.Duration(summary.DurationMs) * time.Millisecond,
		Status:     status,
		Summary: workbench.LoadSummary{
			TotalRequests:     summary.TotalRequests,
			SuccessCount:      summary.SuccessCount,
			FailureCount:      summary.FailureCount,
			SuccessRate:       summary.SuccessRate,
			StatusCodes:       cloneStatusCodes(summary.StatusCodes),
			FailureCategories: loadCategories(summary.FailureCategories),
			FailureReasons:    loadReasons(summary.FailureReasons),
			DurationMs:        summary.DurationMs,
			MinMs:             summary.MinMs,
			MaxMs:             summary.MaxMs,
			AvgMs:             summary.AvgMs,
			P50Ms:             summary.P50Ms,
			P90Ms:             summary.P90Ms,
			P99Ms:             summary.P99Ms,
		},
		DetailSummary: workbench.DetailSummary{
			FailureCount: summary.FailureCount,
			Recorded:     summary.DetailRecorded,
			NotRecorded:  summary.DetailNotRecorded,
		},
	}
	for _, attachment := range record.Attachments {
		if attachment.Kind != "load_detail" {
			continue
		}
		var detail workbench.LoadExportDetail
		if err := json.Unmarshal(attachment.Data, &detail); err != nil {
			continue
		}
		result.Details = append(result.Details, workbench.FailureDetail{
			PlanID:                detail.PlanID,
			PlanName:              detail.PlanName,
			Time:                  attachment.CreatedAt,
			Category:              workbench.AttemptCategory(detail.Category),
			Reason:                workbench.ConditionReason(detail.Reason),
			StatusCode:            detail.StatusCode,
			DurationMs:            detail.DurationMs,
			Method:                detail.Method,
			URL:                   detail.URL,
			FinalURL:              detail.FinalURL,
			RequestHeaders:        detail.RequestHeaders,
			RequestBody:           []byte(detail.RequestBody),
			RequestBodyTruncated:  detail.RequestBodyTruncated,
			ResponseHeaders:       detail.ResponseHeaders,
			ResponseBody:          []byte(detail.ResponseBody),
			ResponseBodyTruncated: detail.ResponseBodyTruncated,
			MissingFields:         detail.MissingFields,
		})
	}
	return result
}

func cloneStatusCodes(source map[int]int) map[int]int {
	if source == nil {
		return nil
	}
	cloned := make(map[int]int, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func loadCategories(source map[string]int) map[workbench.AttemptCategory]int {
	if source == nil {
		return nil
	}
	cloned := make(map[workbench.AttemptCategory]int, len(source))
	for key, value := range source {
		cloned[workbench.AttemptCategory(key)] = value
	}
	return cloned
}

func loadReasons(source map[string]int) map[workbench.ConditionReason]int {
	if source == nil {
		return nil
	}
	cloned := make(map[workbench.ConditionReason]int, len(source))
	for key, value := range source {
		cloned[workbench.ConditionReason(key)] = value
	}
	return cloned
}
