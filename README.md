# Konduit

> Self-hosted distributed tracing and AI-powered root cause analysis for small microservice teams, without the Datadog bill.

## Overview

Konduit is a lightweight observability platform for teams running a handful of microservices. A Go collector accepts traces, logs and metrics from any OpenTelemetry SDK, stores them in ClickHouse, and watches every service's error rate. When a rate jumps, Konduit gathers the failing operations and error logs around that moment and asks Google Gemini for a plain-English root cause. A Next.js dashboard shows it all live. The whole stack starts with one Docker Compose command.

## Features

- **OpenTelemetry ingestion**: OTLP over HTTP for traces, logs and metrics (protobuf or JSON, gzip), plus a simple JSON API
- **Anomaly detection**: z-score against a baseline that excludes the spike itself; one incident per spike, closed automatically when the rate recovers
- **AI root cause analysis**: Gemini gets the metric history, top failing operations and top error messages. Without an API key, a rule-based summary is shown instead
- **Trace explorer**: filter by service, status, duration or operation, then open a nested waterfall with span details and the matching logs
- **Logs and metrics**: server-side search and filters, shareable URLs, charts for any reported metric
- **Survives outages**: rows are batched in memory and retried while ClickHouse is down; when the buffer is full, clients are told to retry
- **Secure by default**: separate write and read keys, dashboard login, collector key never sent to the browser, hardened containers, ports bound to localhost
- **Self-managing storage**: automatic schema migrations, 30-day retention for telemetry and 90 days for anomalies

## Tech Stack

| Layer | Technology |
|-------|------------|
| Collector | Go 1.26, Gin, OTLP/HTTP |
| Storage | ClickHouse 26.8 LTS |
| AI | Google Gemini (model configurable) |
| Dashboard | Next.js 16, React 19, TypeScript |
| Demo | Go with the OpenTelemetry SDK |
| Delivery | Docker Compose, GitHub Actions |

## Architecture

```
your services ──OTLP/HTTP──▶ collector ──batches──▶ ClickHouse
                                │  ▲                    │
                 error rates ───┘  └──── queries ───────┘
                      │                     ▲
                 anomaly engine ──▶ Gemini  │ READ_API_KEY
                                            │
browser ──login──▶ dashboard (server-side proxy)
```

## Project Structure

```
konduit/
├── collector/
│   ├── main.go            startup, shutdown, health check
│   ├── config/            environment settings and validation
│   ├── api/               HTTP routes, authentication, limits
│   ├── otlp/              OpenTelemetry decoding
│   ├── ingest/            validation and batching pipeline
│   ├── analysis/          detector, incident engine, prompts
│   ├── ai/                Gemini client
│   ├── store/             ClickHouse queries, batcher, migrations/
│   ├── models/
│   └── Dockerfile
├── dashboard/
│   ├── src/app/           pages and API routes
│   ├── src/components/    views, charts, waterfall
│   ├── src/lib/           API client, login check, formatting
│   ├── src/proxy.ts       login on every request
│   └── Dockerfile
├── demo-service/          simulated traffic from four services
├── deploy/clickhouse/     server settings
├── scripts/init-env.ps1   creates .env with random secrets
├── .github/               CI and dependency updates
├── docker-compose.yml
└── .env.example
```

## Getting Started

You need [Docker Desktop](https://www.docker.com/products/docker-desktop) and Git.

```bash
git clone https://github.com/MuaazTasawar/konduit.git
cd konduit
```

**1. Create `.env`**

Windows PowerShell generates the secrets for you:

```powershell
powershell -ExecutionPolicy Bypass -File scripts\init-env.ps1
```

On Linux or macOS, run `cp .env.example .env` and fill in the blank values with `openssl rand -hex 24`.

For AI analysis, also set `GEMINI_API_KEY` ([get one here](https://aistudio.google.com/app/apikey)).

**2. Start everything**, with simulated traffic:

```bash
docker compose --profile demo up -d --build
```

Leave out `--profile demo` to run without it.

**3. Open http://localhost:3000** and sign in with `DASHBOARD_USER` and `DASHBOARD_PASSWORD` from `.env`.

### Trigger an anomaly

Wait about a minute after the first start, so that there is a baseline, then:

```powershell
Invoke-RestMethod -Method Post http://localhost:8080/spike/payment-service
```

```bash
curl -X POST http://localhost:8080/spike/payment-service
```

The Anomalies page shows the incident within seconds and its likely cause shortly after. The demo also causes a random spike every 10 minutes.

## Sending Your Own Telemetry

Any OpenTelemetry SDK works. Konduit speaks OTLP over **HTTP**, not gRPC, on port 4317:

```env
OTEL_SERVICE_NAME=my-service
OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317
OTEL_EXPORTER_OTLP_HEADERS=Authorization=Bearer%20<INGEST_API_KEY>
```

Error rates are derived from your spans every 15 seconds. To control the value yourself, report a metric called `error_rate` between 0 and 1.

## API Reference

Send a key as `Authorization: Bearer <key>` or `X-API-Key: <key>`.

| Method | Endpoint | Key | Description |
|--------|----------|-----|-------------|
| POST | `/v1/traces`, `/v1/logs`, `/v1/metrics` | ingest | OTLP/HTTP |
| POST | `/api/v1/traces`, `/api/v1/logs`, `/api/v1/metrics` | ingest | JSON, one object or an array |
| GET | `/api/v1/overview` | read | Totals, per-service latency, throughput |
| GET | `/api/v1/traces` | read | `service`, `status=error`, `min_duration_ms`, `q` |
| GET | `/api/v1/traces/:trace_id` | read | All spans of a trace |
| GET | `/api/v1/logs` | read | `service`, `severity`, `trace_id`, `q` |
| GET | `/api/v1/metrics` | read | `service` (required), `metric` |
| GET | `/api/v1/metrics/catalog` | read | Known services and metrics |
| GET | `/api/v1/anomalies` | read | `service` |
| GET | `/metrics` | read | The collector's own metrics, Prometheus format |
| GET | `/health`, `/ready` | none | Liveness, and readiness including the database |

Read endpoints also take `limit` (up to 1000) and either `window` (minutes) or `since` and `until` (RFC 3339).

## Configuration

`docker compose` reads `.env`; see [.env.example](.env.example). The values you are most likely to change:

| Variable | Description | Default |
|----------|-------------|---------|
| `CLICKHOUSE_PASSWORD` | Database password | required |
| `INGEST_API_KEY` | Key for services that send telemetry | required |
| `READ_API_KEY` | Key the dashboard uses to query | required |
| `DASHBOARD_USER`, `DASHBOARD_PASSWORD` | Dashboard login | `admin`, required |
| `GEMINI_API_KEY`, `GEMINI_MODEL` | AI analysis | off, `gemini-3.8-flash` |
| `BIND_ADDRESS` | Interface for the published ports | `127.0.0.1` |
| `ANOMALY_ZSCORE_THRESHOLD` | Sensitivity; higher means fewer alerts | `2.5` |
| `ANOMALY_MIN_SAMPLES` | Samples needed before detection starts | `10` |
| `CORS_ORIGINS` | Browser origins that may send telemetry directly | `http://localhost:3000` |

[collector/.env.example](collector/.env.example) lists every collector setting, including batching and limits.

## Running in Production

- **Use HTTPS.** The dashboard login and API keys travel in headers. Put a reverse proxy such as Caddy or nginx in front before opening ports beyond localhost.
- **Run one collector.** Incident state is kept in memory, so two collectors on one database would report duplicates.
- **Know the durability limit.** The collector confirms data before it is written, usually within a second. A normal stop writes everything; a crash or power loss can lose what was still buffered.
- **Know what Gemini receives.** With a key set, service names, operation names and error messages around each anomaly are sent to Google. Keep secrets and personal data out of error messages, or leave the key empty.
- **Monitor the monitor.** Scrape `/metrics` and alert when `konduit_rows_buffered` keeps growing or `konduit_rows_rejected_total` increases.
- **Back up ClickHouse.** All data is in the `konduit_clickhouse_data` volume.

### Upgrading from an earlier version

The collector adopts existing tables, and ClickHouse 24.3 data opens in 26.8 unchanged. A volume cannot be opened by the old version again, so copy it first:

```bash
docker compose down
docker run --rm -v konduit_clickhouse_data:/from:ro -v konduit_backup:/to alpine cp -a /from/. /to
```

Also note that spikes are now triggered with `POST` instead of `GET`, ingestion answers `202` instead of `201`, and the dashboard uses `COLLECTOR_URL` instead of `NEXT_PUBLIC_COLLECTOR_URL`.

## Development

Requires Go 1.26+ and Node.js 22+. Start only the database, then each part in its own terminal:

```bash
docker compose up -d clickhouse
cd collector && cp .env.example .env    # set CLICKHOUSE_PASSWORD to the value in the root .env
go run .
```

```bash
cd demo-service && go run .
```

```bash
cd dashboard && npm install && npm run dev
```

Checks, all of which CI runs as well:

```bash
cd collector && go vet ./... && go test ./...
cd demo-service && go vet ./... && go test ./...
cd dashboard && npm run lint && npm run typecheck && npm test && npm run build
```

Set `CLICKHOUSE_TEST_HOST=localhost` and `CLICKHOUSE_TEST_PASSWORD` to include the database tests; they use a temporary database.

To change the schema, add a numbered file to `collector/store/migrations/`. It runs once at the next start and must be safe to repeat.

## Phase Build History

| Phase | Name | What Was Built |
|-------|------|----------------|
| 0 | Project Init | Docker Compose, config, git repo |
| 1 | ClickHouse Schema | Tables, models, queries |
| 2 | Collector API | Trace, log and metric endpoints |
| 3 | Anomaly Detection + AI | Z-score detector, Gemini client |
| 4 | Demo Service | Simulated services with spikes |
| 5 | Dashboard Core | Overview, traces, waterfall |
| 6 | Logs, Metrics, Anomalies | Log table, chart, root cause panel |
| 7 | Polish | Documentation |
| 8 | Storage Foundation | Validated config, migrations, batched writes, filtered queries |
| 9 | Anomaly Engine | Clean baselines, incident lifecycle, evidence-based AI analysis |
| 10 | Production API | OTLP, API keys, limits, graceful shutdown |
| 11 | Realistic Demo | OpenTelemetry SDK, cross-service traces, cascading failures |
| 12 | Dashboard Foundation | Login, server-side proxy, lint and tests |
| 13 | Dashboard UI | Live filtered views, metrics explorer, span details |
| 14 | Containers and CI | Hardened images, full-stack compose, GitHub Actions |
| 15 | Documentation | This README, license |

## License

[MIT](LICENSE)
