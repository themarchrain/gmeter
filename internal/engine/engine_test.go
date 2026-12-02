package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestValidateRejectsInvalidOptions(t *testing.T) {
	plan := TestPlan{
		Request: RequestSpec{
			Method: "GET",
			URL:    "http://example.com",
		},
	}

	err := Validate(plan, RunOptions{Threads: 0, Loops: 1, RequestTimeout: time.Second})
	if err == nil {
		t.Fatal("expected invalid threads to fail")
	}
}

func TestRunnerRunsRequestsAndGeneratesReport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-User"); got == "" {
			t.Errorf("expected merged user header")
		}
		w.Header().Set("X-Test", "ok")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	}))
	defer server.Close()

	plan := TestPlan{
		Request: RequestSpec{
			Method:  "GET",
			URL:     server.URL,
			Headers: map[string]string{"Accept": "text/plain"},
		},
		Users: []UserSpec{
			{Headers: map[string]string{"X-User": "one"}},
			{Headers: map[string]string{"X-User": "two"}},
		},
	}
	opts := RunOptions{Threads: 2, Loops: 2, RequestTimeout: time.Second}

	result, err := NewRunner().Run(context.Background(), plan, opts, nil)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	if result.Report.Summary.TotalThreads != 2 {
		t.Errorf("expected 2 threads, got %d", result.Report.Summary.TotalThreads)
	}
	if result.Report.Summary.TotalRequests != 4 {
		t.Errorf("expected 4 requests, got %d", result.Report.Summary.TotalRequests)
	}
	if result.Report.Summary.SuccessCount != 4 {
		t.Errorf("expected 4 successes, got %d", result.Report.Summary.SuccessCount)
	}
}

func TestValidateRejectsInsufficientUsers(t *testing.T) {
	plan := TestPlan{
		Request: RequestSpec{Method: "GET", URL: "http://example.com"},
		Users:   []UserSpec{{Headers: map[string]string{"X-User": "one"}}},
	}
	opts := RunOptions{Threads: 2, Loops: 1, RequestTimeout: time.Second}

	err := Validate(plan, opts)
	if err == nil {
		t.Fatal("expected insufficient users to fail")
	}
	if got, want := err.Error(), "insufficient user configs: 1 users for 2 threads"; got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestRunnerEmitsRequestFinishedEvents(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	sink := &recordingSink{}
	plan := TestPlan{Request: RequestSpec{Method: "GET", URL: server.URL}}
	opts := RunOptions{Threads: 1, Loops: 1, RequestTimeout: time.Second}

	_, err := NewRunner().Run(context.Background(), plan, opts, sink)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	if !sink.hasEvent(EventRequestFinished) {
		t.Fatalf("expected %s event, got %#v", EventRequestFinished, sink.events)
	}
	if !sink.hasEvent(EventRunCompleted) {
		t.Fatalf("expected %s event, got %#v", EventRunCompleted, sink.events)
	}
}

func TestRunnerHonorsContextCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	plan := TestPlan{Request: RequestSpec{Method: "GET", URL: server.URL}}
	opts := RunOptions{Threads: 1, Loops: 1, RequestTimeout: time.Second}

	_, err := NewRunner().Run(ctx, plan, opts, nil)
	if err == nil {
		t.Fatal("expected canceled context to fail")
	}
}

func TestRunnerMaxDurationStopsLaunchingButKeepsInFlight(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	plan := TestPlan{Request: RequestSpec{Method: "GET", URL: server.URL}}
	opts := RunOptions{
		Threads:        2,
		Loops:          1,
		RampUp:         60 * time.Second,
		RequestTimeout: time.Second,
		MaxDuration:    200 * time.Millisecond,
	}

	result, err := NewRunner().Run(context.Background(), plan, opts, nil)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if result.Report.Summary.TotalThreads != 1 {
		t.Errorf("expected only the first thread to launch, got %d", result.Report.Summary.TotalThreads)
	}
	if result.Report.Summary.SuccessCount != 1 {
		t.Errorf("expected in-flight request to complete, got %d successes", result.Report.Summary.SuccessCount)
	}
}

func TestRunnerRecordsInvalidURLErrorWithoutStrictValidation(t *testing.T) {
	plan := TestPlan{Request: RequestSpec{Method: "GET", URL: "http://[::1"}}
	opts := RunOptions{Threads: 1, Loops: 1, RequestTimeout: time.Second}

	result, err := NewRunner().Run(context.Background(), plan, opts, nil)
	if err != nil {
		t.Fatalf("Run rejected an invalid URL instead of recording a failure: %v", err)
	}
	if result == nil {
		t.Fatal("expected a result")
	}
	if got := result.Report.Summary.TotalRequests; got != 1 {
		t.Errorf("total requests = %d, want 1", got)
	}
	if got := result.Report.Summary.SuccessCount; got != 0 {
		t.Errorf("success count = %d, want 0", got)
	}
	if got := result.Report.Summary.FailCount; got != 1 {
		t.Errorf("fail count = %d, want 1", got)
	}
	if len(result.Records) != 1 || len(result.Records[0].LoopResults) != 1 || len(result.Records[0].LoopResults[0].Requests) != 1 {
		t.Fatalf("unexpected record structure: %+v", result.Records)
	}
	record := result.Records[0].LoopResults[0].Requests[0]
	if record.Success {
		t.Error("invalid URL request should not be marked successful")
	}
	if !strings.Contains(record.Error, "failed to create request") {
		t.Errorf("record error = %q, want request creation failure", record.Error)
	}
}

func TestRunnerAllowsZeroLoops(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	plan := TestPlan{Request: RequestSpec{Method: "GET", URL: server.URL}}
	opts := RunOptions{Threads: 1, Loops: 0, RequestTimeout: time.Second}

	result, err := NewRunner().Run(context.Background(), plan, opts, nil)
	if err != nil {
		t.Fatalf("Run rejected zero loops: %v", err)
	}
	if got := result.Report.Summary.TotalRequests; got != 0 {
		t.Errorf("total requests = %d, want 0", got)
	}
	if got := hits.Load(); got != 0 {
		t.Errorf("server hits = %d, want 0", got)
	}
}

func TestRunnerAllowsZeroRequestTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	plan := TestPlan{Request: RequestSpec{Method: "GET", URL: server.URL}}
	opts := RunOptions{Threads: 1, Loops: 1, RequestTimeout: 0}

	result, err := NewRunner().Run(context.Background(), plan, opts, nil)
	if err != nil {
		t.Fatalf("Run rejected a zero request timeout: %v", err)
	}
	if got := result.Report.Summary.TotalRequests; got != 1 {
		t.Errorf("total requests = %d, want 1", got)
	}
	if got := result.Report.Summary.SuccessCount; got != 1 {
		t.Errorf("success count = %d, want 1", got)
	}
}

type recordingSink struct {
	events []RunEvent
}

func (s *recordingSink) Publish(event RunEvent) {
	s.events = append(s.events, event)
}

func (s *recordingSink) hasEvent(eventType RunEventType) bool {
	for _, event := range s.events {
		if event.Type == eventType {
			return true
		}
	}
	return false
}
