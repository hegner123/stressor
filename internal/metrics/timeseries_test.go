package metrics

import (
	"testing"
	"time"
)

// TestNewTimeSeries_InitialState verifies that a new time series starts
// with zero buckets and the specified capacity.
func TestNewTimeSeries_InitialState(t *testing.T) {
	ts := NewTimeSeries(60)
	buckets := ts.Buckets()
	if len(buckets) != 0 {
		t.Errorf("len(Buckets()) = %d, want 0", len(buckets))
	}
	if cap(ts.buckets) != 60 {
		t.Errorf("cap = %d, want 60", cap(ts.buckets))
	}
}

// TestTimeSeries_WarmupExclusion verifies that warmup buckets and the
// partial boundary bucket are excluded from measurement results.
func TestTimeSeries_WarmupExclusion(t *testing.T) {
	ts := NewTimeSeries(10)
	base := time.Date(2026, 3, 14, 10, 0, 0, 0, time.UTC)

	// Record 5 warmup buckets.
	for i := range 5 {
		ts.RecordBucket(TimeSeriesBucket{
			Timestamp: base.Add(time.Duration(i) * time.Second),
			Requests:  10,
			IsWarmup:  true,
		})
	}

	// Mark warmup end. The next recorded bucket (the partial boundary)
	// will be skipped.
	ts.MarkWarmupEnd()

	// Record partial boundary bucket (discarded).
	ts.RecordBucket(TimeSeriesBucket{
		Timestamp: base.Add(5 * time.Second),
		Requests:  3, // partial second
		IsWarmup:  false,
	})

	// Record 3 measurement buckets.
	for i := range 3 {
		ts.RecordBucket(TimeSeriesBucket{
			Timestamp: base.Add(time.Duration(6+i) * time.Second),
			Requests:  100,
			IsWarmup:  false,
		})
	}

	buckets := ts.Buckets()
	if len(buckets) != 3 {
		t.Fatalf("len(Buckets()) = %d, want 3 (warmup and boundary excluded)", len(buckets))
	}

	// Verify the returned buckets are the measurement ones.
	for i, b := range buckets {
		if b.Requests != 100 {
			t.Errorf("bucket[%d].Requests = %d, want 100", i, b.Requests)
		}
		if b.IsWarmup {
			t.Errorf("bucket[%d].IsWarmup = true, want false", i)
		}
	}
}

// TestTimeSeries_NoWarmup verifies that when warmup is never marked,
// all buckets are returned.
func TestTimeSeries_NoWarmup(t *testing.T) {
	ts := NewTimeSeries(10)
	base := time.Date(2026, 3, 14, 10, 0, 0, 0, time.UTC)

	for i := range 5 {
		ts.RecordBucket(TimeSeriesBucket{
			Timestamp: base.Add(time.Duration(i) * time.Second),
			Requests:  50,
		})
	}

	buckets := ts.Buckets()
	if len(buckets) != 5 {
		t.Fatalf("len(Buckets()) = %d, want 5", len(buckets))
	}
}
