package engine

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/hegner123/stressor/internal/config"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

// TestEngine_New_Preconditions verifies that New panics on invalid config.
func TestEngine_New_Preconditions(t *testing.T) {
	t.Run("zero rate panics", func(t *testing.T) {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic for zero rate")
			}
		}()
		New(config.TestConfig{Rate: 0, Concurrency: 1, Endpoint: "/test"}, testLogger())
	})

	t.Run("zero concurrency panics", func(t *testing.T) {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic for zero concurrency")
			}
		}()
		New(config.TestConfig{Rate: 10, Concurrency: 0, Endpoint: "/test"}, testLogger())
	})

	t.Run("valid config no panic", func(t *testing.T) {
		cfg := config.TestConfig{
			Host:        "http://localhost",
			Endpoint:    "/test",
			Method:      "GET",
			Rate:        10,
			Concurrency: 2,
			Duration:    config.HumanDuration{Duration: 5 * time.Second},
			Timeout:     config.HumanDuration{Duration: 5 * time.Second},
		}
		e := New(cfg, testLogger())
		if e == nil {
			t.Fatal("expected non-nil engine")
		}
	})
}

// TestEngine_Run_BasicExecution verifies end-to-end test execution against
// a test HTTP server.
func TestEngine_Run_BasicExecution(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	cfg := config.TestConfig{
		Host:             config.Hostname(srv.URL),
		Endpoint:         "/test",
		Method:           "GET",
		Rate:             10,
		Concurrency:      2,
		Duration:         config.HumanDuration{Duration: 2 * time.Second},
		Timeout:          config.HumanDuration{Duration: 5 * time.Second},
		ReuseConnections: true,
	}

	e := New(cfg, testLogger())
	snap, err := e.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if snap.TotalRequests <= 0 {
		t.Errorf("TotalRequests = %d, want > 0", snap.TotalRequests)
	}
	if snap.ActualRPS <= 0 {
		t.Errorf("ActualRPS = %f, want > 0", snap.ActualRPS)
	}
	if snap.Latency.P50 <= 0 {
		t.Errorf("Latency.P50 = %d, want > 0", snap.Latency.P50)
	}
	if snap.Phase != "complete" {
		t.Errorf("Phase = %q, want complete", snap.Phase)
	}
	if snap.StatusCodes[200] <= 0 {
		t.Errorf("StatusCodes[200] = %d, want > 0", snap.StatusCodes[200])
	}
}

// TestEngine_Run_WithWarmup verifies that warmup period resets metrics.
func TestEngine_Run_WithWarmup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()

	cfg := config.TestConfig{
		Host:             config.Hostname(srv.URL),
		Endpoint:         "/test",
		Method:           "GET",
		Rate:             20,
		Concurrency:      2,
		Duration:         config.HumanDuration{Duration: 3 * time.Second},
		Timeout:          config.HumanDuration{Duration: 5 * time.Second},
		Warmup:           config.HumanDuration{Duration: 1 * time.Second},
		ReuseConnections: true,
	}

	e := New(cfg, testLogger())
	snap, err := e.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if snap.WarmupDuration.Duration != 1*time.Second {
		t.Errorf("WarmupDuration = %v, want 1s", snap.WarmupDuration.Duration)
	}

	// After 1s warmup at rate 20, we'd expect ~20 warmup requests.
	// After reset, 2s of measurement at rate 20 should give ~40 requests.
	// The total should be closer to 40 than 60.
	if snap.TotalRequests > 55 {
		t.Errorf("TotalRequests = %d, expected closer to 40 (warmup reset should exclude ~20 warmup requests)", snap.TotalRequests)
	}
	if snap.TotalRequests < 10 {
		t.Errorf("TotalRequests = %d, expected at least 10 post-warmup requests", snap.TotalRequests)
	}
}

// TestEngine_Run_WithParams verifies URL template parameter substitution.
func TestEngine_Run_WithParams(t *testing.T) {
	var lastPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path + "?" + r.URL.RawQuery
		w.WriteHeader(200)
	}))
	defer srv.Close()

	cfg := config.TestConfig{
		Host:             config.Hostname(srv.URL),
		Endpoint:         "/api/{type}?limit={limit}",
		Method:           "GET",
		Rate:             5,
		Concurrency:      1,
		Duration:         config.HumanDuration{Duration: 1 * time.Second},
		Timeout:          config.HumanDuration{Duration: 5 * time.Second},
		ReuseConnections: true,
		Params: map[string]config.ParamPool{
			"type":  {Values: []string{"posts"}},
			"limit": {Values: []string{"10"}},
		},
	}

	e := New(cfg, testLogger())
	snap, err := e.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if snap.TotalRequests <= 0 {
		t.Fatalf("TotalRequests = 0, expected > 0")
	}

	// The last request should have substituted params.
	if lastPath != "/api/posts?limit=10" {
		t.Errorf("lastPath = %q, want /api/posts?limit=10", lastPath)
	}
}
