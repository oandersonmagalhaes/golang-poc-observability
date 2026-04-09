# Golang + OTEL

> **[Leia em Portugues](README_PT-BR.md)**

A reference application in Go that shows production-level observability with **OpenTelemetry** across all three pillars: **Traces**, **Metrics** and **Logs** — fully correlated and ready for Datadog, tested locally with **SigNoz**.

## Stack

- **Go 1.25** · Chi · PostgreSQL (pgx/v5) · Redis
- **OTEL SDK** — traces, metrics and logs via OTLP HTTP
- **SigNoz** (community, self-hosted) as local observability backend
- **Datadog** / **New Relic** ready (just change the `OTLP_ENDPOINT`)

## Getting started

```bash
docker compose up --build
```

Wait about 90 seconds for ClickHouse to start and SigNoz migrations to run.

```
zookeeper → init-clickhouse → clickhouse → signoz-telemetrystore-migrator
                                         → signoz-otel-collector
                                         → signoz (UI)
postgres (healthy) ─┐
redis (healthy)    ─┼─→ app
otel-collector     ─┘
```

| Service       | URL                     |
|---------------|-------------------------|
| API           | http://localhost:8080   |
| SigNoz UI     | http://localhost:3301   |
| OTLP gRPC     | localhost:4317         |
| OTLP HTTP     | localhost:4318         |

## Generate a test JWT

Authentication is fake — any HS256 token signed with the secret `supersecret` is accepted.

Go to [jwt.io](https://jwt.io) and create a token with:

- **Algorithm:** `HS256`
- **Secret:** `supersecret`
- **Payload:**
  ```json
  {
    "userId": "user-123",
    "name": "Alice"
  }
  ```

Or generate it from the terminal (no extra dependencies):

```bash
HEADER=$(echo -n '{"alg":"HS256","typ":"JWT"}' | base64 | tr -d '=' | tr '/+' '_-' | tr -d '\n')
PAYLOAD=$(echo -n '{"userId":"user-123","name":"Alice","iat":1712620800}' | base64 | tr -d '=' | tr '/+' '_-' | tr -d '\n')
SIGNATURE=$(echo -n "${HEADER}.${PAYLOAD}" | openssl dgst -sha256 -hmac "supersecret" -binary | base64 | tr -d '=' | tr '/+' '_-' | tr -d '\n')
export TOKEN="${HEADER}.${PAYLOAD}.${SIGNATURE}"
echo $TOKEN
```

## Testing the routes

```bash
export TOKEN="<paste-your-token-here>"
export BASE="http://localhost:8080"

# Create a message
curl -s -X POST $BASE/messages \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"content":"hello world"}' | jq

# List messages (cache MISS — fetches from Postgres)
curl -s $BASE/messages \
  -H "Authorization: Bearer $TOKEN" | jq

# List again (cache HIT — fetches from Redis)
curl -s $BASE/messages \
  -H "Authorization: Bearer $TOKEN" | jq

# Get by ID
curl -s $BASE/messages/<id> \
  -H "Authorization: Bearer $TOKEN" | jq

# Update
curl -s -X PUT $BASE/messages/<id> \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"content":"updated message"}' | jq

# Delete
curl -s -X DELETE $BASE/messages/<id> \
  -H "Authorization: Bearer $TOKEN"
```

## Analyzing in SigNoz

Open **http://localhost:3301**.

### 1. Traces

Go to **Traces** and filter by `Service Name = messages-api`.

Open a `POST /messages` trace and you will see the full span tree:

```
POST /messages  (root span — otelhttp)
  └─ message.create  (service layer)
       ├─ sql.conn.exec_context  (otelsql — INSERT into Postgres)
       └─ redis.del  (redisotel — cache invalidation)
```

Attributes present in the spans:
- `user.id` — user ID extracted from the JWT
- `http.method`, `http.route`, `http.status_code`
- `db.system`, `db.statement` (on DB spans)

### 2. Metrics

Go to **Metrics** and search for:

| Metric | What it shows |
|--------|---------------|
| `http_server_duration` | Request latency per route |
| `messages_created_total` | Total messages created (by `user.id`) |
| `cache_hits_total` | Redis cache hits |
| `cache_misses_total` | Redis cache misses — do 2 GETs in a row and you will see 1 miss + 1 hit |
| `db_sql_*` | Postgres pool metrics (via `otelsql`) |

### 3. Logs

Go to **Logs** and filter by `service = messages-api`.

Each log record contains a `trace_id` — click on it to jump straight to the correlated trace.

---

## Pointing to Datadog or New Relic

Just change the `OTLP_ENDPOINT` in `docker-compose.yml` (or via env var) to the provider's OTLP endpoint:

```bash
# Datadog
OTLP_ENDPOINT=https://api.datadoghq.com/api/intake/otlp/v1

# New Relic
OTLP_ENDPOINT=https://otlp.nr-data.net
```

The data already follows OTEL semantic conventions, which are natively compatible with both providers.

## Working implementations

- [x] OpenTelemetry (Traces + Metrics + Logs)
- [x] SigNoz (local backend)
- [ ] Datadog
- [ ] New Relic
