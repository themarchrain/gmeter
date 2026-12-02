package desktop

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"gmeter/internal/engine"
	"gmeter/internal/workspace"

	"github.com/egoist/mygo"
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

// App holds the desktop application state.
type App struct {
	// Main-thread state, changed by the view and by UI callbacks.
	workspace    *workspace.Workspace
	selection    workspace.Selection
	closedGroups map[string]bool
	tab          tab
	path         string
	dirty        bool

	mu         sync.Mutex
	running    bool
	status     string
	statusKind statusKind
	traces     []workspace.Trace
	lastResult *engine.RunResult
	cancel     context.CancelFunc
	runner     engine.Runner
	dispatch   func(func())
	done       chan struct{}
}

// NewApp returns an app with a default workspace.
func NewApp() *App {
	ws := workspace.Default()
	return &App{
		workspace:    ws,
		selection:    ws.InitialSelection(),
		closedGroups: map[string]bool{},
		status:       "就绪",
		runner:       engine.NewRunner(),
		dispatch:     func(fn func()) { fn() },
	}
}

func (a *App) attach(win *mygo.Window) {
	a.mu.Lock()
	a.dispatch = win.Update
	a.mu.Unlock()
}

func (a *App) post(fn func()) {
	a.mu.Lock()
	dispatch := a.dispatch
	a.mu.Unlock()
	dispatch(fn)
}

// StartRun validates the selected item and runs it, or only validates it when
// dryRun is true.
func (a *App) StartRun(dryRun bool) {
	group, item := a.selected()
	if item == nil {
		a.setStatus("请先选择一个请求条目", statusError)
		return
	}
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

	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return
	}
	buffer := &eventBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.running = true
	a.status = "运行中"
	a.statusKind = statusNeutral
	a.traces = nil
	a.lastResult = nil
	a.cancel = cancel
	a.done = done
	runner := a.runner
	a.mu.Unlock()

	go a.execute(ctx, runner, plan, opts, buffer, done)
}

func (a *App) execute(ctx context.Context, runner engine.Runner, plan engine.TestPlan, opts engine.RunOptions, buffer *eventBuffer, done chan struct{}) {
	type outcome struct {
		result *engine.RunResult
		err    error
	}
	out := make(chan outcome, 1)
	go func() {
		result, err := runner.Run(ctx, plan, opts, buffer)
		out <- outcome{result: result, err: err}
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
	a.post(func() { a.applyEvents(events) })
}

func (a *App) applyEvents(events []engine.RunEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.appendTraces(events)
}

func (a *App) appendTraces(events []engine.RunEvent) {
	for _, event := range events {
		if event.Type != engine.EventRequestFinished || event.Request == nil {
			continue
		}
		request := event.Request
		a.traces = append(a.traces, workspace.Trace{
			ThreadID:       event.ThreadID,
			LoopIndex:      event.LoopIndex,
			RequestIndex:   request.RequestIndex,
			Success:        request.Success,
			Method:         request.Method,
			URL:            request.URL,
			RequestHeaders: request.RequestHeaders,
			ResponseStatus: request.ResponseStatus,
			ResponseTimeMs: request.ResponseTimeMs,
			ResponseBody:   request.ResponseBody,
			Error:          request.Error,
		})
	}
	if len(a.traces) > maxTraces {
		a.traces = append([]workspace.Trace(nil), a.traces[len(a.traces)-maxTraces:]...)
	}
}

func (a *App) finish(buffer *eventBuffer, result *engine.RunResult, err error, done chan struct{}) {
	events := buffer.drain()
	a.post(func() {
		a.mu.Lock()
		a.appendTraces(events)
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

func (a *App) runState() (running bool, status string, kind statusKind, traces []workspace.Trace) {
	a.mu.Lock()
	defer a.mu.Unlock()
	traces = append([]workspace.Trace(nil), a.traces...)
	return a.running, a.status, a.statusKind, traces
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

type eventBuffer struct {
	mu     sync.Mutex
	events []engine.RunEvent
}

// Publish buffers an engine event until the next view refresh.
func (b *eventBuffer) Publish(event engine.RunEvent) {
	b.mu.Lock()
	b.events = append(b.events, event)
	b.mu.Unlock()
}

func (b *eventBuffer) drain() []engine.RunEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.events) == 0 {
		return nil
	}
	events := b.events
	b.events = nil
	return events
}
