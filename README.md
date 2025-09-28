
## License
MIT (add LICENSE file if required).
# service-health-checker (lightmon)

A lightweight Go (1.22) daemon that periodically probes configured HTTP(S) endpoints and TCP sockets, maintains rolling state with recovery semantics, and exposes human + machine friendly endpoints plus Prometheus metrics.

## Features
- Multiple target types: `http`, `tcp`.
- Per-target intervals, timeouts, success/failure thresholds.
- Stateful logic: `unknown → degraded → healthy` and `healthy → degraded → down` with recovery path.
- Prometheus metrics for state, latency (histogram), up status, last check timestamp, consecutive success/fail counts, and errors.
- JSON APIs:
  - `GET /healthz` aggregate summary `{total, healthy, degraded, down, unknown, timestamp}`.
  - `GET /api/status` per-target detailed array.
  - `GET /metrics` Prometheus exposition.
  - `GET /api/version` build information (stretch feature implemented).
- Jitter (±10%) added to intervals to avoid thundering herd.
- Graceful shutdown on SIGINT/SIGTERM.
- Simple YAML configuration with sane defaults.
- Docker & docker-compose with optional Prometheus + Grafana stack.
- Sample Prometheus alert rules.

## Quick Start (Local)
```bash
# Run tests
go test ./...

# Run (uses config.yaml if present)
go run ./cmd/lightmon

# Specify config file
go run ./cmd/lightmon -config config.example.yaml
```

Visit:
- http://localhost:8080/healthz
- http://localhost:8080/api/status
- http://localhost:8080/metrics

## Configuration
Example: `config.example.yaml`
```yaml
server:
  listen: ":8080"
  read_header_timeout: 5s
  read_timeout: 15s
  write_timeout: 15s
  idle_timeout: 60s
  graceful_timeout: 20s

targets:
  - name: example-http
    type: http
    url: https://example.org/
    expected_status: [200,301,302]
    interval: 30s
    timeout: 4s
    failure_threshold: 3
    success_threshold: 2
    tags:
      env: demo
```
Field reference (per target):
- `name` (string, unique, required)
- `type` (http|tcp, required)
- `url` (for http)
- `address` (for tcp, host:port)
- `method` (HTTP method, default GET)
- `headers` (map)
- `expected_status` (array, default [200])
- `allow_redirects` (bool, default false -> treat 3xx as final)
- `skip_tls_verify` (bool, default false; uses `InsecureSkipVerify` #nosec)
- `interval` (duration, default 30s)
- `timeout` (duration, default 4s, auto-clamped < interval)
- `failure_threshold` (int, default 3)
- `success_threshold` (int, default 2)
- `enabled` (bool, default true if omitted)
- `tags` (map[string]string)

## State Machine
Start: `unknown`.
- On success: increment `consecutive_success`, reset `consecutive_fail`.
  - If `consecutive_success >= success_threshold` => `healthy`.
  - If recovering (down/degraded/unknown) but below threshold => `degraded`.
- On failure: increment `consecutive_fail`, reset `consecutive_success`.
  - If `consecutive_fail >= failure_threshold` => `down`.
  - Else if was `healthy` => `degraded`.

## Metrics
(All metrics prefixed with `lightmon_`)
- `lightmon_target_up{ name, type }` gauge: 1 if state healthy|degraded else 0.
- `lightmon_target_state{ name, type }` gauge: 0 unknown, 1 healthy, 2 degraded, 3 down.
- `lightmon_target_latency_seconds{ name, type }` histogram buckets: 0.02,0.05,0.1,0.2,0.5,1,2.
- `lightmon_check_errors_total{ name, type }` counter.
- `lightmon_last_check_timestamp{ name, type }` gauge (Unix seconds).
- `lightmon_consecutive_failures{ name, type }` gauge.
- `lightmon_consecutive_success{ name, type }` gauge.

### Sample PromQL
Down targets:
```
lightmon_target_state == 3
```
Latency p95 > 500ms:
```
histogram_quantile(0.95, sum(rate(lightmon_target_latency_seconds_bucket[5m])) by (le,name,type)) > 0.5
```

## Docker
Build image:
```bash
docker build -t service-health-checker:local .
```
Run:
```bash
docker run --rm -p 8080:8080 -v $(pwd)/config.example.yaml:/config.yaml service-health-checker:local -config /config.yaml
```

## docker-compose (with Prometheus & Grafana)
```bash
docker compose up --build
```
Prometheus: http://localhost:9090
Grafana: http://localhost:3000 (admin/admin)

## GitHub Actions / Image Publishing
Workflow `.github/workflows/docker-publish.yml` builds multi-arch (linux/amd64, linux/arm64) images and pushes to Docker Hub repository `MarzouguiAhmed9/service-health-checker` on pushes to `main` and tags starting with `v`.

Required repository secrets:
- `DOCKERHUB_USERNAME`
- `DOCKERHUB_TOKEN`

## Build Info Endpoint
`/api/version` returns JSON with version, commit, build_time, server_time. These fields are injected via `-ldflags` at build (see Dockerfile). Example:
```json
{"version":"v1.0.0","commit":"abcdef1","build_time":"2025-09-28T12:34:56Z","server_time":"..."}
```

## Development
Lint / vet / tests with race:
```bash
go vet ./...
go test -race ./...
```

## Roadmap
- gRPC target type
- ICMP (with privileged helper)
- UI dashboard
- Persistent state snapshot storage
- Webhook notifications (Slack, etc.)
- Config reload (SIGHUP)

## Security Notes
- TLS skip option uses `InsecureSkipVerify` and should be avoided in production.
- No authentication on endpoints (deploy behind ingress / reverse proxy if needed).

