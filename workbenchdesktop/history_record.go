package workbenchdesktop

import (
	"encoding/json"
	"strconv"
	"time"

	"gmeter/internal/history"
	"gmeter/internal/workbench"
)

func (a *App) now() time.Time {
	if a.opts.Now != nil {
		return a.opts.Now()
	}
	return time.Now()
}

func (a *App) appendDebugHistory(result workbench.DebugResult) error {
	if a.opts.History == nil {
		return nil
	}
	requestID := a.savedID
	if a.draftDirty {
		requestID = ""
	}
	record, err := buildDebugHistoryRecord(result, a.workspace.ID, requestID, a.historyBodies, a.now())
	if err != nil {
		return err
	}
	return a.opts.History.Append(record)
}

func buildDebugHistoryRecord(result workbench.DebugResult, workspaceID, requestID string, bodiesEnabled bool, createdAt time.Time) (history.Record, error) {
	redactor := workbench.NewRedactor(workbench.LoadResult{
		Snapshot: workbench.RunSnapshot{Plans: []workbench.SnapshotPlan{{
			URL:     result.Request.URL,
			Headers: result.Request.Headers,
		}}},
		Details: []workbench.FailureDetail{{
			URL:             result.Request.URL,
			FinalURL:        result.Target,
			RequestHeaders:  result.Request.Headers,
			ResponseHeaders: result.Headers,
		}},
	})

	payload := debugHistoryPayload{
		Method:        result.Request.Method,
		URL:           redactor.URL(result.Request.URL),
		FinalURL:      redactor.URL(result.Target),
		StatusCode:    result.StatusCode,
		StatusText:    result.StatusText,
		BodyTruncated: result.BodyTruncated,
		Error:         redactor.Text(result.Error),
	}
	if bodiesEnabled {
		payload.RequestHeaders = redactor.Headers(result.Request.Headers)
		payload.RequestBody = redactor.Text(result.Request.Body)
		payload.ResponseHeaders = redactor.Headers(result.Headers)
		payload.ResponseBody = redactor.Text(string(result.Body))
	}

	status := strconv.Itoa(result.StatusCode)
	if result.Error != "" {
		status = "error"
	}
	summary := history.Summary{
		ID:                      history.NewID(),
		WorkspaceID:             workspaceID,
		Kind:                    history.KindDebug,
		CreatedAt:               createdAt,
		Target:                  redactor.URL(result.Request.URL),
		RequestID:               requestID,
		Status:                  status,
		ErrorKind:               redactor.Text(result.Error),
		DurationMs:              result.Duration.Milliseconds(),
		BodyState:               history.BodiesNotRetained,
		ExpectedAttachmentKinds: []string{"debug_exchange"},
	}
	record := history.Record{Summary: summary}
	if !bodiesEnabled {
		return record, nil
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return history.Record{}, err
	}
	record.Summary.BodyState = history.BodiesAvailable
	record.Summary.DetailRecorded = 1
	record.Attachments = []history.Attachment{{
		ID:        history.NewID(),
		Kind:      "debug_exchange",
		CreatedAt: createdAt,
		Data:      data,
		Truncated: result.BodyTruncated,
	}}
	return record, nil
}
