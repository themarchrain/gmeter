package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	workspace := normalizeOrFail(t, `{
		"version": 2,
		"name": "Round Trip",
		"defaultExecution": {"threads": 8, "rampUpSeconds": 1, "loops": 2, "requestTimeoutMs": 3000, "dryRun": false},
		"groups": [{
			"id": "g1",
			"name": "API",
			"execution": {"threads": 4},
			"items": [{
				"id": "i1",
				"name": "Create Order",
				"execution": {"loops": 5, "dryRun": true},
				"request": {
					"method": "POST",
					"url": "https://example.com/order",
					"headers": {"Content-Type": "application/json"},
					"body": "{}"
				},
				"users": [{"headers": {"token": "one"}}, {"headers": {"token": "two"}}]
			}],
			"groups": [{
				"id": "g2",
				"name": "Nested",
				"items": [{"id": "i2", "name": "Health", "request": {"method": "GET", "url": "https://example.com/health"}}]
			}]
		}]
	}`)

	path := filepath.Join(t.TempDir(), "workspace.json")
	if err := Save(path, workspace); err != nil {
		t.Fatalf("save: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var head map[string]any
	if err := json.Unmarshal(data, &head); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if head["version"] != float64(Version) {
		t.Errorf("saved version = %v, want %d", head["version"], Version)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !reflect.DeepEqual(loaded, workspace) {
		t.Errorf("round trip mismatch:\n got %+v\nwant %+v", loaded, workspace)
	}
}

func TestLoadLegacyConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "req.json")
	data := `{
		"request": {"url": "https://example.com/api", "method": "POST", "headers": {"X": "1"}, "body": "{}"},
		"users": [{"headers": {"token": "user-token"}}]
	}`
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}

	workspace, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if workspace.Version != Version || len(workspace.Groups) != 1 || len(workspace.Groups[0].Items) != 1 {
		t.Fatalf("workspace = %+v", workspace)
	}
	item := workspace.Groups[0].Items[0]
	if item.Request.URL != "https://example.com/api" || item.Request.Method != "POST" {
		t.Errorf("request = %+v", item.Request)
	}
	if len(item.Users) != 1 || item.Users[0].Headers["token"] != "user-token" {
		t.Errorf("users = %+v", item.Users)
	}
}

func TestLoadIgnoresUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workspace.json")
	data := `{
		"version": 2,
		"name": "Extra",
		"theme": "dark",
		"groups": [{"id": "g1", "name": "G", "items": [], "collapsed": true}]
	}`
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}

	workspace, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if workspace.Name != "Extra" || len(workspace.Groups) != 1 || workspace.Groups[0].Name != "G" {
		t.Errorf("workspace = %+v", workspace)
	}
}

func TestLoadErrors(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Error("expected missing file to fail")
	}

	path := filepath.Join(t.TempDir(), "broken.json")
	if err := os.WriteFile(path, []byte("{"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Error("expected invalid JSON to fail")
	}
}
