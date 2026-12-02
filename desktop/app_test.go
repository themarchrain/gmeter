package desktop

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gmeter/internal/collector"
	"gmeter/internal/engine"
	"gmeter/internal/reporter"
	"gmeter/internal/workspace"

	"github.com/egoist/mygo/ui"
)

type fakeRunner struct {
	events []engine.RunEvent
	result *engine.RunResult
	err    error
	called bool
}

func (f *fakeRunner) Run(ctx context.Context, plan engine.TestPlan, opts engine.RunOptions, sink engine.EventSink) (*engine.RunResult, error) {
	f.called = true
	for _, event := range f.events {
		if sink != nil {
			sink.Publish(event)
		}
	}
	return f.result, f.err
}

type blockingRunner struct{}

func (blockingRunner) Run(ctx context.Context, plan engine.TestPlan, opts engine.RunOptions, sink engine.EventSink) (*engine.RunResult, error) {
	<-ctx.Done()
	return &engine.RunResult{Report: reporter.Report{}}, ctx.Err()
}

func TestEditRequestFields(t *testing.T) {
	app := NewApp()
	tt := ui.NewTester(app.view, 1280, 800)

	if err := tt.Click("Desktop Run"); err != nil {
		t.Fatalf("select item: %v", err)
	}
	if err := tt.Click("URL"); err != nil {
		t.Fatalf("focus url: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("http://127.0.0.1:18080/api")

	if err := tt.Click("请求方法"); err != nil {
		t.Fatalf("open method select: %v", err)
	}
	if err := tt.Click("GET"); err != nil {
		t.Fatalf("choose method: %v", err)
	}

	_, item := app.selected()
	if item == nil {
		t.Fatal("selected item is nil")
	}
	if item.Request.URL != "http://127.0.0.1:18080/api" {
		t.Errorf("url = %q", item.Request.URL)
	}
	if item.Request.Method != "GET" {
		t.Errorf("method = %q", item.Request.Method)
	}
	if !app.dirty {
		t.Error("editing the request should mark the workspace dirty")
	}
}

func TestSelectingAnotherItemShowsItsRequest(t *testing.T) {
	app := NewApp()
	ws, err := workspace.Normalize([]byte(`{
		"version": 2,
		"groups": [{"id": "g1", "name": "API", "items": [
			{"id": "i1", "name": "First", "request": {"method": "GET", "url": "https://example.com/one"}},
			{"id": "i2", "name": "Second", "request": {"method": "GET", "url": "https://example.com/two"}}
		]}]
	}`), workspace.NormalizeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	app.workspace = ws
	app.selection = ws.InitialSelection()

	tt := ui.NewTester(app.view, 1280, 800)
	if err := tt.Click("Second"); err != nil {
		t.Fatalf("select second item: %v", err)
	}
	if app.selection.ItemID != "i2" {
		t.Errorf("selection = %+v", app.selection)
	}
	info, ok := tt.Access("URL")
	if !ok || info.Value != "https://example.com/two" {
		t.Errorf("url input = %+v, found %v", info, ok)
	}
}

func TestRunAppendsTracesAndUpdatesStatus(t *testing.T) {
	app := NewApp()
	app.runner = &fakeRunner{
		events: []engine.RunEvent{
			{Type: engine.EventRunStarted},
			{Type: engine.EventRequestFinished, ThreadID: 0, LoopIndex: 0, Request: &collector.RequestRecord{
				RequestIndex:   0,
				URL:            "https://example.com/api",
				Method:         "POST",
				ResponseStatus: 200,
				ResponseTimeMs: 12,
				Success:        true,
			}},
			{Type: engine.EventRunCompleted},
		},
		result: &engine.RunResult{Report: reporter.Report{Summary: reporter.Summary{
			TotalThreads:      1,
			TotalRequests:     1,
			SuccessCount:      1,
			AvgResponseTimeMs: 12,
			P90ResponseTimeMs: 12,
			P99ResponseTimeMs: 12,
		}}},
	}

	tt := ui.NewTester(app.view, 1280, 800)
	if err := tt.Click("开始"); err != nil {
		t.Fatalf("start: %v", err)
	}
	done := app.runDone()
	if done == nil {
		t.Fatal("run did not start")
	}
	<-done
	tt.Frame()

	if got := app.traceCount(); got != 1 {
		t.Errorf("traces = %d, want 1", got)
	}
	if status, kind := app.currentStatus(); status != "完成：1 成功 / 0 失败" || kind != statusSuccess {
		t.Errorf("status = %q (%d)", status, kind)
	}
	if !tt.HasText("完成：1 成功 / 0 失败") {
		t.Errorf("status text not shown, texts %q", tt.Texts())
	}
	if !tt.HasText("P90") || !tt.HasText("12 ms") {
		t.Errorf("live summary not shown, texts %q", tt.Texts())
	}
}

func TestStopCancelsRun(t *testing.T) {
	app := NewApp()
	app.runner = blockingRunner{}

	tt := ui.NewTester(app.view, 1280, 800)
	if err := tt.Click("开始"); err != nil {
		t.Fatalf("start: %v", err)
	}
	done := app.runDone()
	if done == nil {
		t.Fatal("run did not start")
	}
	if running, status := app.currentRunState(); !running || status != "运行中" {
		t.Fatalf("running = %v, status = %q", running, status)
	}
	if err := tt.Click("停止"); err != nil {
		t.Fatalf("stop: %v", err)
	}
	<-done
	tt.Frame()

	if running, _ := app.currentRunState(); running {
		t.Error("run should be stopped")
	}
	if status, _ := app.currentStatus(); status != "已停止" {
		t.Errorf("status = %q, want 已停止", status)
	}
}

func TestDryRunDoesNotRun(t *testing.T) {
	app := NewApp()
	runner := &fakeRunner{}
	app.runner = runner

	tt := ui.NewTester(app.view, 1280, 800)
	if err := tt.Click("校验"); err != nil {
		t.Fatalf("validate: %v", err)
	}

	if runner.called {
		t.Error("dry run should not execute requests")
	}
	if status, kind := app.currentStatus(); status != "配置有效" || kind != statusSuccess {
		t.Errorf("status = %q (%d)", status, kind)
	}
	if running, _ := app.currentRunState(); running {
		t.Error("dry run should not be running")
	}
}

func TestInvalidConfigFailsValidation(t *testing.T) {
	app := NewApp()
	_, item := app.selected()
	item.Request.URL = ""
	runner := &fakeRunner{}
	app.runner = runner

	tt := ui.NewTester(app.view, 1280, 800)
	if err := tt.Click("校验"); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if runner.called {
		t.Error("invalid config should not run")
	}
	status, kind := app.currentStatus()
	if kind != statusError || !strings.Contains(status, "校验失败") {
		t.Errorf("status = %q (%d)", status, kind)
	}
}

func TestResultsTabEmptyState(t *testing.T) {
	app := NewApp()
	tt := ui.NewTester(app.view, 1280, 800)
	if err := tt.Click("结果"); err != nil {
		t.Fatalf("open results tab: %v", err)
	}
	if !tt.HasText("没有匹配的结果") {
		t.Errorf("empty table message missing, texts %q", tt.Texts())
	}
	if !tt.HasText("选择一条记录查看详情") {
		t.Errorf("empty detail message missing, texts %q", tt.Texts())
	}
}

func TestTraceCapKeepsLatest(t *testing.T) {
	app := NewApp()
	events := make([]engine.RunEvent, 0, 600)
	for i := 0; i < 600; i++ {
		events = append(events, engine.RunEvent{
			Type:    engine.EventRequestFinished,
			Request: &collector.RequestRecord{RequestIndex: i, Success: true},
		})
	}
	app.applyEvents(events)

	if got := app.traceCount(); got != maxTraces {
		t.Fatalf("traces = %d, want %d", got, maxTraces)
	}
	if got := app.firstTraceRequestIndex(); got != 100 {
		t.Errorf("oldest kept request index = %d, want 100", got)
	}
}

func TestRunAgainstLocalServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	app := NewApp()
	app.workspace.DefaultExecution.Threads = 2
	app.workspace.DefaultExecution.Loops = 3
	item := &app.workspace.Groups[0].Items[0]
	item.Request.Method = "GET"
	item.Request.URL = server.URL

	tt := ui.NewTester(app.view, 1280, 800)
	if err := tt.Click("开始"); err != nil {
		t.Fatalf("start: %v", err)
	}
	done := app.runDone()
	if done == nil {
		t.Fatal("run did not start")
	}
	<-done
	tt.Frame()

	if got := app.traceCount(); got != 6 {
		t.Errorf("traces = %d, want 6", got)
	}
	status, kind := app.currentStatus()
	if kind != statusSuccess || !strings.HasPrefix(status, "完成：6 成功") {
		t.Errorf("status = %q (%d)", status, kind)
	}
}

func (a *App) runDone() chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.done
}

func (a *App) traceCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.traces)
}

func (a *App) firstTraceRequestIndex() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.traces) == 0 {
		return -1
	}
	return a.traces[0].RequestIndex
}

func (a *App) currentRunState() (bool, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running, a.status
}

func (a *App) currentStatus() (string, statusKind) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.status, a.statusKind
}
