package engine

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"
	"golang.org/x/time/rate"

	"github.com/hegner123/stressor/internal/config"
	"github.com/hegner123/stressor/internal/metrics"
	"github.com/hegner123/stressor/internal/params"
)

// Engine orchestrates a single stress test run.
type Engine struct {
	cfg       config.TestConfig
	client    *http.Client
	template  ParsedTemplate
	selectors map[string]params.Selector
	collector *metrics.Collector
	log       *slog.Logger
}

// New creates an Engine. Panics on invalid config (trusted caller precondition).
func New(cfg config.TestConfig, log *slog.Logger) *Engine {
	if !cfg.Rate.Valid() {
		panic("engine.New: rate must be > 0")
	}
	if !cfg.Concurrency.Valid() {
		panic("engine.New: concurrency must be > 0")
	}

	tmpl, err := ParseTemplate(cfg.Endpoint)
	if err != nil {
		panic(fmt.Sprintf("engine.New: %v", err))
	}

	// Build selectors for each param pool.
	selectors := make(map[string]params.Selector, len(cfg.Params))
	for name, pool := range cfg.Params {
		values, err := params.ResolvePool(pool)
		if err != nil {
			panic(fmt.Sprintf("engine.New: param %q: %v", name, err))
		}
		sel, err := params.NewSelector(values, pool.Strategy)
		if err != nil {
			panic(fmt.Sprintf("engine.New: param %q: %v", name, err))
		}
		selectors[name] = sel
	}

	return &Engine{
		cfg:       cfg,
		client:    BuildHTTPClient(cfg),
		template:  tmpl,
		selectors: selectors,
		collector: metrics.NewCollector(),
		log:       log,
	}
}

// Run executes the stress test and returns the final snapshot.
func (e *Engine) Run(ctx context.Context) (metrics.Snapshot, error) {
	testID := string(config.NewTestID())
	startTime := time.Now()

	// Create a context bounded by test duration.
	durCtx, durCancel := context.WithTimeout(ctx, e.cfg.Duration.Duration)
	defer durCancel()

	// Rate limiter: burst of 1 for strict pacing.
	limiter := rate.NewLimiter(rate.Limit(e.cfg.Rate), 1)

	// Warmup handling.
	warmupDone := make(chan struct{})
	if e.cfg.Warmup.Duration > 0 {
		go func() {
			select {
			case <-time.After(e.cfg.Warmup.Duration):
				e.collector.ResetForMeasurement()
				close(warmupDone)
			case <-durCtx.Done():
				close(warmupDone)
			}
		}()
	} else {
		close(warmupDone)
	}

	// Launch workers.
	g, gCtx := errgroup.WithContext(durCtx)
	for range int(e.cfg.Concurrency) {
		g.Go(func() error {
			return e.worker(gCtx, limiter)
		})
	}

	// Wait for all workers to finish.
	err := g.Wait()

	// Build final snapshot.
	phase := config.PhaseComplete
	if ctx.Err() != nil {
		phase = config.PhaseCancelled
	}
	if err != nil && phase == config.PhaseComplete {
		phase = config.PhaseFailed
	}

	snap := e.collector.TakeSnapshot(
		testID,
		phase,
		startTime,
		float64(e.cfg.Rate),
		e.cfg.Warmup,
	)

	return snap, nil
}

// CurrentSnapshot returns an in-progress snapshot for live progress display.
func (e *Engine) CurrentSnapshot(startTime time.Time) metrics.Snapshot {
	return e.collector.TakeSnapshot("", config.PhaseRunning, startTime, float64(e.cfg.Rate), e.cfg.Warmup)
}

// worker runs the request loop for a single goroutine.
func (e *Engine) worker(ctx context.Context, limiter *rate.Limiter) error {
	// Per-worker buffer for body validation.
	var buf bytes.Buffer

	// Per-worker param values map to avoid allocation per request.
	paramValues := make(map[string]string, len(e.selectors))

	for {
		// Rate limit. Returns error when context is cancelled.
		if err := limiter.Wait(ctx); err != nil {
			return nil // context cancelled = normal shutdown
		}

		// Build param values for this request.
		for name, sel := range e.selectors {
			paramValues[name] = sel.Next()
		}

		// Expand URL template.
		path := e.template.Expand(paramValues)
		url := formatURL(e.cfg.Host, path)

		// Execute request.
		var statusCode int
		var latencyUs int64
		var errCategory string

		if e.cfg.ResponseCheck != nil {
			statusCode, latencyUs, errCategory = ExecuteRequestWithValidation(
				ctx, e.client, e.cfg.Method, url, e.cfg.Headers, e.cfg.Body,
				e.cfg.ResponseCheck, &buf,
			)
		} else {
			statusCode, latencyUs, errCategory = ExecuteRequest(
				ctx, e.client, e.cfg.Method, url, e.cfg.Headers, e.cfg.Body,
			)
		}

		// Record metrics.
		if errCategory != "" {
			e.collector.RecordError(errCategory)
		} else {
			e.collector.RecordRequest(statusCode, latencyUs)
		}
	}
}
