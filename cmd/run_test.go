package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"gmeter/internal/reporter"
)

func TestDryRunWithValidConfig(t *testing.T) {
	// Create a temp config file
	content := `{
		"request": {
			"url": "http://example.com/api",
			"method": "POST",
			"headers": {"Content-Type": "application/json"},
			"body": "{}"
		},
		"users": [
			{"headers": {"token": "user-token-1"}}
		]
	}`

	tmpfile, err := os.CreateTemp("", "config-*.json")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpfile.Name())

	if _, err := tmpfile.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := tmpfile.Close(); err != nil {
		t.Fatal(err)
	}

	// Set up flags for dry-run
	configFile = tmpfile.Name()
	dryRun = true

	// Run dry-run
	err = runPressureTest(nil, nil)
	if err != nil {
		t.Errorf("dry-run should not fail: %v", err)
	}
}

func TestDryRunWithInvalidJSON(t *testing.T) {
	tmpfile, err := os.CreateTemp("", "config-*.json")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpfile.Name())

	if _, err := tmpfile.Write([]byte("invalid json")); err != nil {
		t.Fatal(err)
	}
	if err := tmpfile.Close(); err != nil {
		t.Fatal(err)
	}

	configFile = tmpfile.Name()
	dryRun = true

	err = runPressureTest(nil, nil)
	if err == nil {
		t.Error("dry-run with invalid JSON should fail")
	}
}

func TestValidateThreadCount(t *testing.T) {
	content := `{
		"request": {
			"url": "http://example.com/api",
			"method": "GET"
		},
		"users": [{"headers": {"token": "user1"}}]
	}`

	tmpfile, err := os.CreateTemp("", "config-*.json")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpfile.Name())

	if _, err := tmpfile.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := tmpfile.Close(); err != nil {
		t.Fatal(err)
	}

	configFile = tmpfile.Name()
	threads = -1 // Invalid
	dryRun = false

	err = runPressureTest(nil, nil)
	if err == nil {
		t.Error("negative threads should fail")
	}
	if err != nil && err.Error() != "threads must be > 0" {
		t.Errorf("wrong error message: %v", err)
	}
}

func TestValidateUserCount(t *testing.T) {
	content := `{
		"request": {
			"url": "http://example.com/api",
			"method": "GET"
		},
		"users": [{"headers": {"token": "user1"}}]
	}`

	tmpfile, err := os.CreateTemp("", "config-*.json")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpfile.Name())

	if _, err := tmpfile.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := tmpfile.Close(); err != nil {
		t.Fatal(err)
	}

	configFile = tmpfile.Name()
	threads = 10 // More than users
	dryRun = false

	err = runPressureTest(nil, nil)
	if err == nil {
		t.Error("insufficient users should fail")
	}
}

func TestRunWritesReportToFileAndStdout(t *testing.T) {
	var failing atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failing.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	configPath := filepath.Join(t.TempDir(), "req.json")
	content := fmt.Sprintf(`{
		"request": {"url": %q, "method": "GET"},
		"users": [{"headers": {"token": "a"}}, {"headers": {"token": "b"}}]
	}`, server.URL)
	if err := os.WriteFile(configPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	saved := []any{threads, rampUp, loop, configFile, outputFile, requestTimeout, maxDuration, dryRun}
	t.Cleanup(func() {
		threads = saved[0].(int)
		rampUp = saved[1].(int)
		loop = saved[2].(int)
		configFile = saved[3].(string)
		outputFile = saved[4].(string)
		requestTimeout = saved[5].(int)
		maxDuration = saved[6].(int)
		dryRun = saved[7].(bool)
	})

	configFile = configPath
	threads = 2
	loop = 2
	rampUp = 0
	requestTimeout = 5000
	maxDuration = 0
	dryRun = false

	outputPath := filepath.Join(t.TempDir(), "report.json")
	outputFile = outputPath
	if err := runPressureTest(nil, nil); err != nil {
		t.Fatalf("run: %v", err)
	}

	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var report reporter.Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if report.Summary.TotalRequests != 4 || report.Summary.SuccessCount != 4 || report.Summary.FailCount != 0 {
		t.Errorf("summary = %+v", report.Summary)
	}
	if report.Summary.TotalThreads != 2 || report.Summary.TotalLoops != 4 {
		t.Errorf("threads = %d, loops = %d", report.Summary.TotalThreads, report.Summary.TotalLoops)
	}
	if len(report.Threads) != 2 {
		t.Errorf("thread records = %d, want 2", len(report.Threads))
	}

	failing.Store(true)
	outputFile = ""
	stdout := captureStdout(t, func() {
		if err := runPressureTest(nil, nil); err != nil {
			t.Fatalf("run: %v", err)
		}
	})
	var printed reporter.Report
	if err := json.Unmarshal([]byte(stdout), &printed); err != nil {
		t.Fatalf("decode stdout report: %v\n%s", err, stdout)
	}
	if printed.Summary.TotalRequests != 4 || printed.Summary.FailCount != 4 {
		t.Errorf("stdout summary = %+v", printed.Summary)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdout
	os.Stdout = writer
	defer func() { os.Stdout = original }()
	fn()
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	return string(data)
}
