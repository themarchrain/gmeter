package workbenchdesktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gmeter/internal/workbench"

	"github.com/egoist/mygo/ui"
)

type fakeDialogs struct {
	mu         sync.Mutex
	openPath   string
	openErr    error
	savePath   string
	saveErr    error
	saveCalls  int
	exportPath string
	exportErr  error
}

func (d *fakeDialogs) OpenWorkspace() (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.openPath, d.openErr
}

func (d *fakeDialogs) SaveWorkspace(defaultPath string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.saveCalls++
	return d.savePath, d.saveErr
}

func (d *fakeDialogs) ExportLoad(defaultPath string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.exportPath, d.exportErr
}

func (d *fakeDialogs) setOpen(path string, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.openPath = path
	d.openErr = err
}

func (d *fakeDialogs) setSave(path string, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.savePath = path
	d.saveErr = err
}

func (d *fakeDialogs) saves() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.saveCalls
}

type fakeExecutor struct {
	mu         sync.Mutex
	debugCalls []workbench.ResolvedRequest
	debugHook  func(workbench.ResolvedRequest) workbench.DebugResult
	loadCalls  []workbench.RunSnapshot
	loadHook   func(workbench.RunSnapshot, func(workbench.LoadUpdate)) (workbench.LoadResult, error)
}

func (e *fakeExecutor) Debug(ctx context.Context, request workbench.ResolvedRequest) workbench.DebugResult {
	e.mu.Lock()
	e.debugCalls = append(e.debugCalls, request)
	hook := e.debugHook
	e.mu.Unlock()
	if hook != nil {
		return hook(request)
	}
	body := []byte(`{"ok":true}`)
	return workbench.DebugResult{
		Request:      request,
		StatusCode:   200,
		StatusText:   "200 OK",
		Body:         body,
		Duration:     12 * time.Millisecond,
		Target:       request.URL,
		Presentation: workbench.DebugPresentation{Kind: workbench.BodyJSON, Text: string(body), FormattedJSON: "{\n  \"ok\": true\n}", JSONValid: true},
	}
}

func (e *fakeExecutor) Load(ctx context.Context, snapshot workbench.RunSnapshot, onUpdate func(workbench.LoadUpdate)) (workbench.LoadResult, error) {
	e.mu.Lock()
	e.loadCalls = append(e.loadCalls, snapshot)
	hook := e.loadHook
	e.mu.Unlock()
	if hook != nil {
		return hook(snapshot, onUpdate)
	}
	return workbench.LoadResult{Snapshot: snapshot, Status: workbench.RunStatusCompleted}, nil
}

func (e *fakeExecutor) debugCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.debugCalls)
}

func (e *fakeExecutor) loadCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.loadCalls)
}

func (e *fakeExecutor) lastDebug() workbench.ResolvedRequest {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.debugCalls) == 0 {
		return workbench.ResolvedRequest{}
	}
	return e.debugCalls[len(e.debugCalls)-1]
}

func newTestApp(t *testing.T, options Options) (*App, *fakeDialogs, *fakeExecutor) {
	t.Helper()
	dialogs := &fakeDialogs{}
	executor := &fakeExecutor{}
	if options.Dialogs == nil {
		options.Dialogs = dialogs
	}
	if options.Executor == nil {
		options.Executor = executor
	}
	if options.Settings == nil {
		options.Settings = NewMemoryModeSettings()
	}
	app := NewApp(options)
	t.Cleanup(app.stopJobs)
	return app, dialogs, executor
}

func TestAPIIsDefaultAndModeRestores(t *testing.T) {
	settings := NewMemoryModeSettings()
	app, _, _ := newTestApp(t, Options{Settings: settings})
	tt := ui.NewTester(app.view, 1280, 800)

	if app.modeID() != ModeAPI {
		t.Fatalf("first mode = %q, want API debug", app.modeID())
	}
	if !tt.HasText("API 调试") || !tt.HasText("请求列表") {
		t.Fatalf("debug view not shown, texts %q", tt.Texts())
	}

	if err := tt.Click("压测工作台"); err != nil {
		t.Fatalf("switch to load mode: %v", err)
	}
	tt.Frame()
	if app.modeID() != ModeLoad {
		t.Fatalf("mode after click = %q, want load", app.modeID())
	}
	if !tt.HasText("负载方案") {
		t.Fatalf("load view not shown, texts %q", tt.Texts())
	}
	if mode, err := settings.LoadMode(); err != nil || mode != ModeLoad {
		t.Fatalf("saved mode = %q, err %v", mode, err)
	}

	reopened, _, _ := newTestApp(t, Options{Settings: settings})
	reopenedTester := ui.NewTester(reopened.view, 1280, 800)
	if reopened.modeID() != ModeLoad {
		t.Fatalf("restored mode = %q, want load", reopened.modeID())
	}
	if !reopenedTester.HasText("负载方案") {
		t.Fatalf("restored load view not shown, texts %q", reopenedTester.Texts())
	}
	if err := reopenedTester.Click("API 调试"); err != nil {
		t.Fatalf("switch back to API: %v", err)
	}
	reopenedTester.Frame()
	if reopened.modeID() != ModeAPI {
		t.Fatalf("mode after returning = %q, want API", reopened.modeID())
	}
}

func TestDebugDraftCanSendWithoutSaving(t *testing.T) {
	ws := workbench.NewWorkspace()
	ws.Requests = []workbench.Request{{
		ID:     "req-1",
		Name:   "Saved Request",
		Method: "GET",
		URL:    "https://saved.example/old",
	}}
	app, _, executor := newTestApp(t, Options{Workspace: ws})
	tt := ui.NewTester(app.view, 1280, 800)

	if err := tt.Click("Saved Request"); err != nil {
		t.Fatalf("select saved request: %v", err)
	}
	if err := tt.Click("URL"); err != nil {
		t.Fatalf("focus url: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://draft.example/new")
	if executor.debugCount() != 0 {
		t.Fatalf("editing sent %d requests", executor.debugCount())
	}
	if saved := ws.FindRequest("req-1"); saved == nil || saved.URL != "https://saved.example/old" {
		t.Fatalf("editing changed the saved request: %+v", saved)
	}

	if err := tt.Click("发送"); err != nil {
		t.Fatalf("send draft: %v", err)
	}
	app.waitJobs()
	tt.Frame()

	if executor.debugCount() != 1 {
		t.Fatalf("debug sends = %d, want exactly one", executor.debugCount())
	}
	if got := executor.lastDebug().URL; got != "https://draft.example/new" {
		t.Errorf("sent URL = %q, want the draft URL", got)
	}
	if saved := ws.FindRequest("req-1"); saved == nil || saved.URL != "https://saved.example/old" {
		t.Errorf("sending overwrote the saved request: %+v", saved)
	}
	if app.draft.URL != "https://draft.example/new" {
		t.Errorf("draft url = %q, want it kept", app.draft.URL)
	}
	if !tt.HasText("200 OK") {
		t.Errorf("response status not shown, texts %q", tt.Texts())
	}
	if body, ok := tt.Access("响应正文"); !ok || !strings.Contains(body.Value, `"ok": true`) {
		t.Errorf("response body = %+v, found %v", body, ok)
	}
	tt.Frame()
	if executor.debugCount() != 1 {
		t.Errorf("frames sent extra requests: %d", executor.debugCount())
	}
}

func TestImportAndCreateLoadPlanDoNotSend(t *testing.T) {
	app, _, executor := newTestApp(t, Options{})
	tt := ui.NewTester(app.view, 1280, 800)

	if err := tt.Click("导入 cURL"); err != nil {
		t.Fatalf("open import: %v", err)
	}
	if err := tt.Click("cURL 命令"); err != nil {
		t.Fatalf("focus curl text: %v", err)
	}
	tt.Type(`curl -X POST 'https://import.example/items?tag=a' -H 'X-Test: yes' -d 'hello'`)
	if err := tt.Click("确认导入"); err != nil {
		t.Fatalf("confirm import: %v", err)
	}
	tt.Frame()

	if app.draft.Method != "POST" || app.draft.URL != "https://import.example/items" {
		t.Fatalf("imported draft = %+v", app.draft)
	}
	if len(app.draft.Query) != 1 || app.draft.Query[0] != (workbench.QueryParam{Name: "tag", Value: "a"}) {
		t.Fatalf("imported query = %+v", app.draft.Query)
	}
	if len(app.draft.Headers) == 0 || app.draft.Headers[0].Name != "X-Test" ||
		app.draft.Headers[0].Value != "yes" || app.draft.Body != "hello" {
		t.Fatalf("imported details = %+v", app.draft)
	}
	if executor.debugCount() != 0 || executor.loadCount() != 0 {
		t.Fatalf("import sent requests: debug %d load %d", executor.debugCount(), executor.loadCount())
	}

	if err := tt.Click("创建压测方案"); err != nil {
		t.Fatalf("create plan: %v", err)
	}
	tt.Frame()
	if !tt.HasText("保存请求并创建压测方案") {
		t.Fatalf("confirmation not shown, texts %q", tt.Texts())
	}
	if err := tt.Click("保存并创建"); err != nil {
		t.Fatalf("confirm create: %v", err)
	}
	tt.Frame()
	if len(app.workspace.Requests) != 1 {
		t.Fatalf("saved requests = %d, want 1", len(app.workspace.Requests))
	}
	if len(app.workspace.LoadPlans) != 1 {
		t.Fatalf("load plans = %d, want 1", len(app.workspace.LoadPlans))
	}
	if got := app.workspace.LoadPlans[0].RequestID; got != app.workspace.Requests[0].ID {
		t.Errorf("plan request = %q, want %q", got, app.workspace.Requests[0].ID)
	}
	if executor.debugCount() != 0 || executor.loadCount() != 0 {
		t.Fatalf("creating a plan sent requests: debug %d load %d", executor.debugCount(), executor.loadCount())
	}
}

func TestOpenLegacyRequiresSaveAs(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "legacy.json")
	original := `{
  "version": 2,
  "name": "Legacy",
  "defaultExecution": {"threads": 10, "rampUpSeconds": 0, "loops": 1, "requestTimeoutMs": 5000, "dryRun": false},
  "groups": [{"id": "g1", "name": "Group", "execution": {}, "items": [
    {"id": "i1", "name": "First", "execution": {}, "request": {"url": "https://a.test/one", "method": "GET", "headers": {}, "body": ""}, "users": []}
  ]}]
}`
	if err := os.WriteFile(source, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	app, dialogs, _ := newTestApp(t, Options{})
	dialogs.setOpen(source, nil)
	tt := ui.NewTester(app.view, 1280, 800)

	if err := tt.Click("打开工作区"); err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	app.waitJobs()
	tt.Frame()
	if len(app.workspace.Requests) != 1 || app.workspace.Requests[0].URL != "https://a.test/one" {
		t.Fatalf("legacy request not loaded: %+v", app.workspace.Requests)
	}
	if !app.opened.RequiresSaveAs {
		t.Fatal("legacy source must require save as")
	}
	if !tt.HasText("旧版文件只读") {
		t.Fatalf("save-as notice not shown, texts %q", tt.Texts())
	}

	dialogs.setSave("", nil)
	if err := tt.Click("保存工作区"); err != nil {
		t.Fatalf("save legacy: %v", err)
	}
	app.waitJobs()
	tt.Frame()
	if dialogs.saves() != 1 {
		t.Fatalf("save dialog calls = %d, want 1", dialogs.saves())
	}
	if got, err := os.ReadFile(source); err != nil || string(got) != original {
		t.Fatalf("legacy source changed after save: %v", err)
	}

	dialogs.setSave(source, nil)
	if err := tt.Click("另存为"); err != nil {
		t.Fatalf("save as original path: %v", err)
	}
	app.waitJobs()
	tt.Frame()
	if !strings.Contains(app.status, "另存失败") {
		t.Fatalf("status = %q, want save-as failure for the source path", app.status)
	}
	if got, err := os.ReadFile(source); err != nil || string(got) != original {
		t.Fatalf("legacy source changed after rejected save as: %v", err)
	}

	target := filepath.Join(dir, "new.json")
	dialogs.setSave(target, nil)
	if err := tt.Click("另存为"); err != nil {
		t.Fatalf("save as new path: %v", err)
	}
	app.waitJobs()
	tt.Frame()
	opened, err := workbench.Open(target)
	if err != nil {
		t.Fatalf("saved workspace cannot be opened: %v", err)
	}
	if opened.Format != workbench.FormatV3 || opened.RequiresSaveAs {
		t.Fatalf("saved workspace = %+v", opened)
	}
	if got, err := os.ReadFile(source); err != nil || string(got) != original {
		t.Fatalf("legacy source changed after successful save as: %v", err)
	}

	failing, failingDialogs, _ := newTestApp(t, Options{})
	failingDialogs.setOpen("", errors.New("dialog failed"))
	failingTester := ui.NewTester(failing.view, 1280, 800)
	if err := failingTester.Click("打开工作区"); err != nil {
		t.Fatalf("open with dialog failure: %v", err)
	}
	failing.waitJobs()
	failingTester.Frame()
	if !strings.Contains(failing.status, "打开失败") {
		t.Fatalf("status = %q, want open failure", failing.status)
	}

	before := failing.workspace.ID
	failingDialogs.setOpen("", nil)
	if err := failingTester.Click("打开工作区"); err != nil {
		t.Fatalf("cancel open: %v", err)
	}
	failing.waitJobs()
	failingTester.Frame()
	if failing.workspace.ID != before {
		t.Error("canceling open replaced the workspace")
	}
}
