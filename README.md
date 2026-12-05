# Vendor Payout API
 
A small REST service (Go + PostgreSQL) with a React frontend. It ingests delivery shipments from CSV, calculates weekly vendor payouts using a slab-based rate card, and moves each payout through an approval and payment workflow.
 
- **Backend:** Go, Echo, pgx (plain SQL), PostgreSQL 16
- **Frontend:** React, TypeScript, Tailwind CSS (Vite)
- **Run with:** Docker Compose (database, API and frontend all start together)
---
 
## Table of contents
 
1. [Quick start](#quick-start)
2. [Project structure and architecture](#project-structure-and-architecture)
3. [API reference with curl samples](#api-reference-with-curl-samples)
4. [Business rules](#business-rules)
5. [Database schema](#database-schema)
6. [Running the tests](#running-the-tests)
7. [Design decisions and assumptions](#design-decisions-and-assumptions)
8. [Scaling to 10 lakh shipments per week](#scaling-to-10-lakh-1-million-shipments-per-week)
9. [Bonus items and known limitations](#bonus-items-and-known-limitations)
---
 
## Quick start
 
### Prerequisites
 
- Docker and Docker Compose
- Node.js 20+ (only if you want to run the frontend dev server outside Docker)
- Go 1.21+ (only if you want to run the unit tests outside Docker)
- `curl` (and optionally `jq` for pretty output)
### 1. Start everything (database, API and frontend)
 
```bash
git clone https://github.com/vaasu44/vendor-payout.git
cd vendor-payout
docker compose up --build
```
 
This builds and starts three containers:
 
| Service | What it is | URL |
|---|---|---|
| `db` | PostgreSQL 16 (user/password/db: `payout`) | internal only |
| `app` | The Go API | http://localhost:8080 |
| `frontend` | React UI, built and served by nginx (nginx also proxies the API) | **http://localhost:3000** |
 
The first build takes a few minutes (Go modules and npm packages are downloaded). When it finishes, open **http://localhost:3000** in your browser.
 
The `app` container waits for the database healthcheck, then creates the tables automatically on startup (`internal/repository/schema.sql`). No manual migration step is needed.
 
Check that it is up:
 
```bash
curl -s "localhost:8080/payouts?week=2026-W47"
# []
```
 
The same call also works through the frontend container, which proves the nginx proxy is wired correctly:
 
```bash
curl -s "localhost:3000/payouts?week=2026-W47"
# []
```
 
### 2. (Optional) Frontend development mode
 
For hot reload while editing the UI, keep `docker compose up` running and, in a second terminal:
 
```bash
cd frontend
npm install
npm run dev
```
 
Open **http://localhost:5173**. The Vite dev server proxies `/payouts` and `/shipments` to `localhost:8080`, so the `app` container must be running.
 
### Useful commands
 
```bash
docker compose down        # stop, keep the data
docker compose down -v     # stop and wipe the database (fresh start)
docker compose logs -f app # follow the API logs
docker compose exec db psql -U payout -d payout   # open a SQL shell
```
 
> Credentials in `docker-compose.yml` are for local development only.
 
### Troubleshooting
 
| Symptom | Fix |
|---|---|
| Port 8080 or 3000 already in use | Stop the other program, or change the left-hand port in `docker-compose.yml` (for example `"3001:80"`) |
| `502 Bad Gateway` in the browser | The API is not up yet or crashed. Run `docker compose logs app` |
| Upload fails with `413` | The file is larger than the nginx limit (50 MB). Raise `client_max_body_size` in `frontend/nginx.conf` |
| Stale data from an earlier run | `docker compose down -v && docker compose up --build` |
 
---
 
## Project structure and architecture
 
```
vendor-payout/
├── cmd/server/main.go            # wiring: DB pool, migration, routes, server
├── internal/
│   ├── handler/handler.go        # HTTP layer (Echo)
│   ├── service/service.go        # business logic, validation
│   ├── repository/
│   │   ├── repo.go               # all SQL and transactions (pgx)
│   │   └── schema.sql            # tables and indexes
│   └── domain/
│       ├── payout.go             # pure logic: slab math, status rules, week parsing
│       └── payout_test.go        # unit tests
├── frontend/                     # React + TypeScript + Tailwind UI
│   ├── Dockerfile                # builds the UI, serves it with nginx
│   └── nginx.conf                # serves static files, proxies the API to the Go app
├── Dockerfile
└── docker-compose.yml
```
 
### Layering
 
```
React UI ──HTTP──> handler ──> service ──> repository ──SQL──> PostgreSQL
                                  │             │
                                  └──> domain <─┘   (pure functions, no I/O)
```
 
| Layer | Responsibility |
|---|---|
| **handler** | Parse the HTTP request, call the service, map errors to status codes. **Never touches the database.** |
| **service** | Validate input (CSV rows, ISO week, UUID), orchestrate the use case |
| **repository** | The only layer with SQL. Owns transactions |
| **domain** | Pure, easily unit-tested logic: `Calculate`, `CanTransition`, `ParseISOWeek`, error values |
 
**Error handling.** The domain package defines `ErrBadInput`, `ErrNotFound` and `ErrInvalidTransition`. Lower layers return them (wrapped with detail), and the handler's single `fail()` function maps them to HTTP codes. Anything else is logged and returned as a generic `500`.
 
---
 
## API reference with curl samples
 
Base URL: `http://localhost:8080`
 
All errors use the same JSON shape: `{"error": "<message>"}`.
 
| Method | Path | Success | Errors |
|---|---|---|---|
| POST | `/shipments/upload` | 200 | 400 |
| POST | `/payouts/calculate?week=YYYY-Www` | 200 | 400 |
| GET | `/payouts?week=YYYY-Www&limit=&offset=` | 200 | 400 |
| POST | `/payouts/:id/approve` | 200 | 400, 404, 409 |
| POST | `/payouts/:id/send` | 200 | 400, 404, 409 |
 
Sample data used below (`samples/shipments.csv`):
 
```csv
vendor_code,shipment_id,delivered_at,weight_kg
V001,SHP1001,2026-11-16,2.5
V001,SHP1002,2026-11-17,6.0
V002,SHP1003,2026-11-18,1.2
V002,SHP1004,2026-13-01,3.0
```
 
(The last row has an invalid date on purpose.)
 
### 1. Upload shipments
 
`POST /shipments/upload` (multipart form, field name `file`)
 
```bash
curl -s -F "file=@samples/shipments.csv" localhost:8080/shipments/upload
```
 
```json
{
  "total_rows": 4,
  "inserted": 3,
  "duplicates": 0,
  "errors": [ { "row": 5, "reason": "invalid delivered_at" } ]
}
```
 
- Valid rows are saved. Invalid rows are skipped, and the upload as a whole does not fail.
- `row` is the line number in the file, where the header is row 1.
- Uploading the same file again returns `"inserted": 0, "duplicates": 3` (existing `shipment_id`s are ignored, not double-counted).
- Missing file field, unreadable header, or a missing required column returns `400`.
Possible row-level reasons: `vendor_code is required`, `shipment_id is required`, `invalid delivered_at`, `invalid weight_kg`, `malformed row`.
 
### 2. Calculate weekly payouts
 
`POST /payouts/calculate?week=2026-W47`
 
```bash
curl -s -X POST "localhost:8080/payouts/calculate?week=2026-W47" | jq
```
 
```json
[
  {
    "id": "73a2c3de-9faa-4070-b093-e4e2118024a0",
    "vendor_code": "V001",
    "week": "2026-W47",
    "shipment_count": 2,
    "gross": 26.00,
    "tds": 0.52,
    "net": 25.48,
    "status": "DRAFT"
  },
  {
    "id": "f1c50541-f3a0-4e45-b1a6-b23fe7d6f7d8",
    "vendor_code": "V002",
    "week": "2026-W47",
    "shipment_count": 1,
    "gross": 12.00,
    "tds": 0.24,
    "net": 11.76,
    "status": "DRAFT"
  }
]
```
 
- Creates one payout per vendor that has shipments in that ISO week (Monday to Sunday).
- Safe to call again: DRAFT payouts are refreshed with the latest numbers, while APPROVED and SENT payouts are never modified.
- A missing or malformed `week` returns `400`.
### 3. List payouts
 
`GET /payouts?week=2026-W47&limit=50&offset=0`
 
```bash
curl -s "localhost:8080/payouts?week=2026-W47" | jq
 
# pagination
curl -s "localhost:8080/payouts?week=2026-W47&limit=1&offset=1" | jq
```
 
| Param | Default | Rules |
|---|---|---|
| `week` | (all weeks) | optional, must be a valid ISO week |
| `limit` | 50 | 1 to 200, otherwise `400` |
| `offset` | 0 | 0 or more, otherwise `400` |
 
Results are ordered by week, then vendor code. Each item has: `id`, `vendor_code`, `week`, `shipment_count`, `gross`, `tds`, `net`, `status`.
 
### 4. Approve a payout (DRAFT to APPROVED)
 
```bash
ID=$(curl -s "localhost:8080/payouts?week=2026-W47" | jq -r '.[0].id')
 
curl -i -X POST localhost:8080/payouts/$ID/approve
```
 
```json
{
  "id": "73a2c3de-9faa-4070-b093-e4e2118024a0",
  "vendor_code": "V001",
  "week": "2026-W47",
  "shipment_count": 2,
  "gross": 26.00,
  "tds": 0.52,
  "net": 25.48,
  "status": "APPROVED"
}
```
 
### 5. Send a payout (APPROVED to SENT)
 
```bash
curl -i -X POST localhost:8080/payouts/$ID/send
```
 
Returns the payout with `"status": "SENT"`.
 
### Error examples
 
```bash
# Sending a DRAFT payout, or sending twice -> 409 Conflict
curl -i -X POST localhost:8080/payouts/$ID/send
# {"error":"invalid status transition: cannot move from SENT to SENT"}
 
# Unknown id -> 404
curl -i -X POST localhost:8080/payouts/00000000-0000-0000-0000-000000000000/approve
# {"error":"payout not found"}
 
# Id that is not a UUID -> 400
curl -i -X POST localhost:8080/payouts/not-a-uuid/approve
 
# Bad or missing week -> 400
curl -i -X POST "localhost:8080/payouts/calculate?week=bad"
curl -i -X POST "localhost:8080/payouts/calculate"
 
# No file in the upload -> 400
curl -i -X POST localhost:8080/shipments/upload
 
# Invalid pagination -> 400
curl -i "localhost:8080/payouts?limit=0"
```
 
### Status codes
 
| Code | When |
|---|---|
| 200 | Success |
| 400 | Bad input: missing file, bad CSV header, bad week, bad UUID, bad `limit`/`offset` |
| 404 | Payout id does not exist |
| 409 | Invalid status transition (for example sending a DRAFT, or sending twice) |
| 500 | Unexpected error (details are logged, not returned) |
 
---
 
## Business rules
 
### Configurable payout rate card

Payout calculations are driven by the `payout_slabs` table in PostgreSQL. Shipment rates, heavy-shipment surcharges and TDS percentages can be configured in the database without changing the Go calculation logic.

Default configuration:

| Minimum shipments | Maximum shipments | Rate per shipment | TDS |
|---:|---:|---:|---:|
| 1 | 500 | ₹12.00 | 2.00% |
| 501 | Unlimited (`NULL`) | ₹10.00 | 2.00% |

Additional rules:

| Rule | Amount |
|---|---:|
| Heavy shipment threshold | More than 5 kg |
| Heavy shipment surcharge | ₹2.00 per shipment |
| TDS | Configurable percentage |

The shipment count is calculated per vendor per ISO week. Slabs are applied progressively: the first 500 shipments use the first slab rate, and shipments above 500 use the next slab rate.

**Calculation:**

```text
SlabAmount = Sum of shipment counts × applicable slab rates

WeightSurcharge = HeavyShipmentCount × HeavySurcharge

Gross = SlabAmount + WeightSurcharge

TDS = Gross × ConfiguredTDSPercentage

Net = Gross - TDS
```

A shipment is considered heavy only when `weight_kg > 5`. A shipment weighing exactly 5 kg does not receive the surcharge.

### Worked example

For 520 shipments, with 10 shipments weighing more than 5 kg:

| Component | Calculation | Amount (₹) |
|---|---|---:|
| First slab | 500 × 12 | 6,000.00 |
| Second slab | 20 × 10 | 200.00 |
| Weight surcharge | 10 × 2 | 20.00 |
| Gross | 6,000 + 200 + 20 | 6,220.00 |
| TDS (2%) | 6,220 × 2% | 124.40 |
| Net | 6,220 − 124.40 | 6,095.60 |

If the configured TDS rate is changed to 2.60%, the calculation becomes:

- Gross: ₹6,220.00
- TDS: ₹161.72
- Net: ₹6,058.28

---

## Database schema

Three tables are used in `internal/repository/schema.sql`.

### `shipments`

Stores the raw uploaded shipment records.

| Column | Type | Notes |
|---|---|---|
| id | BIGSERIAL | Internal primary key |
| vendor_code | TEXT | Vendor identifier |
| shipment_id | TEXT | UNIQUE, used for duplicate detection |
| delivered_at | DATE | Shipment delivery date |
| weight_kg | NUMERIC | CHECK (`weight_kg > 0`) |

Index: `(delivered_at, vendor_code)` for weekly aggregation.

### `payouts`

Stores one calculated payout per vendor per week.

| Column | Type | Notes |
|---|---|---|
| id | UUID | Public ID generated using `gen_random_uuid()` |
| vendor_code | TEXT | Vendor identifier |
| week | TEXT | ISO week, e.g. `2026-W47` |
| shipment_count | INT | Number of shipments |
| gross | BIGINT | Gross amount in paise |
| tds | BIGINT | TDS amount in paise |
| net | BIGINT | Net amount in paise |
| status | TEXT | `DRAFT`, `APPROVED` or `SENT` |
| created_at | TIMESTAMPTZ | Creation timestamp |
| updated_at | TIMESTAMPTZ | Last update timestamp |

Constraint: `UNIQUE (vendor_code, week)`.

### `payout_slabs`

Stores the configurable payout rate card.

| Column | Type | Notes |
|---|---|---|
| id | BIGSERIAL | Primary key |
| min_shipments | INTEGER | Minimum shipment count for the slab |
| max_shipments | INTEGER, nullable | Maximum shipment count; NULL means unlimited |
| rate_paise | BIGINT | Per-shipment payout rate in paise |
| heavy_weight_kg | NUMERIC | Heavy shipment weight threshold; currently the application uses a fixed 5 kg threshold |
| heavy_surcharge_paise | BIGINT | Additional payout per heavy shipment, in paise |
| tds_rate | NUMERIC(5,2) | Configurable TDS percentage, e.g. 2.00 or 2.60 |
| active | BOOLEAN | Indicates whether the slab is active |

The repository retrieves active slabs ordered by `min_shipments` and passes them to the domain calculation function.

The domain layer validates the slab configuration, including shipment ranges and consistent surcharge and TDS settings.

---

## Money precision and TDS calculation

### Integer-based money representation

The application uses integer arithmetic for monetary calculations to avoid floating-point precision errors.

- PostgreSQL `BIGINT` stores monetary amounts in paise.
- Go uses `int64` through the `domain.Money` type.
- PostgreSQL `NUMERIC(5,2)` stores the configurable TDS percentage.
- TDS percentages are converted into integer basis points before calculation.
- Amounts are converted into rupees with two decimal places only when creating API responses.

Examples:

| Value | Internal representation |
|---|---:|
| ₹12.00 | 1200 paise |
| ₹2.00 | 200 paise |
| ₹6,220.00 | 622000 paise |
| 2.00% TDS | 200 basis points |
| 2.60% TDS | 260 basis points |
| 5.25% TDS | 525 basis points |

### TDS percentage conversion

The database stores the TDS percentage in the `tds_rate` column as `NUMERIC(5,2)`.

The repository converts the percentage into integer basis points using:

```sql
(tds_rate * 100)::INTEGER
```

Examples:

```text
2.00 × 100 = 200 basis points
2.60 × 100 = 260 basis points
5.25 × 100 = 525 basis points
```

This allows the Go calculation to work with integer values instead of floating-point percentages.

### TDS calculation in Go

The application uses integer arithmetic with half-up rounding:

```go
tds := (gross*Money(tdsRate) + 5000) / 10000
```

Where:

- `gross` is the gross payout in paise.
- `tdsRate` is the TDS percentage in basis points.
- `10000` represents 100% in basis points.
- `5000` is the rounding adjustment for half-up rounding.
- The result is the TDS amount in paise.

#### Example 1: Gross ₹26.00 with 2.60% TDS

```text
Gross = 2600 paise
TDS rate = 260 basis points

TDS = (2600 × 260 + 5000) / 10000
    = 681000 / 10000
    = 68 paise

TDS = ₹0.68

Net = ₹26.00 - ₹0.68
    = ₹25.32
```

#### Example 2: Gross ₹12.00 with 2.60% TDS

```text
Gross = 1200 paise
TDS rate = 260 basis points

TDS = (1200 × 260 + 5000) / 10000
    = 317000 / 10000
    = 31 paise

TDS = ₹0.31

Net = ₹12.00 - ₹0.31
    = ₹11.69
```

### Why use integer arithmetic?

Using `float32` or `float64` for financial calculations can introduce binary floating-point representation errors. Decimal values such as 0.1 cannot always be represented exactly in binary floating-point.

Using integer paise with `int64` provides:

- Accurate monetary storage and arithmetic.
- Support for configurable TDS percentages with two decimal places.
- Predictable half-up rounding to the nearest paise.
- Consistency between PostgreSQL storage and Go calculations.
- Conversion to rupees only at the API response boundary.

The implementation should also validate input ranges to prevent integer overflow when multiplying very large monetary amounts.

---

## Design decisions and assumptions

### Configurable payout slabs

- Payout slabs are stored in PostgreSQL instead of being hardcoded in the calculation function.
- Each slab defines a minimum shipment count, optional maximum shipment count and payout rate in paise.
- Active slabs are retrieved from the database for weekly payout calculations.
- The domain layer applies slabs progressively.
- TDS is configurable through the `tds_rate` column.
- Updating the database rate card does not require modifying or rebuilding the Go application.

### Precision-safe financial calculations

- Monetary values are represented as integer paise using Go `int64`.
- PostgreSQL uses `BIGINT` for gross, TDS, net and slab monetary values.
- TDS is stored as `NUMERIC(5,2)` and converted into integer basis points.
- TDS is calculated using integer multiplication and half-up rounding.
- API responses convert paise into rupees with two decimal places.

This avoids floating-point arithmetic in monetary calculations and ensures consistent results across database storage, business logic and API responses.

### Workflow
 
```
DRAFT ──approve──> APPROVED ──send──> SENT
```
 
Any other transition returns `409 Conflict`.
 
---
 
## Database schema
 
Two tables (`internal/repository/schema.sql`):
 
**`shipments`** holds the raw uploaded rows.
 
| Column | Type | Notes |
|---|---|---|
| id | BIGSERIAL | internal primary key, never exposed |
| vendor_code | TEXT | |
| shipment_id | TEXT | **UNIQUE**, which gives global de-duplication |
| delivered_at | DATE | |
| weight_kg | NUMERIC | `CHECK (weight_kg > 0)` |
 
Index: `(delivered_at, vendor_code)` for the weekly aggregation.
 
**`payouts`** holds one computed row per vendor per week.
 
| Column | Type | Notes |
|---|---|---|
| id | UUID | public id, `gen_random_uuid()` |
| vendor_code | TEXT | |
| week | TEXT | ISO week, e.g. `2026-W47` |
| shipment_count | INT | |
| gross, tds, net | BIGINT | amounts in **paise** |
| status | TEXT | `CHECK IN ('DRAFT','APPROVED','SENT')` |
| created_at, updated_at | TIMESTAMPTZ | |
 
Constraint: `UNIQUE (vendor_code, week)`.
 
There is deliberately no foreign key between the two tables. `payouts` is derived data: it is computed from the shipments of a vendor whose `delivered_at` falls inside the week.

 **`payout_slabs`** stores the configurable payout rate card used to calculate vendor payouts.

| Column | Type | Notes |
|---|---|---|
| id | BIGSERIAL | Primary key |
| min_shipments | INTEGER | Minimum shipment count for the slab |
| max_shipments | INTEGER | Maximum shipment count; `NULL` means unlimited |
| rate_paise | BIGINT | Per-shipment payout rate in **paise** |
| heavy_weight_kg | NUMERIC | Heavy shipment threshold (default 5 kg) |
| heavy_surcharge_paise | BIGINT | Additional amount per heavy shipment in **paise** |
| tds_rate | NUMERIC(5,2) | Configurable TDS percentage (e.g. 2.00%, 2.60%) |
| active | BOOLEAN | Whether the slab is active |

**Default slab configuration:**

| min_shipments | max_shipments | rate_paise | heavy_weight_kg | heavy_surcharge_paise | tds_rate |
|---:|---:|---:|---:|---:|---:|
| 1 | 500 | 1200 | 5 | 200 | 2.00 |
| 501 | NULL | 1000 | 5 | 200 | 2.00 |

The final slab has `NULL` as its maximum shipment count, meaning there is no upper limit.

TDS is fetched dynamically from this table and converted into integer basis points for precision-safe calculations in Go.
---
 
## Running the tests
 
```bash
go test ./... -v
```
 
The unit tests (`internal/domain/payout_test.go`) cover:
 
- **Slab calculation:** 0, 1 (light and heavy), 500, 501 and 520 shipments (including the worked example from the assignment).
- **Status transitions:** every allowed and a range of disallowed moves (DRAFT to SENT, SENT to SENT, backwards moves).
- **ISO week parsing:** `2026-W47` maps to 2026-11-16 to 2026-11-23, and invalid weeks are rejected.
The API and UI were additionally verified end to end by hand, including duplicate uploads, the 520-shipment slab boundary, recalculation after a payout is SENT, and the 400/404/409 error paths.
 
---
 
## Design decisions and assumptions
 
### Design decisions
 
- **Money is stored and calculated as integer paise.** This avoids floating-point errors completely. Half-up rounding of TDS is done with integer math: `tds = (gross × 2 + 50) / 100`. The API converts to rupees (two decimals) only when writing JSON.
- **Duplicates are handled by the database.** `INSERT ... ON CONFLICT (shipment_id) DO NOTHING` plus the rows-affected count makes de-duplication race-free, even for concurrent uploads.
- **Calculation is atomic.** Aggregation and upserts run in a single transaction. If anything fails, nothing is written.
- **Status changes are atomic and race-safe.** The transition runs in a transaction that locks the payout row (`SELECT ... FOR UPDATE`), checks the rule in the domain layer, then updates. Two concurrent `send` calls cannot both succeed: the second one waits, sees `SENT`, and gets `409`.
- **Idempotent recalculation.** `INSERT ... ON CONFLICT (vendor_code, week) DO UPDATE ... WHERE status = 'DRAFT'` means re-running a calculation refreshes DRAFT payouts only. Approved and sent payouts are frozen.
- **One origin for the browser.** In Docker the frontend is built into static files and served by nginx, which also proxies `/payouts` and `/shipments` to the Go container. The browser talks to a single origin, so no CORS configuration is needed, and nginx allows uploads up to 50 MB.
- **Public IDs are UUIDs.** Internal integer IDs are never exposed in API responses or URLs.
- **Business rules live in `domain`.** The calculation and the transition table are pure functions, which makes them trivial to test and to change.
- **Schema is created at startup** with `CREATE TABLE IF NOT EXISTS`, so `docker compose up` works with no extra step. For a production system I would use a migration tool.
### Assumptions
 
- The ISO week runs Monday to Sunday. A shipment is in week W if `delivered_at` is on or after that Monday and before the next Monday.
- A vendor with no shipments in the week gets no payout row.
- "Heavy" means `weight_kg > 5` strictly, so exactly 5.0 kg gets no surcharge.
- The slab count is per vendor per week: the first 500 shipments of that vendor in that week are ₹12, the rest ₹10.
- Re-calculating a week updates only DRAFT payouts. If shipments are uploaded after a payout was approved or sent, that payout is not changed (it is already approved or paid).
- `row` in upload errors is the line number in the file, with the header as row 1.
- Duplicate `shipment_id`s inside the same file are treated like duplicates already in the database: the first is inserted, the later ones are counted as duplicates.
- CSV header names are matched case-insensitively and in any column order. Values are trimmed. `weight_kg` must be a plain decimal such as `2.5` (no exponent notation). `delivered_at` must be strictly `YYYY-MM-DD`.
- `vendor_code` is not checked against a vendor master table (none was specified).
- Amounts are returned as JSON numbers with two decimals (for example `6220.00`).
- No authentication was requested, so none is implemented. CORS is open for local development.
---
 
## Scaling to 10 lakh (1 million) shipments per week
 
The first change is the upload path: instead of one `INSERT` per row, I would stream the CSV and bulk-load it with `COPY` into a staging table, then run a single `INSERT ... SELECT ... ON CONFLICT DO NOTHING` into `shipments`, and process large files asynchronously with a job status endpoint. I would partition `shipments` by `delivered_at` (weekly or monthly) so a payout calculation scans only one partition, and the existing `(delivered_at, vendor_code)` index keeps the per-vendor aggregation fast. The calculation itself would move to a background worker (or a scheduled job) rather than running inside the HTTP request, optionally maintaining per-vendor daily counts incrementally so the weekly run only sums small pre-aggregated rows. For the API I would replace `OFFSET` pagination with keyset pagination, tune the connection pool, and serve list queries from a read replica if needed.
 
---
 
## Bonus items and known limitations
 
| Bonus item | Status |
|---|---|
| Pagination on `GET /payouts` | Done (`limit` and `offset`) |
| No raw integer IDs in API responses | Done (payout ids are UUIDs) |
| `Idempotency-Key` header on `/send` | **Not implemented.** Today a retried `send` returns `409`, so a payout can never be paid twice, but the retry does not get the original `200` response back |
 
Other limitations:
 
- No integration tests against a real database (unit tests cover the domain logic, and the API was tested manually).
- No authentication or authorization.
- The frontend has no automated tests (it was verified manually end to end).
 
