package desktop

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gmeter/internal/collector"
	"gmeter/internal/engine"
	"gmeter/internal/reporter"
	"gmeter/internal/workspace"
)

type groupRunItem struct {
	GroupName string
	ItemName  string
	RunID     string
	Result    *engine.RunResult
}

type groupRun struct {
	GroupID    string
	Name       string
	StartedAt  time.Time
	FinishedAt time.Time
	DurationMs int64
	Canceled   bool
	Summary    reporter.Summary
	Items      []groupRunItem
}

type groupRunPlan struct {
	Name   string
	Plan   engine.TestPlan
	Opts   engine.RunOptions
	DryRun bool
}

// startGroupRun validates every direct item before starting a serial run.
// Items with a dry-run execution override are validated and skipped.
func (a *App) startGroupRun(group *workspace.Group, dryRun bool) {
	if len(group.Items) == 0 {
		a.setStatus("该分组没有请求条目", statusError)
		return
	}
	items := make([]groupRunPlan, 0, len(group.Items))
	runnable := false
	for i := range group.Items {
		item := &group.Items[i]
		plan := a.workspace.ResolvePlan(group, item)
		config := a.workspace.ResolveExecution(group, item)
		opts := config.RunOptions()
		if err := engine.Validate(plan, opts); err != nil {
			a.selection = workspace.Selection{Type: workspace.SelectionItem, GroupID: group.ID, ItemID: item.ID}
			a.rowsItemID = ""
			a.setStatus("校验失败（"+item.Name+"）："+err.Error(), statusError)
			return
		}
		if !config.DryRun {
			runnable = true
		}
		items = append(items, groupRunPlan{Name: item.Name, Plan: plan, Opts: opts, DryRun: config.DryRun})
	}
	if dryRun || !runnable {
		a.setStatus("配置有效", statusSuccess)
		return
	}

	ctx, done, runner, ok := a.beginRun()
	if !ok {
		return
	}
	buffer := &eventBuffer{}
	go a.executeGroup(ctx, runner, group.ID, group.Name, items, buffer, done)
}

func (a *App) executeGroup(ctx context.Context, runner engine.Runner, groupID, groupName string, items []groupRunPlan, buffer *eventBuffer, done chan struct{}) {
	session := &groupRun{
		GroupID:   groupID,
		Name:      groupName,
		StartedAt: time.Now(),
	}
	var failure error
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for _, item := range items {
		if ctx.Err() != nil {
			session.Canceled = true
			break
		}
		if item.DryRun {
			continue
		}
		buffer.setLabel(groupName, item.Name)
		a.post(func() { a.setStatus("运行中："+item.Name, statusNeutral) })

		itemCtx, cancelItem := context.WithCancel(ctx)
		out := make(chan runOutcome, 1)
		go func(item groupRunPlan) {
			result, err := runner.Run(itemCtx, item.Plan, item.Opts, buffer)
			out <- runOutcome{result: result, err: err}
		}(item)

		var outcome runOutcome
		for waiting := true; waiting; {
			select {
			case <-ticker.C:
				a.flush(buffer)
			case outcome = <-out:
				waiting = false
			}
		}
		cancelItem()
		a.flush(buffer)

		if outcome.err != nil {
			if errors.Is(outcome.err, context.Canceled) || errors.Is(outcome.err, context.DeadlineExceeded) {
				session.Canceled = true
			} else {
				failure = outcome.err
			}
			break
		}
		if outcome.result == nil {
			failure = errors.New("run did not produce a result")
			break
		}
		session.Items = append(session.Items, groupRunItem{
			GroupName: groupName,
			ItemName:  item.Name,
			RunID:     workspace.NewID(),
			Result:    outcome.result,
		})
	}

	session.FinishedAt = time.Now()
	session.DurationMs = session.FinishedAt.Sub(session.StartedAt).Milliseconds()
	session.Summary = summarizeGroup(session.Items, session.DurationMs)
	a.finishGroup(buffer, session, failure, done)
}

func (a *App) finishGroup(buffer *eventBuffer, session *groupRun, failure error, done chan struct{}) {
	events := buffer.drain()
	a.post(func() {
		a.mu.Lock()
		a.appendBufferedLocked(events)
		a.lastGroup = session
		a.lastResult = nil
		a.running = false
		a.cancel = nil
		switch {
		case failure != nil:
			a.status = "运行失败：" + failure.Error()
			a.statusKind = statusError
		case session.Canceled:
			a.status = "已停止"
			a.statusKind = statusNeutral
		case len(session.Items) == 0:
			a.status = "配置有效"
			a.statusKind = statusSuccess
		default:
			summary := session.Summary
			a.status = fmt.Sprintf("完成：%d 成功 / %d 失败", summary.SuccessCount, summary.FailCount)
			a.statusKind = statusSuccess
			if summary.FailCount > 0 {
				a.statusKind = statusNeutral
			}
		}
		a.mu.Unlock()
		close(done)
	})
}

func summarizeGroup(items []groupRunItem, durationMs int64) reporter.Summary {
	var records []collector.ThreadRecord
	for _, item := range items {
		if item.Result != nil {
			records = append(records, item.Result.Records...)
		}
	}
	return reporter.Generate(records, durationMs).Summary
}

type groupReport struct {
	Version    int               `json:"version"`
	Name       string            `json:"name"`
	StartedAt  time.Time         `json:"startedAt"`
	FinishedAt time.Time         `json:"finishedAt"`
	DurationMs int64             `json:"durationMs"`
	Canceled   bool              `json:"canceled"`
	Summary    reporter.Summary  `json:"summary"`
	Items      []groupReportItem `json:"items"`
}

type groupReportItem struct {
	GroupName string          `json:"groupName"`
	ItemName  string          `json:"itemName"`
	RunID     string          `json:"runId"`
	Report    reporter.Report `json:"report"`
}

func buildGroupReport(session *groupRun) groupReport {
	report := groupReport{
		Version:    1,
		Name:       session.Name,
		StartedAt:  session.StartedAt,
		FinishedAt: session.FinishedAt,
		DurationMs: session.DurationMs,
		Canceled:   session.Canceled,
		Summary:    summarizeGroup(session.Items, session.DurationMs),
	}
	for _, item := range session.Items {
		if item.Result == nil {
			continue
		}
		report.Items = append(report.Items, groupReportItem{
			GroupName: item.GroupName,
			ItemName:  item.ItemName,
			RunID:     item.RunID,
			Report:    item.Result.Report,
		})
	}
	return report
}
