# stressor

A dual-mode HTTP load testing tool for CMS APIs. Run tests directly from the CLI for quick local iteration, or deploy as an HTTP server in remote data centers to capture real-world network latency and throughput metrics.

## Features

- **CLI mode** (`stressor run`) — execute stress tests directly with flags or a JSON config file
- **Server mode** (`stressor serve`) — HTTP API for triggering tests remotely, with API key authentication
- **HDR histogram latency** — production-grade percentile accuracy (p50/p95/p99/p99.9) via hdrhistogram-go
- **URL template parameters** — vary requests with `{placeholder}` substitution from value lists or integer ranges
- **Response validation** — optional status code and body substring checks to distinguish fast-and-correct from fast-and-broken
- **Connection reuse toggle** — test with keep-alive (throughput) or fresh connections (cold-start latency)
- **Warmup period** — exclude initial connection establishment from final metrics
- **Per-second time series** — track latency and throughput over time, not just aggregates
- **Error categorization** — separate timeout, connection refused, DNS, TLS, reset, and validation errors
- **Postgres persistence** — cache-then-dump: completed test results flush to Postgres automatically
- **Graceful shutdown** — SIGINT produces partial results instead of losing data
- **JSON output** — `--json` flag for machine-readable results

## Installation

```bash
go install github.com/hegner123/stressor/cmd@latest
```

Or build from source:

```bash
git clone https://github.com/hegner123/stressor.git
cd stressor
just build
# Binary is at out/stressor
```

## Usage

### CLI Mode

Run a basic load test:

```bash
stressor run \
  --host https://cms.example.com \
  --endpoint "/api/content/{id}?limit={limit}" \
  --rate 100 \
  --concurrency 10 \
  --duration 30s \
  --warmup 5s
```

Use a JSON config file with flag overrides:

```bash
stressor run --config test.json --rate 200 --json
```

Example config file:

```json
{
  "host": "https://cms.example.com",
  "endpoint": "/api/content/{id}",
  "rate": 100,
  "concurrency": 10,
  "duration": "30s",
  "warmup": "5s",
  "params": {
    "id": {
      "range_min": 1,
      "range_max": 1000,
      "strategy": "random"
    }
  },
  "validate": {
    "status_code": 200,
    "body_contains": "content"
  }
}
```

### Server Mode

Start the stressor API server:

```bash
stressor serve --api-key your-secret --addr :9090
```

Trigger a test via POST:

```bash
curl -X POST http://localhost:9090/api/v1/test \
  -H "X-API-Key: your-secret" \
  -H "Content-Type: application/json" \
  -d '{"host":"https://cms.example.com","endpoint":"/health","rate":50,"duration":"10s"}'
```

Check results:

```bash
curl http://localhost:9090/api/v1/test/{test_id}/metrics \
  -H "X-API-Key: your-secret"
```

### Output

Human-readable report (default):

```
=== Stress Test Results ===
Duration:    30s (warmup: 5s excluded)
Requests:    2,500 total | 12 errors (0.48%)
Throughput:  100.0 req/s (target: 100)

Latency:
  p50    4.2ms
  p95   12.1ms
  p99   28.4ms
  p99.9 142.3ms
  max   312.1ms

Status Codes:
  200  2488 (99.5%)
  500    12  (0.5%)

Errors:
  timeout            8
  connection_refused  4
```

JSON output with `--json` flag returns the full `Snapshot` struct.

## Configuration

### Postgres Persistence (optional)

Enable result storage with `--db` or the `STRESSOR_DB_URL` environment variable:

```bash
stressor serve --api-key secret --db "postgres://user:pass@host:5432/db?sslmode=disable"
```

Completed tests flush to Postgres automatically and are evicted from memory. Without a database, the server retains the 100 most recent results in memory.

### Server Bounds

Server mode enforces parameter ceilings (configurable via flags):

| Parameter | Default Max | Flag |
|-----------|------------|------|
| Rate | 100,000 req/s | `--max-rate` |
| Concurrency | 10,000 workers | `--max-concurrency` |
| Duration | 1 hour | `--max-duration` |
| Concurrent tests | 1 | `--max-tests` |

## Responsible Use

This tool is intended for testing infrastructure you own or have explicit authorization to test. Unauthorized load testing against third-party services may violate laws and terms of service.

All outgoing requests include a `User-Agent: stressor/<version> (load-test)` header so target servers can identify the traffic source.

## License

[MIT](LICENSE)
