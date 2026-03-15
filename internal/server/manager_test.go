package server

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hegner123/stressor/internal/config"
	"github.com/hegner123/stressor/internal/storage"
)

const testConnStr = "postgres://postgres:postgres@localhost:5431/postgres?sslmode=disable"

func managerTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := storage.Connect(testConnStr)
	if err != nil {
		t.Skipf("skipping: Postgres not available: %v", err)
	}
	ctx := context.Background()
	if err := storage.EnsureSchema(ctx, db); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}
	db.ExecContext(ctx, "DELETE FROM test_results WHERE test_id LIKE 'test-mgr-%'")
	t.Cleanup(func() {
		db.ExecContext(context.Background(), "DELETE FROM test_results WHERE test_id LIKE 'test-mgr-%'")
		db.Close()
	})
	return db
}

func managerTestConfig(targetURL string) config.TestConfig {
	return config.TestConfig{
		Host:             config.Hostname(targetURL),
		Endpoint:         "/test",
		Method:           "GET",
		Rate:             20,
		Concurrency:      2,
		Duration:         config.HumanDuration{Duration: 1 * time.Second},
		Timeout:          config.HumanDuration{Duration: 5 * time.Second},
		ReuseConnections: true,
	}
}

// TestFlushLoop verifies that completed tests are flushed to Postgres
// and removed from memory.
func TestFlushLoop(t *testing.T) {
	db := managerTestDB(t)

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer target.Close()

	mgr := NewTestManager(5, testLogger())
	cfg := managerTestConfig(target.URL)

	// Start a test.
	id, err := mgr.StartTest(cfg, testLogger())
	if err != nil {
		t.Fatalf("StartTest: %v", err)
	}

	// Wait for test to complete.
	time.Sleep(2 * time.Second)

	// Verify test completed.
	rt, err := mgr.GetStatus(id)
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if rt.Phase != config.PhaseComplete {
		t.Fatalf("phase = %q, want complete", rt.Phase)
	}

	// Start flush loop with short interval.
	ctx, cancel := context.WithCancel(context.Background())
	mgr.StartFlushLoop(ctx, db, 100*time.Millisecond)

	// Wait for flush to happen.
	time.Sleep(300 * time.Millisecond)
	cancel()

	// Test should be removed from memory.
	if mgr.TestCount() != 0 {
		t.Errorf("TestCount = %d after flush, want 0", mgr.TestCount())
	}

	// Test should be readable from Postgres.
	snap, _, err := storage.ReadResult(context.Background(), db, string(id))
	if err != nil {
		t.Fatalf("ReadResult from Postgres: %v", err)
	}
	if snap.TestID != string(id) {
		t.Errorf("stored TestID = %q, want %q", snap.TestID, id)
	}
}

// TestGetMetricsWithFallback verifies Postgres fallback after flush.
func TestGetMetricsWithFallback(t *testing.T) {
	db := managerTestDB(t)

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer target.Close()

	mgr := NewTestManager(5, testLogger())
	cfg := managerTestConfig(target.URL)

	id, err := mgr.StartTest(cfg, testLogger())
	if err != nil {
		t.Fatalf("StartTest: %v", err)
	}

	// Wait for completion and flush.
	time.Sleep(2 * time.Second)
	mgr.flushCompleted(db)

	// Memory should be empty.
	if mgr.TestCount() != 0 {
		t.Fatalf("TestCount = %d, want 0", mgr.TestCount())
	}

	// Fallback to Postgres.
	snap, err := mgr.GetMetricsWithFallback(id, db)
	if err != nil {
		t.Fatalf("GetMetricsWithFallback: %v", err)
	}
	if snap.TestID != string(id) {
		t.Errorf("TestID = %q, want %q", snap.TestID, id)
	}
	if snap.TotalRequests <= 0 {
		t.Errorf("TotalRequests = %d, want > 0", snap.TotalRequests)
	}
}

// TestEvictOldest verifies that oldest completed tests are evicted when
// the cap is reached.
func TestEvictOldest(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer target.Close()

	mgr := NewTestManager(10, testLogger())
	cfg := managerTestConfig(target.URL)
	cfg.Duration = config.HumanDuration{Duration: 500 * time.Millisecond}

	// Start 4 tests sequentially.
	for range 4 {
		_, err := mgr.StartTest(cfg, testLogger())
		if err != nil {
			t.Fatalf("StartTest: %v", err)
		}
		time.Sleep(700 * time.Millisecond) // wait for completion
	}

	if mgr.TestCount() != 4 {
		t.Fatalf("TestCount = %d, want 4", mgr.TestCount())
	}

	// Evict with cap of 2.
	mgr.EvictOldest(2)

	if mgr.TestCount() != 2 {
		t.Errorf("TestCount after eviction = %d, want 2", mgr.TestCount())
	}
}
