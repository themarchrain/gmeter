package workspace

import (
	"math"
	"testing"
)

func sampleTraces() []Trace {
	return []Trace{
		{
			ThreadID: 0, LoopIndex: 0, RequestIndex: 0,
			Success: true, Method: "GET", URL: "https://example.com/fast",
			ResponseStatus: 200, ResponseTimeMs: 24, ResponseBody: "ok",
		},
		{
			ThreadID: 1, LoopIndex: 0, RequestIndex: 0,
			Success: false, Method: "GET", URL: "https://example.com/fail",
			ResponseStatus: 503, ResponseTimeMs: 340, Error: "upstream unavailable",
		},
		{
			ThreadID: 2, LoopIndex: 1, RequestIndex: 0,
			Success: true, Method: "POST", URL: "https://example.com/slow",
			ResponseStatus: 200, ResponseTimeMs: 1200, ResponseBody: "ok",
		},
	}
}

func TestBuildResultStats(t *testing.T) {
	stats := BuildResultStats(sampleTraces())

	if stats.Total != 3 || stats.Success != 2 || stats.Failed != 1 {
		t.Errorf("counts = %d/%d/%d", stats.Total, stats.Success, stats.Failed)
	}
	assertFloat(t, "success rate", stats.SuccessRate, 66.666666, 0.001)
	assertFloat(t, "failure rate", stats.FailureRate, 33.333333, 0.001)
	assertFloat(t, "avg latency", stats.AvgLatencyMs, 521.333333, 0.001)
	if stats.P90LatencyMs != 1200 || stats.P99LatencyMs != 1200 {
		t.Errorf("percentiles = %d/%d", stats.P90LatencyMs, stats.P99LatencyMs)
	}
	if stats.Slowest == nil || stats.Slowest.URL != "https://example.com/slow" {
		t.Errorf("slowest = %+v", stats.Slowest)
	}

	assertGroups(t, "status groups", stats.StatusGroups, []ResultGroup{
		{Label: "200", Count: 2, Percent: 66.666666},
		{Label: "503", Count: 1, Percent: 33.333333},
	})
	assertGroups(t, "error groups", stats.ErrorGroups, []ResultGroup{
		{Label: "upstream unavailable", Count: 1, Percent: 100},
	})

	wantBuckets := []struct {
		label string
		count int
	}{
		{"0-50ms", 1}, {"51-100ms", 0}, {"101-300ms", 0}, {"301-1000ms", 1}, {">1000ms", 1},
	}
	if len(stats.LatencyBuckets) != len(wantBuckets) {
		t.Fatalf("buckets = %+v", stats.LatencyBuckets)
	}
	for i, want := range wantBuckets {
		got := stats.LatencyBuckets[i]
		if got.Label != want.label || got.Count != want.count {
			t.Errorf("bucket %d = %+v, want %s/%d", i, got, want.label, want.count)
		}
	}

	wantSlowest := []int64{1200, 340, 24}
	if len(stats.SlowestTraces) != len(wantSlowest) {
		t.Fatalf("slowest traces = %+v", stats.SlowestTraces)
	}
	for i, want := range wantSlowest {
		if got := stats.SlowestTraces[i].ResponseTimeMs; got != want {
			t.Errorf("slowest[%d] = %d, want %d", i, got, want)
		}
	}
}

func TestBuildResultStatsEmpty(t *testing.T) {
	stats := BuildResultStats(nil)

	if stats.Total != 0 || stats.SuccessRate != 0 || stats.FailureRate != 0 || stats.AvgLatencyMs != 0 {
		t.Errorf("stats = %+v", stats)
	}
	if stats.Slowest != nil {
		t.Errorf("slowest = %+v, want nil", stats.Slowest)
	}
	if stats.ErrorGroups == nil || stats.StatusGroups == nil || stats.SlowestTraces == nil {
		t.Error("groups should be empty slices, not nil")
	}
	if len(stats.LatencyBuckets) != 5 {
		t.Errorf("buckets = %+v", stats.LatencyBuckets)
	}
	for _, bucket := range stats.LatencyBuckets {
		if bucket.Count != 0 || bucket.Percent != 0 {
			t.Errorf("bucket = %+v, want zero", bucket)
		}
	}
}

func TestBuildResultStatsLabels(t *testing.T) {
	stats := BuildResultStats([]Trace{
		{Success: false, ResponseStatus: 0, ResponseTimeMs: 10},
		{Success: false, ResponseStatus: 503, ResponseTimeMs: 20},
	})

	assertGroups(t, "status groups", stats.StatusGroups, []ResultGroup{
		{Label: "503", Count: 1, Percent: 50},
		{Label: "ERR", Count: 1, Percent: 50},
	})
	assertGroups(t, "error groups", stats.ErrorGroups, []ResultGroup{
		{Label: "HTTP 503", Count: 1, Percent: 50},
		{Label: "HTTP ERR", Count: 1, Percent: 50},
	})
}

func TestFilterTraces(t *testing.T) {
	filtered := FilterTraces(sampleTraces(), TraceFilterFailed, "upstream", "503")

	if len(filtered) != 1 {
		t.Fatalf("filtered = %+v", filtered)
	}
	if filtered[0].URL != "https://example.com/fail" {
		t.Errorf("url = %q", filtered[0].URL)
	}
}

func TestQueryTracesFiltersByLatencyAndSorts(t *testing.T) {
	filtered := QueryTraces(sampleTraces(), TraceQuery{
		LatencyRange: LatencyRangeSlow,
		Search:       "",
		Sort:         TraceSortLatencyDesc,
		Status:       "all",
		TraceFilter:  TraceFilterAll,
	})

	if len(filtered) != 2 || filtered[0].ResponseTimeMs != 1200 || filtered[1].ResponseTimeMs != 340 {
		t.Errorf("filtered = %+v", filtered)
	}
}

func TestQueryTracesLatencyRangeBoundaries(t *testing.T) {
	traces := []Trace{
		{ResponseTimeMs: 50}, {ResponseTimeMs: 100},
		{ResponseTimeMs: 101}, {ResponseTimeMs: 300},
		{ResponseTimeMs: 301},
	}
	tests := []struct {
		latencyRange LatencyRangeFilter
		want         []int64
	}{
		{LatencyRangeAll, []int64{50, 100, 101, 300, 301}},
		{LatencyRangeFast, []int64{50, 100}},
		{LatencyRangeNormal, []int64{101, 300}},
		{LatencyRangeSlow, []int64{301}},
	}
	for _, test := range tests {
		t.Run(string(test.latencyRange), func(t *testing.T) {
			filtered := QueryTraces(traces, TraceQuery{LatencyRange: test.latencyRange, Sort: TraceSortLatest, Status: "all"})
			if len(filtered) != len(test.want) {
				t.Fatalf("filtered = %+v, want %v", filtered, test.want)
			}
			for i, want := range test.want {
				if filtered[i].ResponseTimeMs != want {
					t.Errorf("filtered[%d] = %d, want %d", i, filtered[i].ResponseTimeMs, want)
				}
			}
		})
	}
}

func TestQueryTracesStatusAndSearch(t *testing.T) {
	traces := []Trace{
		{URL: "https://example.com/A", ResponseStatus: 200, ResponseTimeMs: 1},
		{URL: "https://example.com/B", ResponseStatus: 0, ResponseTimeMs: 2, Error: "dial tcp timeout"},
	}

	byStatus := QueryTraces(traces, TraceQuery{LatencyRange: LatencyRangeAll, Sort: TraceSortLatest, Status: "ERR"})
	if len(byStatus) != 1 || byStatus[0].URL != "https://example.com/B" {
		t.Errorf("status filter = %+v", byStatus)
	}

	bySearch := QueryTraces(traces, TraceQuery{LatencyRange: LatencyRangeAll, Sort: TraceSortLatest, Status: "all", Search: "  TIMEOUT "})
	if len(bySearch) != 1 || bySearch[0].URL != "https://example.com/B" {
		t.Errorf("search filter = %+v", bySearch)
	}

	byURL := QueryTraces(traces, TraceQuery{LatencyRange: LatencyRangeAll, Sort: TraceSortLatest, Status: "all", Search: "/a"})
	if len(byURL) != 1 || byURL[0].URL != "https://example.com/A" {
		t.Errorf("url search = %+v", byURL)
	}
}

func TestQueryTracesSorts(t *testing.T) {
	traces := []Trace{
		{ResponseStatus: 503, ResponseTimeMs: 10},
		{ResponseStatus: 200, ResponseTimeMs: 30},
		{ResponseStatus: 200, ResponseTimeMs: 20},
	}

	asc := QueryTraces(traces, TraceQuery{LatencyRange: LatencyRangeAll, Sort: TraceSortLatencyAsc, Status: "all"})
	if asc[0].ResponseTimeMs != 10 || asc[1].ResponseTimeMs != 20 || asc[2].ResponseTimeMs != 30 {
		t.Errorf("latency asc = %+v", asc)
	}

	status := QueryTraces(traces, TraceQuery{LatencyRange: LatencyRangeAll, Sort: TraceSortStatusAsc, Status: "all"})
	if status[0].ResponseStatus != 200 || status[2].ResponseStatus != 503 {
		t.Errorf("status asc = %+v", status)
	}

	latest := QueryTraces(traces, TraceQuery{LatencyRange: LatencyRangeAll, Sort: TraceSortLatest, Status: "all"})
	for i, want := range traces {
		if latest[i].ResponseTimeMs != want.ResponseTimeMs {
			t.Errorf("latest order changed at %d: %+v", i, latest)
		}
	}
}

func TestSlowestTracesLimit(t *testing.T) {
	traces := make([]Trace, 0, 7)
	for i := 0; i < 7; i++ {
		traces = append(traces, Trace{ResponseTimeMs: int64(i * 10)})
	}
	slowest := slowestTraces(traces, 5)
	if len(slowest) != 5 {
		t.Fatalf("slowest = %d, want 5", len(slowest))
	}
	if slowest[0].ResponseTimeMs != 60 || slowest[4].ResponseTimeMs != 20 {
		t.Errorf("slowest = %+v", slowest)
	}
}

func TestPercentile(t *testing.T) {
	values := []int64{10, 20, 30, 40}
	if got := percentile(values, 0.5); got != 20 {
		t.Errorf("p50 = %d, want 20", got)
	}
	if got := percentile(values, 0.9); got != 40 {
		t.Errorf("p90 = %d, want 40", got)
	}
	if got := percentile(nil, 0.9); got != 0 {
		t.Errorf("empty p90 = %d, want 0", got)
	}
}

func assertFloat(t *testing.T, name string, got, want, tolerance float64) {
	t.Helper()
	if math.Abs(got-want) > tolerance {
		t.Errorf("%s = %f, want %f", name, got, want)
	}
}

func assertGroups(t *testing.T, name string, got, want []ResultGroup) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %+v, want %+v", name, got, want)
	}
	for i := range want {
		if got[i].Label != want[i].Label || got[i].Count != want[i].Count {
			t.Errorf("%s[%d] = %+v, want %+v", name, i, got[i], want[i])
		}
		if math.Abs(got[i].Percent-want[i].Percent) > 0.001 {
			t.Errorf("%s[%d] percent = %f, want %f", name, i, got[i].Percent, want[i].Percent)
		}
	}
}
