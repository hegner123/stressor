package metrics

import (
	"sync"
	"time"

	"github.com/hegner123/stressor/internal/config"

	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"
)

// Collector aggregates metrics from concurrent workers in a thread-safe manner.
// Uses a mutex to protect the HDR histogram and counters.
type Collector struct {
	mu            sync.Mutex
	histogram     *hdrhistogram.Histogram
	statusCodes   map[int]int64
	errorsByType  map[string]int64
	totalRequests int64
	totalErrors   int64
}

// NewCollector creates a collector with pre-sized maps.
func NewCollector() *Collector {
	return &Collector{
		histogram:    NewHistogram(),
		statusCodes:  make(map[int]int64, 8),
		errorsByType: make(map[string]int64, 9),
	}
}

// RecordRequest records a successful HTTP response with its status code and
// latency. Error categorization must happen before this call to minimize
// time under the mutex.
func (c *Collector) RecordRequest(statusCode int, latencyUs int64) {
	c.mu.Lock()
	c.histogram.RecordValue(latencyUs)
	c.statusCodes[statusCode]++
	c.totalRequests++
	c.mu.Unlock()
}

// RecordError records a transport or validation error by category.
func (c *Collector) RecordError(category string) {
	c.mu.Lock()
	c.errorsByType[category]++
	c.totalErrors++
	c.totalRequests++
	c.mu.Unlock()
}

// ResetForMeasurement performs a double-buffer swap: allocates a fresh
// histogram and resets all counters. Returns the old histogram for
// inspection in tests. Workers do not pause — the swap happens between
// RecordRequest calls under the existing mutex.
func (c *Collector) ResetForMeasurement() *hdrhistogram.Histogram {
	c.mu.Lock()
	old := c.histogram
	c.histogram = NewHistogram()
	c.statusCodes = make(map[int]int64, 8)
	c.errorsByType = make(map[string]int64, 9)
	c.totalRequests = 0
	c.totalErrors = 0
	c.mu.Unlock()
	return old
}

// TakeSnapshot builds a Snapshot from the current collector state.
func (c *Collector) TakeSnapshot(testID string, phase config.TestPhase, startTime time.Time, targetRPS float64, warmupDuration config.HumanDuration) Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(startTime)

	var actualRPS float64
	if elapsed.Seconds() > 0 {
		actualRPS = float64(c.totalRequests) / elapsed.Seconds()
	}

	var errorRate float64
	if c.totalRequests > 0 {
		errorRate = float64(c.totalErrors) / float64(c.totalRequests)
	}

	// Copy maps to avoid sharing mutable state.
	statusCodes := make(map[int]int64, len(c.statusCodes))
	for k, v := range c.statusCodes {
		statusCodes[k] = v
	}
	errorsByType := make(map[string]int64, len(c.errorsByType))
	for k, v := range c.errorsByType {
		errorsByType[k] = v
	}

	return Snapshot{
		TestID:         testID,
		Phase:          string(phase),
		StartTime:      startTime,
		EndTime:        now,
		Duration:       config.HumanDuration{Duration: elapsed},
		WarmupDuration: warmupDuration,
		TotalRequests:  c.totalRequests,
		TotalErrors:    c.totalErrors,
		ErrorRate:      errorRate,
		TargetRPS:      targetRPS,
		ActualRPS:      actualRPS,
		Latency: LatencyStats{
			P50:  c.histogram.ValueAtPercentile(50.0),
			P95:  c.histogram.ValueAtPercentile(95.0),
			P99:  c.histogram.ValueAtPercentile(99.0),
			P999: c.histogram.ValueAtPercentile(99.9),
			Max:  c.histogram.Max(),
			Mean: int64(c.histogram.Mean()),
			Min:  c.histogram.Min(),
		},
		StatusCodes: statusCodes,
		Errors:      errorsByType,
	}
}
