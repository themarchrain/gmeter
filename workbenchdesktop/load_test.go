package workbenchdesktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gmeter/internal/history"
	"gmeter/internal/localcredential"
	"gmeter/internal/workbench"

	"github.com/egoist/mygo/ui"
)

func validLoadWorkspace() *workbench.Workspace {
	ws := workbench.NewWorkspace()
	ws.Requests = []workbench.Request{{
		ID:     "req-1",
		Name:   "Saved Request",
		Method: "GET",
		URL:    "https://saved.example/items",
	}}
	ws.LoadPlans = []workbench.LoadPlan{{
		ID:        "plan-1",
		Name:      "Saved Plan",
		RequestID: "req-1",
	}}
	return ws
}

func loadModeSettings(t *testing.T) *MemoryModeSettings {
	t.Helper()
	settings := NewMemoryModeSettings()
	if err := settings.SaveMode(ModeLoad); err != nil {
		t.Fatal(err)
	}
	return settings
}

func waitSignal(t *testing.T, ch <-chan int) int {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the run to start")
		return -1
	}
}

func clickNumberInput(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	rect, ok := tt.Find(label)
	if !ok || rect.W <= 0 || rect.H <= 0 {
		t.Fatalf("number input %q is not visible: %+v", label, rect)
	}
	tt.ClickAt(rect.X+rect.W/4, rect.Y+rect.H/2)
}

func intPointer(value int) *int {
	return &value
}

func TestLoadGroupDefaultsApplyAndEdit(t *testing.T) {
	ws := validLoadWorkspace()
	ws.LoadGroups = []workbench.LoadGroup{{
		ID:       "lg-1",
		Name:     "Group A",
		Defaults: workbench.ExecutionOverrides{Threads: intPointer(3)},
	}}
	app, _, executor := newTestApp(t, Options{Workspace: ws, Settings: loadModeSettings(t)})
	tt := ui.NewTester(app.view, 1280, 1400)

	if err := tt.Click("所属压测组"); err != nil {
		t.Fatalf("open group select: %v", err)
	}
	if err := tt.Click("Group A"); err != nil {
		t.Fatalf("choose group: %v", err)
	}
	if err := tt.Click("保存方案"); err != nil {
		t.Fatalf("save plan: %v", err)
	}
	tt.Frame()
	if err := tt.Click("开始压测"); err != nil {
		t.Fatalf("start inherited run: %v", err)
	}
	app.waitJobs()
	tt.Frame()
	executor.mu.Lock()
	if len(executor.loadCalls) != 1 || len(executor.loadCalls[0].Plans) != 1 {
		executor.mu.Unlock()
		t.Fatalf("load calls = %d", len(executor.loadCalls))
	}
	if got := executor.loadCalls[0].Plans[0].Profile.Threads; got != 3 {
		executor.mu.Unlock()
		t.Fatalf("threads = %d, want the group default 3", got)
	}
	executor.mu.Unlock()

	clickNumberInput(t, tt, "组线程")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("4")
	tt.Frame()
	if err := tt.Click("开始压测"); err != nil {
		t.Fatalf("start edited group run: %v", err)
	}
	app.waitJobs()
	tt.Frame()
	executor.mu.Lock()
	defer executor.mu.Unlock()
	if len(executor.loadCalls) != 2 || len(executor.loadCalls[1].Plans) != 1 {
		t.Fatalf("load calls = %d", len(executor.loadCalls))
	}
	if got := executor.loadCalls[1].Plans[0].Profile.Threads; got != 4 {
		t.Fatalf("threads = %d, want the edited group default 4", got)
	}
}

func TestLoadWorkbenchStartsFromEmptyWorkspace(t *testing.T) {
	ws := workbench.NewWorkspace()
	app, _, executor := newTestApp(t, Options{Workspace: ws, Settings: loadModeSettings(t)})
	tt := ui.NewTester(app.view, 1280, 800)

	if err := tt.Click("新建方案"); err != nil {
		t.Fatalf("new plan: %v", err)
	}
	if err := tt.Click("请求 URL"); err != nil {
		t.Fatalf("focus request url: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://empty.example/items")
	if err := tt.Click("保存方案"); err != nil {
		t.Fatalf("save plan: %v", err)
	}
	tt.Frame()
	if len(ws.Requests) != 1 || len(ws.LoadPlans) != 1 {
		t.Fatalf("workspace after save: requests %d plans %d", len(ws.Requests), len(ws.LoadPlans))
	}
	if ws.LoadPlans[0].RequestID != ws.Requests[0].ID {
		t.Fatalf("plan request = %q, request id %q", ws.LoadPlans[0].RequestID, ws.Requests[0].ID)
	}

	if err := tt.Click("预览目标"); err != nil {
		t.Fatalf("preview: %v", err)
	}
	tt.Frame()
	if !tt.HasText("https://empty.example/items") {
		t.Fatalf("preview target not shown, texts %q", tt.Texts())
	}

	if err := tt.Click("开始压测"); err != nil {
		t.Fatalf("start load: %v", err)
	}
	app.waitJobs()
	tt.Frame()
	if executor.loadCount() != 1 {
		t.Fatalf("load starts = %d, want 1", executor.loadCount())
	}
	if app.loadResultSnapshot() == nil {
		t.Fatal("load result not kept")
	}
}

func TestModeSwitchKeepsRunAndStopAvailable(t *testing.T) {
	ws := validLoadWorkspace()
	app, _, executor := newTestApp(t, Options{Workspace: ws, Settings: loadModeSettings(t)})
	started := make(chan int, 1)
	release := make(chan struct{})
	var once sync.Once
	executor.loadHook = func(snapshot workbench.RunSnapshot, onUpdate func(workbench.LoadUpdate)) (workbench.LoadResult, error) {
		once.Do(func() { started <- 1 })
		<-release
		return workbench.LoadResult{
			Snapshot: snapshot,
			Status:   workbench.RunStatusCompleted,
			Summary:  workbench.LoadSummary{TotalRequests: 10, SuccessCount: 10},
		}, nil
	}
	tt := ui.NewTester(app.view, 1280, 800)

	if err := tt.Click("开始压测"); err != nil {
		t.Fatalf("start: %v", err)
	}
	waitSignal(t, started)
	if !app.loadRunning() {
		t.Fatal("run is not running")
	}

	if err := tt.Click("API 调试"); err != nil {
		t.Fatalf("switch to API: %v", err)
	}
	tt.Frame()
	if app.modeID() != ModeAPI {
		t.Fatalf("mode = %q, want API", app.modeID())
	}
	if !tt.HasText("停止压测") || !tt.HasText("压测会话") {
		t.Fatalf("run session not kept across modes, texts %q", tt.Texts())
	}

	if err := tt.Click("压测工作台"); err != nil {
		t.Fatalf("switch back: %v", err)
	}
	tt.Frame()
	if err := tt.Click("开始压测"); err != nil {
		t.Fatalf("start again: %v", err)
	}
	tt.Frame()
	if executor.loadCount() != 1 {
		t.Fatalf("second start began %d runs", executor.loadCount())
	}
	if !strings.Contains(app.status, "运行中") {
		t.Fatalf("status = %q, want a running notice", app.status)
	}

	if err := tt.Click("停止压测"); err != nil {
		t.Fatalf("stop: %v", err)
	}
	close(release)
	app.waitJobs()
	tt.Frame()
	if app.loadRunning() {
		t.Fatal("run still marked running after stop")
	}
	if app.loadResultSnapshot() == nil {
		t.Fatal("session result was discarded after stop")
	}
	if !tt.HasText("已停止") {
		t.Fatalf("stopped status not shown, texts %q", tt.Texts())
	}
}

func TestDirtyOrMissingRequestCannotStart(t *testing.T) {
	t.Run("unsaved plan", func(t *testing.T) {
		app, _, executor := newTestApp(t, Options{Workspace: workbench.NewWorkspace(), Settings: loadModeSettings(t)})
		tt := ui.NewTester(app.view, 1280, 800)
		if err := tt.Click("新建方案"); err != nil {
			t.Fatalf("new plan: %v", err)
		}
		if err := tt.Click("请求 URL"); err != nil {
			t.Fatalf("focus url: %v", err)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("https://unsaved.example/items")
		if err := tt.Click("开始压测"); err != nil {
			t.Fatalf("start unsaved: %v", err)
		}
		app.waitJobs()
		tt.Frame()
		if executor.loadCount() != 0 {
			t.Fatalf("unsaved plan started %d runs", executor.loadCount())
		}
		if !strings.Contains(app.status, "请先保存方案") {
			t.Fatalf("status = %q, want a save-first notice", app.status)
		}
	})

	t.Run("missing request", func(t *testing.T) {
		ws := workbench.NewWorkspace()
		ws.LoadPlans = []workbench.LoadPlan{{ID: "plan-1", Name: "Missing", RequestID: "gone"}}
		app, _, executor := newTestApp(t, Options{Workspace: ws, Settings: loadModeSettings(t)})
		tt := ui.NewTester(app.view, 1280, 800)
		if err := tt.Click("开始压测"); err != nil {
			t.Fatalf("start missing request: %v", err)
		}
		app.waitJobs()
		tt.Frame()
		if executor.loadCount() != 0 {
			t.Fatalf("missing request started %d runs", executor.loadCount())
		}
		if !strings.Contains(app.status, "关联请求不存在") {
			t.Fatalf("status = %q, want a missing-request notice", app.status)
		}
	})
}

func TestLateResultDoesNotOverwriteNewRun(t *testing.T) {
	ws := validLoadWorkspace()
	app, _, executor := newTestApp(t, Options{Workspace: ws, Settings: loadModeSettings(t)})
	started := make(chan int, 2)
	releases := []chan struct{}{make(chan struct{}), make(chan struct{})}
	var mu sync.Mutex
	var updates []func(workbench.LoadUpdate)
	executor.loadHook = func(snapshot workbench.RunSnapshot, onUpdate func(workbench.LoadUpdate)) (workbench.LoadResult, error) {
		mu.Lock()
		index := len(updates)
		updates = append(updates, onUpdate)
		mu.Unlock()
		started <- index
		<-releases[index]
		return workbench.LoadResult{
			Snapshot: snapshot,
			Status:   workbench.RunStatusCompleted,
			Summary:  workbench.LoadSummary{TotalRequests: index + 1, SuccessCount: index + 1},
		}, nil
	}
	tt := ui.NewTester(app.view, 1280, 800)

	if err := tt.Click("开始压测"); err != nil {
		t.Fatalf("start first run: %v", err)
	}
	if first := waitSignal(t, started); first != 0 {
		t.Fatalf("first run index = %d", first)
	}
	if err := tt.Click("停止压测"); err != nil {
		t.Fatalf("stop first run: %v", err)
	}
	close(releases[0])
	app.waitJobs()
	tt.Frame()

	if err := tt.Click("开始压测"); err != nil {
		t.Fatalf("start second run: %v", err)
	}
	if second := waitSignal(t, started); second != 1 {
		t.Fatalf("second run index = %d", second)
	}
	updates[0](workbench.LoadUpdate{
		Summary: workbench.LoadSummary{TotalRequests: 999},
		Status:  workbench.RunStatusCompleted,
		Final:   true,
	})
	tt.Frame()
	if got := app.liveSummarySnapshot().TotalRequests; got == 999 {
		t.Fatal("late update from the old run overwrote the new run")
	}
	updates[1](workbench.LoadUpdate{
		Summary: workbench.LoadSummary{TotalRequests: 7},
		Status:  workbench.RunStatusRunning,
	})
	if got := app.liveSummarySnapshot().TotalRequests; got != 7 {
		t.Fatalf("live total = %d, want 7 from the new run", got)
	}
	close(releases[1])
	app.waitJobs()
	tt.Frame()
	result := app.loadResultSnapshot()
	if result == nil || result.Summary.TotalRequests != 2 {
		t.Fatalf("final result = %+v, want the second run", result)
	}
	updates[0](workbench.LoadUpdate{Summary: workbench.LoadSummary{TotalRequests: 999}, Final: true})
	if got := app.loadResultSnapshot().Summary.TotalRequests; got != 2 {
		t.Fatalf("late result overwrote the finished session: %d", got)
	}
}

func TestFailureOpensEditableDraftWithoutSending(t *testing.T) {
	ws := validLoadWorkspace()
	app, _, executor := newTestApp(t, Options{Workspace: ws, Settings: loadModeSettings(t)})
	executor.loadHook = func(snapshot workbench.RunSnapshot, onUpdate func(workbench.LoadUpdate)) (workbench.LoadResult, error) {
		result := workbench.LoadResult{
			Snapshot: snapshot,
			Status:   workbench.RunStatusCompleted,
			Summary:  workbench.LoadSummary{TotalRequests: 1, FailureCount: 1},
			Details: []workbench.FailureDetail{{
				Sequence:       1,
				PlanID:         "plan-1",
				PlanName:       "Saved Plan",
				Category:       workbench.CategoryHTTPFailure,
				Reason:         workbench.ReasonHTTPStatus,
				StatusCode:     500,
				DurationMs:     15,
				Method:         "POST",
				URL:            "https://actual.example/fail?tag=1",
				RequestHeaders: []workbench.Header{{Name: "X-Trace", Value: "1"}, {Name: "Authorization", Value: "Bearer secret", Protected: true}},
				RequestBody:    []byte("payload"),
				ResponseBody:   []byte("boom"),
			}},
			DetailSummary: workbench.DetailSummary{FailureCount: 1, Recorded: 1},
		}
		return result, nil
	}
	tt := ui.NewTester(app.view, 1280, 800)

	if err := tt.Click("开始压测"); err != nil {
		t.Fatalf("start: %v", err)
	}
	app.waitJobs()
	tt.Frame()
	if !tt.HasText("失败明细") {
		t.Fatalf("failure details not shown, texts %q", tt.Texts())
	}
	if err := tt.Click("在调试中打开"); err != nil {
		t.Fatalf("open failure draft: %v", err)
	}
	tt.Frame()
	if app.modeID() != ModeAPI {
		t.Fatalf("mode = %q, want API debug", app.modeID())
	}
	if app.draft.URL != "https://actual.example/fail?tag=1" || app.draft.Method != "POST" {
		t.Fatalf("draft = %+v, want the failure target", app.draft)
	}
	if app.draft.Body != "payload" {
		t.Errorf("draft body = %q", app.draft.Body)
	}
	if app.savedID != "" {
		t.Error("failure draft must not overwrite a saved request")
	}
	if saved := ws.FindRequest("req-1"); saved == nil || saved.URL != "https://saved.example/items" {
		t.Errorf("saved request changed: %+v", saved)
	}
	if !tt.HasText("缺少字段") || !strings.Contains(strings.Join(app.draft.MissingFields, ","), "request.header.Authorization") {
		t.Errorf("missing fields not explained: %+v", app.draft.MissingFields)
	}
	app.waitJobs()
	if executor.debugCount() != 0 {
		t.Fatalf("opening the draft sent %d debug requests", executor.debugCount())
	}
}

func TestDebugSendAppendsRedactedHistory(t *testing.T) {
	dir := t.TempDir()
	store, err := history.OpenWithOptions(filepath.Join(dir, "history.json"), history.Options{})
	if err != nil {
		t.Fatalf("open history: %v", err)
	}
	credentials := localcredential.NewMemoryStore()
	if err := credentials.Set("token", "Bearer debug-secret"); err != nil {
		t.Fatal(err)
	}
	ws := workbench.NewWorkspace()
	ws.Requests = []workbench.Request{{
		ID:      "req-1",
		Name:    "Saved",
		Method:  "GET",
		URL:     "https://debug.example/api",
		Headers: []workbench.Header{{Name: "Authorization", Credential: "token"}},
	}}
	app, _, executor := newTestApp(t, Options{Workspace: ws, History: store, Credentials: credentials})
	executor.debugHook = func(request workbench.ResolvedRequest) workbench.DebugResult {
		secretBody := []byte(`{"echo":"Bearer debug-secret","cookie":"sid=resp-secret"}`)
		return workbench.DebugResult{
			Request:      request,
			StatusCode:   200,
			StatusText:   "200 OK",
			Headers:      []workbench.Header{{Name: "Set-Cookie", Value: "sid=resp-secret"}},
			Body:         secretBody,
			Duration:     time.Millisecond,
			Target:       request.URL,
			Presentation: workbench.DebugPresentation{Kind: workbench.BodyJSON, Text: string(secretBody)},
		}
	}
	tt := ui.NewTester(app.view, 1280, 800)

	if err := tt.Click("新建请求"); err != nil {
		t.Fatalf("new draft: %v", err)
	}
	if err := tt.Click("URL"); err != nil {
		t.Fatalf("focus url: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://debug.example/api")
	if err := tt.Click("发送"); err != nil {
		t.Fatalf("send: %v", err)
	}
	app.waitJobs()
	tt.Frame()

	summaries, err := store.List(ws.ID, history.KindDebug)
	if err != nil {
		t.Fatalf("list debug history: %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("debug history = %d records, want 1", len(summaries))
	}
	if summaries[0].RequestID != "" || summaries[0].Target != "https://debug.example/api" {
		t.Fatalf("debug summary = %+v", summaries[0])
	}
	record, err := store.Get(ws.ID, summaries[0].ID)
	if err != nil {
		t.Fatalf("get debug history: %v", err)
	}
	if len(record.Attachments) != 1 {
		t.Fatalf("debug attachments = %d, want 1", len(record.Attachments))
	}
	data, err := os.ReadFile(filepath.Join(dir, "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"Bearer debug-secret", "sid=resp-secret"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("history contains known secret %q", secret)
		}
	}
}

func TestHistoryViewsAndExport(t *testing.T) {
	dir := t.TempDir()
	store, err := history.OpenWithOptions(filepath.Join(dir, "history.json"), history.Options{})
	if err != nil {
		t.Fatalf("open history: %v", err)
	}
	ws := workbench.NewWorkspace()
	base := time.Now().Add(-time.Hour)
	debugRecord := history.Record{
		Summary: history.Summary{
			ID:                      "debug-1",
			WorkspaceID:             ws.ID,
			Kind:                    history.KindDebug,
			CreatedAt:               base,
			Target:                  "https://debug.example/api",
			Status:                  "200",
			DurationMs:              12,
			BodyState:               history.BodiesAvailable,
			ExpectedAttachmentKinds: []string{"debug_exchange"},
		},
		Attachments: []history.Attachment{{
			ID:        "debug-body",
			Kind:      "debug_exchange",
			CreatedAt: base,
			Data:      []byte(`{"method":"GET","url":"https://debug.example/api","statusCode":200,"responseBody":"hello"}`),
		}},
	}
	if err := store.Append(debugRecord); err != nil {
		t.Fatalf("append debug history: %v", err)
	}
	loadRecord := history.Record{Summary: history.Summary{
		ID:                      "load-1",
		WorkspaceID:             ws.ID,
		Kind:                    history.KindLoad,
		CreatedAt:               base.Add(time.Minute),
		Target:                  "https://load.example/api",
		Status:                  string(workbench.RunStatusCompleted),
		TotalRequests:           10,
		SuccessCount:            9,
		FailureCount:            1,
		BodyState:               history.BodiesCleared,
		DetailCleared:           1,
		ExpectedAttachmentKinds: []string{"load_detail"},
	}}
	if err := store.Append(loadRecord); err != nil {
		t.Fatalf("append load history: %v", err)
	}

	app, dialogs, _ := newTestApp(t, Options{Workspace: ws, History: store})
	tt := ui.NewTester(app.view, 1280, 800)

	if err := tt.Click("调试历史"); err != nil {
		t.Fatalf("open debug history: %v", err)
	}
	tt.Frame()
	if !tt.HasText("调试记录 1") || !tt.HasText("https://debug.example/api") {
		t.Fatalf("debug history not listed, texts %q", tt.Texts())
	}
	if err := tt.Click("调试记录 1"); err != nil {
		t.Fatalf("select debug history: %v", err)
	}
	tt.Frame()
	if !tt.HasText("hello") {
		t.Fatalf("debug body not shown, texts %q", tt.Texts())
	}

	if err := tt.Click("压测历史"); err != nil {
		t.Fatalf("open load history: %v", err)
	}
	tt.Frame()
	if !tt.HasText("压测记录 1") || !tt.HasText("https://load.example/api") {
		t.Fatalf("load history not listed, texts %q", tt.Texts())
	}
	if err := tt.Click("压测记录 1"); err != nil {
		t.Fatalf("select load history: %v", err)
	}
	tt.Frame()
	if !tt.HasText("报文已清理，无法恢复") {
		t.Fatalf("cleared bodies not explained, texts %q", tt.Texts())
	}
	if !tt.HasText("导出范围") {
		t.Fatalf("export scope not shown, texts %q", tt.Texts())
	}

	exportPath := filepath.Join(dir, "report.json")
	dialogs.mu.Lock()
	dialogs.exportPath = exportPath
	dialogs.mu.Unlock()
	if err := tt.Click("导出此记录"); err != nil {
		t.Fatalf("export history: %v", err)
	}
	app.waitJobs()
	tt.Frame()
	data, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("export not written: %v", err)
	}
	var probe map[string]any
	if err := json.Unmarshal(data, &probe); err != nil {
		t.Fatalf("export is not JSON: %v", err)
	}
	if scope, _ := probe["detailScope"].(string); scope != "summary_only" {
		t.Errorf("detail scope = %q, want summary_only", scope)
	}
	summary, _ := probe["summary"].(map[string]any)
	if got, _ := summary["totalRequests"].(float64); int(got) != 10 {
		t.Errorf("export totalRequests = %v, want 10", summary["totalRequests"])
	}

	dialogs.mu.Lock()
	dialogs.exportPath = dir
	dialogs.mu.Unlock()
	if err := tt.Click("导出此记录"); err != nil {
		t.Fatalf("export with failing path: %v", err)
	}
	app.waitJobs()
	tt.Frame()
	if !strings.Contains(app.status, "导出失败") {
		t.Fatalf("status = %q, want an export failure", app.status)
	}
}
