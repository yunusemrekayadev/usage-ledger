# Usage Ledger

A bilingual SaaS metering demo. Record usage, rebuild hourly totals from an append-only PostgreSQL ledger, and preview an invoice for a workspace and a UTC billing month. The workspaces, rates, and charges are fictional.

![Usage Ledger showing the daily charge chart, invoice preview, and recent usage events](docs/usage-ledger-desktop.png)

<details>
<summary>Turkish mobile view</summary>

<img src="docs/usage-ledger-mobile-tr.png" alt="Turkish mobile Usage Ledger invoice and usage breakdown" width="390">

</details>

## Features

- Record API requests, compute minutes, and storage GiB-hours for two seeded workspaces.
- Reuse an event ID to safely retry delivery. Changing the payload under the same workspace and event ID returns a conflict.
- Count late usage in the hour it occurred. Rebuild a month without increasing its counts or charges.
- Review daily charges, line items, original event times, and pending aggregations in English or Turkish.
- Keep usage and charges as integers throughout. Invoice previews use USD cents and fixed demo rates.

## Architecture

| Component | Technology | Decision |
| --- | --- | --- |
| Event gateway | Go and pgx | Validates source payloads, applies idempotency and forwards browser requests to the dashboard under one origin. |
| Aggregation worker | Python and Psycopg | Recomputes a bounded hour from its ledger rows and acknowledges work only after saving the whole replacement. |
| Billing dashboard | Ruby, Sinatra, ERB and Puma | Renders a snapshot of the usage and projects it into invoice lines using integer cents. |
| Storage | PostgreSQL 18 | Foreign keys, append-only triggers, a queue keyed by workspace and hour, and separate database roles enforce service boundaries. |
| Delivery | Docker Compose and GitHub Actions | Runs real integration tests across the services and publishes three verified container images. |

```mermaid
flowchart LR
    Client[Meter producer] --> Go[Go event gateway]
    Browser[Browser] --> Go
    Go -->|Record event and queue its hour| Database[(PostgreSQL)]
    Go -->|Forward page requests| Ruby[Ruby invoice dashboard]
    Python[Python aggregation worker] <-->|Lease and replace hour| Database
    Ruby -->|Read-only invoice snapshot| Database
```

An accepted event stores the original UTC timestamp and queues its hour within the same PostgreSQL transaction. Duplicate event IDs leave the ledger unchanged. Workers claim individual hour rows using `FOR UPDATE SKIP LOCKED`. Each worker reads the committed events and replaces the entire workspace-hour projection while holding the queue lock. A writer that arrives during this transaction waits for the queue lock and schedules the hour again once it commits. A worker failure rolls back the replacement and acknowledgement together. The dashboard reads tables in one repeatable-read snapshot and labels previews with pending hours as provisional. [PostgreSQL locking clauses](https://www.postgresql.org/docs/18/sql-select.html#SQL-FOR-UPDATE-SHARE) · [PostgreSQL transaction isolation](https://www.postgresql.org/docs/18/transaction-iso.html)

## Database

```mermaid
erDiagram
    ACCOUNT ||--o{ USAGE_EVENT : owns
    METER ||--o{ USAGE_EVENT : measures
    ACCOUNT ||--o{ DIRTY_HOUR : queues
    ACCOUNT ||--o{ HOURLY_USAGE : projects
    METER ||--o{ HOURLY_USAGE : groups
    USAGE_EVENT {
        text account PK,FK
        uuid event_id PK
        text meter FK
        int quantity
        timestamptz occurred_at
        timestamptz received_at
        timestamptz bucket
    }
    DIRTY_HOUR {
        text account PK,FK
        timestamptz bucket PK
        timestamptz queued_at
    }
    HOURLY_USAGE {
        text account PK,FK
        timestamptz bucket PK
        text meter PK,FK
        bigint quantity
        bigint event_count
    }
    METER {
        text code PK
        int price_cents
    }
```

Compose applies the [schema](db/schema.sql), [seed](db/seed.sql), and [database roles](db/roles.sql). The gateway can write events and enqueue hours. The worker writes hourly projections. The dashboard has read-only access. Periods are half-open UTC intervals from the first day of the requested month to the first day of the next month.

## Run locally

1. Copy [`.env.example`](.env.example) to `.env` and assign a different random password to all four database variables.
2. Run `docker compose up --build -d --wait`.
3. Open the [English dashboard](http://127.0.0.1:4219/) or the [Turkish dashboard](http://127.0.0.1:4219/?lang=tr).

The default billing month is December 2026, the month of the demo seed. Use **Send late event**, **Send same event again**, and **Rebuild this month** to see how the preview responds. The sample adds 250 API requests, which changes the preview by $5.00 exactly once per distinct event ID.

Only the Go gateway is published to localhost. The demo assumes a trusted local operator and contains fictional data.

| Method | Endpoint | Purpose |
| --- | --- | --- |
| GET | `/api/health` | Check database and meter catalog readiness |
| GET | `/?lang=tr&account=northstar&period=2026-12` | Render the Turkish invoice preview |
| POST | `/api/events` | Record an event or return its duplicate receipt |
| POST | `/api/replay` | Queue existing event hours within the given account and month |

Example event payload.

```json
{
  "account": "northstar",
  "event_id": "56f7f2f1-45de-4aa5-8fec-f2379504ce22",
  "meter": "api",
  "quantity": 250,
  "occurred_at": "2026-12-03T08:25:00Z"
}
```

The replay endpoint accepts a body such as `{"account":"northstar","period":"2026-12"}`.

## Tests and GitHub environments

```sh
docker compose --profile verify run --rm --no-deps --build verify-go
docker compose --profile verify run --rm --no-deps --build verify-python
docker compose --profile verify run --rm --no-deps --build verify-ruby
npm ci
npm run check
npx playwright install chromium
npm run test:e2e
```

Go tests cover concurrent duplicate submissions, malformed events, UTC boundaries, and replay. Python tests use isolated PostgreSQL schemas for replay, failed updates, immutable rows, and concurrent arrival of late usage. Ruby tests check period boundaries, cent arithmetic, localized rendering, and workspace selection. Playwright verifies late events, retry after a lost response, stable invoice totals after replay, Turkish mobile layout, and an axe accessibility scan. The Go and browser suites add fictional events to their test database. Use a fresh local stack to restore the seed values.

Pushes to `main`, `dev`, and `test` and pull requests targeting them run the full workflow. Successful branch runs attach test reports and a bundle of the three runtime images. The matching GitHub Environment records the verified revision. Publishing the site to a hosting target would require separate deployment configuration.

## Future work

- Add tenant authentication, scoped producer keys, and API quotas for shared deployments.
- Add effective-dated pricing and finalized invoice versions for formal billing.
- Introduce retention policies, queue freshness metrics, and performance tests for high-volume meters.

## License

Application code is [MIT](LICENSE). The bundled DM Sans font uses the [SIL Open Font License](dashboard/public/fonts/DM-Sans-LICENSE.txt).
