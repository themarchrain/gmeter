package workspace

import (
	"reflect"
	"testing"
)

func TestNormalizeFallsBackToDefaultWorkspace(t *testing.T) {
	inputs := []string{"null", "[]", `"text"`, "42", "{}", `{"version": 2}`}

	for _, input := range inputs {
		t.Run(input, func(t *testing.T) {
			workspace := normalizeOrFail(t, input)
			if workspace.Version != Version {
				t.Errorf("version = %d", workspace.Version)
			}
			if len(workspace.Groups) != 1 || len(workspace.Groups[0].Items) != 1 {
				t.Fatalf("groups = %+v", workspace.Groups)
			}
			group := workspace.Groups[0]
			if group.Name != "Default Group" || group.Items[0].Name != "Desktop Run" {
				t.Errorf("group = %+v", group)
			}
			if len(group.Items[0].Users) != 0 {
				t.Errorf("users = %d, want 0", len(group.Items[0].Users))
			}
		})
	}
}

func TestNormalizeLegacyConfig(t *testing.T) {
	custom := ExecutionConfig{
		Threads:          6,
		RampUpSeconds:    2,
		Loops:            3,
		RequestTimeoutMs: 900,
		DryRun:           true,
	}
	data := `{
		"request": {
			"url": "https://example.com/api",
			"method": "POST",
			"headers": {"Content-Type": "application/json"},
			"body": "{}"
		},
		"users": [{"headers": {"token": "user-token"}}]
	}`

	workspace, err := Normalize([]byte(data), NormalizeOptions{
		DefaultExecution: &custom,
		IDFactory:        prefixIDs("id"),
	})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}

	if workspace.Version != Version || workspace.Name != "GMeter Workspace" {
		t.Errorf("workspace = %+v", workspace)
	}
	if workspace.DefaultExecution != custom {
		t.Errorf("default execution = %+v, want %+v", workspace.DefaultExecution, custom)
	}
	if len(workspace.Groups) != 1 || len(workspace.Groups[0].Items) != 1 {
		t.Fatalf("groups = %+v", workspace.Groups)
	}
	group := workspace.Groups[0]
	if group.ID != "id-1" || group.Name != "Default Group" {
		t.Errorf("group = %+v", group)
	}
	item := group.Items[0]
	if item.ID != "id-2" || item.Name != "Desktop Run" {
		t.Errorf("item = %+v", item)
	}
	if item.Request.URL != "https://example.com/api" || item.Request.Method != "POST" || item.Request.Body != "{}" {
		t.Errorf("request = %+v", item.Request)
	}
	if item.Request.Headers["Content-Type"] != "application/json" {
		t.Errorf("headers = %v", item.Request.Headers)
	}
	wantUsers := []User{{Headers: map[string]string{"token": "user-token"}}}
	if !reflect.DeepEqual(item.Users, wantUsers) {
		t.Errorf("users = %+v, want %+v", item.Users, wantUsers)
	}
}

func TestNormalizeKeepsNestedGroups(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"name": "Smoke Suite",
		"defaultExecution": {"threads": 12, "rampUpSeconds": 0, "loops": 1, "requestTimeoutMs": 5000, "dryRun": false},
		"groups": [
			{"id": "group-api", "name": "API", "execution": {"threads": 4}, "items": [], "groups": [
				{"id": "group-nested", "name": "Nested for future UI", "execution": {"loops": 2}, "items": []}
			]}
		]
	}`)

	if workspace.Name != "Smoke Suite" || workspace.DefaultExecution.Threads != 12 {
		t.Errorf("workspace = %+v", workspace)
	}
	if len(workspace.Groups) != 1 || len(workspace.Groups[0].Groups) != 1 {
		t.Fatalf("groups = %+v", workspace.Groups)
	}
	nested := workspace.Groups[0].Groups[0]
	if nested.ID != "group-nested" || nested.Name != "Nested for future UI" {
		t.Errorf("nested group = %+v", nested)
	}
	if nested.Execution.Loops == nil || *nested.Execution.Loops != 2 {
		t.Errorf("nested loops override = %+v", nested.Execution.Loops)
	}
}

func TestNormalizeEmptyGroupsUsesDefaultGroup(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"name": "Kept Name",
		"defaultExecution": {"threads": 7},
		"groups": []
	}`)

	if workspace.Name != "Kept Name" || workspace.DefaultExecution.Threads != 7 {
		t.Errorf("workspace = %+v", workspace)
	}
	if len(workspace.Groups) != 1 || workspace.Groups[0].Name != "Default Group" {
		t.Errorf("groups = %+v", workspace.Groups)
	}
}

func TestNormalizeMissingFieldsGetsDefaults(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"groups": [{"id": "g1"}]
	}`)

	group := workspace.Groups[0]
	if group.Name != "Group" || len(group.Items) != 0 || group.Groups != nil {
		t.Errorf("group = %+v", group)
	}

	workspace = normalizeOrFail(t, `{
		"version": 2,
		"groups": [{"items": [{}]}]
	}`)
	item := workspace.Groups[0].Items[0]
	if item.Name != "Test Item" {
		t.Errorf("item name = %q", item.Name)
	}
	if !reflect.DeepEqual(item.Request, defaultRequest()) {
		t.Errorf("request = %+v", item.Request)
	}
	if item.Users == nil || len(item.Users) != 0 {
		t.Errorf("users = %+v", item.Users)
	}
}

func TestNormalizeExecutionOverrides(t *testing.T) {
	tests := []struct {
		name string
		json string
		want ExecutionOverrides
	}{
		{
			name: "positive values are kept",
			json: `{"threads": 4, "rampUpSeconds": 2, "loops": 3, "requestTimeoutMs": 900, "dryRun": true}`,
			want: ExecutionOverrides{
				Threads:          intPtr(4),
				RampUpSeconds:    intPtr(2),
				Loops:            intPtr(3),
				RequestTimeoutMs: intPtr(900),
				DryRun:           boolPtr(true),
			},
		},
		{
			name: "zero and negative numbers are ignored",
			json: `{"threads": 0, "rampUpSeconds": -1, "loops": -2, "requestTimeoutMs": 0}`,
			want: ExecutionOverrides{},
		},
		{
			name: "fractions are floored",
			json: `{"threads": 2.9, "loops": 0.5}`,
			want: ExecutionOverrides{Threads: intPtr(2), Loops: intPtr(0)},
		},
		{
			name: "wrong types are ignored",
			json: `{"threads": "4", "dryRun": "yes"}`,
			want: ExecutionOverrides{},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			workspace := normalizeOrFail(t, `{"version": 2, "groups": [{"items": [{"execution": `+test.json+`}]}]}`)
			got := workspace.Groups[0].Items[0].Execution
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("overrides = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestNormalizeRequestAndUserFallbacks(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"groups": [{"items": [{
			"request": {"method": "   ", "headers": {"X": 1}, "body": 5, "url": "  "},
			"users": [null, {"headers": {"a": "b"}}, {"headers": {"c": 1}}]
		}]}]
	}`)

	item := workspace.Groups[0].Items[0]
	if item.Request.Method != "GET" || item.Request.URL != "" || item.Request.Body != "" {
		t.Errorf("request = %+v", item.Request)
	}
	if len(item.Request.Headers) != 0 {
		t.Errorf("headers = %v", item.Request.Headers)
	}
	wantUsers := []User{
		{Headers: map[string]string{}},
		{Headers: map[string]string{"a": "b"}},
		{Headers: map[string]string{}},
	}
	if !reflect.DeepEqual(item.Users, wantUsers) {
		t.Errorf("users = %+v, want %+v", item.Users, wantUsers)
	}
}

func TestNormalizeToleratesNonRecordNodes(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"groups": [null, 5]
	}`)

	if len(workspace.Groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(workspace.Groups))
	}
	for _, group := range workspace.Groups {
		if group.ID == "" || group.Name != "Group" {
			t.Errorf("group = %+v", group)
		}
	}
}

func TestNormalizeInvalidJSONReturnsError(t *testing.T) {
	if _, err := Normalize([]byte("{"), NormalizeOptions{}); err == nil {
		t.Fatal("expected invalid JSON to fail")
	}
}

func intPtr(value int) *int {
	return &value
}

func boolPtr(value bool) *bool {
	return &value
}
