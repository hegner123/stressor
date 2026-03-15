package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lib/pq"

	"github.com/hegner123/stressor/internal/config"
	"github.com/hegner123/stressor/internal/metrics"
)

// Connect opens a Postgres connection pool and verifies connectivity.
func Connect(connStr string) (*sql.DB, error) {
	db, err := sql.Open("postgres", connStr)
	if err != nil {
		return nil, fmt.Errorf("storage.Connect: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("storage.Connect: ping failed: %w", err)
	}

	return db, nil
}

// EnsureSchema creates the test_results table if it does not exist.
// Handles the Postgres race condition where concurrent CREATE TABLE IF NOT
// EXISTS can fail with a duplicate key error on implicit type creation.
func EnsureSchema(ctx context.Context, db *sql.DB) error {
	query := `CREATE TABLE IF NOT EXISTS test_results (
		test_id      TEXT PRIMARY KEY,
		config       JSONB NOT NULL,
		snapshot     JSONB NOT NULL,
		phase        TEXT NOT NULL,
		created_at   TIMESTAMPTZ NOT NULL,
		completed_at TIMESTAMPTZ
	)`
	_, err := db.ExecContext(ctx, query)
	if err != nil {
		// Concurrent CREATE TABLE IF NOT EXISTS can race on pg_type creation.
		// Error code 23505 (unique_violation) on pg_type means the table
		// already exists — safe to ignore.
		if isDuplicateKeyError(err) {
			return nil
		}
		return fmt.Errorf("storage.EnsureSchema: %w", err)
	}
	return nil
}

// WriteResult inserts a single test result. Validates snapshot before write.
func WriteResult(ctx context.Context, db *sql.DB, snap metrics.Snapshot, cfg config.TestConfig, log *slog.Logger) error {
	// Pair assertion: validate snapshot before write.
	if snap.TestID == "" {
		panic("storage.WriteResult: empty TestID")
	}

	cfgJSON, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("storage.WriteResult: marshal config: %w", err)
	}

	snapJSON, err := json.Marshal(snap)
	if err != nil {
		return fmt.Errorf("storage.WriteResult: marshal snapshot: %w", err)
	}

	query := `INSERT INTO test_results (test_id, config, snapshot, phase, created_at, completed_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (test_id) DO UPDATE SET
			snapshot = EXCLUDED.snapshot,
			phase = EXCLUDED.phase,
			completed_at = EXCLUDED.completed_at`

	var completedAt *time.Time
	if !snap.EndTime.IsZero() {
		completedAt = &snap.EndTime
	}

	_, err = db.ExecContext(ctx, query,
		snap.TestID,
		cfgJSON,
		snapJSON,
		snap.Phase,
		snap.StartTime,
		completedAt,
	)
	if err != nil {
		return fmt.Errorf("storage.WriteResult: %w", err)
	}

	// Postcondition: verify row count. Log warning, not panic (no transaction).
	var count int
	err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM test_results WHERE test_id = $1", snap.TestID).Scan(&count)
	if err != nil {
		log.Warn("storage.WriteResult: postcondition check failed", "error", err)
	} else if count != 1 {
		log.Warn("storage.WriteResult: postcondition failed, expected 1 row", "count", count, "test_id", snap.TestID)
	}

	return nil
}

// ReadResult reads a single test result by ID. Validates after read.
func ReadResult(ctx context.Context, db *sql.DB, testID string) (metrics.Snapshot, config.TestConfig, error) {
	query := `SELECT config, snapshot FROM test_results WHERE test_id = $1`

	var cfgJSON, snapJSON []byte
	err := db.QueryRowContext(ctx, query, testID).Scan(&cfgJSON, &snapJSON)
	if err != nil {
		if err == sql.ErrNoRows {
			return metrics.Snapshot{}, config.TestConfig{}, fmt.Errorf("storage.ReadResult: test not found: %s", testID)
		}
		return metrics.Snapshot{}, config.TestConfig{}, fmt.Errorf("storage.ReadResult: %w", err)
	}

	var snap metrics.Snapshot
	if err := json.Unmarshal(snapJSON, &snap); err != nil {
		return metrics.Snapshot{}, config.TestConfig{}, fmt.Errorf("storage.ReadResult: unmarshal snapshot: %w", err)
	}

	var cfg config.TestConfig
	if err := json.Unmarshal(cfgJSON, &cfg); err != nil {
		return metrics.Snapshot{}, config.TestConfig{}, fmt.Errorf("storage.ReadResult: unmarshal config: %w", err)
	}

	// Pair assertion: validate after read.
	if snap.TestID == "" {
		return metrics.Snapshot{}, config.TestConfig{}, fmt.Errorf("storage.ReadResult: empty TestID in stored data")
	}

	return snap, cfg, nil
}

// FlushItem holds the data for a single test to flush to Postgres.
type FlushItem struct {
	Snapshot metrics.Snapshot
	Config   config.TestConfig
}

// FlushResults batch-inserts test results. Returns the count of successfully
// inserted rows. Batch size is bounded by the caller (max 50).
func FlushResults(ctx context.Context, db *sql.DB, items []FlushItem, log *slog.Logger) (int, error) {
	if len(items) == 0 {
		return 0, nil
	}

	inserted := 0
	for _, item := range items {
		if err := WriteResult(ctx, db, item.Snapshot, item.Config, log); err != nil {
			log.Error("flush: failed to write result", "test_id", item.Snapshot.TestID, "error", err)
			continue
		}
		inserted++
	}

	return inserted, nil
}

// isDuplicateKeyError checks if a Postgres error is a unique_violation (23505).
func isDuplicateKeyError(err error) bool {
	var pgErr *pq.Error
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}
