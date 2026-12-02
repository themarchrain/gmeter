package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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

func TestRunRecordsInvalidURLAsFailure(t *testing.T) {
	configPath := writeConfigFile(t, `{"request":{"url":"http://[::1","method":"GET"}}`)
	outputPath := filepath.Join(t.TempDir(), "report.json")
	useRunFlags(t, 1, 0, 1, configPath, outputPath, 1000, 0, false)

	if err := runPressureTest(nil, nil); err != nil {
		t.Fatalf("invalid URL should be reported as a failed request, got error: %v", err)
	}

	report := readReport(t, outputPath)
	if report.Summary.TotalRequests != 1 || report.Summary.SuccessCount != 0 || report.Summary.FailCount != 1 {
		t.Errorf("summary = %+v, want 1 failed request", report.Summary)
	}
	if len(report.Threads) != 1 {
		t.Fatalf("threads = %d, want 1", len(report.Threads))
	}
	if len(report.Threads[0].LoopResults) != 1 || len(report.Threads[0].LoopResults[0].Requests) != 1 {
		t.Fatalf("unexpected thread structure: %+v", report.Threads[0])
	}
	request := report.Threads[0].LoopResults[0].Requests[0]
	if request.Success {
		t.Error("invalid URL request should be marked as failed")
	}
	if request.Error == "" {
		t.Error("failed request should carry an error message")
	}
}

func TestRunZeroLoopsWritesEmptyReport(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	configPath := writeConfigFile(t, fmt.Sprintf(`{"request":{"url":%q,"method":"GET"}}`, server.URL))
	outputPath := filepath.Join(t.TempDir(), "report.json")
	useRunFlags(t, 1, 0, 0, configPath, outputPath, 5000, 0, false)

	if err := runPressureTest(nil, nil); err != nil {
		t.Fatalf("zero loops should write an empty report, got error: %v", err)
	}
	if got := hits.Load(); got != 0 {
		t.Errorf("server hits = %d, want 0", got)
	}
	report := readReport(t, outputPath)
	if report.Summary.TotalRequests != 0 || report.Summary.SuccessCount != 0 || report.Summary.FailCount != 0 {
		t.Errorf("summary = %+v, want zero requests", report.Summary)
	}
}

func TestRunZeroRequestTimeoutGetsResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	configPath := writeConfigFile(t, fmt.Sprintf(`{"request":{"url":%q,"method":"GET"}}`, server.URL))
	outputPath := filepath.Join(t.TempDir(), "report.json")
	useRunFlags(t, 1, 0, 1, configPath, outputPath, 0, 0, false)

	if err := runPressureTest(nil, nil); err != nil {
		t.Fatalf("zero request timeout should mean no timeout, got error: %v", err)
	}
	report := readReport(t, outputPath)
	if report.Summary.TotalRequests != 1 || report.Summary.SuccessCount != 1 || report.Summary.FailCount != 0 {
		t.Errorf("summary = %+v, want 1 successful request", report.Summary)
	}
}

func TestRunDryRunDoesNotSendRequests(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	configPath := writeConfigFile(t, fmt.Sprintf(`{"request":{"url":%q,"method":"GET"}}`, server.URL))
	outputPath := filepath.Join(t.TempDir(), "report.json")
	useRunFlags(t, 1, 0, 1, configPath, outputPath, 1000, 0, true)

	stdout := captureStdout(t, func() {
		if err := runPressureTest(nil, nil); err != nil {
			t.Fatalf("dry-run failed: %v", err)
		}
	})

	if got := hits.Load(); got != 0 {
		t.Errorf("dry-run sent %d requests, want 0", got)
	}
	if !strings.Contains(stdout, "Config is valid:") || !strings.Contains(stdout, server.URL) {
		t.Errorf("dry-run output = %q, want validation summary", stdout)
	}
	if _, err := os.Stat(outputPath); !os.IsNotExist(err) {
		t.Errorf("dry-run should not write a report, stat error = %v", err)
	}
}

func TestRunDryRunSkipsStrictValidation(t *testing.T) {
	configPath := writeConfigFile(t, `{"request":{"url":"http://[::1","method":"GET"}}`)
	useRunFlags(t, 1, 0, 0, configPath, "", 0, 0, true)

	if err := runPressureTest(nil, nil); err != nil {
		t.Fatalf("dry-run should not apply GUI strict validation: %v", err)
	}
}

func TestRunMaxDurationStopsLaunchingNewThreads(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	configPath := writeConfigFile(t, fmt.Sprintf(`{"request":{"url":%q,"method":"GET"}}`, server.URL))
	outputPath := filepath.Join(t.TempDir(), "report.json")
	useRunFlags(t, 2, 4, 1, configPath, outputPath, 5000, 1, false)

	if err := runPressureTest(nil, nil); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	report := readReport(t, outputPath)
	if report.Summary.TotalThreads != 1 {
		t.Errorf("total threads = %d, want 1 launched thread", report.Summary.TotalThreads)
	}
	if report.Summary.TotalRequests != 1 || report.Summary.SuccessCount != 1 {
		t.Errorf("summary = %+v, want the in-flight request to complete", report.Summary)
	}
}

func writeConfigFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "req.json")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func useRunFlags(t *testing.T, threadCount, rampUpSeconds, loops int, cfg, output string, timeoutMs, maxDurationSeconds int, dry bool) {
	t.Helper()
	previous := []any{threads, rampUp, loop, configFile, outputFile, requestTimeout, maxDuration, dryRun}
	t.Cleanup(func() {
		threads = previous[0].(int)
		rampUp = previous[1].(int)
		loop = previous[2].(int)
		configFile = previous[3].(string)
		outputFile = previous[4].(string)
		requestTimeout = previous[5].(int)
		maxDuration = previous[6].(int)
		dryRun = previous[7].(bool)
	})
	threads = threadCount
	rampUp = rampUpSeconds
	loop = loops
	configFile = cfg
	outputFile = output
	requestTimeout = timeoutMs
	maxDuration = maxDurationSeconds
	dryRun = dry
}

func readReport(t *testing.T, path string) reporter.Report {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var report reporter.Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	return report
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
