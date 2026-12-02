package workbench

import (
	"math/rand"
	"sort"
	"testing"
	"time"

	"gmeter/internal/collector"
	"gmeter/internal/reporter"
)

func reporterPercentiles(values []int64) (int64, int64, int64) {
	if len(values) == 0 {
		return 0, 0, 0
	}
	requests := make([]collector.RequestRecord, 0, len(values))
	for _, value := range values {
		requests = append(requests, collector.RequestRecord{ResponseTimeMs: value})
	}
	records := []collector.ThreadRecord{{
		ThreadId:    0,
		LoopResults: []collector.LoopRecord{{LoopIndex: 0, Requests: requests}},
	}}
	summary := reporter.Generate(records, 0).Summary
	return summary.P50ResponseTimeMs, summary.P90ResponseTimeMs, summary.P99ResponseTimeMs
}

func TestHistogramMatchesReporterPercentiles(t *testing.T) {
	random := rand.New(rand.NewSource(42))
	randomValues := make([]int64, 200)
	for i := range randomValues {
		randomValues[i] = int64(random.Intn(5000))
	}

	tests := []struct {
		name   string
		values []int64
	}{
		{name: "empty"},
		{name: "single", values: []int64{42}},
		{name: "plan example", values: []int64{24, 340, 1200}},
		{name: "duplicates", values: []int64{5, 5, 5, 9, 9, 20}},
		{name: "even count", values: []int64{10, 20}},
		{name: "outliers", values: []int64{1, 2, 3, 1000}},
		{name: "random histogram", values: randomValues},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			histogram := &LatencyHistogram{}
			for _, value := range tt.values {
				histogram.Add(value)
			}
			wantP50, wantP90, wantP99 := reporterPercentiles(tt.values)
			if got := histogram.Percentile(50); got != wantP50 {
				t.Errorf("P50 = %d, want %d", got, wantP50)
			}
			if got := histogram.Percentile(90); got != wantP90 {
				t.Errorf("P90 = %d, want %d", got, wantP90)
			}
			if got := histogram.Percentile(99); got != wantP99 {
				t.Errorf("P99 = %d, want %d", got, wantP99)
			}
		})
	}
}

func TestHistogramPlanExampleUsesIntegerRank(t *testing.T) {
	histogram := &LatencyHistogram{}
	for _, value := range []int64{24, 340, 1200} {
		histogram.Add(value)
	}
	if got := histogram.Percentile(90); got != 340 {
		t.Errorf("P90 = %d, want 340", got)
	}
	if got := histogram.Percentile(99); got != 340 {
		t.Errorf("P99 = %d, want 340", got)
	}
}

func TestHistogramKeepsDistinctBucketsOnly(t *testing.T) {
	histogram := &LatencyHistogram{}
	for _, value := range []int64{5, 5, 5, 9, 9} {
		histogram.Add(value)
	}
	if len(histogram.counts) != 2 {
		t.Errorf("bucket count = %d, want 2 distinct latency buckets", len(histogram.counts))
	}
	histogram.Merge(&LatencyHistogram{})
	if got := histogram.Percentile(50); got != 5 {
		t.Errorf("P50 after empty merge = %d, want 5", got)
	}
}

func TestHistogramMergePreservesPercentiles(t *testing.T) {
	left := &LatencyHistogram{}
	right := &LatencyHistogram{}
	var values []int64
	for _, value := range []int64{1, 1000} {
		left.Add(value)
		values = append(values, value)
	}
	for _, value := range []int64{500, 2, 2} {
		right.Add(value)
		values = append(values, value)
	}
	left.Merge(right)
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	wantP50, wantP90, wantP99 := reporterPercentiles(values)
	if got := left.Percentile(50); got != wantP50 {
		t.Errorf("merged P50 = %d, want %d", got, wantP50)
	}
	if got := left.Percentile(90); got != wantP90 {
		t.Errorf("merged P90 = %d, want %d", got, wantP90)
	}
	if got := left.Percentile(99); got != wantP99 {
		t.Errorf("merged P99 = %d, want %d", got, wantP99)
	}
}

func BenchmarkHistogramDuplicateBuckets(b *testing.B) {
	histogram := &LatencyHistogram{}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		histogram.Add(int64(i % 10))
	}
}

func BenchmarkHistogramSpreadBuckets(b *testing.B) {
	histogram := &LatencyHistogram{}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		histogram.Add(int64(i))
	}
	_ = histogram.Percentile(90)
}

func BenchmarkLoadStatsAdd(b *testing.B) {
	stats := newLoadStats()
	outcome := AttemptResult{Category: CategoryHTTPFailure, Reason: ReasonHTTPStatus}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		stats.add(500, outcome, int64(i%50))
	}
	_ = stats.summary(time.Second)
}
