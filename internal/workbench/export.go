package workbench

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"gmeter/internal/history"
)

// LoadExportSummary is the exported statistics block.
type LoadExportSummary struct {
	DurationMs        int64                      `json:"durationMs"`
	TotalRequests     int                        `json:"totalRequests"`
	SuccessCount      int                        `json:"successCount"`
	FailureCount      int                        `json:"failureCount"`
	SuccessRate       float64                    `json:"successRate"`
	MinMs             int64                      `json:"minMs"`
	MaxMs             int64                      `json:"maxMs"`
	AvgMs             float64                    `json:"avgMs"`
	P50Ms             int64                      `json:"p50Ms"`
	P90Ms             int64                      `json:"p90Ms"`
	P99Ms             int64                      `json:"p99Ms"`
	StatusCodes       map[int]int                `json:"statusCodes"`
	FailureCategories map[AttemptCategory]int    `json:"failureCategories"`
	FailureReasons    map[ConditionReason]int    `json:"failureReasons"`
}

// LoadExportProfile is the exported load configuration.
type LoadExportProfile struct {
	Threads          int  `json:"threads"`
	RampUpSeconds    int  `json:"rampUpSeconds"`
	Loops            int  `json:"loops"`
	RequestTimeoutMs int  `json:"requestTimeoutMs"`
	DryRun           bool `json:"dryRun"`
}

// LoadExportCondition is the exported business condition.
type LoadExportCondition struct {
	Field string `json:"field"`
	Value any    `json:"value"`
}

// LoadExportPlan is one plan's exported run conditions.
type LoadExportPlan struct {
	ID        string               `json:"id"`
	Name      string               `json:"name"`
	Target    string               `json:"target"`
	Method    string               `json:"method"`
	Status    string               `json:"status"`
	Profile   LoadExportProfile    `json:"profile"`
	Condition *LoadExportCondition `json:"condition,omitempty"`
}

// LoadExportRun is the exported run context.
type LoadExportRun struct {
	WorkspaceID string           `json:"workspaceId"`
	GroupID     string           `json:"groupId,omitempty"`
	GroupName   string           `json:"groupName,omitempty"`
	Status      string           `json:"status"`
	Error       string           `json:"error,omitempty"`
	StartedAt   time.Time        `json:"startedAt"`
	FinishedAt  time.Time        `json:"finishedAt"`
	DurationMs  int64            `json:"durationMs"`
	Plans       []LoadExportPlan `json:"plans"`
}

// LoadExportDetailCounts reports detail retention for the exported scope.
type LoadExportDetailCounts struct {
	FailureCount int `json:"failureCount"`
	Recorded     int `json:"recorded"`
	NotRecorded  int `json:"notRecorded"`
	Cleared      int `json:"cleared"`
}

// LoadExportDetail is one exported failure detail.
type LoadExportDetail struct {
	PlanID                string   `json:"planId"`
	PlanName              string   `json:"planName"`
	Category              string   `json:"category"`
	Reason                string   `json:"reason"`
	StatusCode            int      `json:"statusCode"`
	DurationMs            int64    `json:"durationMs"`
	Method                string   `json:"method"`
	URL                   string   `json:"url"`
	FinalURL              string   `json:"finalUrl,omitempty"`
	RequestHeaders        []Header `json:"requestHeaders,omitempty"`
	RequestBody           string   `json:"requestBody,omitempty"`
	RequestBodyTruncated  bool     `json:"requestBodyTruncated,omitempty"`
	ResponseHeaders       []Header `json:"responseHeaders,omitempty"`
	ResponseBody          string   `json:"responseBody,omitempty"`
	ResponseBodyTruncated bool     `json:"responseBodyTruncated,omitempty"`
	MissingFields         []string `json:"missingFields,omitempty"`
}

// LoadExport is the complete exported load report.
type LoadExport struct {
	Version      int                  `json:"version"`
	ExportedAt   time.Time            `json:"exportedAt"`
	Run          LoadExportRun        `json:"run"`
	Summary      LoadExportSummary    `json:"summary"`
	DetailScope  string               `json:"detailScope"`
	DetailCounts LoadExportDetailCounts `json:"detailCounts"`
	Details      []LoadExportDetail   `json:"details,omitempty"`
}

// ExportLoad writes a load report with summary statistics and optional details.
func ExportLoad(w io.Writer, result LoadResult, includeDetails bool) error {
	if w == nil {
		return errors.New("export writer is nil")
	}
	redactor := NewRedactor(result)
	document := LoadExport{
		Version:    1,
		ExportedAt: time.Now(),
		Run:        exportRun(result, redactor),
		Summary:    exportSummary(result.Summary),
		DetailCounts: LoadExportDetailCounts{
			FailureCount: result.DetailSummary.FailureCount,
			Recorded:     result.DetailSummary.Recorded,
			NotRecorded:  result.DetailSummary.NotRecorded,
		},
	}
	if includeDetails {
		document.DetailScope = "recorded"
		document.Details = make([]LoadExportDetail, 0, len(result.Details))
		for _, detail := range result.Details {
			document.Details = append(document.Details, exportDetail(detail, redactor))
		}
	} else {
		document.DetailScope = "summary_only"
		document.DetailCounts.Recorded = 0
		document.DetailCounts.NotRecorded = result.DetailSummary.FailureCount
	}

	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(document); err != nil {
		return fmt.Errorf("encode load export: %w", err)
	}
	return nil
}

// BuildLoadHistoryRecord builds the redacted local-history projection of a run.
func BuildLoadHistoryRecord(result LoadResult, bodiesEnabled bool) (history.Record, error) {
	if result.Snapshot.WorkspaceID == "" {
		return history.Record{}, errors.New("load result has no workspace id")
	}
	redactor := NewRedactor(result)
	targets := make([]string, 0, len(result.Snapshot.Plans))
	for _, plan := range result.Snapshot.Plans {
		targets = append(targets, redactor.URL(plan.URL))
	}
	createdAt := result.StartedAt
	if createdAt.IsZero() {
		createdAt = time.Now()
	}

	summary := history.Summary{
		ID:                history.NewID(),
		WorkspaceID:       result.Snapshot.WorkspaceID,
		Kind:              history.KindLoad,
		CreatedAt:         createdAt,
		Targets:           targets,
		Status:            string(result.Status),
		ErrorKind:         redactor.Text(result.Error),
		StartedAt:         result.StartedAt,
		FinishedAt:        result.FinishedAt,
		DurationMs:        result.Duration.Milliseconds(),
		TotalRequests:     result.Summary.TotalRequests,
		SuccessCount:      result.Summary.SuccessCount,
		FailureCount:      result.Summary.FailureCount,
		SuccessRate:       result.Summary.SuccessRate,
		StatusCodes:       cloneIntMap(result.Summary.StatusCodes),
		FailureCategories: stringCategoryCounts(result.Summary.FailureCategories),
		FailureReasons:    stringReasonCounts(result.Summary.FailureReasons),
		MinMs:             result.Summary.MinMs,
		MaxMs:             result.Summary.MaxMs,
		AvgMs:             result.Summary.AvgMs,
		P50Ms:             result.Summary.P50Ms,
		P90Ms:             result.Summary.P90Ms,
		P99Ms:             result.Summary.P99Ms,
		BodiesEnabled:     bodiesEnabled,
	}
	if len(targets) > 0 {
		summary.Target = targets[0]
	}

	var attachments []history.Attachment
	if bodiesEnabled {
		for _, detail := range result.Details {
			payload, err := json.Marshal(exportDetail(detail, redactor))
			if err != nil {
				return history.Record{}, fmt.Errorf("encode failure detail: %w", err)
			}
			attachments = append(attachments, history.Attachment{
				ID:        history.NewID(),
				Kind:      "load_detail",
				CreatedAt: detail.Time,
				Data:      payload,
				Truncated: detail.RequestBodyTruncated || detail.ResponseBodyTruncated,
			})
		}
	}
	if summary.FailureCount > 0 {
		summary.ExpectedAttachmentKinds = []string{"load_detail"}
	}
	summary.DetailRecorded = len(attachments)
	if bodiesEnabled {
		summary.DetailNotRecorded = summary.FailureCount - summary.DetailRecorded
	} else {
		summary.DetailNotRecorded = summary.FailureCount
	}
	switch {
	case len(attachments) > 0:
		summary.BodyState = history.BodiesAvailable
	case !bodiesEnabled && summary.FailureCount > 0:
		summary.BodyState = history.BodiesNotRetained
	default:
		summary.BodyState = history.BodiesNone
	}

	return history.Record{Summary: summary, Attachments: attachments}, nil
}

func exportRun(result LoadResult, redactor *Redactor) LoadExportRun {
	plans := make([]LoadExportPlan, 0, len(result.Snapshot.Plans))
	for _, plan := range result.Snapshot.Plans {
		exported := LoadExportPlan{
			ID:     plan.PlanID,
			Name:   plan.PlanName,
			Target: redactor.URL(plan.URL),
			Method: plan.Method,
			Status: planStatus(result, plan.PlanID),
			Profile: LoadExportProfile{
				Threads:          plan.Profile.Threads,
				RampUpSeconds:    plan.Profile.RampUpSeconds,
				Loops:            plan.Profile.Loops,
				RequestTimeoutMs: plan.Profile.RequestTimeoutMs,
				DryRun:           plan.Profile.DryRun,
			},
		}
		if plan.Condition != nil {
			exported.Condition = &LoadExportCondition{Field: plan.Condition.Field, Value: redactConditionValue(plan.Condition.Value, redactor)}
		}
		plans = append(plans, exported)
	}
	return LoadExportRun{
		WorkspaceID: result.Snapshot.WorkspaceID,
		GroupID:     result.Snapshot.GroupID,
		GroupName:   result.Snapshot.GroupName,
		Status:      string(result.Status),
		Error:       redactor.Text(result.Error),
		StartedAt:   result.StartedAt,
		FinishedAt:  result.FinishedAt,
		DurationMs:  result.Duration.Milliseconds(),
		Plans:       plans,
	}
}

func planStatus(result LoadResult, planID string) string {
	for _, plan := range result.Plans {
		if plan.PlanID == planID {
			return string(plan.Status)
		}
	}
	return string(PlanStatusNotRun)
}

func redactConditionValue(value any, redactor *Redactor) any {
	if text, ok := value.(string); ok {
		return redactor.Text(text)
	}
	return value
}

func exportSummary(summary LoadSummary) LoadExportSummary {
	return LoadExportSummary{
		DurationMs:        summary.DurationMs,
		TotalRequests:     summary.TotalRequests,
		SuccessCount:      summary.SuccessCount,
		FailureCount:      summary.FailureCount,
		SuccessRate:       summary.SuccessRate,
		MinMs:             summary.MinMs,
		MaxMs:             summary.MaxMs,
		AvgMs:             summary.AvgMs,
		P50Ms:             summary.P50Ms,
		P90Ms:             summary.P90Ms,
		P99Ms:             summary.P99Ms,
		StatusCodes:       cloneIntMap(summary.StatusCodes),
		FailureCategories: cloneCategoryMap(summary.FailureCategories),
		FailureReasons:    cloneReasonMap(summary.FailureReasons),
	}
}

func exportDetail(detail FailureDetail, redactor *Redactor) LoadExportDetail {
	return LoadExportDetail{
		PlanID:                detail.PlanID,
		PlanName:              detail.PlanName,
		Category:              string(detail.Category),
		Reason:                string(detail.Reason),
		StatusCode:            detail.StatusCode,
		DurationMs:            detail.DurationMs,
		Method:                detail.Method,
		URL:                   redactor.URL(detail.URL),
		FinalURL:              redactor.URL(detail.FinalURL),
		RequestHeaders:        redactor.Headers(detail.RequestHeaders),
		RequestBody:           redactor.Text(string(detail.RequestBody)),
		RequestBodyTruncated:  detail.RequestBodyTruncated,
		ResponseHeaders:       redactor.Headers(detail.ResponseHeaders),
		ResponseBody:          redactor.Text(string(detail.ResponseBody)),
		ResponseBodyTruncated: detail.ResponseBodyTruncated,
		MissingFields:         append([]string(nil), detail.MissingFields...),
	}
}

func stringCategoryCounts(source map[AttemptCategory]int) map[string]int {
	counts := make(map[string]int, len(source))
	for key, value := range source {
		counts[string(key)] = value
	}
	return counts
}

func stringReasonCounts(source map[ConditionReason]int) map[string]int {
	counts := make(map[string]int, len(source))
	for key, value := range source {
		counts[string(key)] = value
	}
	return counts
}
