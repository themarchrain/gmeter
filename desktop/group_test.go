package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gmeter/internal/collector"
	"gmeter/internal/engine"
	"gmeter/internal/reporter"
	"gmeter/internal/workspace"

	"github.com/egoist/mygo/ui"
)

type countingRunner struct {
	mu    sync.Mutex
	plans []engine.TestPlan
}

func (r *countingRunner) Run(ctx context.Context, plan engine.TestPlan, opts engine.RunOptions, sink engine.EventSink) (*engine.RunResult, error) {
	r.mu.Lock()
	r.plans = append(r.plans, plan)
	r.mu.Unlock()

	request := collector.RequestRecord{
		RequestIndex:   0,
		URL:            plan.Request.URL,
		Method:         plan.Request.Method,
		ResponseStatus: 200,
		ResponseTimeMs: 5,
		Success:        true,
	}
	if sink != nil {
		sink.Publish(engine.RunEvent{Type: engine.EventRequestFinished, Request: &request})
	}
	records := []collector.ThreadRecord{{
		ThreadId:    0,
		LoopResults: []collector.LoopRecord{{LoopIndex: 0, Requests: []collector.RequestRecord{request}}},
	}}
	return &engine.RunResult{Records: records, Report: reporter.Generate(records, 1)}, nil
}

func (r *countingRunner) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.plans)
}

type gatedRunner struct {
	mu      sync.Mutex
	calls   int
	started chan struct{}
	once    sync.Once
}

func (r *gatedRunner) Run(ctx context.Context, plan engine.TestPlan, opts engine.RunOptions, sink engine.EventSink) (*engine.RunResult, error) {
	r.mu.Lock()
	r.calls++
	r.mu.Unlock()
	r.once.Do(func() { close(r.started) })
	<-ctx.Done()
	return nil, ctx.Err()
}

func (r *gatedRunner) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

func groupApp(t *testing.T) (*App, *workspace.Group, *countingRunner, *ui.Tester) {
	t.Helper()
	app := NewApp()
	group := &app.workspace.Groups[0]
	second := workspace.NewItem(workspace.NewID, "Second")
	second.Request.URL = "https://example.com/second"
	second.Request.Method = "GET"
	group.Items = append(group.Items, second)
	app.selection = workspace.Selection{Type: workspace.SelectionGroup, GroupID: group.ID}

	runner := &countingRunner{}
	app.runner = runner
	return app, group, runner, ui.NewTester(app.view, 1280, 1000)
}

func (a *App) groupSession() *groupRun {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lastGroup
}

func TestGroupRunRunsDirectItemsSerially(t *testing.T) {
	app, group, runner, tt := groupApp(t)

	if err := tt.Click("开始"); err != nil {
		t.Fatalf("start group: %v", err)
	}
	done := app.runDone()
	if done == nil {
		t.Fatal("group run did not start")
	}
	<-done
	tt.Frame()

	if calls := runner.callCount(); calls != 2 {
		t.Errorf("runner calls = %d, want 2", calls)
	}
	session := app.groupSession()
	if session == nil {
		t.Fatal("group run was not recorded")
	}
	if len(session.Items) != 2 {
		t.Fatalf("completed items = %d, want 2", len(session.Items))
	}
	if session.Name != group.Name {
		t.Errorf("session name = %q, want %q", session.Name, group.Name)
	}
	if got := session.Items[0].ItemName; got != "Desktop Run" {
		t.Errorf("first item = %q", got)
	}
	if got := session.Items[1].ItemName; got != "Second" {
		t.Errorf("second item = %q", got)
	}
	if session.Summary.TotalRequests != 2 || session.Summary.SuccessCount != 2 {
		t.Errorf("summary = %+v", session.Summary)
	}

	status, kind := app.currentStatus()
	if kind != statusSuccess || !strings.HasPrefix(status, "完成：2 成功 / 0 失败") {
		t.Errorf("status = %q (%d)", status, kind)
	}

	traces := app.snapshotTraces()
	if len(traces) != 2 {
		t.Fatalf("traces = %d, want 2", len(traces))
	}
	if traces[0].GroupName != group.Name || traces[0].ItemName != "Desktop Run" {
		t.Errorf("first trace labels = %q / %q", traces[0].GroupName, traces[0].ItemName)
	}
	if traces[1].ItemName != "Second" {
		t.Errorf("second trace item = %q", traces[1].ItemName)
	}
}

func TestGroupRunPrevalidatesAllItems(t *testing.T) {
	app, group, runner, tt := groupApp(t)
	group.Items[1].Request.URL = ""

	if err := tt.Click("开始"); err != nil {
		t.Fatalf("start group: %v", err)
	}
	if calls := runner.callCount(); calls != 0 {
		t.Errorf("runner calls = %d, want 0", calls)
	}
	if app.runDone() != nil {
		t.Error("invalid group should not start a run")
	}
	if app.groupSession() != nil {
		t.Error("invalid group should not record a session")
	}
	if app.selection.Type != workspace.SelectionItem || app.selection.ItemID != group.Items[1].ID {
		t.Errorf("selection = %+v, want the invalid item", app.selection)
	}
	status, kind := app.currentStatus()
	if kind != statusError || !strings.Contains(status, "校验失败（Second）") {
		t.Errorf("status = %q (%d)", status, kind)
	}
}

func TestGroupRunStopCancelsCurrentItemOnly(t *testing.T) {
	app, _, _, tt := groupApp(t)
	runner := &gatedRunner{started: make(chan struct{})}
	app.runner = runner

	if err := tt.Click("开始"); err != nil {
		t.Fatalf("start group: %v", err)
	}
	done := app.runDone()
	if done == nil {
		t.Fatal("group run did not start")
	}
	select {
	case <-runner.started:
	case <-time.After(2 * time.Second):
		t.Fatal("runner did not start")
	}
	tt.Frame()
	if err := tt.Click("停止"); err != nil {
		t.Fatalf("stop group: %v", err)
	}
	<-done
	tt.Frame()

	if calls := runner.callCount(); calls != 1 {
		t.Errorf("runner calls = %d, want 1", calls)
	}
	if status, _ := app.currentStatus(); status != "已停止" {
		t.Errorf("status = %q, want 已停止", status)
	}
	session := app.groupSession()
	if session == nil || !session.Canceled {
		t.Fatalf("session = %+v, want canceled", session)
	}
	if len(session.Items) != 0 {
		t.Errorf("canceled item should not be exported, items = %d", len(session.Items))
	}
	if app.exportAvailable() {
		t.Error("a canceled group without completed items should not be exportable")
	}
	path := filepath.Join(t.TempDir(), "empty.json")
	if err := app.writeReport(path); !errors.Is(err, errNoReport) {
		t.Errorf("writeReport error = %v", err)
	}
}

func TestGroupRunAgainstLocalServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	app := NewApp()
	app.workspace.DefaultExecution.Threads = 2
	app.workspace.DefaultExecution.Loops = 2
	group := &app.workspace.Groups[0]
	group.Items[0].Request.Method = "GET"
	group.Items[0].Request.URL = server.URL + "/one"
	second := workspace.NewItem(workspace.NewID, "Second")
	second.Request.Method = "GET"
	second.Request.URL = server.URL + "/two"
	group.Items = append(group.Items, second)
	app.selection = workspace.Selection{Type: workspace.SelectionGroup, GroupID: group.ID}

	tt := ui.NewTester(app.view, 1280, 1000)
	if err := tt.Click("开始"); err != nil {
		t.Fatalf("start group: %v", err)
	}
	done := app.runDone()
	if done == nil {
		t.Fatal("group run did not start")
	}
	<-done
	tt.Frame()

	if got := app.traceCount(); got != 8 {
		t.Errorf("traces = %d, want 8", got)
	}
	status, kind := app.currentStatus()
	if kind != statusSuccess || !strings.HasPrefix(status, "完成：8 成功 / 0 失败") {
		t.Errorf("status = %q (%d)", status, kind)
	}
	session := app.groupSession()
	if session == nil || len(session.Items) != 2 {
		t.Fatalf("session = %+v", session)
	}
	if session.Summary.TotalRequests != 8 || session.Summary.SuccessCount != 8 {
		t.Errorf("summary = %+v", session.Summary)
	}

	traces := app.snapshotTraces()
	if traces[0].ItemName != "Desktop Run" || traces[4].ItemName != "Second" {
		t.Errorf("trace labels = %q / %q", traces[0].ItemName, traces[4].ItemName)
	}
}

func TestGroupReportExport(t *testing.T) {
	app, group, _, tt := groupApp(t)

	if err := tt.Click("开始"); err != nil {
		t.Fatalf("start group: %v", err)
	}
	done := app.runDone()
	if done == nil {
		t.Fatal("group run did not start")
	}
	<-done

	path := filepath.Join(t.TempDir(), "group-report.json")
	if err := app.writeReport(path); err != nil {
		t.Fatalf("write report: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var report groupReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if report.Version != 1 {
		t.Errorf("version = %d, want 1", report.Version)
	}
	if report.Name != group.Name {
		t.Errorf("name = %q, want %q", report.Name, group.Name)
	}
	if report.Canceled {
		t.Error("completed group report should not be canceled")
	}
	if report.Summary.TotalRequests != 2 || report.Summary.SuccessCount != 2 {
		t.Errorf("summary = %+v", report.Summary)
	}
	if len(report.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(report.Items))
	}
	for i, item := range report.Items {
		if item.GroupName != group.Name {
			t.Errorf("item %d group = %q", i, item.GroupName)
		}
		if item.RunID == "" {
			t.Errorf("item %d has no run id", i)
		}
		if item.Report.Summary.TotalRequests != 1 {
			t.Errorf("item %d report = %+v", i, item.Report.Summary)
		}
	}
	if report.Items[0].RunID == report.Items[1].RunID {
		t.Error("item run ids should be unique")
	}
}

func TestLiveSummaryCountsBeyondTraceCap(t *testing.T) {
	app := NewApp()
	app.mu.Lock()
	app.running = true
	app.mu.Unlock()

	events := make([]engine.RunEvent, 600)
	for i := range events {
		events[i] = engine.RunEvent{
			Type: engine.EventRequestFinished,
			Request: &collector.RequestRecord{
				Success:        true,
				ResponseTimeMs: int64(i),
			},
		}
	}
	app.applyEvents(events)

	if got := app.traceCount(); got != maxTraces {
		t.Fatalf("traces = %d, want %d", got, maxTraces)
	}
	totals := app.totals(app.snapshotTraces())
	if totals.Requests != 600 || totals.Success != 600 {
		t.Errorf("live totals = %+v", totals)
	}
	if totals.P99Ms != 593 {
		t.Errorf("p99 = %d, want 593", totals.P99Ms)
	}
}
