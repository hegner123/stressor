package metrics

import (
	"testing"
	"time"

	"github.com/hegner123/stressor/internal/config"
)

// TestNewCollector_InitialState verifies that a new collector starts with
// zero requests and initialized maps.
func TestNewCollector_InitialState(t *testing.T) {
	c := NewCollector()
	if c.totalRequests != 0 {
		t.Errorf("totalRequests = %d, want 0", c.totalRequests)
	}
	if c.statusCodes == nil {
		t.Fatal("statusCodes map is nil")
	}
	if c.errorsByType == nil {
		t.Fatal("errorsByType map is nil")
	}
}

// TestCollector_RecordRequest verifies that recording requests updates
// total counts and status code distribution.
func TestCollector_RecordRequest(t *testing.T) {
	c := NewCollector()

	c.RecordRequest(200, 1000)
	c.RecordRequest(200, 2000)
	c.RecordRequest(500, 5000)

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.totalRequests != 3 {
		t.Errorf("totalRequests = %d, want 3", c.totalRequests)
	}
	if c.statusCodes[200] != 2 {
		t.Errorf("statusCodes[200] = %d, want 2", c.statusCodes[200])
	}
	if c.statusCodes[500] != 1 {
		t.Errorf("statusCodes[500] = %d, want 1", c.statusCodes[500])
	}
}

// TestCollector_RecordError verifies error counting by category.
func TestCollector_RecordError(t *testing.T) {
	c := NewCollector()

	c.RecordError("timeout")
	c.RecordError("timeout")
	c.RecordError("dns_error")

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.totalErrors != 3 {
		t.Errorf("totalErrors = %d, want 3", c.totalErrors)
	}
	if c.totalRequests != 3 {
		t.Errorf("totalRequests = %d, want 3 (errors count as requests)", c.totalRequests)
	}
	if c.errorsByType["timeout"] != 2 {
		t.Errorf("errorsByType[timeout] = %d, want 2", c.errorsByType["timeout"])
	}
	if c.errorsByType["dns_error"] != 1 {
		t.Errorf("errorsByType[dns_error] = %d, want 1", c.errorsByType["dns_error"])
	}
}

// TestCollector_ResetForMeasurement verifies the double-buffer swap resets
// all counters and returns the old histogram.
func TestCollector_ResetForMeasurement(t *testing.T) {
	c := NewCollector()

	// Record 100 requests before reset.
	for i := range 100 {
		c.RecordRequest(200, int64(1000+i))
	}

	old := c.ResetForMeasurement()

	// Old histogram should have data.
	if old.TotalCount() != 100 {
		t.Errorf("old histogram count = %d, want 100", old.TotalCount())
	}

	// New state should be zeroed.
	c.mu.Lock()
	if c.totalRequests != 0 {
		t.Errorf("totalRequests after reset = %d, want 0", c.totalRequests)
	}
	c.mu.Unlock()

	// Record 10 more.
	for i := range 10 {
		c.RecordRequest(200, int64(500+i))
	}

	c.mu.Lock()
	if c.totalRequests != 10 {
		t.Errorf("totalRequests after 10 more = %d, want 10", c.totalRequests)
	}
	c.mu.Unlock()
}

// TestCollector_TakeSnapshot verifies that TakeSnapshot produces correct
// percentiles, RPS, and error rate from recorded data.
func TestCollector_TakeSnapshot(t *testing.T) {
	c := NewCollector()

	// Record 10 requests with known latencies.
	for i := range 10 {
		c.RecordRequest(200, int64((i+1)*1000))
	}
	// Record 2 errors.
	c.RecordError("timeout")
	c.RecordError("connection_refused")

	startTime := time.Now().Add(-10 * time.Second)
	snap := c.TakeSnapshot("test-001", config.PhaseRunning, startTime, 100.0, config.HumanDuration{})

	if snap.TestID != "test-001" {
		t.Errorf("TestID = %q, want %q", snap.TestID, "test-001")
	}
	if snap.Phase != "running" {
		t.Errorf("Phase = %q, want %q", snap.Phase, "running")
	}
	if snap.TotalRequests != 12 {
		t.Errorf("TotalRequests = %d, want 12", snap.TotalRequests)
	}
	if snap.TotalErrors != 2 {
		t.Errorf("TotalErrors = %d, want 2", snap.TotalErrors)
	}
	if snap.ErrorRate < 0.16 || snap.ErrorRate > 0.17 {
		t.Errorf("ErrorRate = %f, want ~0.1667", snap.ErrorRate)
	}
	if snap.ActualRPS <= 0 {
		t.Errorf("ActualRPS = %f, want > 0", snap.ActualRPS)
	}
	if snap.Latency.Min <= 0 {
		t.Errorf("Latency.Min = %d, want > 0", snap.Latency.Min)
	}
	if snap.Latency.Max <= snap.Latency.Min {
		t.Errorf("Latency.Max (%d) should be > Min (%d)", snap.Latency.Max, snap.Latency.Min)
	}
	if snap.Latency.P50 <= 0 {
		t.Errorf("Latency.P50 = %d, want > 0", snap.Latency.P50)
	}
	if snap.StatusCodes[200] != 10 {
		t.Errorf("StatusCodes[200] = %d, want 10", snap.StatusCodes[200])
	}
	if snap.Errors["timeout"] != 1 {
		t.Errorf("Errors[timeout] = %d, want 1", snap.Errors["timeout"])
	}
}
