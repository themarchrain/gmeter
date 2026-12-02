package workspace

import (
	"cmp"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// TraceFilter filters traces by outcome.
type TraceFilter string

const (
	TraceFilterAll     TraceFilter = "all"
	TraceFilterFailed  TraceFilter = "failed"
	TraceFilterSuccess TraceFilter = "success"
)

// LatencyRangeFilter filters traces by response time.
type LatencyRangeFilter string

const (
	LatencyRangeAll    LatencyRangeFilter = "all"
	LatencyRangeFast   LatencyRangeFilter = "fast"
	LatencyRangeNormal LatencyRangeFilter = "normal"
	LatencyRangeSlow   LatencyRangeFilter = "slow"
)

// TraceSort sorts the filtered traces.
type TraceSort string

const (
	TraceSortLatest      TraceSort = "latest"
	TraceSortLatencyDesc TraceSort = "latencyDesc"
	TraceSortLatencyAsc  TraceSort = "latencyAsc"
	TraceSortStatusAsc   TraceSort = "statusAsc"
)

// TraceQuery is the full results table query.
type TraceQuery struct {
	LatencyRange LatencyRangeFilter
	Search       string
	Sort         TraceSort
	Status       string
	TraceFilter  TraceFilter
}

// Trace is one request row in the results workbench.
type Trace struct {
	GroupName       string            `json:"groupName"`
	ItemName        string            `json:"itemName"`
	ThreadID        int               `json:"threadId"`
	LoopIndex       int               `json:"loopIndex"`
	RequestIndex    int               `json:"requestIndex"`
	Success         bool              `json:"success"`
	Method          string            `json:"method"`
	URL             string            `json:"url"`
	RequestHeaders  map[string]string `json:"requestHeaders"`
	RequestBody     string            `json:"requestBody"`
	ResponseStatus  int               `json:"responseStatus"`
	ResponseHeaders map[string]string `json:"responseHeaders"`
	ResponseTimeMs  int64             `json:"responseTimeMs"`
	ResponseBody    string            `json:"responseBody"`
	Error           string            `json:"error"`
}

// ResultGroup is a labeled count in the diagnostics panel.
type ResultGroup struct {
	Label   string
	Count   int
	Percent float64
}

// LatencyBucket is one bar of the latency distribution.
type LatencyBucket struct {
	Label   string
	Count   int
	Percent float64
}

// ResultStats aggregates a set of traces for the diagnostics panel.
type ResultStats struct {
	Total          int
	Success        int
	Failed         int
	SuccessRate    float64
	FailureRate    float64
	AvgLatencyMs   float64
	P90LatencyMs   int64
	P99LatencyMs   int64
	Slowest        *Trace
	ErrorGroups    []ResultGroup
	StatusGroups   []ResultGroup
	LatencyBuckets []LatencyBucket
	SlowestTraces  []Trace
}

// BuildResultStats computes summary, diagnostics, and slowest traces.
func BuildResultStats(traces []Trace) ResultStats {
	latencies := make([]int64, len(traces))
	var totalLatency int64
	var success int
	var slowest *Trace
	for i := range traces {
		trace := &traces[i]
		latencies[i] = trace.ResponseTimeMs
		totalLatency += trace.ResponseTimeMs
		if trace.Success {
			success++
		}
		if slowest == nil || trace.ResponseTimeMs > slowest.ResponseTimeMs {
			slowest = trace
		}
	}
	slices.Sort(latencies)

	total := len(traces)
	failed := total - success
	stats := ResultStats{
		Total:          total,
		Success:        success,
		Failed:         failed,
		SuccessRate:    percentOf(success, total),
		FailureRate:    percentOf(failed, total),
		AvgLatencyMs:   0,
		P90LatencyMs:   percentile(latencies, 0.9),
		P99LatencyMs:   percentile(latencies, 0.99),
		Slowest:        slowest,
		ErrorGroups:    groupTraces(filterFailed(traces), errorLabel),
		StatusGroups:   groupTraces(traces, statusLabel),
		LatencyBuckets: buildLatencyBuckets(traces),
		SlowestTraces:  slowestTraces(traces, 5),
	}
	if total > 0 {
		stats.AvgLatencyMs = float64(totalLatency) / float64(total)
	}
	return stats
}

// FilterTraces applies the outcome, status, and search filters with no
// latency range constraint.
func FilterTraces(traces []Trace, filter TraceFilter, search string, status string) []Trace {
	return QueryTraces(traces, TraceQuery{
		LatencyRange: LatencyRangeAll,
		Search:       search,
		Sort:         TraceSortLatest,
		Status:       status,
		TraceFilter:  filter,
	})
}

// QueryTraces filters and sorts traces for the results table.
func QueryTraces(traces []Trace, query TraceQuery) []Trace {
	search := strings.ToLower(strings.TrimSpace(query.Search))
	filtered := make([]Trace, 0, len(traces))
	for _, trace := range traces {
		if query.TraceFilter == TraceFilterFailed && trace.Success {
			continue
		}
		if query.TraceFilter == TraceFilterSuccess && !trace.Success {
			continue
		}
		if query.Status != "all" && statusLabel(trace) != query.Status {
			continue
		}
		if !matchesLatencyRange(trace, query.LatencyRange) {
			continue
		}
		if search != "" &&
			!strings.Contains(strings.ToLower(trace.URL), search) &&
			!strings.Contains(strings.ToLower(trace.Error), search) {
			continue
		}
		filtered = append(filtered, trace)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		return compareTraces(filtered[i], filtered[j], query.Sort) < 0
	})
	return filtered
}

func filterFailed(traces []Trace) []Trace {
	failed := make([]Trace, 0, len(traces))
	for _, trace := range traces {
		if !trace.Success {
			failed = append(failed, trace)
		}
	}
	return failed
}

func statusLabel(trace Trace) string {
	if trace.ResponseStatus == 0 {
		return "ERR"
	}
	return strconv.Itoa(trace.ResponseStatus)
}

func errorLabel(trace Trace) string {
	if trace.Error != "" {
		return trace.Error
	}
	return "HTTP " + statusLabel(trace)
}

func matchesLatencyRange(trace Trace, latencyRange LatencyRangeFilter) bool {
	switch latencyRange {
	case LatencyRangeFast:
		return trace.ResponseTimeMs <= 100
	case LatencyRangeNormal:
		return trace.ResponseTimeMs > 100 && trace.ResponseTimeMs <= 300
	case LatencyRangeSlow:
		return trace.ResponseTimeMs > 300
	default:
		return true
	}
}

func compareTraces(a, b Trace, traceSort TraceSort) int {
	switch traceSort {
	case TraceSortLatencyDesc:
		return cmp.Compare(b.ResponseTimeMs, a.ResponseTimeMs)
	case TraceSortLatencyAsc:
		return cmp.Compare(a.ResponseTimeMs, b.ResponseTimeMs)
	case TraceSortStatusAsc:
		return strings.Compare(statusLabel(a), statusLabel(b))
	default:
		return 0
	}
}

func groupTraces(traces []Trace, labelFor func(Trace) string) []ResultGroup {
	counts := make(map[string]int, len(traces))
	labels := make([]string, 0, len(traces))
	for _, trace := range traces {
		label := labelFor(trace)
		if _, ok := counts[label]; !ok {
			labels = append(labels, label)
		}
		counts[label]++
	}
	groups := make([]ResultGroup, 0, len(counts))
	for _, label := range labels {
		groups = append(groups, ResultGroup{
			Label:   label,
			Count:   counts[label],
			Percent: percentOf(counts[label], len(traces)),
		})
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].Count != groups[j].Count {
			return groups[i].Count > groups[j].Count
		}
		return groups[i].Label < groups[j].Label
	})
	return groups
}

func buildLatencyBuckets(traces []Trace) []LatencyBucket {
	buckets := []struct {
		label string
		max   int64
	}{
		{label: "0-50ms", max: 50},
		{label: "51-100ms", max: 100},
		{label: "101-300ms", max: 300},
		{label: "301-1000ms", max: 1000},
		{label: ">1000ms", max: math.MaxInt64},
	}
	counts := make([]int, len(buckets))
	for _, trace := range traces {
		for i := range buckets {
			if trace.ResponseTimeMs <= buckets[i].max {
				counts[i]++
				break
			}
		}
	}
	result := make([]LatencyBucket, 0, len(buckets))
	for i, bucket := range buckets {
		result = append(result, LatencyBucket{
			Label:   bucket.label,
			Count:   counts[i],
			Percent: percentOf(counts[i], len(traces)),
		})
	}
	return result
}

func slowestTraces(traces []Trace, limit int) []Trace {
	sorted := make([]Trace, len(traces))
	copy(sorted, traces)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].ResponseTimeMs > sorted[j].ResponseTimeMs
	})
	if len(sorted) > limit {
		sorted = sorted[:limit]
	}
	return sorted
}

func percentile(sorted []int64, rank float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	index := int(math.Ceil(float64(len(sorted))*rank)) - 1
	if index < 0 {
		index = 0
	}
	if index > len(sorted)-1 {
		index = len(sorted) - 1
	}
	return sorted[index]
}

func percentOf(count, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(count) / float64(total) * 100
}
