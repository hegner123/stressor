package metrics

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/hegner123/stressor/internal/config"
)

// TestSnapshot_JSONRoundTrip verifies that all Snapshot fields serialize
// with correct JSON keys and survive a marshal/unmarshal cycle.
func TestSnapshot_JSONRoundTrip(t *testing.T) {
	snap := Snapshot{
		TestID:         "01HXYZ",
		Phase:          "complete",
		StartTime:      time.Date(2026, 3, 14, 10, 0, 0, 0, time.UTC),
		EndTime:        time.Date(2026, 3, 14, 10, 1, 0, 0, time.UTC),
		Duration:       config.HumanDuration{Duration: 60 * time.Second},
		WarmupDuration: config.HumanDuration{Duration: 10 * time.Second},
		TotalRequests:  5000,
		TotalErrors:    23,
		ErrorRate:      0.0046,
		TargetRPS:      100.0,
		ActualRPS:      99.5,
		Latency: LatencyStats{
			P50:  4200,
			P95:  12100,
			P99:  28400,
			P999: 142300,
			Max:  312100,
			Mean: 8500,
			Min:  1200,
		},
		StatusCodes: map[int]int64{200: 4950, 404: 27, 500: 23},
		Errors:      map[string]int64{"timeout": 15, "connection_refused": 8},
		TimeSeries: []TimeSeriesBucket{
			{
				Timestamp: time.Date(2026, 3, 14, 10, 0, 11, 0, time.UTC),
				Requests:  100,
				Errors:    2,
				P50:       4000,
				P99:       25000,
				IsWarmup:  false,
			},
		},
	}

	b, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var snap2 Snapshot
	if err := json.Unmarshal(b, &snap2); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if snap2.TestID != snap.TestID {
		t.Errorf("TestID = %q, want %q", snap2.TestID, snap.TestID)
	}
	if snap2.TotalRequests != snap.TotalRequests {
		t.Errorf("TotalRequests = %d, want %d", snap2.TotalRequests, snap.TotalRequests)
	}
	if snap2.Latency.P99 != snap.Latency.P99 {
		t.Errorf("Latency.P99 = %d, want %d", snap2.Latency.P99, snap.Latency.P99)
	}
	if len(snap2.StatusCodes) != len(snap.StatusCodes) {
		t.Errorf("StatusCodes len = %d, want %d", len(snap2.StatusCodes), len(snap.StatusCodes))
	}
	if len(snap2.TimeSeries) != 1 {
		t.Errorf("TimeSeries len = %d, want 1", len(snap2.TimeSeries))
	}

	// Verify JSON keys exist in output.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatalf("unmarshal to map: %v", err)
	}
	for _, key := range []string{"test_id", "phase", "start_time", "end_time", "duration", "warmup_duration", "total_requests", "total_errors", "error_rate", "target_rps", "actual_rps", "latency", "status_codes", "errors", "time_series"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("missing JSON key %q", key)
		}
	}
}
