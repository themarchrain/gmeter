package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gmeter/internal/history"
)

func exportProbe(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var probe map[string]any
	if err := json.Unmarshal(data, &probe); err != nil {
		t.Fatalf("export is not valid JSON: %v\n%s", err, data)
	}
	return probe
}

func probeSummary(t *testing.T, probe map[string]any) map[string]any {
	t.Helper()
	summary, ok := probe["summary"].(map[string]any)
	if !ok {
		t.Fatalf("export summary missing: %v", probe)
	}
	return summary
}

func TestLoadExportStatsAndScope(t *testing.T) {
	sender := &fakeLoadSender{perURL: map[string]func(int, ResolvedRequest) DebugResponse{
		"https://api.example.test/export": func(index int, request ResolvedRequest) DebugResponse {
			if index == 1 {
				return DebugResponse{StatusCode: 500, Body: []byte(`{"error":"boom"}`), Duration: 5 * time.Millisecond}
			}
			return DebugResponse{StatusCode: 200, Body: []byte(`{"ok":true}`), Duration: time.Millisecond}
		},
	}}
	plan := loadTestPlan("plan-1", "https://api.example.test/export", 1, 3)
	snapshot := RunSnapshot{WorkspaceID: "ws-export", Plans: []SnapshotPlan{plan}}
	result, err := RunLoad(context.Background(), snapshot, LoadDeps{Sender: sender})
	if err != nil {
		t.Fatalf("RunLoad() error = %v", err)
	}
	if len(result.Details) != 1 {
		t.Fatalf("details = %d, want 1", len(result.Details))
	}

	var summaryOnly bytes.Buffer
	if err := ExportLoad(&summaryOnly, result, false); err != nil {
		t.Fatalf("ExportLoad(summary) error = %v", err)
	}
	summaryProbe := exportProbe(t, summaryOnly.Bytes())
	if scope, _ := summaryProbe["detailScope"].(string); scope != "summary_only" {
		t.Errorf("summary-only scope = %q, want summary_only", scope)
	}
	if details, ok := summaryProbe["details"]; ok && details != nil {
		t.Errorf("summary-only export included details: %v", details)
	}
	summary := probeSummary(t, summaryProbe)
	if got := int(summary["totalRequests"].(float64)); got != result.Summary.TotalRequests {
		t.Errorf("export totalRequests = %d, want %d", got, result.Summary.TotalRequests)
	}
	if got := int(summary["successCount"].(float64)); got != result.Summary.SuccessCount {
		t.Errorf("export successCount = %d, want %d", got, result.Summary.SuccessCount)
	}
	if got := int(summary["failureCount"].(float64)); got != result.Summary.FailureCount {
		t.Errorf("export failureCount = %d, want %d", got, result.Summary.FailureCount)
	}
	if got := int64(summary["p50Ms"].(float64)); got != result.Summary.P50Ms {
		t.Errorf("export p50Ms = %d, want %d", got, result.Summary.P50Ms)
	}

	var withDetails bytes.Buffer
	if err := ExportLoad(&withDetails, result, true); err != nil {
		t.Fatalf("ExportLoad(details) error = %v", err)
	}
	detailProbe := exportProbe(t, withDetails.Bytes())
	if scope, _ := detailProbe["detailScope"].(string); scope != "recorded" {
		t.Errorf("detail scope = %q, want recorded", scope)
	}
	details, ok := detailProbe["details"].([]any)
	if !ok || len(details) != len(result.Details) {
		t.Errorf("export details = %v, want %d recorded details", detailProbe["details"], len(result.Details))
	}

	record, err := BuildLoadHistoryRecord(result, true)
	if err != nil {
		t.Fatalf("BuildLoadHistoryRecord() error = %v", err)
	}
	if record.TotalRequests != result.Summary.TotalRequests ||
		record.SuccessCount != result.Summary.SuccessCount ||
		record.FailureCount != result.Summary.FailureCount ||
		record.P50Ms != result.Summary.P50Ms {
		t.Errorf("history summary = %+v, want run summary %+v", record.Summary, result.Summary)
	}
	if record.DetailRecorded != len(result.Details) || record.Summary.DetailNotRecorded != result.Summary.FailureCount-len(result.Details) {
		t.Errorf("history detail counts = %+v", record.Summary)
	}

	store, err := history.OpenWithOptions(filepath.Join(t.TempDir(), "history.json"), history.Options{})
	if err != nil {
		t.Fatalf("history.OpenWithOptions() error = %v", err)
	}
	if err := store.Append(record); err != nil {
		t.Fatalf("history.Append() error = %v", err)
	}
	summaries, err := store.List(result.Snapshot.WorkspaceID, history.KindLoad)
	if err != nil {
		t.Fatalf("history.List() error = %v", err)
	}
	if len(summaries) != 1 || summaries[0].TotalRequests != result.Summary.TotalRequests {
		t.Errorf("history list = %+v", summaries)
	}
	stored, err := store.Get(result.Snapshot.WorkspaceID, record.ID)
	if err != nil {
		t.Fatalf("history.Get() error = %v", err)
	}
	if len(stored.Attachments) != len(result.Details) {
		t.Errorf("history attachments = %d, want %d", len(stored.Attachments), len(result.Details))
	}
}

func TestDisabledBodiesKeepSessionAndStatistics(t *testing.T) {
	sender := &fakeLoadSender{perURL: map[string]func(int, ResolvedRequest) DebugResponse{
		"https://api.example.test/no-body": func(index int, request ResolvedRequest) DebugResponse {
			return DebugResponse{StatusCode: 500, Body: []byte(`{"error":"boom"}`), Duration: time.Millisecond}
		},
	}}
	plan := loadTestPlan("plan-1", "https://api.example.test/no-body", 1, 2)
	result, err := RunLoad(context.Background(), RunSnapshot{WorkspaceID: "ws", Plans: []SnapshotPlan{plan}}, LoadDeps{Sender: sender})
	if err != nil {
		t.Fatalf("RunLoad() error = %v", err)
	}
	before, _ := json.Marshal(result)

	record, err := BuildLoadHistoryRecord(result, false)
	if err != nil {
		t.Fatalf("BuildLoadHistoryRecord() error = %v", err)
	}
	after, _ := json.Marshal(result)
	if !bytes.Equal(before, after) {
		t.Error("history projection changed the session result")
	}
	if record.DetailRecorded != 0 {
		t.Errorf("recorded details = %d, want 0 with bodies disabled", record.DetailRecorded)
	}
	if record.DetailNotRecorded != result.Summary.FailureCount {
		t.Errorf("not recorded details = %d, want %d", record.DetailNotRecorded, result.Summary.FailureCount)
	}
	if record.BodyState != history.BodiesNotRetained {
		t.Errorf("body state = %q, want not_retained", record.BodyState)
	}
	if len(record.Attachments) != 0 {
		t.Errorf("attachments = %d, want none", len(record.Attachments))
	}

	path := filepath.Join(t.TempDir(), "history.json")
	store, err := history.OpenWithOptions(path, history.Options{})
	if err != nil {
		t.Fatalf("history.OpenWithOptions() error = %v", err)
	}
	if err := store.Append(record); err != nil {
		t.Fatalf("history.Append() error = %v", err)
	}
	reopened, err := history.OpenWithOptions(path, history.Options{})
	if err != nil {
		t.Fatalf("history reopen error = %v", err)
	}
	stored, err := reopened.Get("ws", record.ID)
	if err != nil {
		t.Fatalf("history.Get() error = %v", err)
	}
	if stored.TotalRequests != result.Summary.TotalRequests || stored.FailureCount != result.Summary.FailureCount {
		t.Errorf("stored statistics = %+v, want run summary", stored.Summary)
	}
	if len(stored.MissingAttachments) == 0 || stored.MissingAttachments[0].Reason != string(history.BodiesNotRetained) {
		t.Errorf("missing attachments = %+v, want not retained reason", stored.MissingAttachments)
	}
}

func TestHistoryWriteFailureKeepsRunResult(t *testing.T) {
	sender := &fakeLoadSender{}
	result, err := RunLoad(context.Background(), RunSnapshot{WorkspaceID: "ws", Plans: []SnapshotPlan{loadTestPlan("plan-1", "https://api.example.test/write", 1, 1)}}, LoadDeps{Sender: sender})
	if err != nil {
		t.Fatalf("RunLoad() error = %v", err)
	}
	before, _ := json.Marshal(result)
	record, err := BuildLoadHistoryRecord(result, true)
	if err != nil {
		t.Fatalf("BuildLoadHistoryRecord() error = %v", err)
	}
	store, err := history.OpenWithOptions(filepath.Join(t.TempDir(), "history.json"), history.Options{
		Replace: func(oldPath, newPath string) error { return errors.New("injected failure") },
	})
	if err != nil {
		t.Fatalf("history.OpenWithOptions() error = %v", err)
	}
	if err := store.Append(record); err == nil {
		t.Fatal("history.Append() = nil, want write failure")
	}
	after, _ := json.Marshal(result)
	if !bytes.Equal(before, after) {
		t.Error("history write failure changed the session result")
	}
	summaries, err := store.List("ws", history.KindLoad)
	if err != nil {
		t.Fatalf("history.List() error = %v", err)
	}
	if len(summaries) != 0 {
		t.Errorf("history list after failed write = %+v, want empty", summaries)
	}
}

func TestPersistentArtifactsDoNotContainKnownSecrets(t *testing.T) {
	secrets := []string{
		"run-secret-value",
		"api-key-secret-value",
		"user-cookie-secret",
		"url-secret-value",
		"response-cookie-secret",
		"response-auth-secret",
		"workspace-secret-value",
	}
	plan := loadTestPlan("plan-1", "https://api.example.test/items?access_token=url-secret-value&tag=a", 1, 1)
	plan.Headers = []Header{
		{Name: "Authorization", Value: "Bearer run-secret-value", Protected: true},
		{Name: "x-api-key", Value: "api-key-secret-value"},
	}
	plan.Users = []SnapshotUser{{Headers: []Header{{Name: "COOKIE", Value: "sid=user-cookie-secret"}}}}
	sender := &fakeLoadSender{perURL: map[string]func(int, ResolvedRequest) DebugResponse{
		plan.URL: func(index int, request ResolvedRequest) DebugResponse {
			return DebugResponse{
				StatusCode: 500,
				Headers: []Header{
					{Name: "Set-Cookie", Value: "session=response-cookie-secret"},
					{Name: "aUtHoRiZaTiOn", Value: "Bearer response-auth-secret"},
				},
				Body:     []byte(`{"echo":"Bearer run-secret-value","cookie":"sid=user-cookie-secret"}`),
				Duration: time.Millisecond,
			}
		},
	}}
	result, err := RunLoad(context.Background(), RunSnapshot{WorkspaceID: "ws", Plans: []SnapshotPlan{plan}}, LoadDeps{Sender: sender})
	if err != nil {
		t.Fatalf("RunLoad() error = %v", err)
	}

	record, err := BuildLoadHistoryRecord(result, true)
	if err != nil {
		t.Fatalf("BuildLoadHistoryRecord() error = %v", err)
	}
	historyPath := filepath.Join(t.TempDir(), "history.json")
	store, err := history.OpenWithOptions(historyPath, history.Options{})
	if err != nil {
		t.Fatalf("history.OpenWithOptions() error = %v", err)
	}
	if err := store.Append(record); err != nil {
		t.Fatalf("history.Append() error = %v", err)
	}
	assertNoSecrets(t, readFileBytes(t, historyPath), secrets)

	var export bytes.Buffer
	if err := ExportLoad(&export, result, true); err != nil {
		t.Fatalf("ExportLoad(details) error = %v", err)
	}
	assertNoSecrets(t, export.Bytes(), secrets)

	var summaryExport bytes.Buffer
	if err := ExportLoad(&summaryExport, result, false); err != nil {
		t.Fatalf("ExportLoad(summary) error = %v", err)
	}
	assertNoSecrets(t, summaryExport.Bytes(), secrets)

	dir := t.TempDir()
	ws := NewWorkspace()
	ws.Requests = []Request{{
		ID:     "req-url",
		Name:   "URL Secret",
		Method: "GET",
		URL:    "https://api.example.test/items?access_token=workspace-secret-value",
	}}
	workspacePath := filepath.Join(dir, "url-workspace.json")
	err = Save(OpenedWorkspace{Workspace: ws, Format: FormatV3, Path: workspacePath})
	if !errors.Is(err, ErrSensitiveURL) {
		t.Fatalf("Save(url secret) error = %v, want ErrSensitiveURL", err)
	}
	if strings.Contains(err.Error(), "workspace-secret-value") {
		t.Error("workspace save error exposed the URL secret")
	}
	if _, statErr := os.Stat(workspacePath); !os.IsNotExist(statErr) {
		t.Errorf("workspace file was written despite the URL secret: %v", statErr)
	}

	ws.Requests[0].URL = "https://api.example.test/items"
	ws.Requests[0].Headers = []Header{{Name: "Authorization", Value: "Bearer workspace-secret-value"}}
	headerPath := filepath.Join(dir, "header-workspace.json")
	err = Save(OpenedWorkspace{Workspace: ws, Format: FormatV3, Path: headerPath})
	if !errors.Is(err, ErrSensitiveHeader) {
		t.Fatalf("Save(header secret) error = %v, want ErrSensitiveHeader", err)
	}
	if strings.Contains(err.Error(), "workspace-secret-value") {
		t.Error("workspace save error exposed the header secret")
	}
}

func assertNoSecrets(t *testing.T, data []byte, secrets []string) {
	t.Helper()
	for _, secret := range secrets {
		if bytes.Contains(data, []byte(secret)) {
			t.Errorf("persistent bytes contain known secret %q", secret)
		}
	}
}

func readFileBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", path, err)
	}
	return data
}
