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
)

func TestPrepareGroupSnapshotSurvivesEdits(t *testing.T) {
	ws := &Workspace{
		Version: Version,
		ID:      "ws-snapshot",
		Name:    "Snapshot",
		Requests: []Request{{
			ID:     "req-1",
			Name:   "Items",
			Method: "POST",
			URL:    "/api/{{version}}/items",
			Query:  []QueryParam{{Name: "tag", Value: "a"}},
			Headers: []Header{
				{Name: "Content-Type", Value: "application/json"},
				{Name: "Authorization", Credential: "token"},
				{Name: "X-Trace", Value: "{{trace}}"},
			},
			Body: `{"v":"{{version}}"}`,
		}},
		RequestGroups: []RequestGroup{{ID: "rg-1", Name: "API", RequestIDs: []string{"req-1"}}},
		Environments: []Environment{{
			ID:        "env-1",
			Name:      "Development",
			BaseURL:   "https://dev.example.test",
			Variables: map[string]string{"version": "v1", "trace": "t1"},
		}},
		LoadDefaults: ExecutionConfig{Threads: 5, RampUpSeconds: 1, Loops: 2, RequestTimeoutMs: 3000},
		LoadGroups: []LoadGroup{{
			ID:       "lg-1",
			Name:     "Load",
			Defaults: ExecutionOverrides{Threads: intPointer(7), Loops: intPointer(3)},
			PlanIDs:  []string{"plan-1", "plan-2"},
			Groups:   []LoadGroup{{ID: "lg-sub", Name: "Sub", PlanIDs: []string{"plan-3"}}},
		}},
		LoadPlans: []LoadPlan{
			{
				ID:            "plan-1",
				Name:          "One",
				RequestID:     "req-1",
				EnvironmentID: "env-1",
				Condition:     &BusinessCondition{Field: "code", Value: "OK"},
				Details:       DetailPolicy{RecordAllFailures: true},
			},
			{
				ID:            "plan-2",
				Name:          "Two",
				RequestID:     "req-1",
				EnvironmentID: "env-1",
				Overrides:     ExecutionOverrides{RampUpSeconds: intPointer(0)},
				Users: []User{{Headers: []Header{
					{Name: "Authorization", Credential: "user-token"},
					{Name: "X-User", Value: "{{trace}}"},
				}}},
			},
			{
				ID:            "plan-3",
				Name:          "Sub",
				RequestID:     "req-1",
				EnvironmentID: "env-1",
			},
		},
	}
	lookup := &mapCredentialLookup{values: map[string]string{
		"token":      "Bearer snapshot-token",
		"user-token": "Bearer user-token-value",
	}}

	snapshot, err := ws.PrepareRun(context.Background(), LoadSelection{GroupID: "lg-1"}, lookup)
	if err != nil {
		t.Fatalf("PrepareRun() error = %v", err)
	}
	if snapshot.WorkspaceID != "ws-snapshot" || snapshot.GroupID != "lg-1" || snapshot.GroupName != "Load" {
		t.Errorf("snapshot identity = %+v", snapshot)
	}
	if len(snapshot.Plans) != 2 {
		t.Fatalf("snapshot plan count = %d, want only the 2 direct plans", len(snapshot.Plans))
	}

	first := snapshot.Plans[0]
	if first.PlanID != "plan-1" || first.PlanName != "One" || first.RequestID != "req-1" || first.EnvironmentID != "env-1" {
		t.Errorf("first snapshot identity = %+v", first)
	}
	if first.Method != "POST" || first.URL != "https://dev.example.test/api/v1/items?tag=a" {
		t.Errorf("first snapshot target = %s %s", first.Method, first.URL)
	}
	if first.Body != `{"v":"v1"}` {
		t.Errorf("first snapshot body = %q", first.Body)
	}
	if len(first.Headers) != 3 {
		t.Fatalf("first snapshot headers = %+v, want 3", first.Headers)
	}
	if first.Headers[0] != (Header{Name: "Content-Type", Value: "application/json"}) {
		t.Errorf("first header = %+v", first.Headers[0])
	}
	if first.Headers[1].Name != "Authorization" || first.Headers[1].Value != "Bearer snapshot-token" {
		t.Errorf("materialized authorization = %+v", first.Headers[1])
	}
	if first.Headers[2].Value != "t1" {
		t.Errorf("interpolated trace header = %+v", first.Headers[2])
	}
	wantFirstProfile := ExecutionProfile{Threads: 7, RampUpSeconds: 1, Loops: 3, RequestTimeoutMs: 3000}
	if first.Profile != wantFirstProfile {
		t.Errorf("first profile = %+v, want %+v", first.Profile, wantFirstProfile)
	}
	if first.Condition == nil || first.Condition.Field != "code" || first.Condition.Value != "OK" {
		t.Errorf("first condition = %+v", first.Condition)
	}
	if !first.Details.RecordAllFailures {
		t.Error("first detail policy not captured")
	}

	second := snapshot.Plans[1]
	wantSecondProfile := ExecutionProfile{Threads: 7, RampUpSeconds: 0, Loops: 3, RequestTimeoutMs: 3000}
	if second.Profile != wantSecondProfile {
		t.Errorf("second profile = %+v, want %+v", second.Profile, wantSecondProfile)
	}
	if len(second.Users) != 1 || len(second.Users[0].Headers) != 2 {
		t.Fatalf("second snapshot users = %+v", second.Users)
	}
	if second.Users[0].Headers[0].Value != "Bearer user-token-value" || second.Users[0].Headers[0].Credential != "" {
		t.Errorf("materialized user authorization = %+v", second.Users[0].Headers[0])
	}
	if second.Users[0].Headers[1].Value != "t1" {
		t.Errorf("interpolated user header = %+v", second.Users[0].Headers[1])
	}

	single, err := ws.PrepareRun(context.Background(), LoadSelection{PlanID: "plan-2"}, lookup)
	if err != nil {
		t.Fatalf("PrepareRun(single) error = %v", err)
	}
	if len(single.Plans) != 1 || single.Plans[0].PlanID != "plan-2" {
		t.Errorf("single selection snapshot = %+v", single.Plans)
	}

	before, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("Marshal(snapshot) error = %v", err)
	}

	ws.Requests[0].URL = "/changed"
	ws.Requests[0].Query[0].Value = "changed"
	ws.Requests[0].Headers[0].Value = "text/plain"
	ws.Requests[0].Headers[1].Credential = "other-token"
	ws.Requests[0].Body = "changed"
	ws.Environments[0].BaseURL = "https://changed.example.test"
	ws.Environments[0].Variables["version"] = "v2"
	ws.Environments[0].Variables["trace"] = "t2"
	ws.LoadGroups[0].Defaults.Threads = intPointer(99)
	ws.LoadGroups[0].Defaults.Loops = intPointer(99)
	ws.LoadPlans[0].Overrides.Threads = intPointer(42)
	ws.LoadPlans[0].EnvironmentID = ""
	ws.LoadPlans[0].Condition.Field = "changed"
	ws.LoadPlans[0].Details.RecordAllFailures = false
	ws.LoadPlans[1].Users[0].Headers[0].Credential = "other-user-token"
	lookup.values["token"] = "Bearer changed-token"

	after, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("Marshal(snapshot) after edits error = %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("snapshot changed after workspace edits:\nbefore %s\nafter  %s", before, after)
	}
}

func TestPrepareGroupFailsAtomically(t *testing.T) {
	t.Run("missing request", func(t *testing.T) {
		ws := snapshotTestWorkspace()
		ws.DeleteRequest("req-1")
		snapshot, err := ws.PrepareRun(context.Background(), LoadSelection{GroupID: "lg-1"}, &mapCredentialLookup{values: map[string]string{}})
		if !errors.Is(err, ErrRequestMissing) {
			t.Fatalf("error = %v, want ErrRequestMissing", err)
		}
		if len(snapshot.Plans) != 0 {
			t.Errorf("partial snapshot returned: %+v", snapshot.Plans)
		}
	})

	t.Run("missing environment", func(t *testing.T) {
		ws := snapshotTestWorkspace()
		ws.LoadPlans[0].EnvironmentID = "missing-env"
		snapshot, err := ws.PrepareRun(context.Background(), LoadSelection{PlanID: "plan-1"}, &mapCredentialLookup{values: map[string]string{}})
		if !errors.Is(err, ErrEnvironmentMissing) {
			t.Fatalf("error = %v, want ErrEnvironmentMissing", err)
		}
		if len(snapshot.Plans) != 0 {
			t.Errorf("partial snapshot returned: %+v", snapshot.Plans)
		}
	})

	t.Run("no selection", func(t *testing.T) {
		ws := snapshotTestWorkspace()
		_, err := ws.PrepareRun(context.Background(), LoadSelection{}, &mapCredentialLookup{values: map[string]string{}})
		if !errors.Is(err, ErrNoSelection) {
			t.Fatalf("error = %v, want ErrNoSelection", err)
		}
	})
}

func snapshotTestWorkspace() *Workspace {
	return &Workspace{
		Version: Version,
		ID:      "ws-snapshot",
		Name:    "Snapshot",
		Requests: []Request{{
			ID:     "req-1",
			Name:   "Items",
			Method: "POST",
			URL:    "/api/{{version}}/items",
			Query:  []QueryParam{{Name: "tag", Value: "a"}},
			Headers: []Header{
				{Name: "Content-Type", Value: "application/json"},
				{Name: "Authorization", Credential: "token"},
				{Name: "X-Trace", Value: "{{trace}}"},
			},
			Body: `{"v":"{{version}}"}`,
		}},
		RequestGroups: []RequestGroup{{ID: "rg-1", Name: "API", RequestIDs: []string{"req-1"}}},
		Environments: []Environment{{
			ID:        "env-1",
			Name:      "Development",
			BaseURL:   "https://dev.example.test",
			Variables: map[string]string{"version": "v1", "trace": "t1"},
		}},
		LoadDefaults: ExecutionConfig{Threads: 5, RampUpSeconds: 1, Loops: 2, RequestTimeoutMs: 3000},
		LoadGroups: []LoadGroup{{
			ID:       "lg-1",
			Name:     "Load",
			Defaults: ExecutionOverrides{Threads: intPointer(7), Loops: intPointer(3)},
			PlanIDs:  []string{"plan-1", "plan-2"},
			Groups:   []LoadGroup{{ID: "lg-sub", Name: "Sub", PlanIDs: []string{"plan-3"}}},
		}},
		LoadPlans: []LoadPlan{
			{
				ID:            "plan-1",
				Name:          "One",
				RequestID:     "req-1",
				EnvironmentID: "env-1",
				Condition:     &BusinessCondition{Field: "code", Value: "OK"},
				Details:       DetailPolicy{RecordAllFailures: true},
			},
			{
				ID:            "plan-2",
				Name:          "Two",
				RequestID:     "req-1",
				EnvironmentID: "env-1",
				Overrides:     ExecutionOverrides{RampUpSeconds: intPointer(0)},
				Users: []User{{Headers: []Header{
					{Name: "Authorization", Credential: "user-token"},
					{Name: "X-User", Value: "{{trace}}"},
				}}},
			},
			{
				ID:            "plan-3",
				Name:          "Sub",
				RequestID:     "req-1",
				EnvironmentID: "env-1",
			},
		},
	}
}

func TestPrepareRunRejectsLiteralSensitiveHeader(t *testing.T) {
	t.Run("request header", func(t *testing.T) {
		ws := snapshotTestWorkspace()
		ws.Requests[0].Headers[1] = Header{Name: "Authorization", Value: "Bearer plain-text"}
		_, err := ws.PrepareRun(context.Background(), LoadSelection{PlanID: "plan-1"}, &mapCredentialLookup{values: map[string]string{}})
		if !errors.Is(err, ErrSensitiveHeader) {
			t.Fatalf("error = %v, want ErrSensitiveHeader", err)
		}
		if strings.Contains(err.Error(), "plain-text") {
			t.Error("error exposed the sensitive header value")
		}
	})

	t.Run("user header", func(t *testing.T) {
		ws := snapshotTestWorkspace()
		ws.LoadPlans[1].Users[0].Headers[0] = Header{Name: "Cookie", Value: "session=plain-text"}
		_, err := ws.PrepareRun(context.Background(), LoadSelection{GroupID: "lg-1"}, &mapCredentialLookup{values: map[string]string{"token": "Bearer token"}})
		if !errors.Is(err, ErrSensitiveHeader) {
			t.Fatalf("error = %v, want ErrSensitiveHeader", err)
		}
		if strings.Contains(err.Error(), "plain-text") {
			t.Error("error exposed the sensitive user header value")
		}
	})
}

func TestSaveWorkspaceDoesNotPersistKnownSecret(t *testing.T) {
	t.Run("v3 literal sensitive header", func(t *testing.T) {
		dir := t.TempDir()
		ws := NewWorkspace()
		ws.Requests = []Request{{
			ID:     "req-1",
			Name:   "Secret",
			Method: "GET",
			URL:    "https://api.example.test/users",
			Headers: []Header{
				{Name: "Content-Type", Value: "application/json"},
				{Name: "aUtHoRiZaTiOn", Value: "Bearer super-secret-value"},
			},
		}}
		path := filepath.Join(dir, "workspace.json")
		opened := OpenedWorkspace{Workspace: ws, Format: FormatV3, Path: path}

		err := Save(opened)
		if !errors.Is(err, ErrSensitiveHeader) {
			t.Fatalf("Save() error = %v, want ErrSensitiveHeader", err)
		}
		if strings.Contains(err.Error(), "super-secret-value") {
			t.Error("save error exposed the sensitive value")
		}
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Errorf("workspace file was written despite sensitive header: %v", statErr)
		}

		newDst := filepath.Join(dir, "save-as.json")
		if err := SaveAs(opened, newDst); !errors.Is(err, ErrSensitiveHeader) {
			t.Fatalf("SaveAs() error = %v, want ErrSensitiveHeader", err)
		}
		if _, statErr := os.Stat(newDst); !os.IsNotExist(statErr) {
			t.Errorf("save-as file was written despite sensitive header: %v", statErr)
		}
	})

	t.Run("legacy import user header", func(t *testing.T) {
		fixture := `{
  "version": 2,
  "name": "Sensitive Legacy",
  "defaultExecution": {"threads": 2, "loops": 1, "requestTimeoutMs": 1000},
  "groups": [{
    "id": "g1",
    "name": "G",
    "execution": {},
    "items": [{
      "id": "i1",
      "name": "I",
      "request": {"url": "https://a.test/u", "method": "GET", "headers": {}},
      "users": [{"headers": {"COOKIE": "session=legacy-secret"}}]
    }]
  }]
}`
		dir := t.TempDir()
		source := writeTestFile(t, dir, "legacy.json", fixture)
		opened, err := Open(source)
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		dst := filepath.Join(dir, "migrated.json")
		err = SaveAs(opened, dst)
		if !errors.Is(err, ErrSensitiveHeader) {
			t.Fatalf("SaveAs() error = %v, want ErrSensitiveHeader", err)
		}
		if strings.Contains(err.Error(), "legacy-secret") {
			t.Error("save error exposed the sensitive cookie")
		}
		if _, statErr := os.Stat(dst); !os.IsNotExist(statErr) {
			t.Errorf("migrated file was written despite sensitive user header: %v", statErr)
		}
	})

	t.Run("credential reference is persisted", func(t *testing.T) {
		dir := t.TempDir()
		ws := NewWorkspace()
		ws.Requests = []Request{{
			ID:     "req-1",
			Name:   "Safe",
			Method: "GET",
			URL:    "https://api.example.test/users",
			Headers: []Header{
				{Name: "Authorization", Credential: "api-token"},
			},
		}}
		path := filepath.Join(dir, "workspace.json")
		if err := Save(OpenedWorkspace{Workspace: ws, Format: FormatV3, Path: path}); err != nil {
			t.Fatalf("Save() error = %v", err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		if !bytes.Contains(data, []byte(`"credential": "api-token"`)) {
			t.Error("credential reference missing from saved workspace")
		}
		if bytes.Contains(data, []byte("super-secret-value")) {
			t.Error("saved workspace contains a secret value")
		}
	})
}
