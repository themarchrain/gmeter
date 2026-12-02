package desktop

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"gmeter/internal/collector"
	"gmeter/internal/engine"
	"gmeter/internal/reporter"
	"gmeter/internal/workspace"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const maxTraces = 500

type statusKind int

const (
	statusNeutral statusKind = iota
	statusSuccess
	statusError
)

type tab int

const (
	tabConfig tab = iota
	tabResults
)

type headerRow struct {
	Key   string
	Value string
}

type confirmAction int

const (
	confirmOpen confirmAction = iota + 1
	confirmDeleteGroup
	confirmDeleteItem
	confirmQuit
)

type confirmState struct {
	Action      confirmAction
	Title       string
	Message     string
	ActionLabel string
	GroupID     string
	ItemID      string
}

// App holds the desktop application state.
type App struct {
	// Main-thread state, changed by the view and by UI callbacks.
	workspace    *workspace.Workspace
	selection    workspace.Selection
	closedGroups map[string]bool
	tab          tab
	path         string

	rowsItemID string
	headerRows []headerRow
	userRows   [][]headerRow
	copyTarget string

	resultsOutcome  string
	resultsStatus   string
	resultsLatency  string
	resultsSort     string
	resultsSearch   string
	resultsSelected int
	resultsPanel    int
	resultsList     ui.ListState

	confirm    *confirmState
	allowClose bool

	mu         sync.Mutex
	running    bool
	status     string
	statusKind statusKind
	dirty      bool
	traces     []workspace.Trace
	live       liveStats
	lastResult *engine.RunResult
	lastGroup  *groupRun
	cancel     context.CancelFunc
	runner     engine.Runner
	dispatch   func(func())
	done       chan struct{}
	win        *mygo.Window
}

// NewApp returns an app with a default workspace.
func NewApp() *App {
	ws := workspace.Default()
	return &App{
		workspace:       ws,
		selection:       ws.InitialSelection(),
		closedGroups:    map[string]bool{},
		status:          "就绪",
		resultsOutcome:  "全部",
		resultsStatus:   "全部",
		resultsLatency:  "全部",
		resultsSort:     "最新",
		resultsSelected: -1,
		runner:          engine.NewRunner(),
		dispatch:        func(fn func()) { fn() },
	}
}

func (a *App) attach(win *mygo.Window) {
	a.mu.Lock()
	a.win = win
	a.dispatch = win.Update
	a.mu.Unlock()
}

func (a *App) post(fn func()) {
	a.mu.Lock()
	dispatch := a.dispatch
	a.mu.Unlock()
	dispatch(fn)
}

// StartRun runs the selected item or group, or only validates it when dryRun
// is true.
func (a *App) StartRun(dryRun bool) {
	group, item := a.selected()
	switch {
	case item != nil:
		a.startItemRun(group, item, dryRun)
	case group != nil:
		a.startGroupRun(group, dryRun)
	default:
		a.setStatus("请先选择一个分组或请求条目", statusError)
	}
}

func (a *App) startItemRun(group *workspace.Group, item *workspace.Item, dryRun bool) {
	plan := a.workspace.ResolvePlan(group, item)
	config := a.workspace.ResolveExecution(group, item)
	opts := config.RunOptions()

	if err := engine.Validate(plan, opts); err != nil {
		a.setStatus("校验失败："+err.Error(), statusError)
		return
	}
	if dryRun || config.DryRun {
		a.setStatus("配置有效", statusSuccess)
		return
	}

	ctx, done, runner, ok := a.beginRun()
	if !ok {
		return
	}
	buffer := &eventBuffer{}
	buffer.setLabel(group.Name, item.Name)
	go a.execute(ctx, runner, plan, opts, buffer, done)
}

// beginRun switches the app into the running state. Callers must have already
// validated the plan.
func (a *App) beginRun() (context.Context, chan struct{}, engine.Runner, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running {
		return nil, nil, nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.running = true
	a.status = "运行中"
	a.statusKind = statusNeutral
	a.traces = nil
	a.live = liveStats{}
	a.lastResult = nil
	a.lastGroup = nil
	a.cancel = cancel
	a.done = done
	a.resultsSelected = -1
	return ctx, done, a.runner, true
}

type runOutcome struct {
	result *engine.RunResult
	err    error
}

func (a *App) execute(ctx context.Context, runner engine.Runner, plan engine.TestPlan, opts engine.RunOptions, buffer *eventBuffer, done chan struct{}) {
	out := make(chan runOutcome, 1)
	go func() {
		result, err := runner.Run(ctx, plan, opts, buffer)
		out <- runOutcome{result: result, err: err}
	}()

	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			a.flush(buffer)
		case o := <-out:
			a.finish(buffer, o.result, o.err, done)
			return
		}
	}
}

func (a *App) flush(buffer *eventBuffer) {
	events := buffer.drain()
	if len(events) == 0 {
		return
	}
	a.post(func() { a.applyBuffered(events) })
}

func (a *App) applyEvents(events []engine.RunEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, event := range events {
		a.appendTrace(event, "", "")
	}
	a.trimTraces()
}

func (a *App) applyBuffered(events []bufferedEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.appendBufferedLocked(events)
}

func (a *App) appendBufferedLocked(events []bufferedEvent) {
	for _, event := range events {
		a.appendTrace(event.event, event.groupName, event.itemName)
	}
	a.trimTraces()
}

func (a *App) appendTrace(event engine.RunEvent, groupName, itemName string) {
	if event.Type != engine.EventRequestFinished || event.Request == nil {
		return
	}
	request := event.Request
	a.traces = append(a.traces, workspace.Trace{
		GroupName:       groupName,
		ItemName:        itemName,
		ThreadID:        event.ThreadID,
		LoopIndex:       event.LoopIndex,
		RequestIndex:    request.RequestIndex,
		Success:         request.Success,
		Method:          request.Method,
		URL:             request.URL,
		RequestHeaders:  request.RequestHeaders,
		RequestBody:     request.RequestBody,
		ResponseStatus:  request.ResponseStatus,
		ResponseHeaders: request.ResponseHeaders,
		ResponseTimeMs:  request.ResponseTimeMs,
		ResponseBody:    request.ResponseBody,
		Error:           request.Error,
	})
	a.live.add(request)
}

func (a *App) trimTraces() {
	if len(a.traces) > maxTraces {
		a.traces = append([]workspace.Trace(nil), a.traces[len(a.traces)-maxTraces:]...)
	}
}

func (a *App) finish(buffer *eventBuffer, result *engine.RunResult, err error, done chan struct{}) {
	events := buffer.drain()
	a.post(func() {
		a.mu.Lock()
		a.appendBufferedLocked(events)
		if result != nil {
			a.lastResult = result
		}
		a.running = false
		a.cancel = nil
		switch {
		case err == nil:
			success, failed := 0, 0
			if result != nil {
				success = result.Report.Summary.SuccessCount
				failed = result.Report.Summary.FailCount
			}
			a.status = fmt.Sprintf("完成：%d 成功 / %d 失败", success, failed)
			a.statusKind = statusSuccess
			if failed > 0 {
				a.statusKind = statusNeutral
			}
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			a.status = "已停止"
			a.statusKind = statusNeutral
		default:
			a.status = "运行失败：" + err.Error()
			a.statusKind = statusError
		}
		a.mu.Unlock()
		close(done)
	})
}

// StopRun cancels the running test, if any.
func (a *App) StopRun() {
	a.mu.Lock()
	cancel := a.cancel
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) setStatus(status string, kind statusKind) {
	a.mu.Lock()
	a.status = status
	a.statusKind = kind
	a.mu.Unlock()
}

func (a *App) setDirty(dirty bool) {
	a.mu.Lock()
	a.dirty = dirty
	a.mu.Unlock()
}

func (a *App) isDirty() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.dirty
}

func (a *App) runState() (running bool, status string, kind statusKind, traces []workspace.Trace) {
	a.mu.Lock()
	defer a.mu.Unlock()
	traces = append([]workspace.Trace(nil), a.traces...)
	return a.running, a.status, a.statusKind, traces
}

type resultTotals struct {
	Requests int
	Success  int
	Failed   int
	AvgMs    float64
	P90Ms    int64
	P99Ms    int64
}

type liveStats struct {
	total     int
	success   int
	failed    int
	totalMs   int64
	latencies []int64
}

func (s *liveStats) add(request *collector.RequestRecord) {
	s.total++
	if request.Success {
		s.success++
	} else {
		s.failed++
	}
	s.totalMs += request.ResponseTimeMs
	s.latencies = append(s.latencies, request.ResponseTimeMs)
}

func (s *liveStats) snapshot() resultTotals {
	if s.total == 0 {
		return resultTotals{}
	}
	sorted := append([]int64(nil), s.latencies...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return resultTotals{
		Requests: s.total,
		Success:  s.success,
		Failed:   s.failed,
		AvgMs:    float64(s.totalMs) / float64(s.total),
		P90Ms:    latencyPercentile(sorted, 90),
		P99Ms:    latencyPercentile(sorted, 99),
	}
}

func latencyPercentile(sorted []int64, p int) int64 {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[(len(sorted)-1)*p/100]
}

func totalsFromSummary(summary reporter.Summary) resultTotals {
	return resultTotals{
		Requests: summary.TotalRequests,
		Success:  summary.SuccessCount,
		Failed:   summary.FailCount,
		AvgMs:    summary.AvgResponseTimeMs,
		P90Ms:    summary.P90ResponseTimeMs,
		P99Ms:    summary.P99ResponseTimeMs,
	}
}

// totals prefers the finished run summary and falls back to the live
// accumulator, which sees every event even when the trace list is capped.
func (a *App) totals(traces []workspace.Trace) resultTotals {
	a.mu.Lock()
	if !a.running {
		if a.lastResult != nil {
			summary := a.lastResult.Report.Summary
			a.mu.Unlock()
			return totalsFromSummary(summary)
		}
		if a.lastGroup != nil && len(a.lastGroup.Items) > 0 {
			summary := a.lastGroup.Summary
			a.mu.Unlock()
			return totalsFromSummary(summary)
		}
	}
	live := a.live.snapshot()
	a.mu.Unlock()
	if live.Requests > 0 {
		return live
	}

	stats := workspace.BuildResultStats(traces)
	return resultTotals{
		Requests: stats.Total,
		Success:  stats.Success,
		Failed:   stats.Failed,
		AvgMs:    stats.AvgLatencyMs,
		P90Ms:    stats.P90LatencyMs,
		P99Ms:    stats.P99LatencyMs,
	}
}

func (a *App) selected() (*workspace.Group, *workspace.Item) {
	group := a.workspace.FindGroup(a.selection.GroupID)
	if group == nil {
		return nil, nil
	}
	if a.selection.Type != workspace.SelectionItem {
		return group, nil
	}
	return group, group.FindItem(a.selection.ItemID)
}

func (a *App) groupOpen(id string) bool {
	return !a.closedGroups[id]
}

func (a *App) setGroupOpen(id string, open bool) {
	if open {
		delete(a.closedGroups, id)
		return
	}
	a.closedGroups[id] = true
}

func (a *App) isTopLevelGroup(id string) bool {
	for i := range a.workspace.Groups {
		if a.workspace.Groups[i].ID == id {
			return true
		}
	}
	return false
}

func (a *App) addGroup() {
	group := workspace.NewGroup(workspace.NewID, "新建分组")
	a.workspace.Groups = append(a.workspace.Groups, group)
	a.selection = workspace.Selection{Type: workspace.SelectionGroup, GroupID: group.ID}
	a.setDirty(true)
}

func (a *App) addSubgroup() {
	parent, _ := a.selected()
	if parent == nil {
		a.addGroup()
		return
	}
	group := workspace.NewGroup(workspace.NewID, "新建分组")
	parent.Groups = append(parent.Groups, group)
	delete(a.closedGroups, parent.ID)
	a.selection = workspace.Selection{Type: workspace.SelectionGroup, GroupID: group.ID}
	a.setDirty(true)
}

func (a *App) addItem() {
	group, _ := a.selected()
	if group == nil {
		a.addGroup()
		group, _ = a.selected()
	}
	item := workspace.NewItem(workspace.NewID, "新建请求")
	group.Items = append(group.Items, item)
	a.selection = workspace.Selection{Type: workspace.SelectionItem, GroupID: group.ID, ItemID: item.ID}
	a.rowsItemID = ""
	a.setDirty(true)
}

func (a *App) requestDeleteItem() {
	group, item := a.selected()
	if item == nil {
		return
	}
	a.confirm = &confirmState{
		Action:      confirmDeleteItem,
		Title:       "删除请求",
		Message:     fmt.Sprintf("确定删除“%s”吗？此操作无法撤销。", item.Name),
		ActionLabel: "删除",
		GroupID:     group.ID,
		ItemID:      item.ID,
	}
}

func (a *App) requestDeleteGroup() {
	group := a.workspace.FindGroup(a.selection.GroupID)
	if group == nil {
		return
	}
	a.confirm = &confirmState{
		Action:      confirmDeleteGroup,
		Title:       "删除分组",
		Message:     fmt.Sprintf("确定删除分组“%s”及其内容吗？此操作无法撤销。", group.Name),
		ActionLabel: "删除",
		GroupID:     group.ID,
	}
}

func (a *App) requestOpen() {
	if a.isDirty() {
		a.confirm = &confirmState{
			Action:      confirmOpen,
			Title:       "打开工作区",
			Message:     "未保存的更改将丢失，是否继续？",
			ActionLabel: "继续",
		}
		return
	}
	go a.pickOpenWorkspace()
}

func (a *App) applyConfirm() {
	if a.confirm == nil {
		return
	}
	confirm := a.confirm
	a.confirm = nil
	switch confirm.Action {
	case confirmDeleteGroup:
		if a.workspace.RemoveGroup(confirm.GroupID) {
			a.selection = a.workspace.InitialSelection()
			a.rowsItemID = ""
			a.setDirty(true)
		}
	case confirmDeleteItem:
		if group := a.workspace.FindGroup(confirm.GroupID); group != nil && group.RemoveItem(confirm.ItemID) {
			a.selection = workspace.Selection{Type: workspace.SelectionGroup, GroupID: group.ID}
			a.rowsItemID = ""
			a.setDirty(true)
		}
	case confirmOpen:
		go a.pickOpenWorkspace()
	case confirmQuit:
		a.allowClose = true
		if a.win != nil {
			a.win.Close()
		}
	}
}

func (a *App) copyItemTo(item *workspace.Item, target *workspace.Group) {
	if item == nil || target == nil {
		return
	}
	cloned := workspace.CloneItem(*item, workspace.NewID)
	cloned.Name = item.Name + " 副本"
	target.Items = append(target.Items, cloned)
	a.selection = workspace.Selection{Type: workspace.SelectionItem, GroupID: target.ID, ItemID: cloned.ID}
	a.rowsItemID = ""
	a.setDirty(true)
}

func (a *App) ensureRows(item *workspace.Item) {
	if a.rowsItemID == item.ID {
		return
	}
	a.rowsItemID = item.ID
	a.headerRows = rowsFromHeaders(item.Request.Headers)
	a.userRows = make([][]headerRow, len(item.Users))
	for i := range item.Users {
		a.userRows[i] = rowsFromHeaders(item.Users[i].Headers)
	}
}

func (a *App) commitRequestHeaders(item *workspace.Item) {
	item.Request.Headers = headersFromRows(a.headerRows)
}

func rowsFromHeaders(headers map[string]string) []headerRow {
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	rows := make([]headerRow, 0, len(keys))
	for _, key := range keys {
		rows = append(rows, headerRow{Key: key, Value: headers[key]})
	}
	if len(rows) == 0 {
		rows = append(rows, headerRow{})
	}
	return rows
}

func headersFromRows(rows []headerRow) map[string]string {
	headers := make(map[string]string, len(rows))
	for _, row := range rows {
		key := strings.TrimSpace(row.Key)
		if key != "" {
			headers[key] = row.Value
		}
	}
	return headers
}

type bufferedEvent struct {
	event     engine.RunEvent
	groupName string
	itemName  string
}

type eventBuffer struct {
	mu        sync.Mutex
	events    []bufferedEvent
	groupName string
	itemName  string
}

func (b *eventBuffer) setLabel(groupName, itemName string) {
	b.mu.Lock()
	b.groupName = groupName
	b.itemName = itemName
	b.mu.Unlock()
}

// Publish buffers an engine event until the next view refresh, keeping the
// group and item that were active when the event fired.
func (b *eventBuffer) Publish(event engine.RunEvent) {
	b.mu.Lock()
	b.events = append(b.events, bufferedEvent{
		event:     event,
		groupName: b.groupName,
		itemName:  b.itemName,
	})
	b.mu.Unlock()
}

func (b *eventBuffer) drain() []bufferedEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.events) == 0 {
		return nil
	}
	events := b.events
	b.events = nil
	return events
}
