package workbench

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func legacyV2Fixture() string {
	return `{
  "version": 2,
  "name": "Legacy Workspace",
  "defaultExecution": {"threads": 10, "rampUpSeconds": 1, "loops": 1, "requestTimeoutMs": 5000, "dryRun": false},
  "groups": [
    {
      "id": "g1",
      "name": "Same",
      "execution": {"threads": 6, "rampUpSeconds": 0},
      "items": [
        {
          "id": "i1",
          "name": "First",
          "execution": {"loops": 3, "rampUpSeconds": 0},
          "request": {"url": "https://a.test/one", "method": "GET", "headers": {"X-A": "1"}, "body": ""},
          "users": [{"headers": {"X-User": "u1"}}]
        },
        {
          "id": "i2",
          "name": "Second",
          "execution": {},
          "request": {"url": "https://a.test/two", "method": "POST", "headers": {}, "body": "hi"},
          "users": []
        }
      ],
      "groups": [
        {
          "id": "g2",
          "name": "Same",
          "execution": {"requestTimeoutMs": 2000},
          "items": [
            {
              "id": "i3",
              "name": "Third",
              "execution": {},
              "request": {"url": "/three", "method": "PUT", "headers": {}, "body": ""},
              "users": []
            }
          ]
        }
      ]
    },
    {"id": "g3", "name": "Empty", "execution": {}, "items": []}
  ]
}`
}

func legacyZeroFixture() string {
	return `{
  "version": 2,
  "name": "Zero Workspace",
  "defaultExecution": {"threads": 25, "rampUpSeconds": 0, "loops": 7, "requestTimeoutMs": 9000, "dryRun": true},
  "groups": [
    {
      "id": "g1",
      "name": "Zero Group",
      "execution": {"threads": 0, "loops": 0, "requestTimeoutMs": 0, "rampUpSeconds": 0, "dryRun": true},
      "items": [
        {
          "id": "i1",
          "name": "Explicit False",
          "execution": {"dryRun": false},
          "request": {"url": "https://a.test/one", "method": "GET", "headers": {}, "body": ""},
          "users": []
        },
        {
          "id": "i2",
          "name": "Inherited True",
          "execution": {},
          "request": {"url": "https://a.test/two", "method": "GET", "headers": {}, "body": ""},
          "users": []
        }
      ]
    }
  ]
}`
}

func cliFixture(userCount int) string {
	var users []string
	for i := 0; i < userCount; i++ {
		users = append(users, fmt.Sprintf(`{"headers": {"Authorization": "Bearer user-%d", "X-User-ID": "%d"}}`, i+1, i+1))
	}
	return `{
  "request": {
    "url": "https://example.test/api",
    "method": "POST",
    "headers": {"Content-Type": "application/json"},
    "body": "{}"
  },
  "users": [` + strings.Join(users, ",") + `]
}`
}

func hasDiagnosticPath(diagnostics []Diagnostic, path string) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic.Path == path {
			return true
		}
	}
	return false
}

func mergedHeaderValue(requestHeaders []Header, userHeaders []Header, name string) (string, bool) {
	value := ""
	found := false
	for _, header := range requestHeaders {
		if strings.EqualFold(header.Name, name) {
			value = header.Value
			found = true
		}
	}
	for _, header := range userHeaders {
		if strings.EqualFold(header.Name, name) {
			value = header.Value
			found = true
		}
	}
	return value, found
}

func TestMigrateV2KeepsOrderAndOverrides(t *testing.T) {
	dir := t.TempDir()
	source := writeTestFile(t, dir, "legacy.json", legacyV2Fixture())
	opened, err := Open(source)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if opened.Format != FormatV2 {
		t.Errorf("Format = %q, want %q", opened.Format, FormatV2)
	}
	if !opened.RequiresSaveAs {
		t.Error("v2 migration must require SaveAs")
	}
	if len(opened.Diagnostics) != 0 {
		t.Errorf("Diagnostics = %v, want none for a fully convertible fixture", opened.Diagnostics)
	}

	ws := opened.Workspace
	if ws.Name != "Legacy Workspace" {
		t.Errorf("workspace name = %q, want Legacy Workspace", ws.Name)
	}
	if ws.ID == "" || ws.ID == "g1" {
		t.Errorf("workspace ID = %q, want a newly assigned ID", ws.ID)
	}
	if ws.LoadDefaults != (ExecutionConfig{Threads: 10, RampUpSeconds: 1, Loops: 1, RequestTimeoutMs: 5000, DryRun: false}) {
		t.Errorf("LoadDefaults = %+v, want migrated workspace defaults", ws.LoadDefaults)
	}
	if len(ws.RequestGroups) != 2 || len(ws.LoadGroups) != 2 {
		t.Fatalf("group counts = %d request / %d load, want 2 / 2", len(ws.RequestGroups), len(ws.LoadGroups))
	}
	if len(ws.Requests) != 3 || len(ws.LoadPlans) != 3 {
		t.Fatalf("request/plan counts = %d/%d, want 3/3", len(ws.Requests), len(ws.LoadPlans))
	}

	outerRequests := ws.RequestGroups[0]
	outerLoads := ws.LoadGroups[0]
	if outerRequests.Name != "Same" || outerLoads.Name != "Same" {
		t.Errorf("top group names = %q / %q, want Same", outerRequests.Name, outerLoads.Name)
	}
	if len(outerRequests.RequestIDs) != 2 || len(outerLoads.PlanIDs) != 2 {
		t.Fatalf("direct child counts = %d / %d, want 2 / 2", len(outerRequests.RequestIDs), len(outerLoads.PlanIDs))
	}
	if len(outerRequests.Groups) != 1 || len(outerLoads.Groups) != 1 {
		t.Fatalf("nested group counts = %d / %d, want 1 / 1", len(outerRequests.Groups), len(outerLoads.Groups))
	}
	if outerRequests.Groups[0].Name != "Same" || outerLoads.Groups[0].Name != "Same" {
		t.Error("nested group names not preserved")
	}
	if len(outerLoads.Groups[0].PlanIDs) != 1 {
		t.Fatalf("nested plan count = %d, want 1", len(outerLoads.Groups[0].PlanIDs))
	}
	if ws.LoadGroups[1].Name != "Empty" || len(ws.LoadGroups[1].PlanIDs) != 0 {
		t.Errorf("second top group = %+v, want empty Empty group", ws.LoadGroups[1])
	}

	firstPlan := ws.FindLoadPlan(outerLoads.PlanIDs[0])
	secondPlan := ws.FindLoadPlan(outerLoads.PlanIDs[1])
	thirdPlan := ws.FindLoadPlan(outerLoads.Groups[0].PlanIDs[0])
	if firstPlan == nil || secondPlan == nil || thirdPlan == nil {
		t.Fatal("migrated plans are missing")
	}
	if firstPlan.Name != "First" || secondPlan.Name != "Second" || thirdPlan.Name != "Third" {
		t.Errorf("plan order = %q, %q, %q", firstPlan.Name, secondPlan.Name, thirdPlan.Name)
	}
	for _, legacyID := range []string{"i1", "i2", "i3"} {
		if ws.FindRequest(legacyID) != nil || ws.FindLoadPlan(legacyID) != nil {
			t.Errorf("legacy ID %q leaked into migrated IDs", legacyID)
		}
	}
	firstRequest := ws.FindRequest(firstPlan.RequestID)
	if firstRequest == nil {
		t.Fatal("first plan request reference is missing")
	}
	if firstRequest.URL != "https://a.test/one" || firstRequest.Method != "GET" {
		t.Errorf("first request = %+v, want migrated URL and method", firstRequest)
	}
	if len(firstRequest.Headers) != 1 || firstRequest.Headers[0].Name != "X-A" || firstRequest.Headers[0].Value != "1" {
		t.Errorf("first request headers = %+v, want X-A: 1", firstRequest.Headers)
	}
	if len(firstPlan.Users) != 1 || len(firstPlan.Users[0].Headers) != 1 {
		t.Fatalf("first plan users = %+v, want one user with one header", firstPlan.Users)
	}
	if firstPlan.Users[0].Headers[0].Name != "X-User" || firstPlan.Users[0].Headers[0].Value != "u1" {
		t.Errorf("first plan user header = %+v, want X-User: u1", firstPlan.Users[0].Headers)
	}

	firstProfile, err := ws.ResolveProfile(firstPlan.ID)
	if err != nil {
		t.Fatalf("ResolveProfile(first) error = %v", err)
	}
	wantFirst := ExecutionProfile{Threads: 6, RampUpSeconds: 0, Loops: 3, RequestTimeoutMs: 5000}
	if firstProfile != wantFirst {
		t.Errorf("first profile = %+v, want %+v", firstProfile, wantFirst)
	}
	secondProfile, err := ws.ResolveProfile(secondPlan.ID)
	if err != nil {
		t.Fatalf("ResolveProfile(second) error = %v", err)
	}
	wantSecond := ExecutionProfile{Threads: 6, RampUpSeconds: 0, Loops: 1, RequestTimeoutMs: 5000}
	if secondProfile != wantSecond {
		t.Errorf("second profile = %+v, want %+v", secondProfile, wantSecond)
	}
	thirdProfile, err := ws.ResolveProfile(thirdPlan.ID)
	if err != nil {
		t.Fatalf("ResolveProfile(third) error = %v", err)
	}
	wantThird := ExecutionProfile{Threads: 10, RampUpSeconds: 1, Loops: 1, RequestTimeoutMs: 2000}
	if thirdProfile != wantThird {
		t.Errorf("third profile = %+v, want %+v (ancestor group must not be inherited)", thirdProfile, wantThird)
	}

	dst := filepath.Join(dir, "migrated.json")
	if err := SaveAs(opened, dst); err != nil {
		t.Fatalf("SaveAs() error = %v", err)
	}
	reopened, err := Open(dst)
	if err != nil {
		t.Fatalf("Open() migrated file error = %v", err)
	}
	if reopened.RequiresSaveAs {
		t.Error("reopened v3 workspace must not require SaveAs")
	}
	if len(reopened.Workspace.RequestGroups) != len(ws.RequestGroups) || len(reopened.Workspace.LoadGroups) != len(ws.LoadGroups) {
		t.Fatal("group tree changed after SaveAs and reopen")
	}
	reopenedFirst, err := reopened.Workspace.ResolveProfile(reopened.Workspace.LoadGroups[0].PlanIDs[0])
	if err != nil {
		t.Fatalf("ResolveProfile() after reopen error = %v", err)
	}
	if reopenedFirst != wantFirst {
		t.Errorf("profile after reopen = %+v, want %+v", reopenedFirst, wantFirst)
	}
}

func TestLegacyDryRunAndZeroDefaultsKeepBehavior(t *testing.T) {
	dir := t.TempDir()
	source := writeTestFile(t, dir, "zero.json", legacyZeroFixture())
	opened, err := Open(source)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	ws := opened.Workspace
	planIDs := ws.LoadGroups[0].PlanIDs
	if len(planIDs) != 2 {
		t.Fatalf("plan count = %d, want 2", len(planIDs))
	}
	explicit := ws.FindLoadPlan(planIDs[0])
	inherited := ws.FindLoadPlan(planIDs[1])
	if explicit == nil || inherited == nil {
		t.Fatal("migrated plans are missing")
	}
	if explicit.Overrides.DryRun == nil || *explicit.Overrides.DryRun {
		t.Errorf("explicit dryRun false was not preserved: %+v", explicit.Overrides.DryRun)
	}
	if inherited.Overrides.DryRun != nil {
		t.Errorf("inherited dryRun became an explicit override: %v", *inherited.Overrides.DryRun)
	}

	explicitProfile, err := ws.ResolveProfile(explicit.ID)
	if err != nil {
		t.Fatalf("ResolveProfile(explicit) error = %v", err)
	}
	if explicitProfile.DryRun {
		t.Error("explicit dryRun false resolved to true")
	}
	inheritedProfile, err := ws.ResolveProfile(inherited.ID)
	if err != nil {
		t.Fatalf("ResolveProfile(inherited) error = %v", err)
	}
	if !inheritedProfile.DryRun {
		t.Error("inherited dryRun true did not resolve")
	}
	want := ExecutionProfile{Threads: 25, RampUpSeconds: 0, Loops: 7, RequestTimeoutMs: 9000}
	for name, profile := range map[string]ExecutionProfile{"explicit": explicitProfile, "inherited": inheritedProfile} {
		if profile.Threads != want.Threads || profile.RampUpSeconds != want.RampUpSeconds || profile.Loops != want.Loops || profile.RequestTimeoutMs != want.RequestTimeoutMs {
			t.Errorf("%s profile = %+v, want zero values to inherit workspace defaults %+v", name, profile, want)
			_ = name
		}
	}

	for _, path := range []string{
		"groups[0].execution.threads",
		"groups[0].execution.loops",
		"groups[0].execution.requestTimeoutMs",
	} {
		if !hasDiagnosticPath(opened.Diagnostics, path) {
			t.Errorf("missing diagnostic for legacy zero at %s; got %v", path, opened.Diagnostics)
		}
	}
	if hasDiagnosticPath(opened.Diagnostics, "groups[0].execution.rampUpSeconds") {
		t.Error("explicit rampUpSeconds 0 must be accepted, not reported as a zero default")
	}
}

func TestLegacyUnknownFieldIsReported(t *testing.T) {
	t.Run("v2", func(t *testing.T) {
		fixture := `{
  "version": 2,
  "name": "Unknowns",
  "defaultExecution": {"threads": 4, "loops": 1, "requestTimeoutMs": 1000},
  "groups": [{
    "id": "g1",
    "name": "G",
    "unknownGroup": 1,
    "execution": {"threads": 2, "mystery": 9},
    "items": [{
      "id": "i1",
      "name": "I",
      "unknownItem": "x",
      "execution": {},
      "request": {"url": "https://a.test/u", "method": "GET", "extraHeaderMode": true},
      "users": []
    }]
  }]
}`
		dir := t.TempDir()
		opened, err := Open(writeTestFile(t, dir, "unknown.json", fixture))
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		for _, path := range []string{
			"groups[0].unknownGroup",
			"groups[0].execution.mystery",
			"groups[0].items[0].unknownItem",
			"groups[0].items[0].request.extraHeaderMode",
		} {
			if !hasDiagnosticPath(opened.Diagnostics, path) {
				t.Errorf("missing diagnostic path %q; got %v", path, opened.Diagnostics)
			}
		}
	})

	t.Run("cli", func(t *testing.T) {
		fixture := `{
  "request": {"url": "https://a.test/u", "method": "GET"},
  "users": [{"headers": {}, "cookies": [{"name": "sid"}]}],
  "script": "return 1"
}`
		dir := t.TempDir()
		opened, err := Open(writeTestFile(t, dir, "unknown-cli.json", fixture))
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		for _, path := range []string{"script", "users[0].cookies"} {
			if !hasDiagnosticPath(opened.Diagnostics, path) {
				t.Errorf("missing diagnostic path %q; got %v", path, opened.Diagnostics)
			}
		}
	})
}

func TestImportCLIConfigKeepsUserHeaders(t *testing.T) {
	tests := []struct {
		name      string
		userCount int
		wantAsync bool
	}{
		{name: "fewer users than default threads", userCount: 2, wantAsync: true},
		{name: "more users than default threads", userCount: 12, wantAsync: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			source := writeTestFile(t, dir, "req.json", cliFixture(tt.userCount))
			opened, err := Open(source)
			if err != nil {
				t.Fatalf("Open() error = %v", err)
			}
			if opened.Format != FormatCLI {
				t.Errorf("Format = %q, want %q", opened.Format, FormatCLI)
			}
			if !opened.RequiresSaveAs {
				t.Error("CLI import must require SaveAs")
			}
			if len(opened.Diagnostics) != 0 {
				t.Errorf("Diagnostics = %v, want none", opened.Diagnostics)
			}
			ws := opened.Workspace
			if len(ws.Requests) != 1 || len(ws.LoadPlans) != 1 {
				t.Fatalf("request/plan counts = %d/%d, want 1/1", len(ws.Requests), len(ws.LoadPlans))
			}
			request := ws.Requests[0]
			plan := ws.LoadPlans[0]
			if request.URL != "https://example.test/api" || request.Method != "POST" || request.Body != "{}" {
				t.Errorf("imported request = %+v, want URL, method, and body from CLI config", request)
			}
			if len(request.Headers) != 1 || request.Headers[0].Name != "Content-Type" || request.Headers[0].Value != "application/json" {
				t.Errorf("request headers = %+v, want Content-Type", request.Headers)
			}
			if plan.RequestID != request.ID {
				t.Errorf("plan.RequestID = %q, want %q", plan.RequestID, request.ID)
			}
			if len(plan.Users) != tt.userCount {
				t.Fatalf("plan user count = %d, want %d", len(plan.Users), tt.userCount)
			}
			if tt.userCount > 0 {
				value, ok := mergedHeaderValue(request.Headers, plan.Users[0].Headers, "Authorization")
				if !ok || value != "Bearer user-1" {
					t.Errorf("effective Authorization = %q (found %v), want Bearer user-1", value, ok)
				}
			}
			if tt.wantAsync {
				if plan.Overrides.Threads == nil || *plan.Overrides.Threads != tt.userCount {
					t.Errorf("plan thread override = %v, want %d (users below default threads)", plan.Overrides.Threads, tt.userCount)
				}
				profile, err := ws.ResolveProfile(plan.ID)
				if err != nil {
					t.Fatalf("ResolveProfile() error = %v", err)
				}
				if profile.Threads != tt.userCount {
					t.Errorf("profile threads = %d, want %d", profile.Threads, tt.userCount)
				}
			} else if plan.Overrides.Threads != nil {
				t.Errorf("plan thread override = %d, want no override when users cover default threads", *plan.Overrides.Threads)
			}
			if len(ws.RequestGroups) != 1 || len(ws.LoadGroups) != 1 {
				t.Errorf("import groups = %d/%d, want 1/1", len(ws.RequestGroups), len(ws.LoadGroups))
			}
		})
	}
}
