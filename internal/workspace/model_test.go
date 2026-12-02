package workspace

import (
	"reflect"
	"strconv"
	"testing"
)

func TestDefaultWorkspace(t *testing.T) {
	workspace := Default()

	if workspace.Version != Version {
		t.Errorf("version = %d, want %d", workspace.Version, Version)
	}
	if workspace.Name != "GMeter Workspace" {
		t.Errorf("name = %q", workspace.Name)
	}
	if workspace.DefaultExecution != DefaultExecutionConfig {
		t.Errorf("default execution = %+v", workspace.DefaultExecution)
	}
	if len(workspace.Groups) != 1 {
		t.Fatalf("groups = %d, want 1", len(workspace.Groups))
	}
	group := workspace.Groups[0]
	if group.Name != "Default Group" || len(group.Items) != 1 {
		t.Fatalf("group = %+v", group)
	}
	item := group.Items[0]
	if item.Name != "Desktop Run" {
		t.Errorf("item name = %q", item.Name)
	}
	if len(item.Users) != 0 {
		t.Errorf("users = %d, want 0", len(item.Users))
	}
	want := defaultRequest()
	if item.Request.Method != want.Method || item.Request.URL != want.URL || item.Request.Body != want.Body {
		t.Errorf("request = %+v, want %+v", item.Request, want)
	}
	if item.Request.Headers["Content-Type"] != "application/json" {
		t.Errorf("headers = %v", item.Request.Headers)
	}
}

func TestNewGroupAndItem(t *testing.T) {
	idFactory := prefixIDs("new")

	group := NewGroup(idFactory, "Payments")
	item := NewItem(idFactory, "Create Payment")

	if group.ID != "new-1" || group.Name != "Payments" {
		t.Errorf("group = %+v", group)
	}
	if len(group.Items) != 0 {
		t.Errorf("group items = %d, want 0", len(group.Items))
	}
	if item.ID != "new-2" || item.Name != "Create Payment" {
		t.Errorf("item = %+v", item)
	}
	if item.Request.Method != "GET" || item.Request.URL != "" {
		t.Errorf("request = %+v", item.Request)
	}
	if len(item.Users) != 0 {
		t.Errorf("users = %d, want 0", len(item.Users))
	}
}

func TestInitialSelection(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"groups": [
			{"id": "g1", "name": "Empty", "items": []},
			{"id": "g2", "name": "With Item", "items": [{"id": "i1", "name": "Item"}]}
		]
	}`)

	selection := workspace.InitialSelection()
	if selection.Type != SelectionGroup || selection.GroupID != "g1" {
		t.Errorf("selection = %+v, want first group", selection)
	}

	workspace.Groups = workspace.Groups[1:]
	selection = workspace.InitialSelection()
	if selection.Type != SelectionItem || selection.GroupID != "g2" || selection.ItemID != "i1" {
		t.Errorf("selection = %+v, want first item", selection)
	}

	empty := &Workspace{}
	if got := empty.InitialSelection(); got.Type != SelectionGroup || got.GroupID != "" {
		t.Errorf("empty selection = %+v", got)
	}
}

func TestFindGroupAndItemInNestedTree(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"groups": [
			{"id": "g1", "name": "API", "items": [], "groups": [
				{"id": "g2", "name": "Nested", "items": [{"id": "i2", "name": "Nested Item"}]}
			]}
		]
	}`)

	group := workspace.FindGroup("g2")
	if group == nil || group.Name != "Nested" {
		t.Fatalf("nested group = %+v", group)
	}
	if item := group.FindItem("i2"); item == nil || item.Name != "Nested Item" {
		t.Errorf("nested item = %+v", item)
	}
	if item := workspace.FindGroup("g1").FindItem("i2"); item == nil {
		t.Error("item not found through parent group subtree")
	}
	if workspace.FindGroup("missing") != nil {
		t.Error("missing group should be nil")
	}
	if workspace.FindGroup("g1").FindItem("missing") != nil {
		t.Error("missing item should be nil")
	}
}

func TestRemoveGroupKeepsAtLeastOne(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"groups": [
			{"id": "g1", "name": "Keep", "items": []},
			{"id": "g2", "name": "Remove", "items": []}
		]
	}`)

	if !workspace.RemoveGroup("g2") {
		t.Fatal("expected g2 removal to succeed")
	}
	if len(workspace.Groups) != 1 || workspace.Groups[0].ID != "g1" {
		t.Fatalf("groups after removal = %+v", workspace.Groups)
	}
	if workspace.RemoveGroup("g1") {
		t.Error("removing the last group should be rejected")
	}
	if len(workspace.Groups) != 1 {
		t.Error("last group should remain")
	}
}

func TestRemoveItem(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"groups": [
			{"id": "g1", "name": "API", "items": [
				{"id": "i1", "name": "Keep"},
				{"id": "i2", "name": "Remove"}
			]}
		]
	}`)

	group := workspace.FindGroup("g1")
	if !group.RemoveItem("i2") {
		t.Fatal("expected i2 removal to succeed")
	}
	if len(group.Items) != 1 || group.Items[0].ID != "i1" {
		t.Fatalf("items after removal = %+v", group.Items)
	}
	if group.RemoveItem("missing") {
		t.Error("removing a missing item should fail")
	}
}

func normalizeOrFail(t *testing.T, data string) *Workspace {
	t.Helper()
	workspace, err := Normalize([]byte(data), NormalizeOptions{IDFactory: prefixIDs("id")})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	return workspace
}

func prefixIDs(prefix string) func() string {
	next := 0
	return func() string {
		next++
		return prefix + "-" + strconv.Itoa(next)
	}
}

func TestRemoveNestedGroup(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"groups": [{"id": "g1", "name": "Parent", "items": [], "groups": [
			{"id": "g2", "name": "Child", "items": []}
		]}]
	}`)

	if !workspace.RemoveGroup("g2") {
		t.Fatal("expected nested group removal to succeed")
	}
	if workspace.FindGroup("g2") != nil {
		t.Error("nested group should be gone")
	}
	if len(workspace.Groups[0].Groups) != 0 {
		t.Errorf("parent groups = %+v", workspace.Groups[0].Groups)
	}
	if workspace.RemoveGroup("g1") {
		t.Error("the last top-level group should be kept")
	}
}

func TestCloneItem(t *testing.T) {
	source := Item{
		ID:   "source",
		Name: "Original",
		Execution: ExecutionOverrides{
			Threads: intPtr(3),
			DryRun:  boolPtr(true),
		},
		Request: Request{
			URL:     "https://example.com",
			Method:  "POST",
			Headers: map[string]string{"X-Shared": "1"},
			Body:    "{}",
		},
		Users: []User{{Headers: map[string]string{"token": "one"}}},
	}

	cloned := CloneItem(source, prefixIDs("clone"))
	if cloned.ID != "clone-1" || cloned.Name != source.Name {
		t.Errorf("cloned = %+v", cloned)
	}
	if !reflect.DeepEqual(cloned.Request, source.Request) {
		t.Errorf("request = %+v, want %+v", cloned.Request, source.Request)
	}
	if len(cloned.Users) != 1 || !reflect.DeepEqual(cloned.Users, source.Users) {
		t.Errorf("users = %+v", cloned.Users)
	}

	cloned.Request.Headers["X-Shared"] = "changed"
	cloned.Users[0].Headers["token"] = "changed"
	*cloned.Execution.Threads = 9
	if source.Request.Headers["X-Shared"] != "1" {
		t.Error("request headers should be deep copied")
	}
	if source.Users[0].Headers["token"] != "one" {
		t.Error("user headers should be deep copied")
	}
	if *source.Execution.Threads != 3 {
		t.Error("execution overrides should be deep copied")
	}
}

func TestGroupNamesAndFindByName(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"groups": [
			{"id": "g1", "name": "API", "items": [], "groups": [{"id": "g2", "name": "Nested", "items": []}]},
			{"id": "g3", "name": "Web", "items": []}
		]
	}`)

	names := workspace.GroupNames()
	want := []string{"API", "Nested", "Web"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("names = %v, want %v", names, want)
	}
	if group := workspace.FindGroupByName("Nested"); group == nil || group.ID != "g2" {
		t.Errorf("nested group = %+v", group)
	}
	if workspace.FindGroupByName("Missing") != nil {
		t.Error("missing group should be nil")
	}
}
