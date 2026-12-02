package workspace

import (
	"reflect"
	"testing"
	"time"

	"gmeter/internal/engine"
)

func TestResolveExecutionMergesDefaultsGroupAndItem(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"defaultExecution": {
			"threads": 10,
			"rampUpSeconds": 0,
			"loops": 1,
			"requestTimeoutMs": 5000,
			"dryRun": false
		},
		"groups": [{
			"id": "group-1",
			"name": "Checkout",
			"execution": {"threads": 4, "dryRun": true},
			"items": [{
				"id": "item-1",
				"name": "Create Order",
				"execution": {"loops": 5, "dryRun": false},
				"request": {"method": "POST", "url": "https://example.com/order"},
				"users": []
			}]
		}]
	}`)

	group := workspace.FindGroup("group-1")
	item := group.Items[0]

	if got, want := workspace.ResolveExecution(group, nil), (ExecutionConfig{
		Threads: 4, RampUpSeconds: 0, Loops: 1, RequestTimeoutMs: 5000, DryRun: true,
	}); got != want {
		t.Errorf("group execution = %+v, want %+v", got, want)
	}
	if got, want := workspace.ResolveExecution(group, &item), (ExecutionConfig{
		Threads: 4, RampUpSeconds: 0, Loops: 5, RequestTimeoutMs: 5000, DryRun: false,
	}); got != want {
		t.Errorf("item execution = %+v, want %+v", got, want)
	}
}

func TestResolveExecutionDoesNotInheritAncestorGroups(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"defaultExecution": {"threads": 10, "rampUpSeconds": 0, "loops": 1, "requestTimeoutMs": 5000, "dryRun": false},
		"groups": [{
			"id": "parent",
			"name": "Parent",
			"execution": {"threads": 2},
			"items": [],
			"groups": [{
				"id": "child",
				"name": "Child",
				"items": [{"id": "item", "name": "Item"}]
			}]
		}]
	}`)

	child := workspace.FindGroup("child")
	item := child.Items[0]
	if got := workspace.ResolveExecution(child, &item).Threads; got != 10 {
		t.Errorf("threads = %d, want 10 from workspace defaults", got)
	}
}

func TestResolveExecutionRunOptions(t *testing.T) {
	config := ExecutionConfig{
		Threads:          4,
		RampUpSeconds:    2,
		Loops:            5,
		RequestTimeoutMs: 900,
		DryRun:           true,
	}
	got := config.RunOptions()
	want := engine.RunOptions{
		Threads:        4,
		Loops:          5,
		RampUp:         2 * time.Second,
		RequestTimeout: 900 * time.Millisecond,
	}
	if got != want {
		t.Errorf("run options = %+v, want %+v", got, want)
	}
}

func TestResolvePlan(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"groups": [{"items": [{
			"name": "Checkout",
			"request": {
				"method": "POST",
				"url": "https://example.com/order",
				"headers": {"Content-Type": "application/json"},
				"body": "{}"
			},
			"users": [
				{"headers": {"token": "one"}},
				{"headers": {"token": "two"}}
			]
		}]}]
	}`)

	group := workspace.FindGroup(workspace.Groups[0].ID)
	item := group.Items[0]
	plan := workspace.ResolvePlan(group, &item)

	want := engine.TestPlan{
		Name: "Checkout",
		Request: engine.RequestSpec{
			Method:  "POST",
			URL:     "https://example.com/order",
			Headers: map[string]string{"Content-Type": "application/json"},
			Body:    "{}",
		},
		Users: []engine.UserSpec{
			{Headers: map[string]string{"token": "one"}},
			{Headers: map[string]string{"token": "two"}},
		},
	}
	if !reflect.DeepEqual(plan, want) {
		t.Errorf("plan = %+v, want %+v", plan, want)
	}

	plan.Request.Headers["Content-Type"] = "text/plain"
	plan.Users[0].Headers["token"] = "changed"
	if item.Request.Headers["Content-Type"] != "application/json" || item.Users[0].Headers["token"] != "one" {
		t.Error("plan should not alias workspace maps")
	}
}

func TestResolvePlanWithNoItem(t *testing.T) {
	workspace := Default()
	if plan := workspace.ResolvePlan(nil, nil); !reflect.DeepEqual(plan, engine.TestPlan{}) {
		t.Errorf("plan = %+v, want empty", plan)
	}
}

func TestResolvePlanValidatesUserCount(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"groups": [{"items": [{
			"request": {"method": "GET", "url": "https://example.com"},
			"users": [{"headers": {"token": "one"}}]
		}]}]
	}`)

	group := workspace.Groups[0]
	item := group.Items[0]
	plan := workspace.ResolvePlan(&group, &item)
	opts := workspace.ResolveExecution(&group, &item).RunOptions()
	opts.Threads = 2

	if err := engine.Validate(plan, opts); err == nil {
		t.Fatal("expected insufficient users to fail validation")
	}
}
