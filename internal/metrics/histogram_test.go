package metrics

import (
	"testing"
)

// TestNewHistogram_RecordAndPercentiles verifies that the HDR histogram
// records values and returns sensible percentiles.
func TestNewHistogram_RecordAndPercentiles(t *testing.T) {
	h := NewHistogram()

	values := []int64{100, 500, 1000, 2000, 5000}
	for _, v := range values {
		if err := h.RecordValue(v); err != nil {
			t.Fatalf("RecordValue(%d): %v", v, err)
		}
	}

	p50 := h.ValueAtPercentile(50.0)
	if p50 < 100 || p50 > 5000 {
		t.Errorf("p50 = %d, expected between 100 and 5000", p50)
	}

	if h.Min() != 100 {
		t.Errorf("Min() = %d, want 100", h.Min())
	}
	if h.Max() < 4900 {
		t.Errorf("Max() = %d, expected >= 4900 (close to 5000)", h.Max())
	}
	if h.Mean() < 100 {
		t.Errorf("Mean() = %f, expected > 100", h.Mean())
	}
}
