package workbench

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeLoadSender struct {
	mu     sync.Mutex
	counts map[string]int
	calls  int
	perURL map[string]func(index int, request ResolvedRequest) DebugResponse
}

func (s *fakeLoadSender) Send(ctx context.Context, request ResolvedRequest) DebugResponse {
	s.mu.Lock()
	if s.counts == nil {
		s.counts = make(map[string]int)
	}
	index := s.counts[request.URL]
	s.counts[request.URL] = index + 1
	s.calls++
	handler := s.perURL[request.URL]
	s.mu.Unlock()

	if handler != nil {
		return handler(index, request)
	}
	return DebugResponse{StatusCode: 200, Duration: time.Millisecond}
}

func (s *fakeLoadSender) CallCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func (s *fakeLoadSender) CountFor(url string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.counts[url]
}

func loadTestPlan(id, url string, threads, loops int) SnapshotPlan {
	return SnapshotPlan{
		PlanID:    id,
		PlanName:  id,
		RequestID: "req-" + id,
		Method:    "GET",
		URL:       url,
		Profile:   ExecutionProfile{Threads: threads, Loops: loops, RequestTimeoutMs: 1000},
	}
}

func TestLoadStatsCountFailuresBeyondDetailLimit(t *testing.T) {
	sender := &fakeLoadSender{perURL: map[string]func(int, ResolvedRequest) DebugResponse{
		"https://api.example.test/items": func(index int, request ResolvedRequest) DebugResponse {
			return DebugResponse{StatusCode: 200, Body: []byte(`{"code":"NO"}`), Duration: time.Millisecond}
		},
	}}
	snapshot := RunSnapshot{
		WorkspaceID: "ws",
		Plans: []SnapshotPlan{{
			PlanID:    "plan-1",
			PlanName:  "Plan",
			RequestID: "req-1",
			Method:    "GET",
			URL:       "https://api.example.test/items",
			Profile:   ExecutionProfile{Threads: 10, Loops: 60, RequestTimeoutMs: 1000},
			Condition: &BusinessCondition{Field: "code", Value: "OK"},
			Details:   DetailPolicy{RecordAllFailures: true},
		}},
	}

	result, err := RunLoad(context.Background(), snapshot, LoadDeps{Sender: sender})
	if err != nil {
		t.Fatalf("RunLoad() error = %v", err)
	}
	if got := result.Summary.TotalRequests; got != 600 {
		t.Errorf("TotalRequests = %d, want 600", got)
	}
	if got := result.Summary.FailureCount; got != 600 {
		t.Errorf("FailureCount = %d, want 600", got)
	}
	if got := result.Summary.FailureCategories[CategoryBusinessFailure]; got != 600 {
		t.Errorf("business failure count = %d, want 600", got)
	}
	if got := result.Summary.FailureReasons[ReasonValueMismatch]; got != 600 {
		t.Errorf("value mismatch count = %d, want 600", got)
	}
	if got := result.DetailSummary.Recorded; got != 500 {
		t.Errorf("recorded details = %d, want 500", got)
	}
	if got := result.DetailSummary.NotRecorded; got != 100 {
		t.Errorf("unrecorded failures = %d, want 100", got)
	}
	if got := len(result.Details); got != 500 {
		t.Errorf("detail count = %d, want 500", got)
	}
	if len(result.Plans) != 1 {
		t.Fatalf("plan result count = %d, want 1", len(result.Plans))
	}
	if got := result.Plans[0].DetailSummary.Recorded; got != 500 {
		t.Errorf("plan recorded details = %d, want 500", got)
	}

	limited := snapshot
	limitedResult, err := RunLoad(context.Background(), limited, LoadDeps{Sender: sender, DetailByteLimit: 1})
	if err != nil {
		t.Fatalf("RunLoad() with byte limit error = %v", err)
	}
	if got := limitedResult.Summary.FailureCount; got != 600 {
		t.Errorf("limited FailureCount = %d, want 600", got)
	}
	if got := limitedResult.DetailSummary.Recorded; got != 0 {
		t.Errorf("limited recorded details = %d, want 0", got)
	}
	if got := limitedResult.DetailSummary.NotRecorded; got != 600 {
		t.Errorf("limited unrecorded failures = %d, want 600", got)
	}
	if got := len(limitedResult.Details); got != 0 {
		t.Errorf("limited detail count = %d, want 0", got)
	}
}

func TestLiveSummaryRefreshLimit(t *testing.T) {
	fakeNow := time.Unix(1_700_000_000, 0)
	var (
		updates []LoadUpdate
		times   []time.Time
	)
	sender := &fakeLoadSender{perURL: map[string]func(int, ResolvedRequest) DebugResponse{
		"https://api.example.test/live": func(index int, request ResolvedRequest) DebugResponse {
			fakeNow = fakeNow.Add(10 * time.Millisecond)
			return DebugResponse{StatusCode: 200, Duration: time.Millisecond}
		},
	}}
	snapshot := RunSnapshot{WorkspaceID: "ws", Plans: []SnapshotPlan{loadTestPlan("live", "https://api.example.test/live", 1, 100)}}

	result, err := RunLoad(context.Background(), snapshot, LoadDeps{
		Sender:          sender,
		Now:             func() time.Time { return fakeNow },
		RefreshInterval: 250 * time.Millisecond,
		OnUpdate: func(update LoadUpdate) {
			updates = append(updates, update)
			times = append(times, fakeNow)
		},
	})
	if err != nil {
		t.Fatalf("RunLoad() error = %v", err)
	}
	if got := result.Summary.TotalRequests; got != 100 {
		t.Errorf("TotalRequests = %d, want 100", got)
	}

	finalCount := 0
	var regularTimes []time.Time
	for i, update := range updates {
		if update.Final {
			finalCount++
			if update.Summary.TotalRequests != 100 {
				t.Errorf("final summary total = %d, want 100", update.Summary.TotalRequests)
			}
			continue
		}
		if update.Summary.TotalRequests >= 100 {
			t.Errorf("regular update already terminal: %+v", update.Summary)
		}
		regularTimes = append(regularTimes, times[i])
	}
	if finalCount != 1 {
		t.Errorf("final update count = %d, want exactly 1", finalCount)
	}
	if len(regularTimes) > 5 {
		t.Errorf("regular updates = %d, want at most 5 for one second at 4 Hz", len(regularTimes))
	}
	for i := 1; i < len(regularTimes); i++ {
		if gap := regularTimes[i].Sub(regularTimes[i-1]); gap < 250*time.Millisecond {
			t.Errorf("regular update gap = %v, want at least 250ms", gap)
		}
	}
}

func TestCanceledGroupKeepsPartialItem(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	sender := &fakeLoadSender{perURL: map[string]func(int, ResolvedRequest) DebugResponse{
		"https://a.test": func(index int, request ResolvedRequest) DebugResponse {
			if index == 0 {
				return DebugResponse{StatusCode: 200, Duration: time.Millisecond}
			}
			return DebugResponse{StatusCode: 200, Duration: 1000 * time.Millisecond}
		},
		"https://b.test": func(index int, request ResolvedRequest) DebugResponse {
			if index == 0 {
				return DebugResponse{StatusCode: 200, Duration: 500 * time.Millisecond}
			}
			cancel()
			return DebugResponse{Duration: 2 * time.Millisecond, Error: "request canceled"}
		},
	}}
	snapshot := RunSnapshot{WorkspaceID: "ws", Plans: []SnapshotPlan{
		loadTestPlan("plan-a", "https://a.test", 1, 2),
		loadTestPlan("plan-b", "https://b.test", 1, 5),
		loadTestPlan("plan-c", "https://c.test", 1, 3),
	}}

	result, err := RunLoad(ctx, snapshot, LoadDeps{Sender: sender})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("RunLoad() error = %v, want context.Canceled", err)
	}
	if result.Status != RunStatusCanceled {
		t.Errorf("status = %q, want canceled", result.Status)
	}
	if len(result.Plans) != 3 {
		t.Fatalf("plan results = %d, want 3", len(result.Plans))
	}
	a, b, c := result.Plans[0], result.Plans[1], result.Plans[2]
	if a.Status != PlanStatusCompleted || a.Summary.TotalRequests != 2 || a.Summary.SuccessCount != 2 {
		t.Errorf("plan A = %+v, want completed with 2 successes", a)
	}
	if b.Status != PlanStatusCanceled || b.Summary.TotalRequests != 2 || b.Summary.SuccessCount != 1 || b.Summary.FailureCount != 1 {
		t.Errorf("plan B = %+v, want canceled with its partial results", b)
	}
	if c.Status != PlanStatusNotRun || c.Summary.TotalRequests != 0 || len(c.Details) != 0 {
		t.Errorf("plan C = %+v, want not run and uncounted", c)
	}
	if got := sender.CountFor("https://c.test"); got != 0 {
		t.Errorf("plan C received %d requests, want 0", got)
	}
	if got := result.Summary.TotalRequests; got != 4 {
		t.Errorf("group TotalRequests = %d, want 4", got)
	}
	if got := result.Summary.SuccessCount; got != 3 {
		t.Errorf("group SuccessCount = %d, want 3", got)
	}
	if got := result.Summary.FailureCount; got != 1 {
		t.Errorf("group FailureCount = %d, want 1", got)
	}
	if got := result.Summary.P50Ms; got != 2 {
		t.Errorf("group P50 = %d, want 2 from merged samples", got)
	}
	if got := result.Summary.P90Ms; got != 500 {
		t.Errorf("group P90 = %d, want 500 from merged samples", got)
	}
	if got := result.Summary.FailureCategories[CategoryTransportFailure]; got != 1 {
		t.Errorf("transport failures = %d, want 1", got)
	}
	if len(result.Details) != 1 || result.Details[0].PlanID != "plan-b" {
		t.Errorf("group details = %+v, want plan B's canceled attempt", result.Details)
	}
	if len(b.Details) != 1 || len(c.Details) != 0 {
		t.Errorf("per-plan details = %d/%d, want 1/0", len(b.Details), len(c.Details))
	}
}

func TestDraftUsesHistoricalTarget(t *testing.T) {
	sender := &fakeLoadSender{perURL: map[string]func(int, ResolvedRequest) DebugResponse{
		"https://api.example.test/items/42?tag=historical": func(index int, request ResolvedRequest) DebugResponse {
			return DebugResponse{
				StatusCode: 500,
				Headers:    []Header{{Name: "Content-Type", Value: "application/json"}},
				Body:       []byte(`{"error":"boom"}`),
				Duration:   5 * time.Millisecond,
			}
		},
	}}
	plan := loadTestPlan("plan-1", "https://api.example.test/items/42?tag=historical", 1, 1)
	plan.Method = "POST"
	plan.Headers = []Header{
		{Name: "Authorization", Value: "Bearer historical-secret", Protected: true},
		{Name: "X-Trace", Value: "trace-1"},
	}
	plan.Body = `{"old":true}`
	snapshot := RunSnapshot{WorkspaceID: "ws", Plans: []SnapshotPlan{plan}}

	result, err := RunLoad(context.Background(), snapshot, LoadDeps{Sender: sender})
	if err != nil {
		t.Fatalf("RunLoad() error = %v", err)
	}
	if len(result.Details) != 1 {
		t.Fatalf("detail count = %d, want 1", len(result.Details))
	}
	callsBefore := sender.CallCount()

	shared := Request{
		ID:     "shared-request",
		URL:    "https://api.example.test/items/42?tag=current",
		Method: "PUT",
		Body:   `{"new":true}`,
	}
	draft, err := DraftFromFailure(result.Details[0])
	if err != nil {
		t.Fatalf("DraftFromFailure() error = %v", err)
	}
	if draft.URL != plan.URL || draft.Method != "POST" || draft.Body != `{"old":true}` {
		t.Errorf("draft = %+v, want the historical target and body", draft)
	}
	if draft.URL == shared.URL || draft.ID == shared.ID {
		t.Error("draft reused the current shared request")
	}
	if len(draft.Headers) != 1 || draft.Headers[0].Name != "X-Trace" || draft.Headers[0].Value != "trace-1" {
		t.Errorf("draft headers = %+v, want only the non-sensitive header", draft.Headers)
	}
	if !containsString(draft.MissingFields, "request.header.Authorization") {
		t.Errorf("missing fields = %v, want the redacted credential header", draft.MissingFields)
	}
	if got := sender.CallCount(); got != callsBefore {
		t.Errorf("draft creation sent %d requests, want 0", got-callsBefore)
	}

	truncated := result.Details[0]
	truncated.RequestBodyTruncated = true
	truncatedDraft, err := DraftFromFailure(truncated)
	if err != nil {
		t.Fatalf("DraftFromFailure(truncated) error = %v", err)
	}
	if truncatedDraft.Body != "" {
		t.Errorf("truncated draft body = %q, want empty", truncatedDraft.Body)
	}
	if !containsString(truncatedDraft.MissingFields, "request.body") {
		t.Errorf("missing fields = %v, want a truncated body marker", truncatedDraft.MissingFields)
	}

	if _, err := DraftFromFailure(FailureDetail{}); !errors.Is(err, ErrIncompleteDraft) {
		t.Fatalf("DraftFromFailure(empty) error = %v, want ErrIncompleteDraft", err)
	}
}

func TestFailureDetailTruncatesLargeBodies(t *testing.T) {
	big := make([]byte, DefaultDetailBodyLimit+1024)
	for i := range big {
		big[i] = 'a'
	}
	sender := &fakeLoadSender{perURL: map[string]func(int, ResolvedRequest) DebugResponse{
		"https://api.example.test/big": func(index int, request ResolvedRequest) DebugResponse {
			return DebugResponse{StatusCode: 500, Body: big, Duration: time.Millisecond}
		},
	}}
	plan := loadTestPlan("plan-1", "https://api.example.test/big", 1, 1)
	plan.Body = string(big)
	snapshot := RunSnapshot{WorkspaceID: "ws", Plans: []SnapshotPlan{plan}}

	result, err := RunLoad(context.Background(), snapshot, LoadDeps{Sender: sender})
	if err != nil {
		t.Fatalf("RunLoad() error = %v", err)
	}
	if len(result.Details) != 1 {
		t.Fatalf("detail count = %d, want 1", len(result.Details))
	}
	detail := result.Details[0]
	if int64(len(detail.RequestBody)) != DefaultDetailBodyLimit || !detail.RequestBodyTruncated {
		t.Errorf("request body = %d bytes truncated=%v, want %d truncated", len(detail.RequestBody), detail.RequestBodyTruncated, DefaultDetailBodyLimit)
	}
	if int64(len(detail.ResponseBody)) != DefaultDetailBodyLimit || !detail.ResponseBodyTruncated {
		t.Errorf("response body = %d bytes truncated=%v, want %d truncated", len(detail.ResponseBody), detail.ResponseBodyTruncated, DefaultDetailBodyLimit)
	}
}

func TestDryRunPlanSendsNothing(t *testing.T) {
	sender := &fakeLoadSender{}
	snapshot := RunSnapshot{WorkspaceID: "ws", Plans: []SnapshotPlan{{
		PlanID:    "plan-dry",
		PlanName:  "Dry",
		RequestID: "req-dry",
		Method:    "GET",
		URL:       "https://api.example.test/dry",
		Profile:   ExecutionProfile{Threads: 2, Loops: 2, RequestTimeoutMs: 1000, DryRun: true},
	}}}

	result, err := RunLoad(context.Background(), snapshot, LoadDeps{Sender: sender})
	if err != nil {
		t.Fatalf("RunLoad() error = %v", err)
	}
	if got := sender.CallCount(); got != 0 {
		t.Errorf("dry-run sent %d requests, want 0", got)
	}
	if result.Summary.TotalRequests != 0 {
		t.Errorf("dry-run total requests = %d, want 0", result.Summary.TotalRequests)
	}
	if result.Plans[0].Status != PlanStatusValidated {
		t.Errorf("dry-run plan status = %q, want validated", result.Plans[0].Status)
	}
}

func TestDefaultFailureSamplesCoverCategories(t *testing.T) {
	sender := &fakeLoadSender{perURL: map[string]func(int, ResolvedRequest) DebugResponse{
		"https://api.example.test/mixed": func(index int, request ResolvedRequest) DebugResponse {
			switch {
			case index < 10:
				return DebugResponse{StatusCode: 500, Duration: time.Millisecond}
			case index < 20:
				return DebugResponse{Error: "connection failed", Duration: time.Millisecond}
			default:
				return DebugResponse{StatusCode: 500, Duration: time.Millisecond}
			}
		},
	}}
	snapshot := RunSnapshot{WorkspaceID: "ws", Plans: []SnapshotPlan{loadTestPlan("mixed", "https://api.example.test/mixed", 1, 30)}}

	result, err := RunLoad(context.Background(), snapshot, LoadDeps{Sender: sender})
	if err != nil {
		t.Fatalf("RunLoad() error = %v", err)
	}
	if got := len(result.Details); got != DefaultSampleLimit {
		t.Fatalf("detail count = %d, want %d", got, DefaultSampleLimit)
	}
	if result.DetailSummary.Recorded != DefaultSampleLimit || result.DetailSummary.NotRecorded != 10 {
		t.Errorf("detail summary = %+v, want 20 recorded and 10 unrecorded", result.DetailSummary)
	}
	if result.Summary.FailureCategories[CategoryHTTPFailure] == 0 {
		t.Error("http failures missing from category counts")
	}
	if result.Summary.FailureCategories[CategoryTransportFailure] == 0 {
		t.Error("transport failures missing from category counts")
	}
	seenCategories := map[AttemptCategory]bool{}
	for _, detail := range result.Details {
		seenCategories[detail.Category] = true
	}
	if !seenCategories[CategoryHTTPFailure] || !seenCategories[CategoryTransportFailure] {
		t.Errorf("sample categories = %v, want both http and transport coverage", seenCategories)
	}
}

func TestLoadMergesUserHeadersCaseInsensitively(t *testing.T) {
	var captured []Header
	sender := &fakeLoadSender{perURL: map[string]func(int, ResolvedRequest) DebugResponse{
		"https://api.example.test/headers": func(index int, request ResolvedRequest) DebugResponse {
			captured = append([]Header(nil), request.Headers...)
			return DebugResponse{StatusCode: 200, Duration: time.Millisecond}
		},
	}}
	plan := loadTestPlan("headers", "https://api.example.test/headers", 1, 1)
	plan.Headers = []Header{
		{Name: "X-Token", Value: "base"},
		{Name: "Accept", Value: "application/json"},
	}
	plan.Users = []SnapshotUser{{Headers: []Header{{Name: "x-token", Value: "user"}}}}
	snapshot := RunSnapshot{WorkspaceID: "ws", Plans: []SnapshotPlan{plan}}

	if _, err := RunLoad(context.Background(), snapshot, LoadDeps{Sender: sender}); err != nil {
		t.Fatalf("RunLoad() error = %v", err)
	}
	tokenCount := 0
	for _, header := range captured {
		if strings.EqualFold(header.Name, "X-Token") {
			tokenCount++
			if header.Value != "user" {
				t.Errorf("X-Token value = %q, want the user override", header.Value)
			}
		}
	}
	if tokenCount != 1 {
		t.Errorf("X-Token header count = %d, want 1 after case-insensitive replacement", tokenCount)
	}
	acceptFound := false
	for _, header := range captured {
		if header.Name == "Accept" && header.Value == "application/json" {
			acceptFound = true
		}
	}
	if !acceptFound {
		t.Errorf("captured headers = %+v, want Accept preserved", captured)
	}
}
