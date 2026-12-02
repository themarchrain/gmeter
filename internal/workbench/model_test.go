package workbench

import (
	"errors"
	"testing"
)

func intPointer(value int) *int {
	return &value
}

func profileTestWorkspace() *Workspace {
	return &Workspace{
		Version:      Version,
		ID:           "ws-test",
		Name:         "Test Workspace",
		LoadDefaults: DefaultExecutionConfig,
		Requests: []Request{{
			ID:     "req-1",
			Name:   "Users",
			Method: "GET",
			URL:    "/users",
		}},
		RequestGroups: []RequestGroup{{
			ID:         "rg-1",
			Name:       "API",
			RequestIDs: []string{"req-1"},
		}},
		Environments: []Environment{
			{ID: "env-dev", Name: "Development", BaseURL: "https://dev.example.test"},
			{ID: "env-test", Name: "Test", BaseURL: "https://test.example.test"},
		},
		LoadGroups: []LoadGroup{{
			ID:      "lg-1",
			Name:    "Default",
			PlanIDs: []string{"plan-1"},
		}},
		LoadPlans: []LoadPlan{{
			ID:            "plan-1",
			Name:          "Users Load",
			RequestID:     "req-1",
			EnvironmentID: "env-dev",
		}},
	}
}

func TestResolveProfileUsesDirectGroupOnly(t *testing.T) {
	ws := profileTestWorkspace()
	ws.LoadDefaults = ExecutionConfig{
		Threads:          10,
		RampUpSeconds:    0,
		Loops:            1,
		RequestTimeoutMs: 5000,
	}
	ws.LoadGroups = []LoadGroup{{
		ID:       "outer",
		Name:     "Outer",
		Defaults: ExecutionOverrides{Threads: intPointer(100)},
		Groups: []LoadGroup{{
			ID:       "inner",
			Name:     "Inner",
			Defaults: ExecutionOverrides{Loops: intPointer(5), RampUpSeconds: intPointer(2)},
			PlanIDs:  []string{"plan-1"},
		}},
	}}

	profile, err := ws.ResolveProfile("plan-1")
	if err != nil {
		t.Fatalf("ResolveProfile() error = %v", err)
	}
	if profile.Threads != 10 {
		t.Errorf("Threads = %d, want 10; ancestor group override must not be inherited", profile.Threads)
	}
	if profile.Loops != 5 {
		t.Errorf("Loops = %d, want 5 from direct group", profile.Loops)
	}
	if profile.RampUpSeconds != 2 {
		t.Errorf("RampUpSeconds = %d, want 2 from direct group", profile.RampUpSeconds)
	}

	ws.LoadGroups[0].Groups[0].Defaults.Threads = intPointer(20)
	updated, err := ws.ResolveProfile("plan-1")
	if err != nil {
		t.Fatalf("ResolveProfile() after group edit error = %v", err)
	}
	if updated.Threads != 20 {
		t.Errorf("Threads after direct group edit = %d, want 20", updated.Threads)
	}
}

func TestExplicitZeroOverridesProfile(t *testing.T) {
	tests := []struct {
		name    string
		group   ExecutionOverrides
		plan    ExecutionOverrides
		want    int
	}{
		{
			name:  "group zero overrides workspace default",
			group: ExecutionOverrides{RampUpSeconds: intPointer(0)},
			want:  0,
		},
		{
			name:  "plan zero overrides group default",
			group: ExecutionOverrides{RampUpSeconds: intPointer(3)},
			plan:  ExecutionOverrides{RampUpSeconds: intPointer(0)},
			want:  0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ws := profileTestWorkspace()
			ws.LoadDefaults.RampUpSeconds = 9
			ws.LoadGroups = []LoadGroup{{
				ID:       "lg-1",
				Name:     "Default",
				Defaults: tt.group,
				PlanIDs:  []string{"plan-1"},
			}}
			ws.LoadPlans[0].Overrides = tt.plan

			profile, err := ws.ResolveProfile("plan-1")
			if err != nil {
				t.Fatalf("ResolveProfile() error = %v", err)
			}
			if profile.RampUpSeconds != tt.want {
				t.Errorf("RampUpSeconds = %d, want explicit %d", profile.RampUpSeconds, tt.want)
			}
		})
	}
}

func TestMoveRequestKeepsLoadPlan(t *testing.T) {
	ws := profileTestWorkspace()
	ws.RequestGroups = []RequestGroup{
		{ID: "rg-a", Name: "Same Name", RequestIDs: []string{"req-1"}},
		{ID: "rg-b", Name: "Same Name"},
	}
	ws.LoadGroups = []LoadGroup{{
		ID:       "lg-1",
		Name:     "Default",
		Defaults: ExecutionOverrides{Threads: intPointer(7)},
		PlanIDs:  []string{"plan-1"},
	}}

	before, err := ws.ResolveProfile("plan-1")
	if err != nil {
		t.Fatalf("ResolveProfile() before move error = %v", err)
	}

	if err := ws.MoveRequest("req-1", "rg-b"); err != nil {
		t.Fatalf("MoveRequest() error = %v", err)
	}

	plan := ws.FindLoadPlan("plan-1")
	if plan == nil {
		t.Fatal("load plan disappeared after moving request")
	}
	if plan.RequestID != "req-1" {
		t.Errorf("plan.RequestID = %q, want req-1", plan.RequestID)
	}
	after, err := ws.ResolveProfile("plan-1")
	if err != nil {
		t.Fatalf("ResolveProfile() after move error = %v", err)
	}
	if after != before {
		t.Errorf("profile changed after moving request: before %+v, after %+v", before, after)
	}
	if containsString(ws.RequestGroups[0].RequestIDs, "req-1") {
		t.Error("request still listed in the source request group")
	}
	if !containsString(ws.RequestGroups[1].RequestIDs, "req-1") {
		t.Error("request not listed in the destination request group")
	}
}

func TestDeletedRequestKeepsPlanButBlocksRun(t *testing.T) {
	ws := profileTestWorkspace()

	if !ws.DeleteRequest("req-1") {
		t.Fatal("DeleteRequest() = false, want true")
	}
	if ws.FindLoadPlan("plan-1") == nil {
		t.Fatal("load plan must remain after deleting its request")
	}

	_, err := ws.ResolveProfile("plan-1")
	if !errors.Is(err, ErrRequestMissing) {
		t.Fatalf("ResolveProfile() error = %v, want ErrRequestMissing", err)
	}
}

func TestResolveProfileUnknownPlan(t *testing.T) {
	ws := profileTestWorkspace()

	_, err := ws.ResolveProfile("missing-plan")
	if !errors.Is(err, ErrPlanNotFound) {
		t.Fatalf("ResolveProfile() error = %v, want ErrPlanNotFound", err)
	}
}

func TestWorkspaceRejectsDuplicateIDsAndInvalidGroupRefs(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Workspace)
	}{
		{
			name: "duplicate request id",
			mutate: func(ws *Workspace) {
				ws.Requests = append(ws.Requests, Request{ID: "req-1", Method: "GET", URL: "/copy"})
			},
		},
		{
			name: "duplicate request group id in tree",
			mutate: func(ws *Workspace) {
				ws.RequestGroups[0].Groups = []RequestGroup{{ID: "rg-1", Name: "Nested"}}
			},
		},
		{
			name: "duplicate load group id in tree",
			mutate: func(ws *Workspace) {
				ws.LoadGroups[0].Groups = []LoadGroup{{ID: "lg-1", Name: "Nested"}}
			},
		},
		{
			name: "duplicate plan id",
			mutate: func(ws *Workspace) {
				ws.LoadPlans = append(ws.LoadPlans, ws.LoadPlans[0])
			},
		},
		{
			name: "plan listed in two groups",
			mutate: func(ws *Workspace) {
				ws.LoadGroups = append(ws.LoadGroups, LoadGroup{ID: "lg-2", Name: "Second", PlanIDs: []string{"plan-1"}})
			},
		},
		{
			name: "load group references unknown plan",
			mutate: func(ws *Workspace) {
				ws.LoadGroups[0].PlanIDs = append(ws.LoadGroups[0].PlanIDs, "missing-plan")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ws := profileTestWorkspace()
			tt.mutate(ws)
			if err := ws.Validate(); err == nil {
				t.Fatal("Validate() = nil, want structural error")
			}
		})
	}
}

func TestRequestCloneIsIndependent(t *testing.T) {
	original := Request{
		ID:      "req-1",
		Name:    "Draft",
		Method:  "POST",
		URL:     "/items",
		Query:   []QueryParam{{Name: "tag", Value: "a"}},
		Headers: []Header{{Name: "X-Test", Value: "original"}},
		Body:    `{"a":1}`,
	}

	cloned := original.Clone()
	if len(cloned.Query) != 1 || len(cloned.Headers) != 1 {
		t.Fatalf("Clone() query/header count = %d/%d, want 1/1", len(cloned.Query), len(cloned.Headers))
	}
	original.Query[0].Value = "changed"
	original.Headers[0].Value = "changed"
	original.Body = "changed"

	if cloned.Query[0].Value != "a" {
		t.Errorf("cloned query value = %q, want a", cloned.Query[0].Value)
	}
	if cloned.Headers[0].Value != "original" {
		t.Errorf("cloned header value = %q, want original", cloned.Headers[0].Value)
	}
	if cloned.Body != `{"a":1}` {
		t.Errorf("cloned body = %q, want original body", cloned.Body)
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
