package config

import (
	"encoding/json"
	"testing"
	"time"
)

// TestHumanDuration_RoundTrip verifies that HumanDuration marshals and
// unmarshals human-readable duration strings, rejecting nanosecond integers.
func TestHumanDuration_RoundTrip(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		want    time.Duration
		wantErr bool
	}{
		{name: "30 seconds", input: `"30s"`, want: 30 * time.Second},
		{name: "5 minutes", input: `"5m"`, want: 5 * time.Minute},
		{name: "1h30m", input: `"1h30m"`, want: 90 * time.Minute},
		{name: "invalid string", input: `"invalid"`, wantErr: true},
		{name: "nanosecond integer rejected", input: `30000000000`, wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var d HumanDuration
			err := json.Unmarshal([]byte(tc.input), &d)

			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for input %s, got nil", tc.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if d.Duration != tc.want {
				t.Fatalf("got %v, want %v", d.Duration, tc.want)
			}

			// Marshal back and verify round-trip.
			b, err := json.Marshal(d)
			if err != nil {
				t.Fatalf("marshal error: %v", err)
			}
			var d2 HumanDuration
			if err := json.Unmarshal(b, &d2); err != nil {
				t.Fatalf("re-unmarshal error: %v", err)
			}
			if d2.Duration != tc.want {
				t.Fatalf("round-trip: got %v, want %v", d2.Duration, tc.want)
			}
		})
	}
}

// TestHostname_Validate verifies hostname validation rules: scheme required,
// port allowed, trailing slash stripped, no path, not empty after scheme.
func TestHostname_Validate(t *testing.T) {
	cases := []struct {
		name    string
		host    Hostname
		valid   bool
		normVal string
	}{
		{name: "https valid", host: "https://example.com", valid: true, normVal: "https://example.com"},
		{name: "http valid", host: "http://example.com", valid: true, normVal: "http://example.com"},
		{name: "with port", host: "https://example.com:8080", valid: true, normVal: "https://example.com:8080"},
		{name: "trailing slash stripped", host: "https://example.com/", valid: true, normVal: "https://example.com"},
		{name: "no scheme", host: "example.com", valid: false},
		{name: "has path", host: "https://example.com/api", valid: false},
		{name: "empty after scheme", host: "https://", valid: false},
		{name: "empty", host: "", valid: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.host.Valid()
			if got != tc.valid {
				t.Fatalf("Valid() = %v, want %v (err: %v)", got, tc.valid, tc.host.Validate())
			}
			if tc.valid && tc.host.Normalized() != tc.normVal {
				t.Fatalf("Normalized() = %q, want %q", tc.host.Normalized(), tc.normVal)
			}
		})
	}
}

// TestTestID_Generation verifies that generated test IDs are 26 characters
// and lexicographically ordered when generated sequentially.
func TestTestID_Generation(t *testing.T) {
	id1 := NewTestID()
	id2 := NewTestID()

	if len(string(id1)) != 26 {
		t.Fatalf("expected 26-char ULID, got %d chars: %s", len(string(id1)), id1)
	}
	if len(string(id2)) != 26 {
		t.Fatalf("expected 26-char ULID, got %d chars: %s", len(string(id2)), id2)
	}
	if string(id1) >= string(id2) {
		t.Fatalf("expected id1 < id2 (lexicographic), got %s >= %s", id1, id2)
	}
}

// TestRate_Valid verifies that Rate must be positive.
func TestRate_Valid(t *testing.T) {
	cases := []struct {
		rate Rate
		want bool
	}{
		{100, true},
		{1, true},
		{0, false},
		{-1, false},
	}
	for _, tc := range cases {
		if got := tc.rate.Valid(); got != tc.want {
			t.Errorf("Rate(%d).Valid() = %v, want %v", tc.rate, got, tc.want)
		}
	}
}

// TestConcurrency_Valid verifies that Concurrency must be positive.
func TestConcurrency_Valid(t *testing.T) {
	cases := []struct {
		conc Concurrency
		want bool
	}{
		{10, true},
		{1, true},
		{0, false},
		{-1, false},
	}
	for _, tc := range cases {
		if got := tc.conc.Valid(); got != tc.want {
			t.Errorf("Concurrency(%d).Valid() = %v, want %v", tc.conc, got, tc.want)
		}
	}
}

// TestTestPhase_StringValues verifies that each phase constant has the
// expected string representation for JSON serialization.
func TestTestPhase_StringValues(t *testing.T) {
	phases := map[TestPhase]string{
		PhaseConfiguring: "configuring",
		PhaseWarmup:      "warmup",
		PhaseRunning:     "running",
		PhaseDraining:    "draining",
		PhaseComplete:    "complete",
		PhaseFailed:      "failed",
		PhaseCancelled:   "cancelled",
	}
	for phase, want := range phases {
		if string(phase) != want {
			t.Errorf("phase %v = %q, want %q", phase, string(phase), want)
		}
	}
}
