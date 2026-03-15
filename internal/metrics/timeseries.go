package metrics

import "sync"

// TimeSeries records per-second metric buckets with warmup boundary tracking.
type TimeSeries struct {
	mu             sync.Mutex
	buckets        []TimeSeriesBucket
	warmupEndIndex int // Index of first measurement bucket. -1 means warmup not ended.
}

// NewTimeSeries creates a time series with pre-allocated capacity.
func NewTimeSeries(capacity int) *TimeSeries {
	return &TimeSeries{
		buckets:        make([]TimeSeriesBucket, 0, capacity),
		warmupEndIndex: -1,
	}
}

// RecordBucket appends a per-second bucket to the time series.
func (ts *TimeSeries) RecordBucket(bucket TimeSeriesBucket) {
	ts.mu.Lock()
	ts.buckets = append(ts.buckets, bucket)
	ts.mu.Unlock()
}

// MarkWarmupEnd records that warmup completed. The partial bucket at
// the boundary is discarded — the next full bucket will be the first
// measurement bucket.
func (ts *TimeSeries) MarkWarmupEnd() {
	ts.mu.Lock()
	// The next bucket recorded after this call is the first measurement bucket.
	// Current length + 1 skips the partial boundary bucket.
	ts.warmupEndIndex = len(ts.buckets) + 1
	ts.mu.Unlock()
}

// Buckets returns only the measurement buckets (warmup excluded).
// If warmup was never marked, all buckets are returned.
func (ts *TimeSeries) Buckets() []TimeSeriesBucket {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	if ts.warmupEndIndex < 0 {
		result := make([]TimeSeriesBucket, len(ts.buckets))
		copy(result, ts.buckets)
		return result
	}

	if ts.warmupEndIndex >= len(ts.buckets) {
		return nil
	}

	measurement := ts.buckets[ts.warmupEndIndex:]
	result := make([]TimeSeriesBucket, len(measurement))
	copy(result, measurement)
	return result
}
