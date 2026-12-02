package workbenchdesktop

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gmeter/internal/workbench"
)

func (a *App) resetLoadDraft() {
	if len(a.workspace.LoadPlans) == 0 {
		a.planDraft = workbench.LoadPlan{}
		a.planRequest = workbench.Request{}
		a.planSaved = false
		a.planDirty = false
		a.planRequestMissing = false
		a.loadPreview = ""
		a.loadPreviewErr = ""
		return
	}
	a.selectPlan(a.workspace.LoadPlans[0].ID)
}

func (a *App) selectPlan(id string) {
	plan := a.workspace.FindLoadPlan(id)
	if plan == nil {
		return
	}
	a.discardUnsavedPlan()
	a.planDraft = cloneLoadPlan(*plan)
	a.planSaved = true
	a.planDirty = false
	a.loadPreview = ""
	a.loadPreviewErr = ""
	request := a.workspace.FindRequest(plan.RequestID)
	if request == nil {
		a.planRequest = workbench.Request{}
		a.planRequestMissing = true
		return
	}
	a.planRequest = request.Clone()
	a.planRequestMissing = false
}

func (a *App) discardUnsavedPlan() {
	if a.planSaved || a.planDraft.ID == "" {
		return
	}
	if a.workspace.FindLoadPlan(a.planDraft.ID) != nil {
		return
	}
	removePlanFromLoadGroups(a.workspace.LoadGroups, a.planDraft.ID)
}

func (a *App) refreshPlanRequest() {
	if a.planDraft.ID == "" || !a.planSaved || a.planDirty {
		return
	}
	request := a.workspace.FindRequest(a.planDraft.RequestID)
	if request == nil {
		a.planRequest = workbench.Request{}
		a.planRequestMissing = true
		return
	}
	a.planRequest = request.Clone()
	a.planRequestMissing = false
}

func cloneLoadPlan(plan workbench.LoadPlan) workbench.LoadPlan {
	cloned := plan
	cloned.Overrides = cloneOverrides(plan.Overrides)
	cloned.Users = make([]workbench.User, len(plan.Users))
	for i := range plan.Users {
		cloned.Users[i].Headers = append([]workbench.Header(nil), plan.Users[i].Headers...)
	}
	if plan.Condition != nil {
		cloned.Condition = &workbench.BusinessCondition{
			Field: plan.Condition.Field,
			Value: plan.Condition.Value,
		}
	}
	return cloned
}

func cloneOverrides(overrides workbench.ExecutionOverrides) workbench.ExecutionOverrides {
	cloned := overrides
	if overrides.Threads != nil {
		value := *overrides.Threads
		cloned.Threads = &value
	}
	if overrides.RampUpSeconds != nil {
		value := *overrides.RampUpSeconds
		cloned.RampUpSeconds = &value
	}
	if overrides.Loops != nil {
		value := *overrides.Loops
		cloned.Loops = &value
	}
	if overrides.RequestTimeoutMs != nil {
		value := *overrides.RequestTimeoutMs
		cloned.RequestTimeoutMs = &value
	}
	if overrides.DryRun != nil {
		value := *overrides.DryRun
		cloned.DryRun = &value
	}
	return cloned
}

func (a *App) startSelectedLoad() {
	a.runMu.Lock()
	running := a.running
	a.runMu.Unlock()
	if running {
		a.setStatus("压测运行中，请先停止当前运行", statusNeutral)
		return
	}
	if a.planDraft.ID == "" {
		a.setStatus("请先新建或选择压测方案", statusError)
		return
	}
	if !a.planSaved || a.planDirty {
		a.setStatus("请先保存方案，再开始压测", statusError)
		return
	}
	if a.planRequestMissing {
		a.setStatus("关联请求不存在，请先修复方案", statusError)
		return
	}
	a.beginLoad(workbench.LoadSelection{PlanID: a.planDraft.ID}, a.planDraft.Name)
}

func (a *App) startGroupLoad(groupID, groupName string) {
	a.runMu.Lock()
	running := a.running
	a.runMu.Unlock()
	if running {
		a.setStatus("压测运行中，请先停止当前运行", statusNeutral)
		return
	}
	a.beginLoad(workbench.LoadSelection{GroupID: groupID}, groupName)
}

func (a *App) beginLoad(selection workbench.LoadSelection, label string) {
	ctx, cancel := context.WithCancel(context.Background())
	snapshot, err := a.workspace.PrepareRun(ctx, selection, a.opts.Credentials)
	if err != nil {
		cancel()
		a.setStatus("无法开始："+err.Error(), statusError)
		return
	}
	id := a.runSequence.Add(1)
	a.runMu.Lock()
	a.runID = id
	a.running = true
	a.runCancel = cancel
	a.stopRequested = false
	a.liveSummary = workbench.LoadSummary{}
	a.liveStatus = workbench.RunStatusRunning
	a.lastLoad = nil
	a.runMu.Unlock()
	a.setStatus("压测运行中："+label, statusNeutral)

	executor := a.executor
	a.startJob(func() {
		result, err := executor.Load(ctx, snapshot, func(update workbench.LoadUpdate) {
			a.post(func() { a.applyLoadUpdate(id, update) })
		})
		a.post(func() { a.finishLoad(id, result, err) })
	})
}

func (a *App) applyLoadUpdate(id uint64, update workbench.LoadUpdate) {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	if a.runID != id || !a.running {
		return
	}
	a.liveSummary = update.Summary
	a.liveStatus = update.Status
}

func (a *App) finishLoad(id uint64, result workbench.LoadResult, err error) {
	a.runMu.Lock()
	if a.runID != id {
		a.runMu.Unlock()
		return
	}
	if !a.running {
		a.runMu.Unlock()
		return
	}
	a.running = false
	cancel := a.runCancel
	a.runCancel = nil
	stopped := a.stopRequested
	a.runMu.Unlock()
	if cancel != nil {
		cancel()
	}

	if result.Status == "" {
		result.Status = workbench.RunStatusCompleted
	}
	a.runMu.Lock()
	a.lastLoad = &result
	a.liveSummary = result.Summary
	a.liveStatus = result.Status
	a.runMu.Unlock()
	a.failureDetailIndex = -1

	switch {
	case stopped || result.Status == workbench.RunStatusCanceled || errors.Is(err, context.Canceled):
		a.setStatus("已停止", statusNeutral)
	case err != nil:
		a.setStatus("压测失败："+err.Error(), statusError)
	case result.Status == workbench.RunStatusFailed:
		a.setStatus("压测失败："+result.Error, statusError)
	default:
		a.setStatus(fmt.Sprintf("完成：%d 成功 / %d 失败", result.Summary.SuccessCount, result.Summary.FailureCount), statusSuccess)
	}

	if historyErr := a.appendLoadHistory(result); historyErr != nil {
		a.setStatus(a.status+"；历史未保存："+historyErr.Error(), statusError)
	}
	if a.historyKind != "" {
		a.refreshHistory()
	}
}

func (a *App) stopLoad() {
	a.runMu.Lock()
	cancel := a.runCancel
	running := a.running
	if running {
		a.stopRequested = true
	}
	a.runMu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	a.setStatus("正在停止…", statusNeutral)
}

func (a *App) loadRunning() bool {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	return a.running
}

func (a *App) loadResultSnapshot() *workbench.LoadResult {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	if a.lastLoad == nil {
		return nil
	}
	cloned := *a.lastLoad
	return &cloned
}

func (a *App) liveSummarySnapshot() workbench.LoadSummary {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	return a.liveSummary
}

func (a *App) liveStatusSnapshot() workbench.RunStatus {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	return a.liveStatus
}

func (a *App) appendLoadHistory(result workbench.LoadResult) error {
	if a.opts.History == nil {
		return nil
	}
	record, err := workbench.BuildLoadHistoryRecord(result, a.historyBodies)
	if err != nil {
		return err
	}
	return a.opts.History.Append(record)
}

func statusLabel(status workbench.RunStatus) string {
	switch status {
	case workbench.RunStatusRunning:
		return "运行中"
	case workbench.RunStatusCompleted:
		return "已完成"
	case workbench.RunStatusCanceled:
		return "已停止"
	case workbench.RunStatusFailed:
		return "失败"
	default:
		return strings.TrimSpace(string(status))
	}
}
