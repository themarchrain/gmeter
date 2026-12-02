package workbench

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gmeter/internal/engine"
	"gmeter/internal/httpclient"
)

const (
	// DefaultSampleLimit is the default failure-sample count per run.
	DefaultSampleLimit = 20
	// DefaultRecordedLimit is the per-failure detail limit when enabled.
	DefaultRecordedLimit = 500
	// DefaultDetailByteLimit is the per-run detail byte budget.
	DefaultDetailByteLimit int64 = 16 << 20
	// DefaultDetailBodyLimit is the per-side request or response body limit.
	DefaultDetailBodyLimit int64 = 64 << 10
	// DefaultRefreshInterval keeps regular summary refreshes at or below 4 Hz.
	DefaultRefreshInterval = 250 * time.Millisecond
)

// RunStatus is the terminal state of a run.
type RunStatus string

const (
	RunStatusRunning   RunStatus = "running"
	RunStatusCompleted RunStatus = "completed"
	RunStatusCanceled  RunStatus = "canceled"
	RunStatusFailed    RunStatus = "failed"
)

// PlanRunStatus is the terminal state of one plan inside a run.
type PlanRunStatus string

const (
	PlanStatusCompleted PlanRunStatus = "completed"
	PlanStatusCanceled  PlanRunStatus = "canceled"
	PlanStatusFailed    PlanRunStatus = "failed"
	PlanStatusNotRun    PlanRunStatus = "not_run"
	PlanStatusValidated PlanRunStatus = "validated"
)

// LoadSummary contains full-run or per-plan statistics.
type LoadSummary struct {
	TotalRequests     int
	SuccessCount      int
	FailureCount      int
	SuccessRate       float64
	StatusCodes       map[int]int
	FailureCategories map[AttemptCategory]int
	FailureReasons    map[ConditionReason]int
	DurationMs        int64
	MinMs             int64
	MaxMs             int64
	AvgMs             float64
	P50Ms             int64
	P90Ms             int64
	P99Ms             int64
}

// DetailSummary contains failure-detail retention counts.
type DetailSummary struct {
	FailureCount int
	Recorded     int
	NotRecorded  int
	Bytes        int64
	LimitReached bool
}

// FailureDetail is one retained failure sample.
type FailureDetail struct {
	Sequence              int64
	PlanID                string
	PlanName              string
	ThreadIndex           int
	LoopIndex             int
	Time                  time.Time
	Category              AttemptCategory
	Reason                ConditionReason
	StatusCode            int
	DurationMs            int64
	Method                string
	URL                   string
	FinalURL              string
	RequestHeaders        []Header
	RequestBody           []byte
	RequestBodyTruncated  bool
	ResponseHeaders       []Header
	ResponseBody          []byte
	ResponseBodyTruncated bool
	MissingFields         []string
}

// PlanRunResult is one plan's result inside a run.
type PlanRunResult struct {
	PlanID        string
	PlanName      string
	Target        string
	Profile       ExecutionProfile
	Status        PlanRunStatus
	SkipReason    string
	Error         string
	StartedAt     time.Time
	FinishedAt    time.Time
	Summary       LoadSummary
	Details       []FailureDetail
	DetailSummary DetailSummary
}

// LoadResult is the result of one single-plan or group run.
type LoadResult struct {
	Snapshot      RunSnapshot
	StartedAt     time.Time
	FinishedAt    time.Time
	Duration      time.Duration
	Status        RunStatus
	Error         string
	Plans         []PlanRunResult
	Summary       LoadSummary
	Details       []FailureDetail
	DetailSummary DetailSummary
}

// LoadSender sends one resolved request during a load run.
type LoadSender interface {
	Send(ctx context.Context, request ResolvedRequest) DebugResponse
}

// LoadDeps injects the sender, clock, refresh callback, and detail limits.
type LoadDeps struct {
	Sender          LoadSender
	OnUpdate        func(LoadUpdate)
	Now             func() time.Time
	RefreshInterval time.Duration
	SampleLimit     int
	RecordLimit     int
	DetailByteLimit int64
	BodyDetailLimit int64
}

// LoadUpdate is one incremental or terminal summary publication.
type LoadUpdate struct {
	Summary LoadSummary
	Status  RunStatus
	Final   bool
}

// ErrIncompleteDraft reports failure detail that cannot identify a request.
var ErrIncompleteDraft = errors.New("failure detail cannot produce a request draft")

// RunLoad executes one snapshot and returns full statistics plus details.
func RunLoad(ctx context.Context, snapshot RunSnapshot, deps LoadDeps) (LoadResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	deps = normalizeLoadDeps(deps)
	startedAt := deps.Now()
	recorder := newRunRecorder(snapshot, deps, startedAt)

	result := LoadResult{Snapshot: snapshot, StartedAt: startedAt, Status: RunStatusCompleted}
	var runErr error

	for index := range snapshot.Plans {
		plan := snapshot.Plans[index]
		planStartedAt := deps.Now()
		planResult := PlanRunResult{
			PlanID:    plan.PlanID,
			PlanName:  plan.PlanName,
			Target:    plan.URL,
			Profile:   plan.Profile,
			Status:    PlanStatusCompleted,
			StartedAt: planStartedAt,
		}
		if plan.Profile.DryRun {
			planResult.Status = PlanStatusValidated
			planResult.SkipReason = "dry_run"
			result.Plans = append(result.Plans, planResult)
			continue
		}
		if err := validateLoadProfile(plan.Profile); err != nil {
			planResult.Status = PlanStatusFailed
			planResult.Error = err.Error()
			planResult.FinishedAt = deps.Now()
			result.Plans = append(result.Plans, planResult)
			result.Status = RunStatusFailed
			runErr = err
			appendNotRunPlans(&result, snapshot.Plans[index+1:])
			break
		}

		recorder.addPlan(plan.PlanID)
		attempt := func(attemptCtx context.Context, threadIndex, loopIndex int) {
			runAttempt(attemptCtx, deps, recorder, plan, threadIndex, loopIndex)
		}
		err := engine.RunStream(ctx, engine.RunOptions{
			Threads: plan.Profile.Threads,
			Loops:   plan.Profile.Loops,
			RampUp:  time.Duration(plan.Profile.RampUpSeconds) * time.Second,
		}, attempt)

		planResult.FinishedAt = deps.Now()
		planResult.Summary = recorder.planSummary(plan.PlanID, planResult.FinishedAt.Sub(planStartedAt))
		planResult.Details = recorder.detailsForPlan(plan.PlanID)
		planResult.DetailSummary = recorder.detailSummaryForPlan(plan.PlanID, planResult.Summary.FailureCount)

		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				planResult.Status = PlanStatusCanceled
				result.Status = RunStatusCanceled
			} else {
				planResult.Status = PlanStatusFailed
				planResult.Error = err.Error()
				result.Status = RunStatusFailed
			}
			runErr = err
			result.Plans = append(result.Plans, planResult)
			appendNotRunPlans(&result, snapshot.Plans[index+1:])
			break
		}
		result.Plans = append(result.Plans, planResult)
	}

	result.FinishedAt = deps.Now()
	result.Duration = result.FinishedAt.Sub(startedAt)
	result.Summary = recorder.overallSummary(result.Duration)
	result.Details = recorder.allDetails()
	result.DetailSummary = recorder.overallDetailSummary(result.Summary.FailureCount)
	if runErr != nil {
		result.Error = runErr.Error()
	}
	recorder.publishFinal(result.Status)
	return result, runErr
}

func normalizeLoadDeps(deps LoadDeps) LoadDeps {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.RefreshInterval <= 0 {
		deps.RefreshInterval = DefaultRefreshInterval
	}
	if deps.SampleLimit <= 0 {
		deps.SampleLimit = DefaultSampleLimit
	}
	if deps.RecordLimit <= 0 {
		deps.RecordLimit = DefaultRecordedLimit
	}
	if deps.DetailByteLimit <= 0 {
		deps.DetailByteLimit = DefaultDetailByteLimit
	}
	if deps.BodyDetailLimit <= 0 {
		deps.BodyDetailLimit = DefaultDetailBodyLimit
	}
	if deps.Sender == nil {
		bodyLimit := DefaultConditionBodyLimit
		if deps.BodyDetailLimit > bodyLimit {
			bodyLimit = deps.BodyDetailLimit
		}
		deps.Sender = HTTPDebugSender{Client: httpclient.NewDebugClient(0, bodyLimit)}
	}
	return deps
}

func validateLoadProfile(profile ExecutionProfile) error {
	if profile.Threads <= 0 {
		return fmt.Errorf("threads must be > 0")
	}
	if profile.Loops <= 0 {
		return fmt.Errorf("loops must be > 0")
	}
	if profile.RampUpSeconds < 0 {
		return fmt.Errorf("ramp up must be >= 0")
	}
	if profile.RequestTimeoutMs < 0 {
		return fmt.Errorf("request timeout must be >= 0")
	}
	return nil
}

func appendNotRunPlans(result *LoadResult, plans []SnapshotPlan) {
	for _, plan := range plans {
		result.Plans = append(result.Plans, PlanRunResult{
			PlanID:   plan.PlanID,
			PlanName: plan.PlanName,
			Target:   plan.URL,
			Profile:  plan.Profile,
			Status:   PlanStatusNotRun,
		})
	}
}

func runAttempt(ctx context.Context, deps LoadDeps, recorder *runRecorder, plan SnapshotPlan, threadIndex, loopIndex int) {
	headers := threadHeaders(plan.Headers, userHeaders(plan, threadIndex))
	request := ResolvedRequest{
		Method:  plan.Method,
		URL:     plan.URL,
		Headers: headers,
		Body:    plan.Body,
	}

	callCtx := ctx
	if plan.Profile.RequestTimeoutMs > 0 {
		var cancel context.CancelFunc
		callCtx, cancel = context.WithTimeout(ctx, time.Duration(plan.Profile.RequestTimeoutMs)*time.Millisecond)
		defer cancel()
	}
	response := deps.Sender.Send(callCtx, request)
	outcome := ClassifyAttempt(ClassifyInput{
		TransportFailed: response.Error != "",
		StatusCode:      response.StatusCode,
		Body:            response.Body,
		BodyTruncated:   response.BodyTruncated,
		Condition:       plan.Condition,
	})
	recorder.record(deps, plan, threadIndex, loopIndex, request, response, outcome)
}

func threadHeaders(base, overrides []Header) []Header {
	merged := cloneHeaders(base)
	for _, override := range overrides {
		kept := merged[:0]
		for _, header := range merged {
			if !strings.EqualFold(header.Name, override.Name) {
				kept = append(kept, header)
			}
		}
		merged = append(kept, override)
	}
	return merged
}

func userHeaders(plan SnapshotPlan, threadIndex int) []Header {
	if len(plan.Users) == 0 {
		return nil
	}
	return plan.Users[threadIndex%len(plan.Users)].Headers
}

type loadStats struct {
	histogram  LatencyHistogram
	total      int
	success    int
	failure    int
	status     map[int]int
	categories map[AttemptCategory]int
	reasons    map[ConditionReason]int
}

func newLoadStats() *loadStats {
	return &loadStats{
		status:     make(map[int]int),
		categories: make(map[AttemptCategory]int),
		reasons:    make(map[ConditionReason]int),
	}
}

func (s *loadStats) add(statusCode int, outcome AttemptResult, latencyMs int64) {
	s.total++
	if outcome.Success {
		s.success++
	} else {
		s.failure++
		s.categories[outcome.Category]++
		s.reasons[outcome.Reason]++
	}
	if statusCode > 0 {
		s.status[statusCode]++
	}
	s.histogram.Add(latencyMs)
}

func (s *loadStats) summary(duration time.Duration) LoadSummary {
	successRate := 0.0
	if s.total > 0 {
		successRate = float64(s.success) / float64(s.total)
	}
	minMs, maxMs := s.histogram.Bounds()
	return LoadSummary{
		TotalRequests:     s.total,
		SuccessCount:      s.success,
		FailureCount:      s.failure,
		SuccessRate:       successRate,
		StatusCodes:       cloneIntMap(s.status),
		FailureCategories: cloneCategoryMap(s.categories),
		FailureReasons:    cloneReasonMap(s.reasons),
		DurationMs:        duration.Milliseconds(),
		MinMs:             minMs,
		MaxMs:             maxMs,
		AvgMs:             s.histogram.Average(),
		P50Ms:             s.histogram.Percentile(50),
		P90Ms:             s.histogram.Percentile(90),
		P99Ms:             s.histogram.Percentile(99),
	}
}

func cloneIntMap(source map[int]int) map[int]int {
	cloned := make(map[int]int, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func cloneCategoryMap(source map[AttemptCategory]int) map[AttemptCategory]int {
	cloned := make(map[AttemptCategory]int, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func cloneReasonMap(source map[ConditionReason]int) map[ConditionReason]int {
	cloned := make(map[ConditionReason]int, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

type detailCollector struct {
	sampleLimit  int
	recordLimit  int
	byteLimit    int64
	bytes        int64
	entries      []FailureDetail
	limitReached bool
}

func (c *detailCollector) add(detail FailureDetail, recordAll bool) {
	if c.limitReached {
		return
	}
	limit := c.sampleLimit
	if recordAll {
		limit = c.recordLimit
	}
	size := failureDetailSize(detail)

	if len(c.entries) < limit {
		if c.bytes+size > c.byteLimit {
			c.limitReached = true
			return
		}
		c.entries = append(c.entries, detail)
		c.bytes += size
		return
	}
	if recordAll {
		return
	}
	if c.categoryCount(detail.Category) > 0 {
		return
	}
	replaceIndex := c.replacementIndex()
	if replaceIndex < 0 {
		return
	}
	oldSize := failureDetailSize(c.entries[replaceIndex])
	if c.bytes-oldSize+size > c.byteLimit {
		c.limitReached = true
		return
	}
	c.entries[replaceIndex] = detail
	c.bytes += size - oldSize
}

func (c *detailCollector) categoryCount(category AttemptCategory) int {
	count := 0
	for _, entry := range c.entries {
		if entry.Category == category {
			count++
		}
	}
	return count
}

func (c *detailCollector) replacementIndex() int {
	counts := make(map[AttemptCategory]int)
	for _, entry := range c.entries {
		counts[entry.Category]++
	}
	bestCategory := AttemptCategory("")
	bestCount := 0
	for category, count := range counts {
		if count > bestCount {
			bestCategory = category
			bestCount = count
		}
	}
	if bestCount < 2 {
		return -1
	}
	for index := len(c.entries) - 1; index >= 0; index-- {
		if c.entries[index].Category == bestCategory {
			return index
		}
	}
	return -1
}

func failureDetailSize(detail FailureDetail) int64 {
	size := int64(len(detail.Method) + len(detail.URL) + len(detail.FinalURL) + len(detail.RequestBody) + len(detail.ResponseBody))
	for _, header := range detail.RequestHeaders {
		size += int64(len(header.Name) + len(header.Value))
	}
	for _, header := range detail.ResponseHeaders {
		size += int64(len(header.Name) + len(header.Value))
	}
	for _, field := range detail.MissingFields {
		size += int64(len(field))
	}
	return size
}

func buildFailureDetail(plan SnapshotPlan, sequence int64, now time.Time, threadIndex, loopIndex int, request ResolvedRequest, response DebugResponse, outcome AttemptResult, bodyLimit int64) FailureDetail {
	requestHeaders, missing := redactDetailHeaders(request.Headers)
	requestBody, requestTruncated := clampDetailBody([]byte(request.Body), bodyLimit)
	responseBody, responseTruncated := clampDetailBody(response.Body, bodyLimit)
	detail := FailureDetail{
		Sequence:              sequence,
		PlanID:                plan.PlanID,
		PlanName:              plan.PlanName,
		ThreadIndex:           threadIndex,
		LoopIndex:             loopIndex,
		Time:                  now,
		Category:              outcome.Category,
		Reason:                outcome.Reason,
		StatusCode:            response.StatusCode,
		DurationMs:            response.Duration.Milliseconds(),
		Method:                request.Method,
		URL:                   request.URL,
		FinalURL:              response.FinalURL,
		RequestHeaders:        requestHeaders,
		RequestBody:           requestBody,
		RequestBodyTruncated:  requestTruncated,
		ResponseHeaders:       cloneHeaders(response.Headers),
		ResponseBody:          responseBody,
		ResponseBodyTruncated: responseTruncated,
		MissingFields:         missing,
	}
	return detail
}

func redactDetailHeaders(headers []Header) ([]Header, []string) {
	redacted := make([]Header, 0, len(headers))
	var missing []string
	for _, header := range headers {
		cloned := header
		if cloned.Protected || isSensitiveHeaderName(cloned.Name) {
			if cloned.Value != "" {
				missing = append(missing, "request.header."+cloned.Name)
			}
			cloned.Value = ""
		}
		redacted = append(redacted, cloned)
	}
	return redacted, missing
}

func clampDetailBody(body []byte, limit int64) ([]byte, bool) {
	if int64(len(body)) <= limit {
		cloned := make([]byte, len(body))
		copy(cloned, body)
		return cloned, false
	}
	cloned := make([]byte, limit)
	copy(cloned, body[:limit])
	return cloned, true
}

type runRecorder struct {
	mu          sync.Mutex
	overall     *loadStats
	plans       map[string]*loadStats
	collector   *detailCollector
	update      func(LoadUpdate)
	now         func() time.Time
	interval    time.Duration
	bodyLimit   int64
	startedAt   time.Time
	lastPublish time.Time
	sequence    atomic.Int64
	finalSent   bool
}

func newRunRecorder(snapshot RunSnapshot, deps LoadDeps, startedAt time.Time) *runRecorder {
	plans := make(map[string]*loadStats, len(snapshot.Plans))
	for _, plan := range snapshot.Plans {
		plans[plan.PlanID] = newLoadStats()
	}
	return &runRecorder{
		overall:   newLoadStats(),
		plans:     plans,
		collector: &detailCollector{sampleLimit: deps.SampleLimit, recordLimit: deps.RecordLimit, byteLimit: deps.DetailByteLimit},
		update:    deps.OnUpdate,
		now:       deps.Now,
		interval:  deps.RefreshInterval,
		bodyLimit: deps.BodyDetailLimit,
		startedAt: startedAt,
	}
}

func (r *runRecorder) addPlan(planID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.plans[planID]; !ok {
		r.plans[planID] = newLoadStats()
	}
}

func (r *runRecorder) record(deps LoadDeps, plan SnapshotPlan, threadIndex, loopIndex int, request ResolvedRequest, response DebugResponse, outcome AttemptResult) {
	latencyMs := response.Duration.Milliseconds()
	sequence := r.sequence.Add(1) - 1
	var detail FailureDetail
	if !outcome.Success {
		detail = buildFailureDetail(plan, sequence, deps.Now(), threadIndex, loopIndex, request, response, outcome, r.bodyLimit)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.overall.add(response.StatusCode, outcome, latencyMs)
	planStats := r.plans[plan.PlanID]
	if planStats == nil {
		planStats = newLoadStats()
		r.plans[plan.PlanID] = planStats
	}
	planStats.add(response.StatusCode, outcome, latencyMs)
	if !outcome.Success {
		r.collector.add(detail, plan.Details.RecordAllFailures)
	}
	r.publishRegularLocked()
}

func (r *runRecorder) publishRegularLocked() {
	if r.update == nil {
		return
	}
	now := r.now()
	if !r.lastPublish.IsZero() && now.Sub(r.lastPublish) < r.interval {
		return
	}
	r.lastPublish = now
	r.update(LoadUpdate{
		Summary: r.overall.summary(now.Sub(r.startedAt)),
		Status:  RunStatusRunning,
	})
}

func (r *runRecorder) publishFinal(status RunStatus) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.finalSent {
		return
	}
	r.finalSent = true
	if r.update == nil {
		return
	}
	r.update(LoadUpdate{
		Summary: r.overall.summary(r.now().Sub(r.startedAt)),
		Status:  status,
		Final:   true,
	})
}

func (r *runRecorder) planSummary(planID string, duration time.Duration) LoadSummary {
	r.mu.Lock()
	defer r.mu.Unlock()
	stats := r.plans[planID]
	if stats == nil {
		stats = newLoadStats()
	}
	return stats.summary(duration)
}

func (r *runRecorder) overallSummary(duration time.Duration) LoadSummary {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.overall.summary(duration)
}

func (r *runRecorder) allDetails() []FailureDetail {
	r.mu.Lock()
	defer r.mu.Unlock()
	details := make([]FailureDetail, len(r.collector.entries))
	copy(details, r.collector.entries)
	sort.Slice(details, func(i, j int) bool { return details[i].Sequence < details[j].Sequence })
	return details
}

func (r *runRecorder) detailsForPlan(planID string) []FailureDetail {
	r.mu.Lock()
	defer r.mu.Unlock()
	var details []FailureDetail
	for _, detail := range r.collector.entries {
		if detail.PlanID == planID {
			details = append(details, detail)
		}
	}
	sort.Slice(details, func(i, j int) bool { return details[i].Sequence < details[j].Sequence })
	return details
}

func (r *runRecorder) overallDetailSummary(failureCount int) DetailSummary {
	r.mu.Lock()
	defer r.mu.Unlock()
	return DetailSummary{
		FailureCount: failureCount,
		Recorded:     len(r.collector.entries),
		NotRecorded:  failureCount - len(r.collector.entries),
		Bytes:        r.collector.bytes,
		LimitReached: r.collector.limitReached,
	}
}

func (r *runRecorder) detailSummaryForPlan(planID string, failureCount int) DetailSummary {
	r.mu.Lock()
	defer r.mu.Unlock()
	recorded := 0
	var bytes int64
	for _, detail := range r.collector.entries {
		if detail.PlanID == planID {
			recorded++
			bytes += failureDetailSize(detail)
		}
	}
	return DetailSummary{
		FailureCount: failureCount,
		Recorded:     recorded,
		NotRecorded:  failureCount - recorded,
		Bytes:        bytes,
		LimitReached: r.collector.limitReached,
	}
}

// DraftFromFailure creates an editable request from historical failure data.
func DraftFromFailure(detail FailureDetail) (Request, error) {
	if strings.TrimSpace(detail.URL) == "" || strings.TrimSpace(detail.Method) == "" {
		return Request{}, ErrIncompleteDraft
	}
	draft := Request{
		ID:            NewID(),
		Name:          "Failure Draft",
		Method:        detail.Method,
		URL:           detail.URL,
		Body:          string(detail.RequestBody),
		MissingFields: append([]string(nil), detail.MissingFields...),
	}
	for _, header := range detail.RequestHeaders {
		if header.Protected || (header.Value == "" && isSensitiveHeaderName(header.Name)) {
			draft.addMissingField("request.header." + header.Name)
			continue
		}
		draft.Headers = append(draft.Headers, header)
	}
	if detail.RequestBodyTruncated {
		draft.Body = ""
		draft.addMissingField("request.body")
	}
	return draft, nil
}

func (r *Request) addMissingField(field string) {
	for _, existing := range r.MissingFields {
		if existing == field {
			return
		}
	}
	r.MissingFields = append(r.MissingFields, field)
}
