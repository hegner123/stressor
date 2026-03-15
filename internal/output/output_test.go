package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hegner123/stressor/internal/config"
	"github.com/hegner123/stressor/internal/metrics"
)

// TestLiveWriter_TTY verifies that TTY mode produces output with expected fields.
func TestLiveWriter_TTY(t *testing.T) {
	var buf bytes.Buffer
	lw := NewLiveWriter(&buf, true)
	lw.Update(15*time.Second, 1520, 101.2, 5, 12400)

	out := buf.String()
	if !strings.Contains(out, "elapsed=") {
		t.Errorf("output missing elapsed=: %q", out)
	}
	if !strings.Contains(out, "requests=1520") {
		t.Errorf("output missing requests=1520: %q", out)
	}
	if !strings.Contains(out, "rps=101.2") {
		t.Errorf("output missing rps=101.2: %q", out)
	}
}

// TestLiveWriter_NonTTY verifies that non-TTY mode produces no output.
func TestLiveWriter_NonTTY(t *testing.T) {
	var buf bytes.Buffer
	lw := NewLiveWriter(&buf, false)
	lw.Update(15*time.Second, 1520, 101.2, 5, 12400)

	if buf.Len() != 0 {
		t.Errorf("expected no output in non-TTY mode, got %q", buf.String())
	}
}

// TestWriteJSON verifies JSON output round-trips correctly.
func TestWriteJSON(t *testing.T) {
	snap := metrics.Snapshot{
		TestID:        "test-json-001",
		Phase:         "complete",
		TotalRequests: 100,
		Duration:      config.HumanDuration{Duration: 10 * time.Second},
		StatusCodes:   map[int]int64{200: 100},
		Errors:        map[string]int64{},
	}

	var buf bytes.Buffer
	if err := WriteJSON(&buf, snap); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}

	var snap2 metrics.Snapshot
	if err := json.Unmarshal(buf.Bytes(), &snap2); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if snap2.TestID != "test-json-001" {
		t.Errorf("TestID = %q, want test-json-001", snap2.TestID)
	}
	if snap2.TotalRequests != 100 {
		t.Errorf("TotalRequests = %d, want 100", snap2.TotalRequests)
	}
}
