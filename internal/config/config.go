package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// ParamPool defines a set of values for URL template parameter substitution.
// Either Values or RangeMin/RangeMax must be set, not both.
type ParamPool struct {
	Values   []string `json:"values"`
	RangeMin int      `json:"range_min"`
	RangeMax int      `json:"range_max"`
	Strategy string   `json:"strategy"`
}

// Validate checks that the pool has exactly one source and a valid strategy.
func (p ParamPool) Validate() error {
	hasValues := len(p.Values) > 0
	hasRange := p.RangeMin != 0 || p.RangeMax != 0

	if hasValues && hasRange {
		return fmt.Errorf("param pool: values and range are mutually exclusive")
	}
	if !hasValues && !hasRange {
		return fmt.Errorf("param pool: either values or range_min/range_max must be set")
	}
	if hasRange && p.RangeMax < p.RangeMin {
		return fmt.Errorf("param pool: range_max (%d) must be >= range_min (%d)", p.RangeMax, p.RangeMin)
	}

	strategy := p.effectiveStrategy()
	if strategy != "sequential" && strategy != "random" {
		return fmt.Errorf("param pool: unknown strategy %q (must be \"sequential\" or \"random\")", p.Strategy)
	}

	return nil
}

func (p ParamPool) effectiveStrategy() string {
	if p.Strategy == "" {
		return "sequential"
	}
	return p.Strategy
}

// ResponseValidation defines optional checks applied to each HTTP response.
type ResponseValidation struct {
	StatusCode   int    `json:"status_code"`
	BodyContains string `json:"body_contains"`
}

// TestConfig holds all parameters for a single stress test run.
type TestConfig struct {
	Host             Hostname             `json:"host"`
	Endpoint         string               `json:"endpoint"`
	Method           string               `json:"method"`
	Headers          map[string]string    `json:"headers"`
	Body             string               `json:"body"`
	BodyFile         string               `json:"body_file"`
	Params           map[string]ParamPool `json:"params"`
	Rate             Rate                 `json:"rate"`
	Concurrency      Concurrency          `json:"concurrency"`
	Duration         HumanDuration        `json:"duration"`
	Timeout          HumanDuration        `json:"timeout"`
	Warmup           HumanDuration        `json:"warmup"`
	ReuseConnections bool                 `json:"reuse_connections"`
	ResponseCheck    *ResponseValidation  `json:"validate"`
}

// Validate checks all required fields and applies defaults.
// Returns all validation errors at once.
func (c *TestConfig) Validate() error {
	var errs []string

	// Apply defaults.
	if c.Method == "" {
		c.Method = "GET"
	}
	if c.Concurrency == 0 {
		c.Concurrency = 10
	}
	if c.Timeout.Duration == 0 {
		c.Timeout = HumanDuration{Duration: 10 * time.Second}
	}

	// Check required fields.
	if !c.Host.Valid() {
		errs = append(errs, fmt.Sprintf("host: %v", c.Host.Validate()))
	}
	if c.Endpoint == "" {
		errs = append(errs, "endpoint: required")
	}
	if !c.Rate.Valid() {
		errs = append(errs, "rate: must be > 0")
	}
	if c.Duration.Duration <= 0 {
		errs = append(errs, "duration: required and must be > 0")
	}

	// Body/BodyFile mutual exclusivity.
	if c.Body != "" && c.BodyFile != "" {
		errs = append(errs, "body and body_file are mutually exclusive")
	}

	// BodyFile path traversal check.
	if c.BodyFile != "" && strings.Contains(c.BodyFile, "..") {
		errs = append(errs, "body_file: path must not contain \"..\"")
	}

	// Validate param pools.
	for name, pool := range c.Params {
		if err := pool.Validate(); err != nil {
			errs = append(errs, fmt.Sprintf("params[%s]: %v", name, err))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("validation failed: %s", strings.Join(errs, "; "))
	}
	return nil
}

// ValidateServerBounds checks that config values are within server-mode limits.
func ValidateServerBounds(cfg TestConfig, rateLimitMax Rate, concurrencyMax Concurrency, durationMax HumanDuration) error {
	var errs []string

	if cfg.Rate > rateLimitMax {
		errs = append(errs, fmt.Sprintf("rate %d exceeds server max %d", cfg.Rate, rateLimitMax))
	}
	if cfg.Concurrency > concurrencyMax {
		errs = append(errs, fmt.Sprintf("concurrency %d exceeds server max %d", cfg.Concurrency, concurrencyMax))
	}
	if cfg.Duration.Duration > durationMax.Duration {
		errs = append(errs, fmt.Sprintf("duration %s exceeds server max %s", cfg.Duration, durationMax))
	}

	if len(errs) > 0 {
		return fmt.Errorf("server bounds exceeded: %s", strings.Join(errs, "; "))
	}
	return nil
}

// LoadConfigFile reads a JSON config file, unmarshals it, and validates.
func LoadConfigFile(path string) (TestConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return TestConfig{}, fmt.Errorf("load config: %w", err)
	}

	var cfg TestConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return TestConfig{}, fmt.Errorf("load config: invalid JSON: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return TestConfig{}, err
	}

	return cfg, nil
}
