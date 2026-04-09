# Golang + OTEL

Aplicacao de referencia em Go demonstrando observabilidade de producao com **OpenTelemetry** nos tres pilares: **Traces**, **Metricas** e **Logs** — correlacionados e prontos para Datadog, testados localmente com **SigNoz**.

## Stack

- **Go 1.25** · Chi · PostgreSQL (pgx/v5) · Redis
- **OTEL SDK** — traces, metricas e logs via OTLP HTTP
- **SigNoz** (community, self-hosted) como backend local de observabilidade
- **Datadog** / **New Relic** prontos (basta apontar o `OTLP_ENDPOINT`)

## Subir o ambiente

```bash
docker compose up --build
```

Aguarde ~90 segundos para o ClickHouse inicializar e as migracoes do SigNoz rodarem.

```
zookeeper → init-clickhouse → clickhouse → signoz-telemetrystore-migrator
                                         → signoz-otel-collector
                                         → signoz (UI)
postgres (healthy) ─┐
redis (healthy)    ─┼─→ app
otel-collector     ─┘
```

| Servico       | URL                     |
|---------------|-------------------------|
| API           | http://localhost:8080   |
| SigNoz UI     | http://localhost:3301   |
| OTLP gRPC     | localhost:4317         |
| OTLP HTTP     | localhost:4318         |

## Gerar um JWT de teste

A autenticacao e fake — qualquer token HS256 assinado com o secret `supersecret` e aceito.

Acesse [jwt.io](https://jwt.io) e crie um token com:

- **Algorithm:** `HS256`
- **Secret:** `supersecret`
- **Payload:**
  ```json
  {
    "userId": "user-123",
    "name": "Alice"
  }
  ```

Ou gere via terminal (sem dependencias externas):

```bash
HEADER=$(echo -n '{"alg":"HS256","typ":"JWT"}' | base64 | tr -d '=' | tr '/+' '_-' | tr -d '\n')
PAYLOAD=$(echo -n '{"userId":"user-123","name":"Alice","iat":1712620800}' | base64 | tr -d '=' | tr '/+' '_-' | tr -d '\n')
SIGNATURE=$(echo -n "${HEADER}.${PAYLOAD}" | openssl dgst -sha256 -hmac "supersecret" -binary | base64 | tr -d '=' | tr '/+' '_-' | tr -d '\n')
export TOKEN="${HEADER}.${PAYLOAD}.${SIGNATURE}"
echo $TOKEN
```

## Testar as rotas

```bash
export TOKEN="<cole-seu-token-aqui>"
export BASE="http://localhost:8080"

# Criar mensagem
curl -s -X POST $BASE/messages \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"content":"ola mundo"}' | jq

# Listar mensagens (cache MISS — busca no Postgres)
curl -s $BASE/messages \
  -H "Authorization: Bearer $TOKEN" | jq

# Listar de novo (cache HIT — busca no Redis)
curl -s $BASE/messages \
  -H "Authorization: Bearer $TOKEN" | jq

# Buscar por ID
curl -s $BASE/messages/<id> \
  -H "Authorization: Bearer $TOKEN" | jq

# Atualizar
curl -s -X PUT $BASE/messages/<id> \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"content":"mensagem atualizada"}' | jq

# Deletar
curl -s -X DELETE $BASE/messages/<id> \
  -H "Authorization: Bearer $TOKEN"
```

## Analisar no SigNoz

Acesse **http://localhost:3301**.

### 1. Traces

Va em **Traces** e filtre por `Service Name = messages-api`.

Abra um trace de `POST /messages` e voce vera a arvore completa de spans:

```
POST /messages  (span raiz — otelhttp)
  └─ message.create  (service layer)
       ├─ sql.conn.exec_context  (otelsql — INSERT no Postgres)
       └─ redis.del  (redisotel — invalidacao de cache)
```

Atributos presentes nos spans:
- `user.id` — ID do usuario extraido do JWT
- `http.method`, `http.route`, `http.status_code`
- `db.system`, `db.statement` (nos spans de DB)

### 2. Metricas

Va em **Metrics** e procure por:

| Metrica | O que mostra |
|---------|--------------|
| `http_server_duration` | Latencia das requisicoes por rota |
| `messages_created_total` | Total de mensagens criadas (por `user.id`) |
| `cache_hits_total` | Hits no cache Redis |
| `cache_misses_total` | Misses no cache Redis — faca 2 GETs seguidos e veja 1 miss + 1 hit |
| `db_sql_*` | Metricas de pool do Postgres (via `otelsql`) |

### 3. Logs

Va em **Logs** e filtre por `service = messages-api`.

Cada log contem `trace_id` — clique nele para navegar direto para o trace correlacionado.

---

## Apontar para Datadog ou New Relic

Basta trocar o `OTLP_ENDPOINT` no `docker-compose.yml` (ou via env var) para o endpoint OTLP do provedor:

```bash
# Datadog
OTLP_ENDPOINT=https://api.datadoghq.com/api/intake/otlp/v1

# New Relic
OTLP_ENDPOINT=https://otlp.nr-data.net
```

Os dados ja seguem as semantic conventions do OTEL, compativeis nativamente com ambos.

## Implementacoes funcionais

- [x] OpenTelemetry (Traces + Metricas + Logs)
- [x] SigNoz (backend local)
- [ ] Datadog
- [ ] New Relic
