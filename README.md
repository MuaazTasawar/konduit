<div align="center">

# ◈ Konduit

**Self-hosted distributed tracing that explains itself: OpenTelemetry in, ClickHouse underneath,
and an AI-written root cause when a service starts failing.**

[![CI](https://github.com/MuaazTasawar/konduit/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/MuaazTasawar/konduit/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![OpenTelemetry](https://img.shields.io/badge/OpenTelemetry-OTLP%2FHTTP-425CC7?logo=opentelemetry&logoColor=white)
![ClickHouse](https://img.shields.io/badge/ClickHouse-26.8%20LTS-FFCC01?logo=clickhouse&logoColor=black)
![Next.js](https://img.shields.io/badge/Next.js-16%20%2F%20React%2019-000000?logo=nextdotjs&logoColor=white)
![Gemini](https://img.shields.io/badge/AI-Google%20Gemini-8E75B2?logo=googlegemini&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?logo=docker&logoColor=white)

The whole platform starts with one command, with simulated traffic to explore.

[Quick start](#quick-start) · [Screenshots](#screenshots) · [Architecture](#architecture) · [Anomaly detection](#anomaly-detection) · [Send telemetry](#sending-your-own-telemetry) · [API](#api-reference) · [Production](#running-in-production)

<img src="docs/images/anomalies.png" alt="The Anomalies page: a list of incidents, the root cause summary for the payment service, and its error rate around the moment of detection" width="900">

</div>

---

## Table of contents

1. [Overview](#overview)
2. [Highlights](#highlights)
3. [Screenshots](#screenshots)
4. [Quick start](#quick-start)
5. [Architecture](#architecture)
6. [Anomaly detection](#anomaly-detection)
7. [Root cause analysis](#root-cause-analysis)
8. [Sending your own telemetry](#sending-your-own-telemetry)
9. [API reference](#api-reference)
10. [Configuration](#configuration)
11. [Security model](#security-model)
12. [Running in production](#running-in-production)
13. [Development](#development)
14. [Testing and quality](#testing-and-quality)
15. [Repository layout](#repository-layout)
16. [Troubleshooting](#troubleshooting)
17. [Known limitations](#known-limitations)
18. [Roadmap](#roadmap)
19. [Project history](#project-history)
20. [License](#license)

---

## Overview

Konduit is an observability platform for teams that run a handful of microservices and do not want a
per-host monitoring bill. A Go collector accepts traces, logs and metrics from any OpenTelemetry SDK
and stores them in ClickHouse. It also watches the error rate of every service. When a rate jumps,
Konduit collects the failing operations and error messages around that moment and asks Google Gemini
for a likely cause in plain English. A Next.js dashboard shows all of it live.

| Part | Technology | Folder |
|---|---|---|
| Collector, API and anomaly engine | Go 1.26, Gin | [`collector/`](collector) |
| Dashboard | Next.js 16, React 19, TypeScript | [`dashboard/`](dashboard) |
| Demo traffic | Go, OpenTelemetry SDK | [`demo-service/`](demo-service) |
| Storage | ClickHouse 26.8 LTS | (container) |

## Highlights

- **Standard OpenTelemetry.** Traces, logs and metrics over OTLP/HTTP, as protobuf or JSON, with gzip.
  No Konduit library to install.
- **One incident per spike.** A sample from an incident never enters the baseline, so a long spike
  cannot hide itself. The incident closes on its own when the rate recovers.
- **Works without reported metrics.** Error rates are derived from spans, so services that only send
  traces are watched too.
- **AI that is allowed to fail.** Without a Gemini key, or when Gemini is down, the incident gets a
  rule-based summary of the same evidence, and the dashboard says which one you are reading.
- **Outages do not lose accepted data.** Rows wait in memory while ClickHouse is away and are written
  when it returns. A full buffer makes the collector ask clients to retry; it never drops old rows.
- **From symptom to cause in two clicks.** An incident links to its failing traces and error logs, a
  trace opens as a waterfall, and a span shows its logs.
- **Locked by default.** Separate write and read keys, a dashboard login, a collector key that never
  reaches the browser, read-only containers without extra privileges, and ports bound to localhost.
- **Looks after itself.** Schema migrations run at start-up, and old data expires on its own.

---

## Screenshots

All pictures show the real dashboard with traffic from the bundled demo service. They were taken without a
Gemini key, so the root cause at the top of this page is the rule-based summary.

### Overview

![System overview with totals, spans over time, and latency percentiles per service](docs/images/overview.png)

### Traces

Pick a request to see where its time went. Here the payment service fails, and the failure travels up
to the gateway.

![A failed checkout request opened as a waterfall of spans across four services](docs/images/trace-waterfall.png)

### Logs and metrics

| Logs, filtered on the server | Any metric a service reports |
|---|---|
| ![Error logs from all services](docs/images/logs.png) | ![Error rate of the payment service with a spike](docs/images/metrics.png) |

<details>
<summary><b>On a phone</b></summary>
<br>
<img src="docs/images/overview-mobile.png" alt="The system overview in a single column on a phone-sized screen" width="300">
</details>

---

## Quick start

You need [Docker](https://www.docker.com/products/docker-desktop) and Git.

```bash
git clone https://github.com/MuaazTasawar/konduit.git
cd konduit
```

**1. Create `.env`.** On Windows, this script fills in random secrets:

```powershell
powershell -ExecutionPolicy Bypass -File scripts\init-env.ps1
```

<details>
<summary><b>Linux or macOS</b></summary>

```bash
cp .env.example .env
openssl rand -hex 24    # run once for each blank password and key in .env
```

</details>

**2. Start everything**, including simulated traffic:

```bash
docker compose --profile demo up -d --build
```

Leave out `--profile demo` to run without it.

**3. Open <http://localhost:3000>** and sign in with `DASHBOARD_USER` and `DASHBOARD_PASSWORD` from
`.env`.

### Cause an incident

Wait about a minute, so that there is a baseline, and then make the payment service fail for 30
seconds:

```powershell
Invoke-RestMethod -Method Post http://localhost:8080/spike/payment-service
```

```bash
curl -X POST http://localhost:8080/spike/payment-service
```

The incident appears on the Anomalies page within seconds, and its likely cause a few seconds later.
The gateway gets an incident too, because its requests fail when payments fail. The demo also causes a
spike of its own every ten minutes.

For AI analysis, set `GEMINI_API_KEY` in `.env`
([get a key](https://aistudio.google.com/app/apikey)) and run the `up` command again.

---

## Architecture

### System overview

```mermaid
flowchart LR
    SVC["Your services<br/>any OpenTelemetry SDK"]
    USER(["You"])

    subgraph COMPOSE["Docker Compose"]
        subgraph COL["Collector (Go)"]
            IN["Ingest API<br/>OTLP and JSON"]
            PIPE["Pipeline<br/>validate, batch, retry"]
            ENG["Anomaly engine"]
            Q["Query API"]
        end
        CH[("ClickHouse")]
        DASH["Dashboard<br/>Next.js server"]
    end

    GEM["Google Gemini<br/>optional"]

    SVC -->|"OTLP/HTTP + ingest key"| IN
    IN --> PIPE
    PIPE -->|"batched inserts"| CH
    PIPE -->|"error rates"| ENG
    ENG <-->|"incidents, evidence"| CH
    ENG -->|"evidence"| GEM
    Q --> CH
    DASH -->|"read key"| Q
    USER -->|"login"| DASH
```

The collector is one Go binary. The dashboard is the only part a person talks to: its server checks
the login, adds the read key and forwards the query, so the browser knows neither the key nor the
collector's address.

### Collector packages

```mermaid
flowchart TB
    MAIN["main"] --> API["api"]
    MAIN --> CFG["config"]
    API --> OTLP["otlp"]
    API --> ING["ingest"]
    ING --> ANA["analysis"]
    ING --> ST["store"]
    ANA --> AI["ai"]
    ST --> CHD[("ClickHouse")]
    AI --> GEM["Gemini API"]
```

| Package | Responsibility |
|---|---|
| [`main.go`](collector/main.go) | Start-up, graceful shutdown, health probe |
| [`config/`](collector/config) | Settings, validated together before anything starts |
| [`api/`](collector/api) | Routes, keys, size limits, CORS, the collector's own metrics |
| [`otlp/`](collector/otlp) | OpenTelemetry requests to Konduit's models |
| [`ingest/`](collector/ingest) | Validation, limits, hand-over to storage and detection |
| [`analysis/`](collector/analysis) | Error rates, detector, incident engine, prompts |
| [`ai/`](collector/ai) | Gemini client with timeouts and retries |
| [`store/`](collector/store) | Batching, queries and [migrations](collector/store/migrations) |

### The life of a span

```mermaid
sequenceDiagram
    autonumber
    participant S as Your service
    participant C as Collector
    participant B as Buffer
    participant D as ClickHouse

    S->>C: POST /v1/traces with the ingest key
    C->>C: check key, size limit, decode, validate
    C->>B: add all spans, or none
    alt buffer has room
        C-->>S: 200, invalid spans reported as rejected
    else buffer is full
        C-->>S: 503 with Retry-After
        Note over S: the SDK sends the batch again
    end
    loop every second, or at 1000 rows
        B->>D: insert one batch
        alt stored
            B->>B: remove the batch
        else database unavailable
            B->>B: keep it, wait up to 15 s, try again
        end
    end
```

ClickHouse prefers a few large inserts to many small ones, which is why rows are batched. Traces, logs
and metrics have separate buffers, so a problem with one table does not hold up the others.

### Data model

| Table | One row per | Sorted by | Kept for |
|---|---|---|---|
| `traces` | Span | service, start time, trace ID | 30 days |
| `logs` | Log entry | service, time | 30 days |
| `metrics` | Sample | service, metric, time | 30 days |
| `anomalies` | Incident, newest version wins | service, detection time, ID | 90 days |

All tables are partitioned by date. Bloom filter indexes on `trace_id` keep "show me this trace" fast
although the tables are sorted by service.

---

## Anomaly detection

Every service has an `error_rate` series between 0 and 1. Konduit derives it from spans every 15
seconds, once a service has at least five new ones. A service that reports its own `error_rate`
metric is left to do so.

Each new sample is compared with the mean and standard deviation of up to 120 earlier samples:

```text
z = (value − mean) / max(standard deviation, 0.02)
```

A sample is anomalous when `z` is above 2.5. The floor of 0.02 means that the rate must also be more
than 5 percentage points above normal, so a tiny wobble in a perfectly quiet service does not raise
an alarm.

```mermaid
stateDiagram-v2
    direction LR
    [*] --> Learning
    Learning --> Watching: 10 samples
    Watching --> Open: anomalous sample
    Open --> Cooldown: 2 normal samples in a row
    Cooldown --> Watching: 60 seconds
    Open --> Learning: 120 anomalous samples
```

| Situation | What Konduit does |
|---|---|
| Spike goes on | Keeps the same incident open; its samples stay out of the baseline |
| Rate stays high for a whole window | Accepts it as the new normal and closes the incident |
| Service goes silent for 10 minutes | Closes the incident |
| Collector restarts | Reloads open incidents, and rebuilds baselines from the last hour |
| Database is unavailable | Keeps the incident in memory and saves it later |

The thresholds can be [changed](#configuration).

## Root cause analysis

```mermaid
flowchart TD
    A["Incident opens"] --> W["Wait 5 s for late spans and logs"]
    W --> E["Collect evidence<br/>recent samples, top failing operations,<br/>top error messages"]
    E --> K{"Gemini key set?"}
    K -->|yes| G["Ask Gemini<br/>up to 3 attempts"]
    K -->|no| F["Rule-based summary"]
    G -->|answer| R["Saved and marked<br/>AI, with the model name"]
    G -->|"error or timeout"| F
    F --> S["Saved and marked<br/>rule-based"]
```

- Analysis runs beside ingestion, so a slow answer never delays telemetry.
- Error messages are untrusted input. They are passed to the model as marked evidence, with an
  instruction not to follow anything written inside.
- The answer is a hypothesis. The dashboard shows it next to the numbers, the failing traces and the
  error logs, so you can check it.

---

## Sending your own telemetry

Point any OpenTelemetry SDK at the collector with its standard environment variables:

```env
OTEL_SERVICE_NAME=my-service
OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317
OTEL_EXPORTER_OTLP_HEADERS=Authorization=Bearer%20<INGEST_API_KEY>
```

> [!IMPORTANT]
> Konduit speaks OTLP over **HTTP**. Port 4317 is the usual port for OTLP over gRPC, which is not
> supported, so set the protocol explicitly.

No SDK? Send JSON:

```bash
curl -X POST http://localhost:4317/api/v1/logs \
  -H "Authorization: Bearer $INGEST_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"service_name":"my-service","severity":"ERROR","message":"card declined"}'
```

```json
{"accepted":1,"rejected":0}
```

Histograms and summaries are stored as `<name>.avg` and `<name>.count`; their buckets are not kept.

## API reference

Send a key as `Authorization: Bearer <key>` or `X-API-Key: <key>`.

| Method and path | Key | Purpose |
|---|---|---|
| `POST /v1/traces`, `/v1/logs`, `/v1/metrics` | ingest | OTLP/HTTP, protobuf or JSON |
| `POST /api/v1/traces`, `/api/v1/logs`, `/api/v1/metrics` | ingest | One JSON object or an array; answers `202` |
| `GET /api/v1/overview` | read | Totals, latency per service, throughput |
| `GET /api/v1/traces` | read | Filter by `service`, `status=error`, `min_duration_ms`, `q` |
| `GET /api/v1/traces/{trace_id}` | read | All spans of one trace |
| `GET /api/v1/logs` | read | Filter by `service`, `severity`, `trace_id`, `q` |
| `GET /api/v1/metrics` | read | `service` is required; `metric` defaults to `error_rate` |
| `GET /api/v1/metrics/catalog` | read | Services and the metrics they report |
| `GET /api/v1/anomalies` | read | Incidents; filter by `service` |
| `GET /metrics` | read | The collector's own metrics, in Prometheus format |
| `GET /health` | none | The process is running |
| `GET /ready` | none | The database is reachable too |

Lists accept `limit` (up to 1000) and a time range: `window` in minutes, or `since` and `until` as
RFC 3339 times.

| Status | Meaning |
|---|---|
| `400` | Invalid data or parameter; the message names the first problem |
| `401` | Missing or wrong key |
| `413` | Body larger than 8 MiB, before or after decompression |
| `415` | OTLP body that is neither protobuf nor JSON |
| `503` | Buffer full (retry after the given time), or database not reachable on `/ready` |

## Configuration

Docker Compose reads [`.env`](.env.example):

| Variable | Default | Meaning |
|---|---|---|
| `CLICKHOUSE_PASSWORD` | required | Database password |
| `INGEST_API_KEY` | required | Key for services that send telemetry; 16 characters or more |
| `READ_API_KEY` | required | Key the dashboard queries with; must differ from the ingest key |
| `DASHBOARD_USER`, `DASHBOARD_PASSWORD` | `admin`, required | Dashboard login |
| `GEMINI_API_KEY` | empty | Turns on AI analysis |
| `GEMINI_MODEL` | `gemini-3.8-flash` | Model used for it |
| `ANOMALY_ZSCORE_THRESHOLD` | `2.5` | Higher means fewer incidents |
| `ANOMALY_MIN_SAMPLES` | `10` | Samples needed before detection starts |
| `CORS_ORIGINS` | `http://localhost:3000` | Browser origins that may call the collector directly |
| `BIND_ADDRESS` | `127.0.0.1` | Interface for the collector and dashboard ports |
| `COLLECTOR_PORT`, `DASHBOARD_PORT` | `4317`, `3000` | Published ports |
| `CLICKHOUSE_HTTP_PORT`, `DEMO_PORT` | `8123`, `8080` | Published on localhost only |

<details>
<summary><b>More settings, for a collector or demo service running outside Compose</b></summary>

| Collector variable | Default | Meaning |
|---|---|---|
| `APP_ENV` | `development` | `production` requires keys and a password, and logs JSON |
| `PORT` | `4317` | Listening port |
| `CLICKHOUSE_HOST`, `CLICKHOUSE_PORT` | `localhost`, `8123` | Database address, HTTP interface |
| `CLICKHOUSE_DB`, `CLICKHOUSE_USER` | `konduit`, `konduit_user` | Database and user |
| `CLICKHOUSE_SECURE` | `false` | Connect with TLS |
| `GEMINI_TIMEOUT_SECONDS` | `30` | Time allowed per attempt |
| `ANOMALY_WINDOW_SIZE` | `120` | Samples in a baseline |
| `ANOMALY_MIN_DELTA` | `0.05` | Smallest rise that counts |
| `ANOMALY_COOLDOWN_SECONDS` | `60` | Pause after an incident |
| `BATCH_SIZE`, `BATCH_FLUSH_MS` | `1000`, `1000` | Write at this many rows, or after this time |
| `BATCH_MAX_BUFFERED` | `50000` | Rows kept per table before clients must retry |
| `MAX_BODY_BYTES` | `8388608` | Largest request |

| Demo variable | Default | Meaning |
|---|---|---|
| `REQUESTS_PER_SECOND` | `4` | Simulated traffic |
| `AUTO_SPIKE`, `SPIKE_INTERVAL_SECONDS` | `true`, `600` | Automatic failures |

</details>

A bad value stops the collector at start-up with a list of everything that is wrong.

---

## Security model

```mermaid
flowchart LR
    B["Browser"] -->|"username and password"| D["Dashboard server"]
    D -->|"READ_API_KEY<br/>GET only"| C["Collector"]
    S["Services"] -->|"INGEST_API_KEY<br/>write only"| C
    C -->|"password"| DB[("ClickHouse")]
    C -->|"evidence, over HTTPS"| G["Gemini"]
```

| Risk | Protection |
|---|---|
| A service's key leaks | It can write telemetry but not read any |
| The dashboard is opened by a stranger | Login on every page and API route; without a password it answers 503 to everything |
| The proxy is misused | Only `GET`, and only five known resources |
| Oversized or compressed-bomb requests | Limited before and after decompression |
| SQL injection | Values are bound as parameters |
| Hostile text in telemetry | Content security policy in the browser, marked evidence in prompts |
| A container is compromised | Collector, dashboard and demo run as non-root on a read-only file system, without capabilities |
| Internal details leak | Database errors are logged, not returned |

## Running in production

- **Add HTTPS.** Keys and the login travel in headers. Put a reverse proxy such as Caddy or nginx in
  front before you open ports beyond localhost.
- **Run one collector per database.** Incident state is in memory, so a second collector would report
  every incident twice.
- **Know the durability limit.** Data is confirmed before it is written, usually by less than a
  second. A normal stop writes everything; a crash can lose what was still buffered.
- **Know what Gemini receives.** With a key set, service names, operation names and error messages
  around an incident go to Google. Keep personal data out of error messages, or leave the key empty.
- **Watch the watcher.** Scrape `/metrics`:

| Metric | Alert when |
|---|---|
| `konduit_rows_buffered` | It keeps growing: ClickHouse is not keeping up |
| `konduit_rows_rejected_total` | It increases: clients are being told to retry |
| `konduit_flush_failures_total` | It increases: inserts are failing |
| `konduit_detector_dropped_total` | It increases: samples skip anomaly detection |

### Backup

All data is in one Docker volume. Stop the stack for a consistent copy:

```bash
docker compose --profile demo down
docker run --rm -v konduit_clickhouse_data:/from:ro -v konduit_backup:/to alpine cp -a /from/. /to
```

<details>
<summary><b>Upgrading from a version before phase 8</b></summary>
<br>

The collector adopts existing tables, and ClickHouse 26.8 opens data from 24.3. The old version cannot
open the volume again afterwards, so make a backup first.

- Spikes are triggered with `POST` instead of `GET`.
- JSON ingestion answers `202` instead of `201`.
- The dashboard uses `COLLECTOR_URL` instead of `NEXT_PUBLIC_COLLECTOR_URL`.
- `.env` is now required.

</details>

---

## Development

You need Go 1.26 and Node.js 22 or newer. Run the database in Docker, and each part in its own
terminal:

```bash
docker compose up -d clickhouse
cd collector
cp .env.example .env    # set CLICKHOUSE_PASSWORD to the value in the root .env
go run .
```

```bash
cd demo-service
go run .
```

```bash
cd dashboard
npm install
npm run dev
```

To change the schema, add the next numbered file to
[`collector/store/migrations/`](collector/store/migrations). It runs once, at the next start, and must
be safe to repeat because ClickHouse cannot roll back schema changes.

## Testing and quality

```bash
cd collector && go vet ./... && go test ./...
cd demo-service && go vet ./... && go test ./...
cd dashboard && npm run lint && npm run typecheck && npm test && npm run build
```

Set `CLICKHOUSE_TEST_HOST=localhost` and `CLICKHOUSE_TEST_PASSWORD` to include the database tests. They
create a temporary database and leave your data alone.

```mermaid
flowchart LR
    P["Push to main<br/>or pull request"] --> G["Go: format, vet,<br/>race detector, real ClickHouse,<br/>govulncheck"]
    P --> D["Dashboard: lint, types,<br/>tests, build, npm audit"]
    P --> S["Full stack: build images,<br/>start demo, query through<br/>the dashboard login"]
```

Dependabot proposes updates for Go, npm, Docker and GitHub Actions every week.

## Repository layout

```text
konduit/
├── collector/
│   ├── main.go                 Start-up, shutdown, health probe
│   ├── config/                 Settings and validation
│   ├── api/                    Routes, keys, limits
│   ├── otlp/                   OpenTelemetry decoding
│   ├── ingest/                 Validation and pipeline
│   ├── analysis/               Detector, incidents, prompts
│   ├── ai/                     Gemini client
│   ├── store/                  Batcher, queries, migrations/
│   ├── models/
│   └── Dockerfile
├── dashboard/
│   ├── src/app/                Pages and API routes
│   ├── src/components/         Views, chart, waterfall
│   ├── src/lib/                API client, login check, formatting
│   ├── src/proxy.ts            Login on every request
│   └── Dockerfile
├── demo-service/               Four simulated services
├── deploy/clickhouse/          Database server settings
├── docs/images/                Screenshots
├── scripts/init-env.ps1        Creates .env with random secrets
├── .github/                    CI and dependency updates
├── docker-compose.yml
└── .env.example
```

## Troubleshooting

| Symptom | What to do |
|---|---|
| `run scripts/init-env.ps1 or copy .env.example to .env` | Create `.env`; see [Quick start](#quick-start) |
| `port is already allocated` | Change the port in `.env`, for example `DASHBOARD_PORT=3001` |
| Collector cannot sign in to ClickHouse | `CLICKHOUSE_PASSWORD` changed; run `docker compose up -d` so both containers get the new value |
| "The collector is not reachable" on the dashboard | `docker compose logs collector` shows why |
| An SDK reports connection or protocol errors | Set `OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`; gRPC is not supported |
| An SDK gets `401` | The header value must be `Bearer%20<key>`, with the ingest key |
| No incident after a spike | Detection needs 10 samples first: about 30 seconds with the demo, 2 to 3 minutes for your own services |
| Incidents say "Rule-based summary" | Set `GEMINI_API_KEY`; if it is set, the collector's log has Gemini's error |

## Known limitations

- **One collector per database.** There is no clustering or leader election.
- **Error rate only.** Slow but successful requests do not raise an incident.
- **No notifications.** Incidents appear on the dashboard and in the API; nothing is sent to chat or
  email.
- **OTLP over HTTP only**, not gRPC.
- **One dashboard account.** There are no roles or single sign-on.

## Roadmap

- [ ] Webhook and Slack notifications for incidents
- [ ] Latency anomalies next to error rates
- [ ] OTLP over gRPC
- [ ] A service map drawn from traces

## Project history

<details>
<summary><b>Built in 17 phases</b></summary>

| Phase | Name | What was built |
|---|---|---|
| 0 | Project Init | Docker Compose, config, git repository |
| 1 | ClickHouse Schema | Tables, models, queries |
| 2 | Collector API | Trace, log and metric endpoints |
| 3 | Anomaly Detection + AI | Z-score detector, Gemini client |
| 4 | Demo Service | Simulated services with spikes |
| 5 | Dashboard Core | Overview, traces, waterfall |
| 6 | Logs, Metrics, Anomalies | Log table, chart, root cause panel |
| 7 | Polish | Documentation |
| 8 | Storage Foundation | Validated config, migrations, batched writes |
| 9 | Anomaly Engine | Clean baselines, incident lifecycle, evidence-based analysis |
| 10 | Production API | OTLP, API keys, limits, graceful shutdown |
| 11 | Realistic Demo | OpenTelemetry SDK, cascading failures |
| 12 | Dashboard Foundation | Login, server-side proxy, lint and tests |
| 13 | Dashboard UI | Live filters, metrics explorer, span details |
| 14 | Containers and CI | Hardened images, full-stack Compose, GitHub Actions |
| 15 | Documentation | First complete README, license |
| 16 | README | Architecture diagrams, screenshots, reference |

</details>

## License

[MIT](LICENSE)
