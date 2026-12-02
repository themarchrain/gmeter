package workbench

import "sort"

// LatencyHistogram keeps integer-millisecond latency frequencies.
type LatencyHistogram struct {
	counts map[int64]int
	total  int
	sum    int64
	min    int64
	max    int64
}

// Add records one latency sample.
func (h *LatencyHistogram) Add(ms int64) {
	if h.counts == nil {
		h.counts = make(map[int64]int)
	}
	if h.total == 0 || ms < h.min {
		h.min = ms
	}
	if h.total == 0 || ms > h.max {
		h.max = ms
	}
	h.counts[ms]++
	h.total++
	h.sum += ms
}

// Merge adds every sample from another histogram.
func (h *LatencyHistogram) Merge(other *LatencyHistogram) {
	if other == nil || other.total == 0 {
		return
	}
	if h.counts == nil {
		h.counts = make(map[int64]int, len(other.counts))
	}
	for value, count := range other.counts {
		if h.total == 0 || value < h.min {
			h.min = value
		}
		if h.total == 0 || value > h.max {
			h.max = value
		}
		h.counts[value] += count
		h.total += count
		h.sum += value * int64(count)
	}
}

// Percentile returns the integer-rank percentile in reporter order.
func (h *LatencyHistogram) Percentile(p int) int64 {
	if h.total == 0 {
		return 0
	}
	values := make([]int64, 0, len(h.counts))
	for value := range h.counts {
		values = append(values, value)
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	if len(values) == 1 {
		return values[0]
	}
	rank := (h.total-1)*p/100 + 1
	if rank >= h.total {
		rank = h.total - 1
	}
	cumulative := 0
	for _, value := range values {
		cumulative += h.counts[value]
		if cumulative >= rank {
			return value
		}
	}
	return values[len(values)-1]
}

// Count returns the number of recorded samples.
func (h *LatencyHistogram) Count() int {
	return h.total
}

// Average returns the mean latency, or zero for an empty histogram.
func (h *LatencyHistogram) Average() float64 {
	if h.total == 0 {
		return 0
	}
	return float64(h.sum) / float64(h.total)
}

// Bounds returns the minimum and maximum latency, both zero when empty.
func (h *LatencyHistogram) Bounds() (int64, int64) {
	if h.total == 0 {
		return 0, 0
	}
	return h.min, h.max
}
