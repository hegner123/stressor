package storage

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/hegner123/stressor/internal/config"
	"github.com/hegner123/stressor/internal/metrics"
)

const testConnStr = "postgres://postgres:postgres@localhost:5431/postgres?sslmode=disable"

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Connect(testConnStr)
	if err != nil {
		t.Skipf("skipping: Postgres not available: %v", err)
	}

	// Create schema and clean up test data.
	ctx := context.Background()
	if err := EnsureSchema(ctx, db); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}

	// Clean test data before each test.
	db.ExecContext(ctx, "DELETE FROM test_results WHERE test_id LIKE 'test-storage-%'")

	t.Cleanup(func() {
		db.ExecContext(context.Background(), "DELETE FROM test_results WHERE test_id LIKE 'test-storage-%'")
		db.Close()
	})

	return db
}

func testLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func testSnapshot(id string) metrics.Snapshot {
	return metrics.Snapshot{
		TestID:        id,
		Phase:         "complete",
		StartTime:     time.Date(2026, 3, 14, 10, 0, 0, 0, time.UTC),
		EndTime:       time.Date(2026, 3, 14, 10, 1, 0, 0, time.UTC),
		Duration:      config.HumanDuration{Duration: 60 * time.Second},
		TotalRequests: 1000,
		TotalErrors:   5,
		ErrorRate:     0.005,
		TargetRPS:     100,
		ActualRPS:     99.5,
		Latency: metrics.LatencyStats{
			P50: 4200, P95: 12100, P99: 28400, P999: 142300,
			Max: 312100, Mean: 8500, Min: 1200,
		},
		StatusCodes: map[int]int64{200: 995, 500: 5},
		Errors:      map[string]int64{"timeout": 5},
	}
}

func testConfig() config.TestConfig {
	return config.TestConfig{
		Host:        "https://example.com",
		Endpoint:    "/api/test",
		Method:      "GET",
		Rate:        100,
		Concurrency: 10,
		Duration:    config.HumanDuration{Duration: 60 * time.Second},
		Timeout:     config.HumanDuration{Duration: 10 * time.Second},
	}
}

// TestConnect verifies Postgres connectivity.
func TestConnect(t *testing.T) {
	db := testDB(t)
	if db == nil {
		t.Fatal("expected non-nil db")
	}
}

// TestEnsureSchema_Idempotent verifies schema creation is idempotent.
func TestEnsureSchema_Idempotent(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	// Second call should not error.
	if err := EnsureSchema(ctx, db); err != nil {
		t.Fatalf("second EnsureSchema: %v", err)
	}
}

// TestWriteResult_ReadResult verifies round-trip persistence.
func TestWriteResult_ReadResult(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	snap := testSnapshot("test-storage-001")
	cfg := testConfig()

	if err := WriteResult(ctx, db, snap, cfg, testLog()); err != nil {
		t.Fatalf("WriteResult: %v", err)
	}

	readSnap, readCfg, err := ReadResult(ctx, db, "test-storage-001")
	if err != nil {
		t.Fatalf("ReadResult: %v", err)
	}

	if readSnap.TestID != "test-storage-001" {
		t.Errorf("TestID = %q, want test-storage-001", readSnap.TestID)
	}
	if readSnap.TotalRequests != 1000 {
		t.Errorf("TotalRequests = %d, want 1000", readSnap.TotalRequests)
	}
	if readSnap.Latency.P99 != 28400 {
		t.Errorf("Latency.P99 = %d, want 28400", readSnap.Latency.P99)
	}
	if readCfg.Rate != 100 {
		t.Errorf("Config.Rate = %d, want 100", readCfg.Rate)
	}
}

// TestReadResult_NotFound verifies error on missing ID.
func TestReadResult_NotFound(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	_, _, err := ReadResult(ctx, db, "nonexistent-id")
	if err == nil {
		t.Fatal("expected error for nonexistent ID")
	}
}

// TestFlushResults_Batch verifies batch insertion.
func TestFlushResults_Batch(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	items := []FlushItem{
		{Snapshot: testSnapshot("test-storage-batch-1"), Config: testConfig()},
		{Snapshot: testSnapshot("test-storage-batch-2"), Config: testConfig()},
		{Snapshot: testSnapshot("test-storage-batch-3"), Config: testConfig()},
	}

	count, err := FlushResults(ctx, db, items, testLog())
	if err != nil {
		t.Fatalf("FlushResults: %v", err)
	}
	if count != 3 {
		t.Errorf("count = %d, want 3", count)
	}

	// Verify all readable.
	for _, item := range items {
		snap, _, err := ReadResult(ctx, db, item.Snapshot.TestID)
		if err != nil {
			t.Errorf("ReadResult(%s): %v", item.Snapshot.TestID, err)
		}
		if snap.TotalRequests != 1000 {
			t.Errorf("%s: TotalRequests = %d, want 1000", item.Snapshot.TestID, snap.TotalRequests)
		}
	}
}
