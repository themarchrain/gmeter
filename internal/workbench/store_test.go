package workbench

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeTestFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	return path
}

func readTestFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	return data
}

func validV3JSON() string {
	return `{
  "version": 3,
  "id": "ws-1",
  "name": "Valid Workspace",
  "requests": [{"id": "req-1", "name": "Users", "method": "GET", "url": "/users"}],
  "requestGroups": [{"id": "rg-1", "name": "API", "requestIds": ["req-1"]}],
  "environments": [],
  "loadDefaults": {"threads": 10, "rampUpSeconds": 0, "loops": 1, "requestTimeoutMs": 5000, "dryRun": false},
  "loadGroups": [{"id": "lg-1", "name": "Load", "defaults": {}, "planIds": ["plan-1"]}],
  "loadPlans": [{"id": "plan-1", "name": "Users Load", "requestId": "req-1", "environmentId": ""}]
}`
}

func TestOpenInvalidWorkspaceDoesNotReplaceSession(t *testing.T) {
	t.Run("valid workspace is accepted", func(t *testing.T) {
		dir := t.TempDir()
		path := writeTestFile(t, dir, "valid.json", validV3JSON())
		opened, err := Open(path)
		if err != nil {
			t.Fatalf("Open(valid) error = %v", err)
		}
		if opened.Workspace == nil {
			t.Fatal("Open(valid) returned no workspace")
		}
	})

	tests := []struct {
		name    string
		content string
	}{
		{
			name:    "unknown version",
			content: `{"version": 4, "id": "ws-1", "requests": []}`,
		},
		{
			name:    "corrupt json",
			content: `{"version": 3,`,
		},
		{
			name:    "trailing document",
			content: validV3JSON() + "\n" + validV3JSON(),
		},
		{
			name:    "empty file",
			content: "",
		},
		{
			name:    "non-object document",
			content: `[1, 2, 3]`,
		},
		{
			name:    "missing version with structural fields",
			content: `{"id": "ws-1", "requests": []}`,
		},
		{
			name: "structural duplicate ids",
			content: `{
  "version": 3,
  "id": "ws-1",
  "name": "Duplicate",
  "requests": [
    {"id": "req-1", "name": "A", "method": "GET", "url": "/a"},
    {"id": "req-1", "name": "B", "method": "GET", "url": "/b"}
  ],
  "requestGroups": [],
  "environments": [],
  "loadDefaults": {"threads": 10, "rampUpSeconds": 0, "loops": 1, "requestTimeoutMs": 5000, "dryRun": false},
  "loadGroups": [],
  "loadPlans": []
}`,
		},
		{
			name: "unknown v3 field",
			content: `{
  "version": 3,
  "id": "ws-1",
  "name": "Unknown",
  "requests": [],
  "requestGroups": [],
  "environments": [],
  "loadDefaults": {"threads": 10, "rampUpSeconds": 0, "loops": 1, "requestTimeoutMs": 5000, "dryRun": false},
  "loadGroups": [],
  "loadPlans": [],
  "scriptPlatform": true
}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeTestFile(t, dir, "bad.json", tt.content)
			before := readTestFile(t, path)

			opened, err := Open(path)
			if err == nil {
				t.Fatal("Open() error = nil, want rejection")
			}
			if opened.Workspace != nil {
				t.Error("Open() returned a workspace on failure; callers must keep the existing session")
			}
			if opened.Path != "" || opened.Format != "" {
				t.Errorf("Open() returned metadata on failure: path %q, format %q", opened.Path, opened.Format)
			}
			if after := readTestFile(t, path); string(after) != string(before) {
				t.Error("Open() modified the rejected file")
			}
		})
	}
}

func TestSaveAsCannotWriteLegacySource(t *testing.T) {
	dir := t.TempDir()
	source := writeTestFile(t, dir, "legacy.json", legacyV2Fixture())
	opened, err := Open(source)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if !opened.RequiresSaveAs {
		t.Fatal("legacy workspace must require SaveAs")
	}
	before := readTestFile(t, source)

	if err := Save(opened); err == nil {
		t.Error("Save() on a legacy source = nil, want read-only error")
	}
	if err := SaveAs(opened, source); err == nil {
		t.Error("SaveAs() to the legacy source = nil, want rejection")
	}
	if err := SaveAs(opened, filepath.Join(dir, "sub", "..", "legacy.json")); err == nil {
		t.Error("SaveAs() through a path alias = nil, want rejection")
	}
	if runtime.GOOS == "windows" {
		if err := SaveAs(opened, strings.ToUpper(source)); err == nil {
			t.Error("SaveAs() through a Windows case alias = nil, want rejection")
		}
	}
	hardlink := filepath.Join(dir, "hardlink.json")
	if err := os.Link(source, hardlink); err == nil {
		if err := SaveAs(opened, hardlink); err == nil {
			t.Error("SaveAs() to an existing file alias = nil, want rejection")
		}
	}

	if after := readTestFile(t, source); string(after) != string(before) {
		t.Fatal("legacy source changed after rejected saves")
	}

	dst := filepath.Join(dir, "migrated.json")
	if err := SaveAs(opened, dst); err != nil {
		t.Fatalf("SaveAs() to a new path error = %v", err)
	}
	if after := readTestFile(t, source); string(after) != string(before) {
		t.Fatal("legacy source changed after successful SaveAs")
	}
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("SaveAs() did not create the destination: %v", err)
	}
}

func TestSaveFailureKeepsPreviousFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "workspace.json")
	ws := NewWorkspace()
	opened := OpenedWorkspace{Workspace: ws, Format: FormatV3, Path: path}
	if err := Save(opened); err != nil {
		t.Fatalf("initial Save() error = %v", err)
	}
	before := readTestFile(t, path)

	ws.Name = "Changed after failed save"
	originalReplace := replaceFile
	replaceFile = func(oldPath, newPath string) error {
		return errors.New("injected replace failure")
	}
	defer func() { replaceFile = originalReplace }()

	if err := Save(opened); err == nil {
		t.Fatal("Save() with injected replace failure = nil, want error")
	}
	if after := readTestFile(t, path); string(after) != string(before) {
		t.Fatal("previous file changed after failed save")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "."+filepath.Base(path)+".tmp-") {
			t.Errorf("temporary file left behind after failed save: %s", entry.Name())
		}
	}

	newDst := filepath.Join(dir, "never-created.json")
	if err := SaveAs(opened, newDst); err == nil {
		t.Fatal("SaveAs() with injected replace failure = nil, want error")
	}
	if _, err := os.Stat(newDst); !os.IsNotExist(err) {
		t.Errorf("SaveAs() left a file after failure: %v", err)
	}
}

func TestOpenV3KeepsIdentityAndCollections(t *testing.T) {
	dir := t.TempDir()
	path := writeTestFile(t, dir, "v3.json", validV3JSON())

	opened, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if opened.Format != FormatV3 {
		t.Errorf("Format = %q, want %q", opened.Format, FormatV3)
	}
	if opened.RequiresSaveAs {
		t.Error("v3 workspace must not require SaveAs")
	}
	if opened.Workspace.ID != "ws-1" {
		t.Errorf("workspace ID = %q, want ws-1", opened.Workspace.ID)
	}
	if opened.Workspace.Version != Version {
		t.Errorf("version = %d, want %d", opened.Workspace.Version, Version)
	}

	opened.Workspace.Name = "Renamed"
	if err := Save(opened); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("Open() after Save() error = %v", err)
	}
	if reopened.Workspace.ID != "ws-1" {
		t.Errorf("workspace ID after reopen = %q, want ws-1", reopened.Workspace.ID)
	}
	if reopened.Workspace.Name != "Renamed" {
		t.Errorf("workspace name after reopen = %q, want Renamed", reopened.Workspace.Name)
	}
}
