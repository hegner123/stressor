package metrics

import (
	"time"

	"github.com/hegner123/stressor/internal/config"
)

// LatencyStats holds percentile and aggregate latency values in microseconds.
type LatencyStats struct {
	P50  int64 `json:"p50_us"`
	P95  int64 `json:"p95_us"`
	P99  int64 `json:"p99_us"`
	P999 int64 `json:"p999_us"`
	Max  int64 `json:"max_us"`
	Mean int64 `json:"mean_us"`
	Min  int64 `json:"min_us"`
}

// TimeSeriesBucket holds per-second aggregated metrics.
type TimeSeriesBucket struct {
	Timestamp time.Time `json:"timestamp"`
	Requests  int64     `json:"requests"`
	Errors    int64     `json:"errors"`
	P50       int64     `json:"p50_us"`
	P99       int64     `json:"p99_us"`
	IsWarmup  bool      `json:"is_warmup"`
}

// Snapshot is the primary output of a completed or in-progress test.
// Used for JSON CLI output, API responses, and Postgres storage.
type Snapshot struct {
	TestID         string              `json:"test_id"`
	Phase          string              `json:"phase"`
	StartTime      time.Time           `json:"start_time"`
	EndTime        time.Time           `json:"end_time"`
	Duration       config.HumanDuration `json:"duration"`
	WarmupDuration config.HumanDuration `json:"warmup_duration"`
	TotalRequests  int64               `json:"total_requests"`
	TotalErrors    int64               `json:"total_errors"`
	ErrorRate      float64             `json:"error_rate"`
	TargetRPS      float64             `json:"target_rps"`
	ActualRPS      float64             `json:"actual_rps"`
	Latency        LatencyStats        `json:"latency"`
	StatusCodes    map[int]int64       `json:"status_codes"`
	Errors         map[string]int64    `json:"errors"`
	TimeSeries     []TimeSeriesBucket  `json:"time_series"`
}
