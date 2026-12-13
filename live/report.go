package live

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

const (
	percentileP99Numerator   = 99
	percentileP99Denominator = 100
)

// ErrNoSamples is returned when summarizing an empty slice of latency samples.
var ErrNoSamples = errors.New("no latency samples recorded")

// LatencyStats holds summary statistics for a set of latency measurements.
type LatencyStats struct {
	// Count is the number of samples.
	Count int
	// Mean is the mean latency.
	Mean time.Duration
	// P50 is the median latency.
	P50 time.Duration
	// P99 is the 99th percentile latency.
	P99 time.Duration
	// Max is the largest latency.
	Max time.Duration
}

// SummarizeLatencies computes mean, p50, p99, and max without mutating the input slice.
func SummarizeLatencies(samples []time.Duration) (LatencyStats, error) {
	// Guard against empty inputs before indexing percentiles.
	n := len(samples)
	if n == 0 {
		return LatencyStats{}, ErrNoSamples
	}

	// Sort a private copy so callers retain their original sample order.
	sorted := slices.Clone(samples)
	slices.Sort(sorted)

	// Accumulate total duration to derive the arithmetic mean.
	var total time.Duration
	for _, d := range sorted {
		total += d
	}

	return LatencyStats{
		Count: n,
		Mean:  total / time.Duration(n),
		P50:   sorted[n/2],
		P99:   sorted[(n*percentileP99Numerator)/percentileP99Denominator],
		Max:   sorted[n-1],
	}, nil
}

// FormatReport renders latency statistics in a single summary line.
func FormatReport(label string, stats LatencyStats) string {
	return fmt.Sprintf(
		"%s: mean %v, p50 %v, p99 %v, max %v (%d runs)",
		label,
		stats.Mean,
		stats.P50,
		stats.P99,
		stats.Max,
		stats.Count,
	)
}
