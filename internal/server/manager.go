package server

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"database/sql"
	"sort"

	"github.com/hegner123/stressor/internal/config"
	"github.com/hegner123/stressor/internal/engine"
	"github.com/hegner123/stressor/internal/metrics"
	"github.com/hegner123/stressor/internal/storage"
)

// runningTest tracks a single test lifecycle.
type runningTest struct {
	ID       config.TestID
	Config   config.TestConfig
	Phase    config.TestPhase
	Cancel   context.CancelFunc
	Snapshot *metrics.Snapshot
	Started  time.Time
	engine   *engine.Engine
}

// TestManager manages concurrent test execution with a bounded limit.
type TestManager struct {
	mu       sync.RWMutex
	tests    map[config.TestID]*runningTest
	testsMax int
	db       *sql.DB
	log      *slog.Logger
}

// NewTestManager creates a manager with the given concurrency limit.
func NewTestManager(testsMax int, log *slog.Logger) *TestManager {
	return &TestManager{
		tests:    make(map[config.TestID]*runningTest),
		testsMax: testsMax,
		log:      log,
	}
}

// StartTest launches a new test. Returns ErrMaxTests if at capacity.
func (m *TestManager) StartTest(cfg config.TestConfig, log *slog.Logger) (config.TestID, error) {
	m.mu.Lock()

	// Count active (non-completed) tests.
	active := 0
	for _, t := range m.tests {
		if t.Phase != config.PhaseComplete && t.Phase != config.PhaseFailed && t.Phase != config.PhaseCancelled {
			active++
		}
	}

	if active >= m.testsMax {
		m.mu.Unlock()
		return "", fmt.Errorf("max concurrent tests reached")
	}

	id := config.NewTestID()
	ctx, cancel := context.WithCancel(context.Background())

	e := engine.New(cfg, log)
	rt := &runningTest{
		ID:      id,
		Config:  cfg,
		Phase:   config.PhaseRunning,
		Cancel:  cancel,
		Started: time.Now(),
		engine:  e,
	}
	m.tests[id] = rt
	m.mu.Unlock()

	// Run in background.
	go func() {
		snap, err := e.Run(ctx)
		m.mu.Lock()
		if err != nil {
			rt.Phase = config.PhaseFailed
		} else if ctx.Err() != nil {
			rt.Phase = config.PhaseCancelled
		} else {
			rt.Phase = config.PhaseComplete
		}
		snap.TestID = string(id)
		snap.Phase = string(rt.Phase)
		rt.Snapshot = &snap
		m.mu.Unlock()
	}()

	return id, nil
}

// GetStatus returns the current status of a test.
func (m *TestManager) GetStatus(id config.TestID) (*runningTest, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	rt, ok := m.tests[id]
	if !ok {
		return nil, fmt.Errorf("test not found: %s", id)
	}
	return rt, nil
}

// GetMetrics returns the snapshot for a test. For in-progress tests, takes
// a live snapshot from the engine.
func (m *TestManager) GetMetrics(id config.TestID) (metrics.Snapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	rt, ok := m.tests[id]
	if !ok {
		return metrics.Snapshot{}, fmt.Errorf("test not found: %s", id)
	}

	if rt.Snapshot != nil {
		return *rt.Snapshot, nil
	}

	// In-progress: take a live snapshot.
	snap := rt.engine.CurrentSnapshot(rt.Started)
	snap.TestID = string(rt.ID)
	return snap, nil
}

// CancelTest cancels a running test.
func (m *TestManager) CancelTest(id config.TestID) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rt, ok := m.tests[id]
	if !ok {
		return fmt.Errorf("test not found: %s", id)
	}

	if rt.Cancel != nil {
		rt.Cancel()
	}
	return nil
}

// CompletedTests returns test IDs that have reached a terminal phase.
func (m *TestManager) CompletedTests() []config.TestID {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var ids []config.TestID
	for id, rt := range m.tests {
		if rt.Phase == config.PhaseComplete || rt.Phase == config.PhaseFailed || rt.Phase == config.PhaseCancelled {
			ids = append(ids, id)
		}
	}
	return ids
}

// RemoveTest removes a test from the in-memory map.
func (m *TestManager) RemoveTest(id config.TestID) {
	m.mu.Lock()
	delete(m.tests, id)
	m.mu.Unlock()
}

// TestCount returns the total number of tests in memory.
func (m *TestManager) TestCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.tests)
}

// SetDB sets the Postgres connection for the manager. Enables flush loop
// and Postgres fallback for GetStatus/GetMetrics.
func (m *TestManager) SetDB(db *sql.DB) {
	m.mu.Lock()
	m.db = db
	m.mu.Unlock()
}

// StartFlushLoop runs a background goroutine that periodically flushes
// completed test results to Postgres and removes them from memory.
func (m *TestManager) StartFlushLoop(ctx context.Context, db *sql.DB, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				// Final flush on shutdown.
				m.flushCompleted(db)
				return
			case <-ticker.C:
				m.flushCompleted(db)
			}
		}
	}()
}

// flushCompleted collects completed tests and writes them to Postgres.
func (m *TestManager) flushCompleted(db *sql.DB) {
	completed := m.CompletedTests()
	if len(completed) == 0 {
		return
	}

	// Batch limit: max 50 per flush.
	if len(completed) > 50 {
		completed = completed[:50]
	}

	// Build items and track which IDs they correspond to.
	type flushEntry struct {
		id   config.TestID
		item storage.FlushItem
	}
	var entries []flushEntry

	m.mu.RLock()
	for _, id := range completed {
		rt, ok := m.tests[id]
		if !ok || rt.Snapshot == nil {
			continue
		}
		entries = append(entries, flushEntry{
			id: id,
			item: storage.FlushItem{
				Snapshot: *rt.Snapshot,
				Config:   rt.Config,
			},
		})
	}
	m.mu.RUnlock()

	if len(entries) == 0 {
		return
	}

	// Write each individually so we can track which succeeded.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	flushed := 0
	for _, e := range entries {
		if err := storage.WriteResult(ctx, db, e.item.Snapshot, e.item.Config, m.log); err != nil {
			m.log.Error("flush: write failed", "test_id", e.id, "error", err)
			continue
		}
		m.RemoveTest(e.id)
		flushed++
	}

	if flushed > 0 {
		m.log.Info("flushed completed tests to Postgres", "count", flushed)
	}
}

// GetStatusWithFallback checks memory, then falls back to Postgres.
func (m *TestManager) GetStatusWithFallback(id config.TestID, db *sql.DB) (*runningTest, error) {
	// Check memory first.
	rt, err := m.GetStatus(id)
	if err == nil {
		return rt, nil
	}

	if db == nil {
		return nil, err
	}

	// Fallback to Postgres.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	snap, cfg, readErr := storage.ReadResult(ctx, db, string(id))
	if readErr != nil {
		return nil, fmt.Errorf("test not found: %s", id)
	}

	return &runningTest{
		ID:       id,
		Config:   cfg,
		Phase:    config.TestPhase(snap.Phase),
		Snapshot: &snap,
		Started:  snap.StartTime,
	}, nil
}

// GetMetricsWithFallback checks memory, then falls back to Postgres.
func (m *TestManager) GetMetricsWithFallback(id config.TestID, db *sql.DB) (metrics.Snapshot, error) {
	snap, err := m.GetMetrics(id)
	if err == nil {
		return snap, nil
	}

	if db == nil {
		return metrics.Snapshot{}, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	snap, _, readErr := storage.ReadResult(ctx, db, string(id))
	if readErr != nil {
		return metrics.Snapshot{}, fmt.Errorf("test not found: %s", id)
	}

	return snap, nil
}

// EvictOldest removes the oldest completed test from memory when the cap
// is reached. Used as fallback when no DB is configured.
func (m *TestManager) EvictOldest(cap int) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.tests) <= cap {
		return
	}

	// Collect completed tests sorted by start time.
	type entry struct {
		id      config.TestID
		started time.Time
	}
	var completed []entry
	for id, rt := range m.tests {
		if rt.Phase == config.PhaseComplete || rt.Phase == config.PhaseFailed || rt.Phase == config.PhaseCancelled {
			completed = append(completed, entry{id: id, started: rt.Started})
		}
	}

	sort.Slice(completed, func(i, j int) bool {
		return completed[i].started.Before(completed[j].started)
	})

	// Evict oldest until at or below cap.
	for _, e := range completed {
		if len(m.tests) <= cap {
			break
		}
		delete(m.tests, e.id)
	}
}
