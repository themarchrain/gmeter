package workbenchdesktop

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"gmeter/internal/history"
	"gmeter/internal/httpclient"
	"gmeter/internal/localcredential"
	"gmeter/internal/workbench"
)

// Mode is the persistent entry selected in the desktop shell.
type Mode string

const (
	// ModeAPI is the API debug entry.
	ModeAPI Mode = "api"
	// ModeLoad is the load-testing workbench entry.
	ModeLoad Mode = "load"
)

// ModeSettings persists the selected entry across restarts.
type ModeSettings interface {
	LoadMode() (Mode, error)
	SaveMode(Mode) error
}

// FileDialogs wraps the native file dialogs so tests never open one.
type FileDialogs interface {
	OpenWorkspace() (string, error)
	SaveWorkspace(defaultPath string) (string, error)
	ExportLoad(defaultPath string) (string, error)
}

// Executor performs the two network-facing actions of the workbench.
type Executor interface {
	Debug(ctx context.Context, request workbench.ResolvedRequest) workbench.DebugResult
	Load(ctx context.Context, snapshot workbench.RunSnapshot, onUpdate func(workbench.LoadUpdate)) (workbench.LoadResult, error)
}

// CredentialStore is the local credential backend used by the workbench.
type CredentialStore interface {
	Lookup(ctx context.Context, name string) (string, error)
	Set(name, value string) error
	Delete(name string) error
}

// HistoryStore is the local history backend shown by the workbench.
type HistoryStore interface {
	Append(record history.Record) error
	List(workspaceID string, kind history.Kind) ([]history.Summary, error)
	Get(workspaceID, recordID string) (history.Record, error)
	Clear(workspaceID string, scope history.ClearScope) error
}

// Options injects the desktop dependencies. Zero values select safe defaults.
type Options struct {
	Dialogs     FileDialogs
	Executor    Executor
	Settings    ModeSettings
	Credentials CredentialStore
	History     HistoryStore
	Workspace   *workbench.Workspace
	Now         func() time.Time
}

type statusKind int

const (
	statusNeutral statusKind = iota
	statusSuccess
	statusError
)

type confirmAction int

const (
	confirmNone confirmAction = iota
	confirmCreatePlan
	confirmOpenWorkspace
	confirmDeleteRequest
	confirmDeletePlan
	confirmClearHistoryBodies
	confirmClearHistoryAll
	confirmQuit
)

type confirmState struct {
	Action      confirmAction
	Title       string
	Message     string
	ActionLabel string
}

// App holds the desktop shell state.
type App struct {
	opts     Options
	settings ModeSettings
	dialogs  FileDialogs
	executor Executor

	mode       Mode
	workspace  *workbench.Workspace
	opened     workbench.OpenedWorkspace
	status     string
	statusKind statusKind

	dirty      bool
	draft      workbench.Request
	savedID    string
	draftDirty bool
	debugEnvID string

	envVarText      map[string]string
	credentialName  string
	credentialValue string

	debugResult  *workbench.DebugResult
	debugSending bool
	debugGen     atomic.Uint64
	debugCancel  context.CancelFunc

	importOpen    bool
	importText    string
	importDialect string
	importError   string

	planDraft          workbench.LoadPlan
	planRequest        workbench.Request
	planSaved          bool
	planDirty          bool
	planRequestMissing bool
	loadPreview        string
	loadPreviewErr     string

	runMu              sync.Mutex
	runID              uint64
	runSequence        atomic.Uint64
	running            bool
	runCancel          context.CancelFunc
	stopRequested      bool
	liveSummary        workbench.LoadSummary
	liveStatus         workbench.RunStatus
	lastLoad           *workbench.LoadResult
	failureDetailIndex int

	historyKind      history.Kind
	historySummaries []history.Summary
	historySelected  string
	historyRecord    *history.Record
	historyError     string
	historyBodies    bool
	exportDetails    bool

	confirm *confirmState
	closing bool

	mu       sync.Mutex
	dispatch func(func())
	win      uiWindow
	jobs     sync.WaitGroup
}

type uiWindow interface {
	Update(func())
	Close()
}

// NewApp builds the desktop state from the injected dependencies.
func NewApp(options Options) *App {
	if options.Dialogs == nil {
		options.Dialogs = nativeDialogs{}
	}
	if options.Executor == nil {
		options.Executor = defaultExecutor{client: httpclient.NewDebugClient(30000, httpclient.DefaultDebugBodyLimit)}
	}
	settings := options.Settings
	if settings == nil {
		settings = NewMemoryModeSettings()
	}
	mode, err := settings.LoadMode()
	if err != nil || (mode != ModeAPI && mode != ModeLoad) {
		mode = ModeAPI
	}
	ws := options.Workspace
	if ws == nil {
		ws = workbench.NewWorkspace()
	}
	app := &App{
		opts:               options,
		settings:           settings,
		dialogs:            options.Dialogs,
		executor:           options.Executor,
		mode:               mode,
		workspace:          ws,
		opened:             workbench.OpenedWorkspace{Workspace: ws},
		status:             "就绪",
		importDialect:      "Bash",
		envVarText:         make(map[string]string),
		historyBodies:      true,
		dispatch:           func(fn func()) { fn() },
		failureDetailIndex: -1,
	}
	app.resetDraft()
	app.resetLoadDraft()
	return app
}

func (a *App) modeID() Mode {
	return a.mode
}

func (a *App) resetDraft() {
	a.savedID = ""
	a.draftDirty = false
	a.debugResult = nil
	a.importOpen = false
	if len(a.workspace.Requests) > 0 {
		request := a.workspace.Requests[0].Clone()
		a.draft = request
		a.savedID = request.ID
		return
	}
	a.draft = workbench.Request{ID: workbench.NewID(), Name: "新建请求", Method: "GET"}
}

func (a *App) setMode(mode Mode) {
	if mode != ModeAPI && mode != ModeLoad {
		return
	}
	if a.mode == mode {
		return
	}
	a.mode = mode
	a.historyKind = ""
	a.historySelected = ""
	a.historyRecord = nil
	if mode == ModeLoad {
		a.refreshPlanRequest()
	}
	if err := a.settings.SaveMode(mode); err != nil {
		a.setStatus("模式保存失败："+err.Error(), statusError)
	}
}

func (a *App) setStatus(status string, kind statusKind) {
	a.status = status
	a.statusKind = kind
}

func (a *App) post(fn func()) {
	a.mu.Lock()
	dispatch := a.dispatch
	a.mu.Unlock()
	dispatch(fn)
}

func (a *App) startJob(fn func()) {
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		fn()
	}()
}

func (a *App) waitJobs() {
	a.jobs.Wait()
}

func (a *App) stopJobs() {
	a.mu.Lock()
	debugCancel := a.debugCancel
	a.mu.Unlock()
	if debugCancel != nil {
		debugCancel()
	}
	a.runMu.Lock()
	runCancel := a.runCancel
	a.runMu.Unlock()
	if runCancel != nil {
		runCancel()
	}
}

type defaultExecutor struct {
	client *httpclient.DebugClient
}

func (e defaultExecutor) Debug(ctx context.Context, request workbench.ResolvedRequest) workbench.DebugResult {
	return workbench.SendDebug(ctx, request, workbench.HTTPDebugSender{Client: e.client})
}

func (e defaultExecutor) Load(ctx context.Context, snapshot workbench.RunSnapshot, onUpdate func(workbench.LoadUpdate)) (workbench.LoadResult, error) {
	return workbench.RunLoad(ctx, snapshot, workbench.LoadDeps{
		Sender:   workbench.HTTPDebugSender{Client: e.client},
		OnUpdate: onUpdate,
	})
}

var _ CredentialStore = localcredential.NewSystemStore()
