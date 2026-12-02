package desktop

import (
	"path/filepath"
	"strings"
	"testing"

	"gmeter/internal/workspace"

	"github.com/egoist/mygo/ui"
)

// clickNumberInput focuses a NumberInput by clicking inside its text field.
// The center of the row can fall between the field and its step buttons
// when font metrics differ, which would leave the field unfocused.
func clickNumberInput(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok || r.W <= 0 || r.H <= 0 {
		t.Fatalf("number input %q is not visible: %+v", label, r)
	}
	tt.ClickAt(r.X+r.W/4, r.Y+r.H/2)
}

func TestAddRenameAndDeleteGroup(t *testing.T) {
	app := NewApp()
	tt := ui.NewTester(app.view, 1280, 800)

	if err := tt.Click("新建分组"); err != nil {
		t.Fatalf("add group: %v", err)
	}
	if app.selection.Type != workspace.SelectionGroup {
		t.Fatalf("selection = %+v", app.selection)
	}
	groupID := app.selection.GroupID
	group := app.workspace.FindGroup(groupID)
	if group == nil || group.Name != "新建分组" {
		t.Fatalf("group = %+v", group)
	}

	if err := tt.Click("分组名称"); err != nil {
		t.Fatalf("focus group name: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Payments")
	if group.Name != "Payments" {
		t.Errorf("group name = %q", group.Name)
	}
	if !app.isDirty() {
		t.Error("renaming should mark the workspace dirty")
	}

	if err := tt.Click("删除分组"); err != nil {
		t.Fatalf("ask delete group: %v", err)
	}
	if !tt.HasText("确定删除分组") {
		t.Fatalf("confirmation not shown, texts %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel delete: %v", err)
	}
	if app.workspace.FindGroup(groupID) == nil {
		t.Fatal("group should remain after cancel")
	}

	if err := tt.Click("删除分组"); err != nil {
		t.Fatalf("ask delete group again: %v", err)
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatalf("confirm delete: %v", err)
	}
	if app.workspace.FindGroup(groupID) != nil {
		t.Error("group should be deleted")
	}
}

func TestAddItemWithHeadersAndUsers(t *testing.T) {
	app := NewApp()
	tt := ui.NewTester(app.view, 1280, 800)

	if err := tt.Click("新建请求"); err != nil {
		t.Fatalf("add item: %v", err)
	}
	group, item := app.selected()
	if item == nil || group == nil {
		t.Fatalf("selection = %+v", app.selection)
	}
	if item.Name != "新建请求" {
		t.Errorf("item name = %q", item.Name)
	}

	if err := tt.Click("请求名称"); err != nil {
		t.Fatalf("focus item name: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Login")
	if item.Name != "Login" {
		t.Errorf("item name = %q", item.Name)
	}

	if err := tt.Click("添加请求头"); err != nil {
		t.Fatalf("add header: %v", err)
	}
	if err := tt.Click("请求头 2 键"); err != nil {
		t.Fatalf("focus header key: %v", err)
	}
	tt.Type("X-Token")
	if err := tt.Click("请求头 2 值"); err != nil {
		t.Fatalf("focus header value: %v", err)
	}
	tt.Type("abc")
	if item.Request.Headers["X-Token"] != "abc" {
		t.Errorf("headers = %v", item.Request.Headers)
	}

	if err := tt.Click("添加用户"); err != nil {
		t.Fatalf("add user: %v", err)
	}
	if len(item.Users) != 1 {
		t.Fatalf("users = %d", len(item.Users))
	}
	if err := tt.Click("用户 1 请求头 1 键"); err != nil {
		t.Fatalf("focus user header key: %v", err)
	}
	tt.Type("Authorization")
	if err := tt.Click("用户 1 请求头 1 值"); err != nil {
		t.Fatalf("focus user header value: %v", err)
	}
	tt.Type("Bearer x")
	if item.Users[0].Headers["Authorization"] != "Bearer x" {
		t.Errorf("user headers = %v", item.Users[0].Headers)
	}
	if !tt.HasText("用户数少于线程数") {
		t.Errorf("coverage warning missing, texts %q", tt.Texts())
	}
}

func TestExecutionOverrides(t *testing.T) {
	app := NewApp()
	tt := ui.NewTester(app.view, 1280, 800)

	clickNumberInput(t, tt, "条目线程")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("3")
	_, item := app.selected()
	if item.Execution.Threads == nil || *item.Execution.Threads != 3 {
		t.Fatalf("item threads override = %+v", item.Execution.Threads)
	}
	if !tt.HasText("线程 3") {
		t.Errorf("effective value not updated, texts %q", tt.Texts())
	}

	if err := tt.Click("重置条目线程"); err != nil {
		t.Fatalf("reset item threads: %v", err)
	}
	if item.Execution.Threads != nil {
		t.Errorf("item threads override = %+v, want nil", item.Execution.Threads)
	}

	if err := tt.Click("Default Group"); err != nil {
		t.Fatalf("select group: %v", err)
	}
	clickNumberInput(t, tt, "默认循环")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("2")
	if app.workspace.DefaultExecution.Loops != 2 {
		t.Errorf("default loops = %d", app.workspace.DefaultExecution.Loops)
	}

	clickNumberInput(t, tt, "分组线程")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("4")
	group := app.workspace.FindGroup(app.selection.GroupID)
	if group.Execution.Threads == nil || *group.Execution.Threads != 4 {
		t.Fatalf("group threads override = %+v", group.Execution.Threads)
	}

	if err := tt.Click("清除分组覆盖"); err != nil {
		t.Fatalf("clear group overrides: %v", err)
	}
	if group.Execution.HasOverrides() {
		t.Errorf("group overrides = %+v, want none", group.Execution)
	}

	if err := tt.Click("Desktop Run"); err != nil {
		t.Fatalf("select item: %v", err)
	}
	_, item = app.selected()
	effective := app.workspace.ResolveExecution(group, item)
	if effective.Threads != app.workspace.DefaultExecution.Threads || effective.Loops != 2 {
		t.Errorf("effective = %+v", effective)
	}
}

func TestNestedGroupsAndItem(t *testing.T) {
	app := NewApp()
	tt := ui.NewTester(app.view, 1280, 800)

	if err := tt.Click("新建分组"); err != nil {
		t.Fatalf("add group: %v", err)
	}
	parentID := app.selection.GroupID

	if err := tt.Click("添加子分组"); err != nil {
		t.Fatalf("add subgroup: %v", err)
	}
	childID := app.selection.GroupID
	parent := app.workspace.FindGroup(parentID)
	if parent == nil || len(parent.Groups) != 1 || parent.Groups[0].ID != childID {
		t.Fatalf("parent groups = %+v", parent.Groups)
	}

	if err := tt.Click("分组名称"); err != nil {
		t.Fatalf("focus subgroup name: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Child")

	if err := tt.Click("在分组中添加请求"); err != nil {
		t.Fatalf("add item to subgroup: %v", err)
	}
	_, item := app.selected()
	if item == nil || len(parent.Groups[0].Items) != 1 {
		t.Fatalf("subgroup items = %+v", parent.Groups[0].Items)
	}

	if err := tt.Click("Child"); err != nil {
		t.Fatalf("select subgroup: %v", err)
	}
	if err := tt.Click("删除分组"); err != nil {
		t.Fatalf("ask delete subgroup: %v", err)
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatalf("confirm delete: %v", err)
	}
	if app.workspace.FindGroup(childID) != nil {
		t.Error("subgroup should be deleted")
	}
	if len(app.workspace.FindGroup(parentID).Groups) != 0 {
		t.Error("parent should keep no child groups")
	}
}

func TestDeleteItemConfirmation(t *testing.T) {
	app := NewApp()
	group, item := app.selected()
	itemID := item.ID

	tt := ui.NewTester(app.view, 1280, 800)
	if err := tt.Click("删除请求"); err != nil {
		t.Fatalf("ask delete item: %v", err)
	}
	if !tt.HasText("确定删除") {
		t.Fatalf("confirmation not shown, texts %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel delete: %v", err)
	}
	if group.FindItem(itemID) == nil {
		t.Fatal("item should remain after cancel")
	}

	if err := tt.Click("删除请求"); err != nil {
		t.Fatalf("ask delete item again: %v", err)
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatalf("confirm delete: %v", err)
	}
	if group.FindItem(itemID) != nil {
		t.Error("item should be deleted")
	}
	if app.selection.Type != workspace.SelectionGroup {
		t.Errorf("selection = %+v, want the group", app.selection)
	}
}

func TestCopyItemToGroup(t *testing.T) {
	app := NewApp()
	group, _ := app.selected()

	tt := ui.NewTester(app.view, 1280, 1400)
	if err := tt.Click("复制到选中分组"); err != nil {
		t.Fatalf("copy item: %v", err)
	}
	if len(group.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(group.Items))
	}
	cloned := group.Items[1]
	if cloned.Name != "Desktop Run 副本" {
		t.Errorf("cloned name = %q", cloned.Name)
	}
	if cloned.ID == group.Items[0].ID {
		t.Error("clone should get a new ID")
	}
	if cloned.Request.Headers["Content-Type"] != "application/json" {
		t.Errorf("cloned headers = %v", cloned.Request.Headers)
	}
	if app.selection.ItemID != cloned.ID {
		t.Errorf("selection = %+v", app.selection)
	}
}

func TestDirtyPromptBeforeOpen(t *testing.T) {
	app := NewApp()
	tt := ui.NewTester(app.view, 1280, 800)
	app.setDirty(true)
	app.requestOpen()
	tt.Frame()

	if !tt.HasText("未保存的更改将丢失") {
		t.Fatalf("dirty prompt missing, texts %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel open: %v", err)
	}
	if app.confirm != nil {
		t.Error("confirmation should be cleared")
	}
}

func TestSaveFailureShowsError(t *testing.T) {
	app := NewApp()
	app.path = filepath.Join(t.TempDir(), "missing", "workspace.json")
	app.SaveWorkspace()

	status, kind := app.currentStatus()
	if kind != statusError || !strings.Contains(status, "保存失败") {
		t.Errorf("status = %q (%d)", status, kind)
	}
}

func TestEditedWorkspaceSurvivesSaveAndLoad(t *testing.T) {
	app := NewApp()
	tt := ui.NewTester(app.view, 1280, 1600)

	if err := tt.Click("新建分组"); err != nil {
		t.Fatalf("add group: %v", err)
	}
	clickNumberInput(t, tt, "默认循环")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("2")

	if err := tt.Click("添加子分组"); err != nil {
		t.Fatalf("add subgroup: %v", err)
	}
	if err := tt.Click("分组名称"); err != nil {
		t.Fatalf("focus subgroup name: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Nested")
	clickNumberInput(t, tt, "分组线程")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("4")

	if err := tt.Click("在分组中添加请求"); err != nil {
		t.Fatalf("add item: %v", err)
	}
	if err := tt.Click("请求名称"); err != nil {
		t.Fatalf("focus item name: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Health")
	if err := tt.Click("URL"); err != nil {
		t.Fatalf("focus url: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://example.com/health")
	clickNumberInput(t, tt, "条目循环")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("7")

	path := filepath.Join(t.TempDir(), "workspace.json")
	if err := workspace.Save(path, app.workspace); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded, err := workspace.Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if loaded.DefaultExecution.Loops != 2 {
		t.Errorf("default loops = %d", loaded.DefaultExecution.Loops)
	}
	nested := loaded.FindGroupByName("Nested")
	if nested == nil {
		t.Fatal("nested group missing after reload")
	}
	if nested.Execution.Threads == nil || *nested.Execution.Threads != 4 {
		t.Errorf("group threads = %+v", nested.Execution.Threads)
	}
	if len(nested.Items) != 1 {
		t.Fatalf("items = %+v", nested.Items)
	}
	item := nested.Items[0]
	if item.Name != "Health" || item.Request.URL != "https://example.com/health" {
		t.Errorf("item = %+v", item)
	}
	if item.Execution.Loops == nil || *item.Execution.Loops != 7 {
		t.Errorf("item loops = %+v", item.Execution.Loops)
	}
}
