package desktop

import (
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

func resultEvents() []engine.RunEvent {
	return []engine.RunEvent{
		{Type: engine.EventRunStarted},
		{Type: engine.EventRequestFinished, ThreadID: 0, LoopIndex: 0, Request: &collector.RequestRecord{
			RequestIndex:   0,
			Method:         "GET",
			URL:            "https://example.com/fast",
			RequestHeaders: map[string]string{"Accept": "text/plain"},
			ResponseStatus: 200,
			ResponseHeaders: map[string]string{
				"X-Test": "ok",
			},
			ResponseTimeMs: 24,
			ResponseBody:   "hello",
			Success:        true,
		}},
		{Type: engine.EventRequestFinished, ThreadID: 1, LoopIndex: 0, Request: &collector.RequestRecord{
			RequestIndex:   0,
			Method:         "POST",
			URL:            "https://example.com/fail",
			RequestBody:    "{}",
			ResponseStatus: 503,
			ResponseTimeMs: 340,
			Error:          "upstream unavailable",
			Success:        false,
		}},
		{Type: engine.EventRequestFinished, ThreadID: 2, LoopIndex: 0, Request: &collector.RequestRecord{
			RequestIndex:   0,
			Method:         "GET",
			URL:            "https://example.com/slow",
			ResponseStatus: 200,
			ResponseTimeMs: 1200,
			Success:        true,
		}},
		{Type: engine.EventRunCompleted},
	}
}

func runResultFixture(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	app := NewApp()
	app.runner = &fakeRunner{
		events: resultEvents(),
		result: &engine.RunResult{Report: reporter.Report{Summary: reporter.Summary{
			TotalThreads: 3, TotalRequests: 3, SuccessCount: 2, FailCount: 1,
		}}},
	}
	tt := ui.NewTester(app.view, 1280, 1400)
	if err := tt.Click("开始"); err != nil {
		t.Fatalf("start: %v", err)
	}
	done := app.runDone()
	if done == nil {
		t.Fatal("run did not start")
	}
	<-done
	tt.Frame()
	if err := tt.Click("结果"); err != nil {
		t.Fatalf("open results: %v", err)
	}
	return app, tt
}

func TestResultsTableShowsTraces(t *testing.T) {
	_, tt := runResultFixture(t)

	if !tt.HasText("https://example.com/fast") || !tt.HasText("https://example.com/fail") {
		t.Errorf("table rows missing, texts %q", tt.Texts())
	}
	if !tt.HasText("3 / 3 条") {
		t.Errorf("count missing, texts %q", tt.Texts())
	}
}

func TestResultsDetailPanel(t *testing.T) {
	_, tt := runResultFixture(t)

	if !tt.HasText("选择一条记录查看详情") {
		t.Fatalf("detail should start empty, texts %q", tt.Texts())
	}
	if err := tt.Click("https://example.com/fast"); err != nil {
		t.Fatalf("select trace: %v", err)
	}
	for _, want := range []string{"HTTP 200 · 24 ms · 成功", "Accept: text/plain", "X-Test: ok", "hello"} {
		if !tt.HasText(want) {
			t.Errorf("detail missing %q, texts %q", want, tt.Texts())
		}
	}

	if err := tt.Click("https://example.com/fail"); err != nil {
		t.Fatalf("select failed trace: %v", err)
	}
	for _, want := range []string{"HTTP 503 · 340 ms · 失败", "upstream unavailable", "{}"} {
		if !tt.HasText(want) {
			t.Errorf("failed detail missing %q, texts %q", want, tt.Texts())
		}
	}
}

func TestResultsFilters(t *testing.T) {
	app, tt := runResultFixture(t)
	traces := app.snapshotTraces()

	app.resultsOutcome = "失败"
	if got := len(app.queryTraces(traces)); got != 1 {
		t.Errorf("failed filter = %d, want 1", got)
	}

	app.resultsOutcome = "全部"
	app.resultsSearch = "SLOW"
	if got := len(app.queryTraces(traces)); got != 1 {
		t.Errorf("search filter = %d, want 1", got)
	}

	app.resultsSearch = ""
	app.resultsLatency = "慢 >300ms"
	if got := len(app.queryTraces(traces)); got != 2 {
		t.Errorf("slow filter = %d, want 2", got)
	}

	app.resultsLatency = "全部"
	app.resultsStatus = "503"
	if got := len(app.queryTraces(traces)); got != 1 {
		t.Errorf("status filter = %d, want 1", got)
	}

	app.resultsStatus = "全部"
	app.resultsSort = "延迟降序"
	sorted := app.queryTraces(traces)
	if len(sorted) != 3 || sorted[0].ResponseTimeMs != 1200 {
		t.Errorf("sorted = %+v", sorted)
	}
	tt.Frame()

	if err := tt.Click("延迟过滤"); err != nil {
		t.Fatalf("open latency filter: %v", err)
	}
	if err := tt.Click("慢 >300ms"); err != nil {
		t.Fatalf("choose slow filter: %v", err)
	}
	if !tt.HasText("2 / 3 条") {
		t.Errorf("filtered count missing, texts %q", tt.Texts())
	}
}

func TestResultsNoMatches(t *testing.T) {
	app, tt := runResultFixture(t)
	app.resultsSearch = "does-not-exist"
	tt.Frame()

	if !tt.HasText("没有匹配的结果") {
		t.Errorf("no-match message missing, texts %q", tt.Texts())
	}
	if !tt.HasText("0 / 3 条") {
		t.Errorf("filtered count missing, texts %q", tt.Texts())
	}
}

func TestResultsDiagnostics(t *testing.T) {
	_, tt := runResultFixture(t)

	if err := tt.Click("诊断"); err != nil {
		t.Fatalf("open diagnostics: %v", err)
	}
	for _, want := range []string{"失败分组", "upstream unavailable", "状态分布", "延迟分布", "最慢请求", "1200 ms"} {
		if !tt.HasText(want) {
			t.Errorf("diagnostics missing %q, texts %q", want, tt.Texts())
		}
	}
}

func TestExportWithoutResult(t *testing.T) {
	app := NewApp()
	app.ExportReport()

	status, kind := app.currentStatus()
	if kind != statusError || !strings.Contains(status, "还没有可导出的运行报告") {
		t.Errorf("status = %q (%d)", status, kind)
	}
}

func (a *App) snapshotTraces() []workspace.Trace {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]workspace.Trace(nil), a.traces...)
}

func TestRunThousandRequests(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	app := NewApp()
	app.workspace.DefaultExecution.Threads = 10
	app.workspace.DefaultExecution.Loops = 100
	item := &app.workspace.Groups[0].Items[0]
	item.Request.Method = "GET"
	item.Request.URL = server.URL

	tt := ui.NewTester(app.view, 1280, 1000)
	if err := tt.Click("开始"); err != nil {
		t.Fatalf("start: %v", err)
	}
	done := app.runDone()
	if done == nil {
		t.Fatal("run did not start")
	}
	<-done
	tt.Frame()

	if got := app.traceCount(); got != maxTraces {
		t.Errorf("traces = %d, want %d", got, maxTraces)
	}
	status, _ := app.currentStatus()
	if !strings.HasPrefix(status, "完成：1000 成功 / 0 失败") {
		t.Errorf("status = %q", status)
	}

	if err := tt.Click("结果"); err != nil {
		t.Fatalf("open results: %v", err)
	}
	if !tt.HasText("500 / 500 条") {
		t.Errorf("table count missing, texts %q", tt.Texts())
	}
}
