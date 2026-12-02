package workbenchdesktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"gmeter/internal/history"
	"gmeter/internal/workbench"

	"github.com/egoist/mygo/ui"
)

func TestS1BothCurlDialectsImportWithoutRequests(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	app, _, executor := newTestApp(t, Options{Workspace: workbench.NewWorkspace()})
	tt := ui.NewTester(app.view, 1280, 800)
	bash := fmt.Sprintf("curl -X POST '%s/users?tag=a&tag=b' -H 'Content-Type: application/json' -H 'X-User: user-1' -d '{\"name\":\"x\"}'", server.URL)
	powershell := fmt.Sprintf("curl.exe -X POST '%s/users?tag=a&tag=b' -H 'Content-Type: application/json' -H 'X-User: user-1' -d '{\"name\":\"x\"}'", server.URL)

	importCurl := func(dialect, command string) {
		t.Helper()
		if err := tt.Click("导入 cURL"); err != nil {
			t.Fatalf("open import: %v", err)
		}
		if err := tt.Click("命令类型"); err != nil {
			t.Fatalf("open dialect: %v", err)
		}
		if err := tt.Click(dialect); err != nil {
			t.Fatalf("choose %s: %v", dialect, err)
		}
		if err := tt.Click("cURL 命令"); err != nil {
			t.Fatalf("focus command: %v", err)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(command)
		if err := tt.Click("确认导入"); err != nil {
			t.Fatalf("confirm import: %v", err)
		}
		tt.Frame()
	}

	importCurl("Bash", bash)
	bashDraft := app.draft.Clone()
	importCurl("PowerShell", powershell)
	powershellDraft := app.draft.Clone()

	for _, request := range []workbench.Request{bashDraft, powershellDraft} {
		if request.Method != "POST" || request.URL != server.URL+"/users" || request.Body != `{"name":"x"}` {
			t.Fatalf("imported request = %+v", request)
		}
		wantQuery := []workbench.QueryParam{{Name: "tag", Value: "a"}, {Name: "tag", Value: "b"}}
		if !reflect.DeepEqual(request.Query, wantQuery) {
			t.Errorf("query = %+v, want %+v", request.Query, wantQuery)
		}
		wantHeaders := []workbench.Header{
			{Name: "Content-Type", Value: "application/json"},
			{Name: "X-User", Value: "user-1"},
		}
		if !reflect.DeepEqual(request.Headers, wantHeaders) {
			t.Errorf("headers = %+v, want %+v", request.Headers, wantHeaders)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("import sent %d requests to the local server", hits.Load())
	}
	if executor.debugCount() != 0 || executor.loadCount() != 0 {
		t.Fatalf("import used the executor: debug %d load %d", executor.debugCount(), executor.loadCount())
	}
}

func TestS2DebugAndLoadUseIndependentEnvironments(t *testing.T) {
	var devHits, testHits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dev/items":
			devHits.Add(1)
		case "/test/items":
			testHits.Add(1)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	ws := workbench.NewWorkspace()
	ws.Environments = []workbench.Environment{
		{ID: "env-dev", Name: "开发", BaseURL: server.URL + "/dev/"},
		{ID: "env-test", Name: "测试", BaseURL: server.URL + "/test/"},
	}
	ws.Requests = []workbench.Request{{ID: "req-1", Name: "Items", Method: "GET", URL: "items"}}
	ws.LoadPlans = []workbench.LoadPlan{{
		ID:            "plan-1",
		Name:          "Items Plan",
		RequestID:     "req-1",
		EnvironmentID: "env-test",
		Overrides:     workbench.ExecutionOverrides{Threads: intPointer(1), Loops: intPointer(1)},
	}}
	app := NewApp(Options{Workspace: ws})
	tt := ui.NewTester(app.view, 1280, 800)

	if err := tt.Click("调试环境"); err != nil {
		t.Fatalf("open debug environment: %v", err)
	}
	if err := tt.Click("开发"); err != nil {
		t.Fatalf("choose dev environment: %v", err)
	}
	tt.Frame()
	if app.planDraft.EnvironmentID != "env-test" {
		t.Fatalf("debug environment changed the plan environment to %q", app.planDraft.EnvironmentID)
	}
	if err := tt.Click("发送"); err != nil {
		t.Fatalf("send debug: %v", err)
	}
	app.waitJobs()
	tt.Frame()
	if devHits.Load() != 1 || testHits.Load() != 0 {
		t.Fatalf("debug hits dev %d test %d, want 1/0", devHits.Load(), testHits.Load())
	}

	if err := tt.Click("压测工作台"); err != nil {
		t.Fatalf("open load workbench: %v", err)
	}
	tt.Frame()
	if err := tt.Click("开始压测"); err != nil {
		t.Fatalf("start load: %v", err)
	}
	app.waitJobs()
	tt.Frame()
	if testHits.Load() != 1 || devHits.Load() != 1 {
		t.Fatalf("load hits test %d dev %d, want 1/1", testHits.Load(), devHits.Load())
	}
	if app.planDraft.EnvironmentID != "env-test" {
		t.Fatalf("plan environment = %q", app.planDraft.EnvironmentID)
	}
}

func TestS2RunSnapshotIgnoresLaterRequestEdits(t *testing.T) {
	ws := validLoadWorkspace()
	app, _, executor := newTestApp(t, Options{Workspace: ws, Settings: loadModeSettings(t)})
	started := make(chan struct{})
	release := make(chan struct{})
	var captured workbench.RunSnapshot
	executor.loadHook = func(snapshot workbench.RunSnapshot, onUpdate func(workbench.LoadUpdate)) (workbench.LoadResult, error) {
		captured = snapshot
		close(started)
		<-release
		return workbench.LoadResult{Snapshot: snapshot, Status: workbench.RunStatusCompleted}, nil
	}
	tt := ui.NewTester(app.view, 1280, 800)
	if err := tt.Click("开始压测"); err != nil {
		t.Fatalf("start: %v", err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("run did not start")
	}
	ws.Requests[0].URL = "https://changed.example/items"
	close(release)
	app.waitJobs()
	tt.Frame()
	if len(captured.Plans) != 1 || captured.Plans[0].URL != "https://saved.example/items" {
		t.Fatalf("run snapshot = %+v, want the pre-edit target", captured.Plans)
	}
}

func TestS3RestartOpensExistingPlanWithoutDebug(t *testing.T) {
	ws := validLoadWorkspace()
	path := filepath.Join(t.TempDir(), "workspace.json")
	if err := workbench.SaveAs(workbench.OpenedWorkspace{Workspace: ws, Format: workbench.FormatV3}, path); err != nil {
		t.Fatalf("save workspace: %v", err)
	}
	opened, err := workbench.Open(path)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	app, _, _ := newTestApp(t, Options{Workspace: opened.Workspace, Settings: loadModeSettings(t)})
	tt := ui.NewTester(app.view, 1280, 800)

	if app.modeID() != ModeLoad {
		t.Fatalf("restart mode = %q, want load", app.modeID())
	}
	if !tt.HasText("Saved Plan") || !tt.HasText("负载方案") {
		t.Fatalf("existing plan not shown, texts %q", tt.Texts())
	}
	if err := tt.Click("开始压测"); err != nil {
		t.Fatalf("start restored plan: %v", err)
	}
	app.waitJobs()
	tt.Frame()
	if app.loadResultSnapshot() == nil {
		t.Fatal("restored plan did not run")
	}
}

func TestS6DebugHistorySurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	store, err := history.OpenWithOptions(path, history.Options{})
	if err != nil {
		t.Fatalf("open history: %v", err)
	}
	ws := workbench.NewWorkspace()
	app, _, _ := newTestApp(t, Options{Workspace: ws, History: store})
	tt := ui.NewTester(app.view, 1280, 800)
	if err := tt.Click("新建请求"); err != nil {
		t.Fatalf("new draft: %v", err)
	}
	if err := tt.Click("URL"); err != nil {
		t.Fatalf("focus url: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://history.example/restart")
	if err := tt.Click("发送"); err != nil {
		t.Fatalf("send: %v", err)
	}
	app.waitJobs()

	reopened, err := history.OpenWithOptions(path, history.Options{})
	if err != nil {
		t.Fatalf("reopen history: %v", err)
	}
	restarted, _, _ := newTestApp(t, Options{Workspace: ws, History: reopened})
	restartedTester := ui.NewTester(restarted.view, 1280, 800)
	if err := restartedTester.Click("调试历史"); err != nil {
		t.Fatalf("open history after restart: %v", err)
	}
	restartedTester.Frame()
	if !restartedTester.HasText("https://history.example/restart") {
		t.Fatalf("restarted history not listed, texts %q", restartedTester.Texts())
	}
}
