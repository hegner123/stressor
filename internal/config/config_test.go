package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestParamPool_Validate verifies mutual exclusivity of values/range,
// strategy defaults, and range ordering.
func TestParamPool_Validate(t *testing.T) {
	cases := []struct {
		name    string
		pool    ParamPool
		wantErr string
	}{
		{
			name: "values only valid",
			pool: ParamPool{Values: []string{"a", "b"}},
		},
		{
			name: "range only valid",
			pool: ParamPool{RangeMin: 1, RangeMax: 10},
		},
		{
			name:    "both set",
			pool:    ParamPool{Values: []string{"a"}, RangeMin: 1, RangeMax: 5},
			wantErr: "mutually exclusive",
		},
		{
			name:    "neither set",
			pool:    ParamPool{},
			wantErr: "either values or range",
		},
		{
			name:    "range max < min",
			pool:    ParamPool{RangeMin: 10, RangeMax: 5},
			wantErr: "range_max",
		},
		{
			name: "strategy defaults to sequential",
			pool: ParamPool{Values: []string{"x"}},
		},
		{
			name: "explicit sequential valid",
			pool: ParamPool{Values: []string{"x"}, Strategy: "sequential"},
		},
		{
			name: "random valid",
			pool: ParamPool{Values: []string{"x"}, Strategy: "random"},
		},
		{
			name:    "unknown strategy",
			pool:    ParamPool{Values: []string{"x"}, Strategy: "weighted"},
			wantErr: "unknown strategy",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.pool.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantErr)
			}
		})
	}
}

// TestResponseValidation_JSONRoundTrip verifies JSON serialization of
// ResponseValidation.
func TestResponseValidation_JSONRoundTrip(t *testing.T) {
	v := ResponseValidation{StatusCode: 200, BodyContains: "ok"}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var v2 ResponseValidation
	if err := json.Unmarshal(b, &v2); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if v2.StatusCode != 200 {
		t.Errorf("StatusCode = %d, want 200", v2.StatusCode)
	}
	if v2.BodyContains != "ok" {
		t.Errorf("BodyContains = %q, want %q", v2.BodyContains, "ok")
	}
}

// TestTestConfig_Validate verifies required fields, defaults, and multi-error
// reporting.
func TestTestConfig_Validate(t *testing.T) {
	// Helper to build a minimal valid config.
	validCfg := func() TestConfig {
		return TestConfig{
			Host:     "https://example.com",
			Endpoint: "/api/test",
			Rate:     100,
			Duration: HumanDuration{Duration: 30 * time.Second},
		}
	}

	t.Run("valid config passes", func(t *testing.T) {
		cfg := validCfg()
		if err := cfg.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("defaults applied", func(t *testing.T) {
		cfg := validCfg()
		cfg.Validate()
		if cfg.Method != "GET" {
			t.Errorf("Method = %q, want GET", cfg.Method)
		}
		if cfg.Concurrency != 10 {
			t.Errorf("Concurrency = %d, want 10", cfg.Concurrency)
		}
		if cfg.Timeout.Duration != 10*time.Second {
			t.Errorf("Timeout = %v, want 10s", cfg.Timeout.Duration)
		}
	})

	t.Run("missing host", func(t *testing.T) {
		cfg := validCfg()
		cfg.Host = ""
		err := cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), "host") {
			t.Fatalf("expected host error, got: %v", err)
		}
	})

	t.Run("missing rate", func(t *testing.T) {
		cfg := validCfg()
		cfg.Rate = 0
		err := cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), "rate") {
			t.Fatalf("expected rate error, got: %v", err)
		}
	})

	t.Run("missing duration", func(t *testing.T) {
		cfg := validCfg()
		cfg.Duration = HumanDuration{}
		err := cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), "duration") {
			t.Fatalf("expected duration error, got: %v", err)
		}
	})

	t.Run("body and body_file both set", func(t *testing.T) {
		cfg := validCfg()
		cfg.Body = "data"
		cfg.BodyFile = "file.json"
		err := cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
			t.Fatalf("expected mutual exclusivity error, got: %v", err)
		}
	})

	t.Run("body_file path traversal", func(t *testing.T) {
		cfg := validCfg()
		cfg.BodyFile = "../etc/passwd"
		err := cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), "..") {
			t.Fatalf("expected path traversal error, got: %v", err)
		}
	})

	t.Run("multiple errors at once", func(t *testing.T) {
		cfg := TestConfig{}
		err := cfg.Validate()
		if err == nil {
			t.Fatal("expected errors, got nil")
		}
		// Should contain at least host, rate, endpoint, and duration errors.
		msg := err.Error()
		for _, substr := range []string{"host", "rate", "endpoint", "duration"} {
			if !strings.Contains(msg, substr) {
				t.Errorf("error should mention %q: %s", substr, msg)
			}
		}
	})
}

// TestValidateServerBounds verifies server-mode parameter ceilings.
func TestValidateServerBounds(t *testing.T) {
	base := TestConfig{
		Rate:        100,
		Concurrency: 10,
		Duration:    HumanDuration{Duration: 30 * time.Second},
	}
	maxRate := Rate(1000)
	maxConc := Concurrency(100)
	maxDur := HumanDuration{Duration: time.Hour}

	t.Run("within bounds", func(t *testing.T) {
		if err := ValidateServerBounds(base, maxRate, maxConc, maxDur); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("rate exceeded", func(t *testing.T) {
		cfg := base
		cfg.Rate = 2000
		err := ValidateServerBounds(cfg, maxRate, maxConc, maxDur)
		if err == nil || !strings.Contains(err.Error(), "rate") {
			t.Fatalf("expected rate error, got: %v", err)
		}
	})

	t.Run("concurrency exceeded", func(t *testing.T) {
		cfg := base
		cfg.Concurrency = 200
		err := ValidateServerBounds(cfg, maxRate, maxConc, maxDur)
		if err == nil || !strings.Contains(err.Error(), "concurrency") {
			t.Fatalf("expected concurrency error, got: %v", err)
		}
	})

	t.Run("duration exceeded", func(t *testing.T) {
		cfg := base
		cfg.Duration = HumanDuration{Duration: 2 * time.Hour}
		err := ValidateServerBounds(cfg, maxRate, maxConc, maxDur)
		if err == nil || !strings.Contains(err.Error(), "duration") {
			t.Fatalf("expected duration error, got: %v", err)
		}
	})
}

// TestLoadConfigFile verifies reading and validating a JSON config file.
func TestLoadConfigFile(t *testing.T) {
	t.Run("valid file", func(t *testing.T) {
		content := `{
			"host": "https://example.com",
			"endpoint": "/api/test",
			"rate": 50,
			"duration": "10s"
		}`
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}

		cfg, err := LoadConfigFile(path)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Rate != 50 {
			t.Errorf("Rate = %d, want 50", cfg.Rate)
		}
		if cfg.Duration.Duration != 10*time.Second {
			t.Errorf("Duration = %v, want 10s", cfg.Duration.Duration)
		}
		if cfg.Method != "GET" {
			t.Errorf("Method = %q, want GET (default)", cfg.Method)
		}
	})

	t.Run("invalid JSON", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "bad.json")
		if err := os.WriteFile(path, []byte("{invalid"), 0644); err != nil {
			t.Fatal(err)
		}
		_, err := LoadConfigFile(path)
		if err == nil || !strings.Contains(err.Error(), "invalid JSON") {
			t.Fatalf("expected JSON error, got: %v", err)
		}
	})

	t.Run("missing required fields", func(t *testing.T) {
		content := `{"method": "POST"}`
		path := filepath.Join(t.TempDir(), "incomplete.json")
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		_, err := LoadConfigFile(path)
		if err == nil || !strings.Contains(err.Error(), "validation failed") {
			t.Fatalf("expected validation error, got: %v", err)
		}
	})

	t.Run("file not found", func(t *testing.T) {
		_, err := LoadConfigFile("/nonexistent/path.json")
		if err == nil {
			t.Fatal("expected error for missing file")
		}
	})
}
