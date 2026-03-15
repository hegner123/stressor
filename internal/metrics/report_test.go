package metrics

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hegner123/stressor/internal/config"
)

func testSnapshot() Snapshot {
	return Snapshot{
		TestID:         "test-report-001",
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
	}
}

// TestFormatHumanReport verifies that the human-readable report contains
// all expected sections and values.
func TestFormatHumanReport(t *testing.T) {
	report := FormatHumanReport(testSnapshot())

	required := []string{
		"Stress Test Results",
		"warmup: 10s excluded",
		"5000 total",
		"23 errors",
		"99.5 req/s",
		"target: 100",
		"p50",
		"p95",
		"p99",
		"p99.9",
		"max",
		"200",
		"404",
		"500",
		"timeout",
		"connection_refused",
	}

	for _, s := range required {
		if !strings.Contains(report, s) {
			t.Errorf("report missing %q:\n%s", s, report)
		}
	}
}

// TestFormatJSON verifies JSON round-trip of the snapshot.
func TestFormatJSON(t *testing.T) {
	snap := testSnapshot()

	b, err := FormatJSON(snap)
	if err != nil {
		t.Fatalf("FormatJSON: %v", err)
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
}
