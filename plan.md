# Stressor — CMS Load Testing Tool

## Context

The user is building a production-grade CMS in Go and needs accurate performance metrics under load. Localhost testing masks network latency, so stressor is designed as a dual-mode binary: CLI for quick local iteration, HTTP server for deployment in remote data centers to capture real-world network conditions. Tests are triggered via POST with a JSON config body.

## Architecture

**Dual-mode binary:**
- `stressor run` — CLI mode, immediate test execution
- `stressor serve` — HTTP server, tests triggered via REST API

## Coding Standards (ModulaStyle)

Follow [MODULA_STYLE.md](../modulacms/MODULA_STYLE.md). Key rules applied to this project:

### Trust Boundaries

| Boundary | Trust Level | Invalid Input Response |
|----------|-------------|----------------------|
| HTTP handler (POST /api/v1/test body) | Untrusted | Return error (400 with message). |
| Config file / CLI flags | Untrusted | Return error with descriptive message. |
| Engine internals (post-validation config) | Trusted | Panic — config should already be validated. |
| Metrics collector (latency, status code) | Trusted | Panic — workers produce valid data. |
| Postgres read-back (flushed test results) | Semi-trusted | Return error — data crossed a network boundary. |

### Assertions

- **Preconditions**: Every public function in `engine/`, `metrics/`, `params/` panics on invalid arguments (nil config, zero rate, negative concurrency). These are programmer errors — callers must validate first.
- **Pair assertions**: Validate config before engine starts (precondition). Validate Snapshot before Postgres write and after Postgres read (write-side and read-side pair).
- **Split assertions**: One assertion per condition. Never combine `rate > 0 && concurrency > 0` into a single check.
- **Postconditions**: After Postgres flush, verify the row count matches the number of tests flushed. Log a warning (not panic) because the write and read-back are not in a transaction.

### Recovery Middleware

The server must include recovery middleware that catches panics in request handlers and returns 500 with `{"error": "internal server error"}`. Do not leak panic messages to API clients. Log the panic message and stack trace via `slog.Error`.

### Function Length

Hard limit: 70 lines per function. When splitting:
- Keep control flow (switch/if) in the parent function. Push non-branching logic into helpers.
- Keep state manipulation in the parent. Let helpers compute what needs to change, not apply it.

### Naming

- No abbreviations except Go idioms (`ctx`, `err`, `req`, `resp`, `cfg`).
- Units and qualifiers last, sorted by descending significance: `rateLimitMax`, `concurrencyMax`, `durationMax` — not `maxRate`, `maxConcurrency`, `maxDuration`. (CLI flags remain `--max-rate` etc. for user-facing convention.)
- Comments are sentences. Capital letter, full stop. Inline end-of-line comments can be phrases without punctuation.

### Limits

Put a limit on everything:
- POST request body: `http.MaxBytesReader` with 1MB limit on every handler that reads a body.
- Worker loop: bounded by context cancellation (duration timer) — document this as the loop bound.
- Time series buckets: capped at `duration / 1s` entries (pre-allocate slice to this capacity).
- In-memory completed tests: capped at 100 (oldest evicted first) when no DB configured.
- Response body read for validation: 1MB max.
- Postgres query results: always use parameterized queries. Flush query uses `WHERE test_id = ANY($1)` with bounded batch size (max 50 per flush).

### Performance (Hot Path)

The worker request loop is the hot path. Apply these rules:
- Pre-size `statusCodes` map to 8 entries (covers common HTTP codes).
- Pre-size `errors` map to 9 entries (one per error category).
- Reuse `bytes.Buffer` per worker for body reading (when validation is enabled). Do not allocate per request.
- `RecordRequest` on the collector must minimize time under the mutex: record the histogram value and increment counters, nothing else. Format strings and error categorization happen before acquiring the lock.
- URL template expansion: pre-parse the template once during engine init (extract placeholder positions as `[]struct{start, end int, name string}`). Each request substitutes values by index, not by re-scanning the template string.

### Errors

- All errors handled. No `_` for error returns.
- Wrap with context: `fmt.Errorf("engine.Run: %w", err)`.
- Compare with `errors.Is` / `errors.As`, not `==`.
- At trust boundaries (HTTP responses, Postgres errors), translate to safe external representations. Never leak internal paths or stack traces to API clients.

### Resource Cleanup

- Group resource allocation with its deferred cleanup. `defer` immediately after open/create.
- HTTP response bodies: `defer resp.Body.Close()` immediately after `http.Client.Do`.
- Postgres connections: use `sql.DB` connection pool (not manual open/close). `defer rows.Close()` after query.

### Scope

- Declare variables at smallest possible scope.
- Minimize distance between check and use (POCPOU). Do not validate config fields at the top of a function and use them 50 lines later.

## Package Layout

```
stressor/
  go.mod
  Justfile
  cmd/
    main.go              # Entry point
    root.go              # Cobra root, global flags (--json, --verbose)
    run.go               # CLI test execution
    serve.go             # HTTP server mode
    version.go           # Version subcommand
  internal/
    config/
      config.go          # TestConfig struct, validation, defaults
      types.go           # Hostname, Rate, Concurrency, TestID, TestPhase, HumanDuration
    engine/
      engine.go          # Test orchestrator: rate limiter + errgroup workers
      worker.go          # HTTP client construction, request execution
      url.go             # URL template expansion ({param} substitution, no regex)
    metrics/
      collector.go       # Thread-safe aggregation (double-buffered HDR histogram)
      histogram.go       # hdrhistogram-go wrapper (1us–60s, 3 sig figs)
      snapshot.go        # Snapshot type: latency percentiles, status codes, errors, time series
      timeseries.go      # Per-second bucket recorder
      report.go          # Human-readable and JSON report formatting
    params/
      pool.go            # Parameter pools: list values, int ranges
      strategy.go        # Selection: sequential, random
    server/
      server.go          # HTTP server lifecycle, graceful shutdown
      handlers.go        # POST /api/v1/test, GET .../status, GET .../metrics, DELETE, health
      middleware.go      # Recovery, request logging, request-ID, API key auth
    storage/
      postgres.go        # Completed test result persistence to Postgres
    output/
      terminal.go        # Live stderr progress during CLI runs
      json.go            # JSON output formatter
```

## Module Path

`github.com/hegner123/stressor`

## Dependencies

- `github.com/HdrHistogram/hdrhistogram-go` — production-grade latency histograms (import alias: `hdrhistogram`)
- `github.com/spf13/cobra` — CLI framework
- `github.com/oklog/ulid/v2` — ULID generation for TestID
- `github.com/lib/pq` — Postgres driver
- `golang.org/x/sync` — errgroup for worker coordination
- `golang.org/x/time` — token-bucket rate limiter

## Core Types

### HumanDuration

Custom type wrapping `time.Duration` that accepts human-readable strings in JSON (`"30s"`, `"5m"`, `"1h30m"`). Implements `json.Unmarshaler` using `time.ParseDuration`. Implements `json.Marshaler` to emit the human string (e.g. `"30s"`), not nanoseconds.

### Hostname

Validated target hostname. Validation rules:
- Scheme required (`http://` or `https://`)
- Port allowed (e.g. `:8080`)
- Trailing slash stripped
- Must not be empty after scheme
- No path component (path belongs in Endpoint)

Use `net/url.Parse` for validation. Return a descriptive error if any rule fails.

### TestID

ULID string (`github.com/oklog/ulid/v2`). Sortable by creation time, URL-safe, no coordination required for generation. Generated via `ulid.Make().String()`.

### Rate

Custom type wrapping `int`. Must be > 0. Represents target requests per second.

### Concurrency

Custom type wrapping `int`. Must be > 0. Represents number of concurrent worker goroutines.

### TestPhase

```go
type TestPhase string

const (
    PhaseConfiguring TestPhase = "configuring"
    PhaseWarmup      TestPhase = "warmup"
    PhaseRunning     TestPhase = "running"
    PhaseDraining    TestPhase = "draining"
    PhaseComplete    TestPhase = "complete"
    PhaseFailed      TestPhase = "failed"
    PhaseCancelled   TestPhase = "cancelled"
)
```

### TestConfig

JSON body for POST, also loadable from file in CLI mode. CLI flags take precedence over config file values.

```go
type TestConfig struct {
    Host             Hostname             `json:"host"`              // https://cms.example.com
    Endpoint         string               `json:"endpoint"`          // /api/v1/query/{datatype}?limit={limit}
    Method           string               `json:"method"`            // GET (default)
    Headers          map[string]string    `json:"headers"`           // Auth, API keys
    Body             string               `json:"body"`              // Request body template (param substitution applies)
    BodyFile         string               `json:"body_file"`         // Path to file for request body (mutually exclusive with Body)
    Params           map[string]ParamPool `json:"params"`            // Per-variable pools
    Rate             Rate                 `json:"rate"`              // Target req/s (server mode max: 100,000)
    Concurrency      Concurrency          `json:"concurrency"`      // Worker count (server mode max: 10,000)
    Duration         HumanDuration        `json:"duration"`          // Test length ("30s", "5m")
    Timeout          HumanDuration        `json:"timeout"`           // Per-request timeout ("5s")
    Warmup           HumanDuration        `json:"warmup"`            // Excluded from final stats ("10s")
    ReuseConnections bool                 `json:"reuse_connections"` // HTTP keep-alive (default: true)
    ResponseCheck    *ResponseValidation  `json:"validate"`         // Optional response checks
}

type ResponseValidation struct {
    StatusCode     int    `json:"status_code"`      // Expected status (e.g. 200); 0 = any 2xx
    BodyContains   string `json:"body_contains"`    // Response body must contain this substring
}
```

### ParamPool

```go
type ParamPool struct {
    Values   []string `json:"values"`     // Explicit value list. Mutually exclusive with RangeMin/RangeMax.
    RangeMin int      `json:"range_min"`  // Range start (inclusive). Mutually exclusive with Values.
    RangeMax int      `json:"range_max"`  // Range end (inclusive). Must be >= RangeMin.
    Strategy string   `json:"strategy"`   // "sequential" (default) or "random"
}
```

Validation: if both `Values` and `RangeMin`/`RangeMax` are set, return validation error. If neither is set, return validation error. Range values are converted to strings (e.g. `42` → `"42"`) before substitution.

Sequential strategy: each worker maintains its own cursor, advancing through the pool values in order, wrapping at the end. Random strategy: each selection is uniformly random across the pool.

### Config Defaults and Required Fields

| Field           | Default  | Required |
|-----------------|----------|----------|
| Host            | —        | yes      |
| Endpoint        | —        | yes      |
| Method          | GET      | no       |
| Rate            | —        | yes      |
| Concurrency     | 10       | no       |
| Duration        | —        | yes      |
| Timeout         | 10s      | no       |
| Warmup          | 0s       | no       |
| ReuseConnections| true     | no       |

Validation errors: return all validation failures at once (not one-at-a-time).

### Config Validation Rules

- If both `Body` and `BodyFile` are non-empty, return validation error
- `BodyFile` is read once during config loading; its contents replace the `Body` field (parameter substitution applies to the loaded content)
- Both `Body` and `BodyFile` may be empty (valid for GET/HEAD/DELETE)
- `BodyFile` in server mode: path is relative to the server's working directory. Reject paths containing `..` to prevent directory traversal.

### Config Precedence (CLI mode)

1. CLI flags (highest priority)
2. Config file (`--config path.json`)
3. Built-in defaults (lowest priority)

Loading: if `--config` is provided, parse the JSON file first, then overlay any explicitly-set CLI flags on top. Use cobra's `cmd.Flags().Changed("flag-name")` to distinguish "user set this" from "default value."

## Snapshot (primary output type)

```go
type Snapshot struct {
    TestID        string              `json:"test_id"`
    Phase         string              `json:"phase"`
    StartTime     time.Time           `json:"start_time"`
    EndTime       time.Time           `json:"end_time"`
    Duration      HumanDuration       `json:"duration"`
    WarmupDuration HumanDuration      `json:"warmup_duration"`
    TotalRequests int64               `json:"total_requests"`
    TotalErrors   int64               `json:"total_errors"`
    ErrorRate     float64             `json:"error_rate"`
    TargetRPS     float64             `json:"target_rps"`
    ActualRPS     float64             `json:"actual_rps"`
    Latency       LatencyStats        `json:"latency"`
    StatusCodes   map[int]int64       `json:"status_codes"`
    Errors        map[string]int64    `json:"errors"`
    TimeSeries    []TimeSeriesBucket  `json:"time_series"`
}

type LatencyStats struct {
    P50  int64 `json:"p50_us"`   // microseconds
    P95  int64 `json:"p95_us"`
    P99  int64 `json:"p99_us"`
    P999 int64 `json:"p999_us"`
    Max  int64 `json:"max_us"`
    Mean int64 `json:"mean_us"`
    Min  int64 `json:"min_us"`
}

type TimeSeriesBucket struct {
    Timestamp time.Time      `json:"timestamp"`
    Requests  int64          `json:"requests"`
    Errors    int64          `json:"errors"`
    P50       int64          `json:"p50_us"`
    P99       int64          `json:"p99_us"`
    IsWarmup  bool           `json:"is_warmup"`
}
```

This struct is used for: JSON CLI output, human-readable report input, API response body, Postgres JSONB column. All latency values are in microseconds (int64).

## Engine Design

1. Build HTTP client with tuned transport:
   - `MaxIdleConns` and `MaxIdleConnsPerHost` = concurrency + 10
   - `DisableKeepAlives` = `!ReuseConnections`
   - Disable automatic redirect following: set `CheckRedirect` to return `http.ErrUseLastResponse` so the redirect response itself (301, 302, etc.) is captured and recorded with its actual status code
   - Force HTTP/1.1: set `Transport.ForceAttemptHTTP2` to `false` and `Transport.TLSNextProto` to `map[string]func(string, *tls.Conn) http.RoundTripper{}` (empty map)
2. Create `rate.Limiter` from target rate with burst of 1 (strict pacing; no request spikes)
3. Launch N workers via `errgroup.Group`
4. Each worker loop: `limiter.Wait(ctx)` → expand URL template → execute request → read body (validate if configured, otherwise discard via `io.Copy(io.Discard, resp.Body)`) → close body → record metrics
5. Warmup transition: double-buffer swap (allocate new histogram, atomically swap pointer under mutex, discard old). Workers do not pause — the swap happens between `RecordRequest` calls under the existing mutex.
6. Duration timer: cancel worker context when done
7. Workers drain in-flight requests (bounded by per-request Timeout), then errgroup completes
8. Return final `Snapshot`

### Parameter Bounds (enforced during config validation)

Server mode enforces these maximums (CLI mode does not, since you're only hurting your own machine):
- `Rate`: max 100,000 req/s
- `Concurrency`: max 10,000 workers
- `Duration`: max 1 hour
- These defaults are configurable via `stressor serve` flags (`--max-rate`, `--max-concurrency`, `--max-duration`)

### Response Validation

When `Validate` is non-nil:
- If `StatusCode` is set (non-zero), any response with a different status is recorded as a validation error
- If `StatusCode` is 0, any 2xx is accepted, non-2xx is a validation error
- If `BodyContains` is set, response body is read into memory (up to 1MB); if the response exceeds 1MB, only the first 1MB is searched. Substring mismatch is a validation error.
- Validation errors are categorized separately from transport errors (`validation_status`, `validation_body`)
- When `Validate` is nil, response body is read and discarded (`io.Copy(io.Discard, resp.Body)`) to free connections

## Server API

All endpoints except `/api/v1/health` require an `X-API-Key` header matching the server's configured key. Requests without a valid key receive 401 Unauthorized.

`--api-key` is required for `stressor serve`. The server refuses to start if no API key is provided (exit 1 with usage message).

Default listen address: `:8080`. Configurable via `--addr` flag.

| Method | Path | Purpose |
|--------|------|---------|
| POST | `/api/v1/test` | Launch test (JSON body = TestConfig) → 201 + test_id |
| GET | `/api/v1/test/{id}` | Test status (phase, elapsed, rps, errors) |
| GET | `/api/v1/test/{id}/metrics` | Full Snapshot (in-progress or final) |
| DELETE | `/api/v1/test/{id}` | Cancel running test |
| GET | `/api/v1/health` | Health check (no auth required) |

### Error Response Format

All error responses use this JSON format:
```json
{"error": "descriptive message"}
```

Specific cases:
- 400 — Invalid config: `{"error": "validation failed: rate must be > 0"}`
- 401 — Missing/invalid API key: `{"error": "unauthorized"}`
- 404 — Test not found (not in memory and not in Postgres): `{"error": "test not found: 01HXYZ..."}`
- 409 — Max concurrent tests reached: `{"error": "max concurrent tests reached"}`

### Request-ID Middleware

Generate a ULID for each request. Include as `X-Request-ID` response header. If the incoming request has an `X-Request-ID` header, use that value instead. Include the request ID in all log entries for that request.

### Test Lifecycle and Storage

Active and recently-completed tests stored in `map[TestID]*runningTest` protected by `sync.RWMutex`. Configurable max concurrent tests (default: 1).

If max concurrent tests is reached, `POST /api/v1/test` returns 409 Conflict.

```go
type runningTest struct {
    ID       TestID
    Config   TestConfig
    Phase    TestPhase            // updated under the parent map's RWMutex
    Cancel   context.CancelFunc   // cancels the engine context
    Snapshot *Snapshot            // nil until phase reaches complete/failed/cancelled
    Started  time.Time
}
```

Both `GET /api/v1/test/{id}` and `GET /api/v1/test/{id}/metrics` check memory first, then fall back to Postgres for flushed results.

**Cache-then-dump retention:**
1. When a test completes (phase = complete, failed, or cancelled), its Snapshot remains in memory
2. A background goroutine periodically flushes completed test results to Postgres (configurable interval, default: 30s)
3. After successful flush, the test is removed from the in-memory map
4. If the server shuts down gracefully, all pending results are flushed before exit

**Postgres schema** (created by the server on startup if not exists):
```sql
CREATE TABLE IF NOT EXISTS test_results (
    test_id    TEXT PRIMARY KEY,
    config     JSONB NOT NULL,
    snapshot   JSONB NOT NULL,
    phase      TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    completed_at TIMESTAMPTZ
);
```

Connection string provided via `--db` flag or `STRESSOR_DB_URL` environment variable. If neither is set, persistence is disabled and completed tests are retained in memory with a cap (default: 100, oldest evicted first).

## Metrics

- **HDR histogram**: 1μs–60s range, 3 significant figures (~128KB memory per histogram)
- **Double-buffer for warmup**: new histogram allocated at warmup end, old discarded. No worker pause needed — swap is atomic under existing mutex.
- **Percentiles**: p50, p95, p99, p99.9, max, mean, min
- **Status codes**: map[int]int64
- **Errors**: categorized:
  - `timeout` — context deadline exceeded or client timeout
  - `connection_refused` — dial TCP connection refused
  - `connection_reset` — connection accepted then dropped by server
  - `dns_error` — DNS resolution failure
  - `tls_error` — TLS handshake failure
  - `read_error` — response body read failure
  - `context_cancelled` — test was stopped (distinct from timeout)
  - `validation_status` — response status code mismatch
  - `validation_body` — response body substring check failed
- **Time series**: per-second buckets with request count, errors, p50/p99
  - Buckets where warmup ends mid-second are excluded from the time series (the partial second is discarded)
  - First included bucket starts at the first full second after warmup completes
  - When a test is cancelled mid-second, the partial final second is included in the time series (unlike warmup, this data is valuable)

## CLI Output

### Live Terminal Progress (stderr)

Print a single updating line to stderr every second:
```
elapsed=15s requests=1520 rps=101.2 errors=5 p99=12.4ms
```
Use `\r` to overwrite the previous line. Detect `!term.IsTerminal(os.Stderr.Fd())` and disable live output when stderr is piped (print nothing to stderr in that case).

### Final Human-Readable Report (stdout)

```
=== Stress Test Results ===
Duration:    60s (warmup: 10s excluded)
Requests:    5,000 total | 23 errors (0.46%)
Throughput:  100.0 req/s (target: 100)

Latency:
  p50    4.2ms
  p95   12.1ms
  p99   28.4ms
  p99.9 142.3ms
  max   312.1ms

Status Codes:
  200  4950 (99.0%)
  404    27  (0.5%)
  500    23  (0.5%)

Errors:
  timeout            15
  connection_refused  8
```

With `--json` flag: output the full `Snapshot` struct as JSON to stdout instead. Do not print the human-readable report when `--json` is set.

### --verbose Flag

When set: log each HTTP request to stderr with timestamp, method, URL, status code, and latency (e.g. `2026-03-14T10:00:01Z GET /api/v1/query/posts?limit=10 200 4.2ms`). In server mode, increase log verbosity to include per-request entries in the structured logger.

## Graceful Shutdown

- SIGINT/SIGTERM → cancel context → workers drain in-flight requests → final metrics collected
- Second signal → `os.Exit(1)`
- Server mode: `http.Server.Shutdown(ctx)` with 30s deadline, flush all pending test results to Postgres, then exit

## Implementation Steps

Each step builds one function or equivalent unit of boilerplate. Run `go build ./...` and `go test ./...` after every step. Do not proceed to the next step until the current step compiles and all tests pass.

### Phase 1: Foundation

1.1. `go mod init github.com/hegner123/stressor` + Justfile with build/install targets.
     **Test:** `go build ./...` compiles (empty module).

1.2. `cmd/main.go` — package main, calls `Execute()`.
     **Test:** binary compiles and exits 0.

1.3. `cmd/root.go` — cobra root command with `--json` and `--verbose` global flags.
     **Test:** `stressor --help` prints usage to stderr.

1.4. `cmd/version.go` — `var version string` + version subcommand that prints it to stdout.
     **Test:** `stressor version` outputs a string to stdout.

1.5. `internal/config/types.go` — `HumanDuration` type with `UnmarshalJSON`/`MarshalJSON`.
     **Test:** round-trip marshal `"30s"` → HumanDuration → `"30s"`. Verify `"invalid"` returns error. Verify nanosecond integer input is rejected.

1.6. `internal/config/types.go` — `Hostname` type with `Valid() bool` and `Validate() error`.
     **Test:** `"https://example.com"` valid. `"example.com"` (no scheme) invalid. `"https://example.com/"` strips trailing slash. `"https://example.com/path"` invalid (has path). `"https://"` invalid (empty after scheme). `"https://example.com:8080"` valid.

1.7. `internal/config/types.go` — `TestID` type with `NewTestID() TestID` using `ulid.Make().String()`.
     **Test:** generated ID is 26 characters. Two sequential IDs are lexicographically ordered.

1.8. `internal/config/types.go` — `Rate` type with `Valid() bool`. Must be > 0.
     **Test:** `Rate(100).Valid()` true. `Rate(0).Valid()` false. `Rate(-1).Valid()` false.

1.9. `internal/config/types.go` — `Concurrency` type with `Valid() bool`. Must be > 0.
     **Test:** `Concurrency(10).Valid()` true. `Concurrency(0).Valid()` false.

1.10. `internal/config/types.go` — `TestPhase` type with all 7 constants.
      **Test:** verify each constant's string value matches its expected JSON representation.

1.11. `internal/config/config.go` — `ParamPool` struct with `Validate() error`.
      **Test:** values-only valid. Range-only valid. Both set returns error. Neither set returns error. `RangeMax < RangeMin` returns error. `Strategy` defaults to `"sequential"`. Unknown strategy returns error.

1.12. `internal/config/config.go` — `ResponseValidation` struct (data-only, no methods needed yet).
      **Test:** JSON round-trip with `StatusCode` and `BodyContains`.

1.13. `internal/config/config.go` — `TestConfig` struct with `Validate() error`. Applies defaults table, checks required fields, validates nested types. Returns all errors at once. Does not enforce server-mode bounds (that is a separate function).
      **Test:** valid config passes. Missing `Host` returns error. Missing `Rate` returns error. Missing `Duration` returns error. `Method` defaults to `"GET"`. `Concurrency` defaults to 10. `Timeout` defaults to 10s. `Body` + `BodyFile` both set returns error. Multiple missing fields returns multiple errors.

1.14. `internal/config/config.go` — `ValidateServerBounds(cfg TestConfig, rateLimitMax Rate, concurrencyMax Concurrency, durationMax HumanDuration) error`. Enforces server-mode parameter ceilings.
      **Test:** rate within bounds passes. Rate exceeding bound returns error. Same for concurrency and duration.

1.15. `internal/config/config.go` — `LoadConfigFile(path string) (TestConfig, error)`. Reads JSON file, unmarshals, calls `Validate()`.
      **Test:** write a temp JSON file, load it, verify fields. Invalid JSON returns error. Missing required fields returns validation error.

### Phase 2: Metrics

2.1. `internal/metrics/histogram.go` — `NewHistogram() *hdrhistogram.Histogram` wrapper. Constructs with 1μs–60s range, 3 significant figures.
     **Test:** record values 100, 500, 1000. Verify `ValueAtPercentile(50.0)` returns a value in expected range. Verify `Min()`, `Max()`, `Mean()` are sensible.

2.2. `internal/metrics/snapshot.go` — `Snapshot`, `LatencyStats`, `TimeSeriesBucket` struct definitions.
     **Test:** JSON round-trip a populated Snapshot. Verify all fields serialize with correct JSON keys.

2.3. `internal/metrics/collector.go` — `NewCollector() *Collector`. Constructor pre-sizes `statusCodes` (8) and `errors` (9) maps. Holds mutex + histogram.
     **Test:** newly created collector has zero `TotalRequests`. Maps are initialized with correct capacity (verify non-nil).

2.4. `internal/metrics/collector.go` — `RecordRequest(statusCode int, latencyUs int64, errCategory string)`. Locks mutex, records histogram value, increments counters. Error categorization string is computed by caller before this call.
     **Test:** record 3 requests (200/1000μs, 200/2000μs, 500/5000μs). Verify `TotalRequests` is 3. Verify `statusCodes[200]` is 2, `statusCodes[500]` is 1.

2.5. `internal/metrics/collector.go` — `RecordError(category string)`. Increments error counter under mutex.
     **Test:** record "timeout" twice, "dns_error" once. Verify counts.

2.6. `internal/metrics/collector.go` — `ResetForMeasurement()`. Double-buffer swap: allocates new histogram, swaps under mutex, resets counters. Returns old histogram (for inspection in tests).
     **Test:** record 100 requests, call reset, verify new counts are zero. Record 10 more, verify counts are 10.

2.7. `internal/metrics/collector.go` — `TakeSnapshot(testID string, phase TestPhase, startTime time.Time, targetRPS float64, warmupDuration HumanDuration) Snapshot`. Reads histogram percentiles, computes actual RPS, builds Snapshot under mutex.
     **Test:** record known values, take snapshot, verify p50/p95/p99/max/min are in expected ranges. Verify `ErrorRate` computation.

2.8. `internal/metrics/timeseries.go` — `NewTimeSeries(capacity int) *TimeSeries`. Pre-allocates bucket slice.
     **Test:** `NewTimeSeries(60)` has zero buckets, capacity 60.

2.9. `internal/metrics/timeseries.go` — `RecordBucket(bucket TimeSeriesBucket)`. Appends bucket. `MarkWarmupEnd()` records the boundary index.
     **Test:** record 5 warmup buckets, call `MarkWarmupEnd()`, record 3 measurement buckets. `Buckets()` returns only the 3 measurement buckets (warmup excluded). Partial warmup-end bucket is discarded.

2.10. `internal/metrics/report.go` — `FormatHumanReport(snap Snapshot) string`. Produces the human-readable report string matching the format in the CLI Output section.
      **Test:** pass a known Snapshot, verify output contains expected substrings ("Stress Test Results", latency values, status codes).

2.11. `internal/metrics/report.go` — `FormatJSON(snap Snapshot) ([]byte, error)`. JSON-marshals the Snapshot.
      **Test:** marshal and unmarshal a Snapshot, verify round-trip equality.

### Phase 3: Params + URL

3.1. `internal/params/pool.go` — `ResolvePool(p ParamPool) ([]string, error)`. Expands range to string slice, or returns values directly.
     **Test:** range 1–5 produces `["1","2","3","4","5"]`. Values `["a","b"]` returned as-is. Invalid pool returns error.

3.2. `internal/params/strategy.go` — `NewSequentialSelector(values []string) *SequentialSelector` with `Next() string`. Per-instance cursor, wraps at end.
     **Test:** values `["a","b","c"]`, call `Next()` 5 times → `"a","b","c","a","b"`.

3.3. `internal/params/strategy.go` — `NewRandomSelector(values []string) *RandomSelector` with `Next() string`. Uniform random.
     **Test:** values `["a","b","c"]`, call `Next()` 100 times, verify all 3 values appear at least once (statistical, not deterministic).

3.4. `internal/params/strategy.go` — `NewSelector(values []string, strategy string) (Selector, error)`. Factory that returns sequential or random. `Selector` interface has `Next() string`.
     **Test:** `"sequential"` returns SequentialSelector. `"random"` returns RandomSelector. `"unknown"` returns error.

3.5. `internal/engine/url.go` — `ParseTemplate(template string) (ParsedTemplate, error)`. Pre-parses `{name}` placeholders, extracts positions. No regex — scan for `{` and `}`.
     **Test:** `"/api/{datatype}?limit={limit}"` produces 2 placeholders: `datatype` at correct offsets, `limit` at correct offsets. `"/no/placeholders"` produces 0 placeholders. Unclosed `{` returns error.

3.6. `internal/engine/url.go` — `(pt ParsedTemplate) Expand(params map[string]string) string`. Substitutes placeholder values by index.
     **Test:** template `"/api/{datatype}?limit={limit}"` with `{"datatype":"posts","limit":"10"}` produces `"/api/posts?limit=10"`. Missing param key panics (trusted caller, precondition).

### Phase 4: Engine

4.1. `internal/engine/worker.go` — `BuildHTTPClient(cfg TestConfig) *http.Client`. Tuned transport, keep-alive toggle, redirect capture, HTTP/1.1 forced.
     **Test:** client with `ReuseConnections=true` has keep-alives enabled. Client with `ReuseConnections=false` has keep-alives disabled. `CheckRedirect` returns `http.ErrUseLastResponse`. `ForceAttemptHTTP2` is false.

4.2. `internal/engine/worker.go` — `CategorizeError(err error) string`. Maps Go error types to category strings (`"timeout"`, `"connection_refused"`, `"dns_error"`, etc.). Uses `errors.Is`/`errors.As`.
     **Test:** `context.DeadlineExceeded` → `"timeout"`. `*net.OpError` with connection refused → `"connection_refused"`. `context.Canceled` → `"context_cancelled"`. Unknown error → `"unknown"`.

4.3. `internal/engine/worker.go` — `ValidateResponse(resp *http.Response, body []byte, v ResponseValidation) (string, bool)`. Returns error category and whether validation passed.
     **Test:** status 200 with `StatusCode=200` passes. Status 404 with `StatusCode=200` returns `"validation_status"`. Body containing `"hello"` with `BodyContains="hello"` passes. Body missing substring returns `"validation_body"`.

4.4. `internal/engine/worker.go` — `ExecuteRequest(ctx context.Context, client *http.Client, method string, url string, headers map[string]string, body string) (statusCode int, latencyUs int64, errCategory string)`. Single request execution. Times the round trip. Reads/discards body. Defers `resp.Body.Close()`.
     **Test:** use `httptest.NewServer` returning 200, verify statusCode=200 and latencyUs > 0 and errCategory is empty. Use server returning 500, verify statusCode=500. Use unreachable address, verify errCategory is `"connection_refused"`.

4.5. `internal/engine/worker.go` — `ExecuteRequestWithValidation(ctx context.Context, client *http.Client, method string, url string, headers map[string]string, body string, validation *ResponseValidation, buf *bytes.Buffer) (statusCode int, latencyUs int64, errCategory string)`. Like ExecuteRequest but reads body into buffer for validation when validation is non-nil.
     **Test:** server returns `{"ok":true}` with status 200. Validation `StatusCode=200, BodyContains="ok"` passes. Validation `BodyContains="missing"` returns `"validation_body"`.

4.6. `internal/engine/engine.go` — `New(cfg TestConfig, log *slog.Logger) *Engine`. Constructor. Precondition panics: config must already be validated (rate > 0, concurrency > 0). Pre-parses URL template. Builds HTTP client. Creates rate limiter.
     **Test:** valid config produces Engine without panic. Zero rate panics (`requirePanic`). Zero concurrency panics.

4.7. `internal/engine/engine.go` — `(e *Engine) Run(ctx context.Context) (Snapshot, error)`. Full orchestration: launches workers via errgroup, rate-limited loop, warmup timer, duration timer, returns final snapshot.
     **Test:** run against `httptest.NewServer` at rate=10, concurrency=2, duration=2s. Verify snapshot has `TotalRequests` > 0, `ActualRPS` > 0, latency percentiles > 0. Verify `Phase` is `"complete"`.

4.8. `internal/engine/engine.go` — warmup integration within `Run`. When warmup > 0, collector resets after warmup elapses.
     **Test:** run with warmup=1s, duration=2s, rate=10. Verify snapshot `WarmupDuration` is ~1s. Verify `TotalRequests` reflects only post-warmup requests (approximately 10, not 20).

### Phase 5: CLI Mode

5.1. `cmd/run.go` — `runCmd` cobra command with all flags (`--host`, `--endpoint`, `--method`, `--header`, `--rate`, `--concurrency`, `--duration`, `--timeout`, `--warmup`, `--config`, `--reuse-connections`). Parses flags into TestConfig. No execution yet — just prints the parsed config as JSON for verification.
     **Test:** `stressor run --host http://localhost --endpoint /test --rate 10 --duration 5s` outputs valid JSON config.

5.2. `cmd/run.go` — config file loading with flag overlay. When `--config` is set, load file first, then override with explicitly-set flags using `cmd.Flags().Changed()`.
     **Test:** write temp config JSON with rate=5. Run with `--config <file> --rate 20`. Verify rate is 20 (flag wins). Verify other fields from file are preserved.

5.3. `cmd/run.go` — wire Engine execution. `runCmd` creates Engine, calls `Run(ctx)`, captures Snapshot.
     **Test:** integration test with `httptest.NewServer` + `exec.Command`. Verify exit code 0 and stdout contains "Stress Test Results".

5.4. `internal/output/terminal.go` — `NewLiveWriter(w io.Writer, isTTY bool) *LiveWriter` with `Update(elapsed time.Duration, requests int64, rps float64, errors int64, p99Us int64)`. Writes `\r`-overwriting line when TTY, nothing when not.
     **Test:** write to a `bytes.Buffer` (non-TTY mode), verify empty output. Write to buffer with `isTTY=true`, verify output contains `"elapsed="`.

5.5. `internal/output/json.go` — `WriteJSON(w io.Writer, snap Snapshot) error`. Marshals snapshot to writer.
     **Test:** write to buffer, unmarshal, verify round-trip.

5.6. `cmd/run.go` — wire `--json` flag. When set, output JSON snapshot to stdout. When not set, output human-readable report.
     **Test:** integration test with `--json` flag. Verify stdout is valid JSON. Without flag, verify stdout contains `"Stress Test Results"`.

5.7. `cmd/run.go` — wire `--verbose` flag. When set, log each request to stderr.
     **Test:** integration test with `--verbose`. Verify stderr contains request log lines with method, URL, status.

5.8. `cmd/run.go` — graceful shutdown. Wire SIGINT/SIGTERM handling: first signal cancels context, second calls `os.Exit(1)`.
     **Test:** start a long run, send SIGINT, verify exit code 0 and stdout contains partial results.

### Phase 6: Server Mode

6.1. `internal/server/middleware.go` — `RecoveryMiddleware(log *slog.Logger) func(http.Handler) http.Handler`. Catches panics, returns 500 `{"error":"internal server error"}`, logs stack trace.
     **Test:** handler that panics → response is 500 with correct JSON body. Handler that doesn't panic → passes through.

6.2. `internal/server/middleware.go` — `APIKeyMiddleware(key string) func(http.Handler) http.Handler`. Checks `X-API-Key` header. Returns 401 on mismatch.
     **Test:** correct key → passes through. Missing key → 401. Wrong key → 401.

6.3. `internal/server/middleware.go` — `RequestIDMiddleware() func(http.Handler) http.Handler`. Generates ULID or uses incoming `X-Request-ID`. Sets response header. Stores in context.
     **Test:** no incoming header → response has `X-Request-ID` (26 chars). Incoming `X-Request-ID: abc` → response has `X-Request-ID: abc`.

6.4. `internal/server/handlers.go` — `handleHealth(w http.ResponseWriter, r *http.Request)`. Returns 200 `{"status":"ok"}`.
     **Test:** GET /api/v1/health returns 200 with correct body. No auth required.

6.5. `internal/server/server.go` — `TestManager` struct with `map[TestID]*runningTest`, `sync.RWMutex`, `testsMax int`. Constructor `NewTestManager(testsMax int) *TestManager`.
     **Test:** new manager has empty map. `testsMax` is stored.

6.6. `internal/server/server.go` — `(m *TestManager) StartTest(cfg TestConfig, log *slog.Logger) (TestID, error)`. Creates runningTest, checks concurrent limit, launches engine in goroutine. Returns 409-mapped error if at capacity.
     **Test:** start one test (mock engine or short duration), verify ID returned. Start second test when max=1, verify error.

6.7. `internal/server/server.go` — `(m *TestManager) GetStatus(id TestID) (runningTest, error)`. Returns test by ID or not-found error.
     **Test:** start a test, get status by ID, verify phase. Get unknown ID, verify error.

6.8. `internal/server/server.go` — `(m *TestManager) GetMetrics(id TestID) (Snapshot, error)`. Returns snapshot (in-progress or complete) by ID.
     **Test:** start and complete a test, get metrics, verify snapshot has data.

6.9. `internal/server/server.go` — `(m *TestManager) CancelTest(id TestID) error`. Calls cancel func, sets phase to cancelled.
     **Test:** start a long test, cancel it, verify phase is cancelled.

6.10. `internal/server/handlers.go` — `handleCreateTest(w http.ResponseWriter, r *http.Request)`. Reads body with `MaxBytesReader` (1MB), unmarshals TestConfig, validates (with server bounds), calls `StartTest`. Returns 201 + test_id or error.
      **Test:** valid POST → 201 with test_id in response. Invalid JSON → 400. Missing required fields → 400 with validation message. Body > 1MB → 413.

6.11. `internal/server/handlers.go` — `handleGetTestStatus(w http.ResponseWriter, r *http.Request)`. Extracts ID from path, calls `GetStatus`.
      **Test:** valid ID → 200 with phase/elapsed. Unknown ID → 404.

6.12. `internal/server/handlers.go` — `handleGetTestMetrics(w http.ResponseWriter, r *http.Request)`. Extracts ID from path, calls `GetMetrics`.
      **Test:** completed test → 200 with full Snapshot JSON. Unknown ID → 404.

6.13. `internal/server/handlers.go` — `handleDeleteTest(w http.ResponseWriter, r *http.Request)`. Extracts ID, calls `CancelTest`.
      **Test:** running test → 200. Unknown ID → 404. Already completed → 200 (no-op).

6.14. `internal/server/server.go` — `NewServer(addr string, apiKey string, manager *TestManager, log *slog.Logger) *Server`. Wires routes and middleware chain (recovery → request-ID → API key → handler). Health bypasses API key.
      **Test:** create server, verify `/api/v1/health` responds without auth. Verify `/api/v1/test` requires auth.

6.15. `internal/server/server.go` — `(s *Server) ListenAndServe(ctx context.Context) error`. Starts HTTP server with graceful shutdown wired to context.
      **Test:** start server, make health request, cancel context, verify server stops without error.

6.16. `cmd/serve.go` — `serveCmd` cobra command with flags (`--addr`, `--api-key`, `--db`, `--max-rate`, `--max-concurrency`, `--max-duration`, `--max-tests`). Wires signal handling.
      **Test:** `stressor serve --help` prints flag usage. `stressor serve` without `--api-key` exits with error.

### Phase 7: Storage

7.1. `internal/storage/postgres.go` — `Connect(connStr string) (*sql.DB, error)`. Opens connection, pings, returns pool.
     **Test:** skip if no DB available. Otherwise connect to test DB, verify ping succeeds.

7.2. `internal/storage/postgres.go` — `EnsureSchema(ctx context.Context, db *sql.DB) error`. Creates `test_results` table if not exists.
     **Test:** call twice, no error on second call (idempotent).

7.3. `internal/storage/postgres.go` — `WriteResult(ctx context.Context, db *sql.DB, snap Snapshot, cfg TestConfig) error`. Inserts one row with parameterized query. Pair assertion: validates Snapshot fields before write.
     **Test:** write a result, read it back with raw SQL, verify fields match.

7.4. `internal/storage/postgres.go` — `ReadResult(ctx context.Context, db *sql.DB, testID string) (Snapshot, TestConfig, error)`. Reads one row by ID. Pair assertion: validates Snapshot after read.
     **Test:** write then read, verify round-trip. Read nonexistent ID, verify not-found error.

7.5. `internal/storage/postgres.go` — `FlushResults(ctx context.Context, db *sql.DB, results []flushItem) (int, error)`. Batch insert up to 50 results. Returns count inserted.
     **Test:** flush 3 items, verify 3 returned and all readable.

7.6. `internal/server/server.go` — `(m *TestManager) StartFlushLoop(ctx context.Context, db *sql.DB, interval time.Duration)`. Background goroutine: every interval, collects completed tests, calls `FlushResults`, removes flushed tests from map.
     **Test:** start flush loop with 100ms interval, complete a test, wait 200ms, verify test removed from in-memory map and present in DB.

7.7. `internal/server/server.go` — integrate Postgres fallback into `GetStatus` and `GetMetrics`. When test not in memory and DB is configured, query Postgres.
     **Test:** complete test, flush to DB, remove from memory, query status → returns from DB. Query metrics → returns from DB.

7.8. `internal/server/server.go` — in-memory fallback when no DB configured. `(m *TestManager) evictOldest()`. Removes oldest completed test when cap (100) is reached.
     **Test:** set cap to 3, complete 4 tests, verify only 3 remain (oldest evicted).

### Phase 8: Integration Tests

8.1. `cmd/run_test.go` — CLI integration: `exec.Command` runs `stressor run` against an `httptest.NewServer`. Verifies stdout report, exit code 0.
     **Test:** end-to-end CLI happy path.

8.2. `cmd/run_test.go` — CLI integration with `--json` flag. Verifies stdout is valid JSON matching Snapshot.
     **Test:** JSON output mode.

8.3. `cmd/run_test.go` — CLI integration with `--config` + flag override. Writes temp config, overrides rate via flag.
     **Test:** config precedence.

8.4. `cmd/serve_test.go` — Server integration: start server in goroutine, POST test, poll status until complete, GET metrics, verify Snapshot.
     **Test:** end-to-end server happy path.

8.5. `cmd/serve_test.go` — Server integration: POST test when one already running, verify 409.
     **Test:** concurrent test limit.

8.6. `cmd/serve_test.go` — Server integration: POST test, DELETE mid-run, verify cancelled phase.
     **Test:** cancellation.

8.7. `cmd/serve_test.go` — Server integration: verify unauthenticated requests get 401.
     **Test:** API key enforcement.

## Build

```justfile
version := `git describe --tags --always --dirty 2>/dev/null || echo "dev"`

build:
    go build -ldflags '-s -w -X main.version={{version}}' -o out/stressor ./cmd/
    codesign -s - out/stressor

install: build
    cp out/stressor /usr/local/bin/stressor
```

`cmd/version.go` declares `var version string` at package level, populated by ldflags at build time. The `stressor version` subcommand prints this value to stdout.

## Verification

1. `go build ./...` compiles cleanly
2. `stressor run --host http://localhost:8080 --endpoint /health --rate 10 --duration 5s` produces latency report on stdout
3. `stressor run --config test.json --json` outputs valid JSON matching Snapshot struct to stdout
4. `stressor run --config test.json --rate 20` uses rate=20 (flag overrides file value)
5. `stressor serve --addr :9090 --api-key secret123` starts server; requests without `X-API-Key: secret123` receive 401
6. `curl -H "X-API-Key: secret123" -X POST localhost:9090/api/v1/test -d '{...}'` returns 201 with ULID test_id
7. POST when test already running returns 409
8. SIGINT during a run produces partial results (graceful shutdown)
9. With `--db` configured, completed tests appear in `test_results` table and are evicted from memory
10. `go test ./...` passes
