package history

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func fixedNow() time.Time {
	return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
}

func historyTestAttachment(kind string, size int, at time.Time) Attachment {
	data := make([]byte, size)
	for i := range data {
		data[i] = 'x'
	}
	return Attachment{Kind: kind, CreatedAt: at, Data: data}
}

func debugHistoryRecord(id string, createdAt time.Time) Record {
	return Record{
		Summary: Summary{
			ID:                        id,
			WorkspaceID:               "ws-1",
			Kind:                      KindDebug,
			CreatedAt:                 createdAt,
			Target:                    "https://dev.example.test/users",
			RequestID:                 "",
			Status:                    "200",
			DurationMs:                12,
			BodyState:                 BodiesAvailable,
			BodiesEnabled:             true,
			ExpectedAttachmentKinds:   []string{"debug_request", "debug_response"},
		},
		Attachments: []Attachment{
			historyTestAttachment("debug_request", 4, createdAt),
			historyTestAttachment("debug_response", 4, createdAt),
		},
	}
}

func loadHistoryRecord(id string, createdAt time.Time, attachmentCount, notRecorded int) Record {
	attachments := make([]Attachment, 0, attachmentCount)
	for i := 0; i < attachmentCount; i++ {
		attachments = append(attachments, historyTestAttachment("load_detail", 8, createdAt))
	}
	failureCount := attachmentCount + notRecorded
	return Record{
		Summary: Summary{
			ID:                      id,
			WorkspaceID:             "ws-1",
			Kind:                    KindLoad,
			CreatedAt:               createdAt,
			Target:                  "https://dev.example.test/load",
			Status:                  "completed",
			StartedAt:               createdAt,
			FinishedAt:              createdAt.Add(time.Second),
			DurationMs:              1000,
			TotalRequests:           10,
			SuccessCount:            8,
			FailureCount:            failureCount,
			SuccessRate:             0.8,
			StatusCodes:             map[int]int{200: 8, 500: failureCount},
			FailureCategories:       map[string]int{"http_failure": failureCount},
			FailureReasons:          map[string]int{"http_status": failureCount},
			DetailRecorded:          attachmentCount,
			DetailNotRecorded:       notRecorded,
			BodyState:               BodiesAvailable,
			BodiesEnabled:           true,
			ExpectedAttachmentKinds: []string{"load_detail"},
		},
		Attachments: attachments,
	}
}

func TestHistorySurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	now := fixedNow()
	store, err := OpenWithOptions(path, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("OpenWithOptions() error = %v", err)
	}
	if err := store.Append(debugHistoryRecord("debug-1", now)); err != nil {
		t.Fatalf("Append(debug) error = %v", err)
	}
	if err := store.Append(loadHistoryRecord("load-1", now.Add(time.Second), 1, 1)); err != nil {
		t.Fatalf("Append(load) error = %v", err)
	}

	reopened, err := OpenWithOptions(path, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("reopen error = %v", err)
	}
	debugList, err := reopened.List("ws-1", KindDebug)
	if err != nil {
		t.Fatalf("List(debug) error = %v", err)
	}
	if len(debugList) != 1 {
		t.Fatalf("debug summaries = %d, want 1", len(debugList))
	}
	if debugList[0].RequestID != "" {
		t.Errorf("unsaved debug request ID = %q, want empty", debugList[0].RequestID)
	}
	loadList, err := reopened.List("ws-1", KindLoad)
	if err != nil {
		t.Fatalf("List(load) error = %v", err)
	}
	if len(loadList) != 1 || loadList[0].TotalRequests != 10 || loadList[0].FailureCount != 2 {
		t.Fatalf("load summaries = %+v", loadList)
	}

	debugRecord, err := reopened.Get("ws-1", "debug-1")
	if err != nil {
		t.Fatalf("Get(debug) error = %v", err)
	}
	if len(debugRecord.Attachments) != 2 {
		t.Errorf("debug attachments = %d, want 2", len(debugRecord.Attachments))
	}
	if len(debugRecord.MissingAttachments) != 0 {
		t.Errorf("debug missing attachments = %+v, want none", debugRecord.MissingAttachments)
	}
	loadRecord, err := reopened.Get("ws-1", "load-1")
	if err != nil {
		t.Fatalf("Get(load) error = %v", err)
	}
	if len(loadRecord.Attachments) != 1 || loadRecord.Attachments[0].Kind != "load_detail" {
		t.Errorf("load attachments = %+v", loadRecord.Attachments)
	}

	if _, err := reopened.Get("ws-1", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(missing) error = %v, want ErrNotFound", err)
	}
}

func TestHistoryEvictsBodiesBeforeSummaries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	now := fixedNow()
	store, err := OpenWithOptions(path, Options{
		Now:        func() time.Time { return now },
		BodyBudget: 10,
		DebugLimit: 200,
		LoadLimit:  100,
	})
	if err != nil {
		t.Fatalf("OpenWithOptions() error = %v", err)
	}

	for i := 0; i < 3; i++ {
		record := debugHistoryRecord("debug-"+string(rune('a'+i)), now.Add(time.Duration(i)*time.Second))
		if err := store.Append(record); err != nil {
			t.Fatalf("Append() error = %v", err)
		}
	}
	summaries, err := store.List("ws-1", KindDebug)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(summaries) != 3 {
		t.Fatalf("summaries = %d, want 3; body eviction must not delete summaries", len(summaries))
	}
	var bodyBytes int64
	for _, attachment := range store.profile.Attachments {
		bodyBytes += int64(len(attachment.Data))
	}
	if bodyBytes > 10 {
		t.Errorf("retained body bytes = %d, want at most 10", bodyBytes)
	}
	oldest, err := store.Get("ws-1", "debug-a")
	if err != nil {
		t.Fatalf("Get(oldest) error = %v", err)
	}
	if len(oldest.Attachments) != 0 {
		t.Errorf("oldest attachments = %d, want evicted", len(oldest.Attachments))
	}
	if oldest.BodyState != BodiesCleared {
		t.Errorf("oldest body state = %q, want cleared", oldest.BodyState)
	}
	if len(oldest.MissingAttachments) == 0 || oldest.MissingAttachments[0].Reason != string(BodiesCleared) {
		t.Errorf("oldest missing attachments = %+v, want cleared reason", oldest.MissingAttachments)
	}
	newest, err := store.Get("ws-1", "debug-c")
	if err != nil {
		t.Fatalf("Get(newest) error = %v", err)
	}
	if len(newest.Attachments) == 0 {
		t.Error("newest attachments were evicted before older ones")
	}

	summaryPath := filepath.Join(t.TempDir(), "summary-limit.json")
	limited, err := OpenWithOptions(summaryPath, Options{
		Now:        func() time.Time { return now },
		BodyBudget: 1 << 20,
		DebugLimit: 2,
		LoadLimit:  100,
	})
	if err != nil {
		t.Fatalf("OpenWithOptions(limited) error = %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := limited.Append(debugHistoryRecord("debug-"+string(rune('a'+i)), now.Add(time.Duration(i)*time.Second))); err != nil {
			t.Fatalf("Append(limited) error = %v", err)
		}
	}
	limitedList, err := limited.List("ws-1", KindDebug)
	if err != nil {
		t.Fatalf("List(limited) error = %v", err)
	}
	if len(limitedList) != 2 {
		t.Fatalf("limited summaries = %d, want 2", len(limitedList))
	}
	if _, err := limited.Get("ws-1", "debug-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("oldest summary still exists: %v", err)
	}
	for _, attachment := range limited.profile.Attachments {
		if attachment.RecordID == "debug-a" {
			t.Error("orphan attachment left after summary eviction")
		}
	}
}

func TestHistoryClearBodiesMovesRecordedToCleared(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	now := fixedNow()
	store, err := OpenWithOptions(path, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("OpenWithOptions() error = %v", err)
	}
	if err := store.Append(loadHistoryRecord("load-1", now, 3, 2)); err != nil {
		t.Fatalf("Append() error = %v", err)
	}
	if err := store.Clear("ws-1", ClearBodies); err != nil {
		t.Fatalf("Clear(bodies) error = %v", err)
	}
	record, err := store.Get("ws-1", "load-1")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if record.DetailRecorded != 0 {
		t.Errorf("recorded details = %d, want 0", record.DetailRecorded)
	}
	if record.DetailCleared != 3 {
		t.Errorf("cleared details = %d, want 3", record.DetailCleared)
	}
	if record.DetailNotRecorded != 2 {
		t.Errorf("not recorded details = %d, want 2", record.DetailNotRecorded)
	}
	if record.DetailRecorded+record.DetailCleared+record.DetailNotRecorded != record.FailureCount {
		t.Error("detail counts no longer add up to the failure count")
	}
	if record.BodyState != BodiesCleared {
		t.Errorf("body state = %q, want cleared", record.BodyState)
	}
	if len(record.MissingAttachments) == 0 || record.MissingAttachments[0].Reason != string(BodiesCleared) {
		t.Errorf("missing attachments = %+v, want cleared reason", record.MissingAttachments)
	}
}

func TestHistoryDisabledBodiesReportNotRetained(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	now := fixedNow()
	store, err := OpenWithOptions(path, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("OpenWithOptions() error = %v", err)
	}
	record := loadHistoryRecord("load-1", now, 0, 5)
	record.BodyState = BodiesNotRetained
	record.BodiesEnabled = false
	record.DetailRecorded = 0
	record.DetailNotRecorded = 5
	if err := store.Append(record); err != nil {
		t.Fatalf("Append() error = %v", err)
	}
	stored, err := store.Get("ws-1", "load-1")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if stored.BodyState != BodiesNotRetained {
		t.Errorf("body state = %q, want not retained", stored.BodyState)
	}
	if len(stored.Attachments) != 0 {
		t.Errorf("attachments = %d, want none", len(stored.Attachments))
	}
	if len(stored.MissingAttachments) == 0 || stored.MissingAttachments[0].Reason != string(BodiesNotRetained) {
		t.Errorf("missing attachments = %+v, want not retained reason", stored.MissingAttachments)
	}
}

func TestHistoryClearAllRemovesWorkspaceRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	now := fixedNow()
	store, err := OpenWithOptions(path, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("OpenWithOptions() error = %v", err)
	}
	if err := store.Append(debugHistoryRecord("debug-1", now)); err != nil {
		t.Fatalf("Append(debug) error = %v", err)
	}
	if err := store.Append(loadHistoryRecord("load-1", now, 1, 0)); err != nil {
		t.Fatalf("Append(load) error = %v", err)
	}
	if err := store.Clear("ws-1", ClearAll); err != nil {
		t.Fatalf("Clear(all) error = %v", err)
	}
	for _, kind := range []Kind{KindDebug, KindLoad} {
		summaries, err := store.List("ws-1", kind)
		if err != nil {
			t.Fatalf("List(%s) error = %v", kind, err)
		}
		if len(summaries) != 0 {
			t.Errorf("%s summaries = %d, want 0", kind, len(summaries))
		}
	}
	if len(store.profile.Attachments) != 0 {
		t.Errorf("attachments = %d, want 0", len(store.profile.Attachments))
	}
}

func TestHistoryWriteFailureKeepsReadableVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	now := fixedNow()
	store, err := OpenWithOptions(path, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("OpenWithOptions() error = %v", err)
	}
	if err := store.Append(debugHistoryRecord("debug-1", now)); err != nil {
		t.Fatalf("Append(first) error = %v", err)
	}

	failing, err := OpenWithOptions(path, Options{
		Now: func() time.Time { return now },
		Replace: func(oldPath, newPath string) error {
			return errors.New("injected replace failure")
		},
	})
	if err != nil {
		t.Fatalf("OpenWithOptions(failing) error = %v", err)
	}
	if err := failing.Append(debugHistoryRecord("debug-2", now.Add(time.Second))); err == nil {
		t.Fatal("Append() with failing replace = nil, want error")
	}
	if summaries, err := failing.List("ws-1", KindDebug); err != nil {
		t.Fatalf("List() error = %v", err)
	} else if len(summaries) != 1 || summaries[0].ID != "debug-1" {
		t.Errorf("memory state after failed append = %+v, want only debug-1", summaries)
	}

	reopened, err := OpenWithOptions(path, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("reopen error = %v", err)
	}
	summaries, err := reopened.List("ws-1", KindDebug)
	if err != nil {
		t.Fatalf("List(reopened) error = %v", err)
	}
	if len(summaries) != 1 || summaries[0].ID != "debug-1" {
		t.Errorf("readable version after failed append = %+v, want only debug-1", summaries)
	}
}
