package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

// HumanDuration wraps time.Duration with human-readable JSON marshaling.
// Accepts strings like "30s", "5m", "1h30m" instead of nanosecond integers.
type HumanDuration struct {
	Duration time.Duration
}

func (d HumanDuration) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.Duration.String())
}

func (d *HumanDuration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("HumanDuration: expected a string like \"30s\", got %s", string(b))
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("HumanDuration: %w", err)
	}
	d.Duration = parsed
	return nil
}

func (d HumanDuration) String() string {
	return d.Duration.String()
}

// Hostname is a validated target hostname with scheme, optional port, and no path.
type Hostname string

// Valid returns true if the hostname passes all validation rules.
func (h Hostname) Valid() bool {
	return h.Validate() == nil
}

// Validate checks all hostname rules and returns a descriptive error on failure.
func (h Hostname) Validate() error {
	s := string(h)
	if s == "" {
		return fmt.Errorf("hostname: empty")
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		return fmt.Errorf("hostname: scheme required (http:// or https://), got %q", s)
	}
	u, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf("hostname: %w", err)
	}
	if u.Host == "" {
		return fmt.Errorf("hostname: empty after scheme in %q", s)
	}
	if u.Path != "" && u.Path != "/" {
		return fmt.Errorf("hostname: must not contain a path (path belongs in Endpoint), got %q", u.Path)
	}
	return nil
}

// Normalized returns the hostname with any trailing slash stripped.
func (h Hostname) Normalized() string {
	return strings.TrimRight(string(h), "/")
}

// TestID uniquely identifies a test run. ULID-based, sortable by creation time.
type TestID string

// NewTestID generates a new ULID-based test ID.
func NewTestID() TestID {
	return TestID(ulid.Make().String())
}

// Rate represents target requests per second. Must be > 0.
type Rate int

// Valid returns true if the rate is positive.
func (r Rate) Valid() bool {
	return r > 0
}

// Concurrency represents the number of concurrent worker goroutines. Must be > 0.
type Concurrency int

// Valid returns true if the concurrency is positive.
func (c Concurrency) Valid() bool {
	return c > 0
}

// TestPhase indicates the current phase of a test run.
type TestPhase string

const (
	PhaseConfiguring TestPhase = "configuring"
	PhaseWarmup      TestPhase = "warmup"
	PhaseRunning     TestPhase = "running"
	PhaseDraining    TestPhase = "draining"
	PhaseComplete    TestPhase = "complete"
	PhaseFailed      TestPhase = "failed"
	PhaseCancelled   TestPhase = "cancelled"
)
