# Distributed Rate Limiter & Token-Bucket Gateway (Go)

A small, production-style HTTP gateway that enforces per-key rate limits using a **Token Bucket** algorithm.  
Primary enforcement is done in **Redis** via an **atomic Lua script** (`go-redis/v9`) to avoid race conditions. If Redis is slow/unavailable, the gateway **falls back to an in-memory token bucket** with configurable **FAIL_OPEN** / **FAIL_CLOSED** behavior.

## Architecture (ASCII)

```
                +-------------------+
                |      Client       |
                | curl / hey / wrk  |
                +---------+---------+
                          |
                          v
                +---------+---------+
                |  HTTP Gateway     |
                |  (net/http)       |
                |                   |
                |  Middleware:      |
                |  - key extraction |
                |  - rate limit     |
                |  - headers/429    |
                +----+----------+---+
                     |          |
          allow/deny |          | Redis timeout/error
                     v          v
          +----------+--+   +---+-------------------+
          |  Handlers   |   | Limiter Manager       |
          | /health     |   | - RedisStore (Lua)    |
          | /metrics    |   | - timeout ctx (50ms)  |
          | /api/v1/... |   | - FAIL_OPEN/CLOSED    |
          +-------------+   +---+--------------+----+
                                |              |
                                v              v
                       +--------+----+   +-----+-----------+
                       | Redis       |   | In-memory       |
                       | (token bucket   | token bucket   |
                       |  Lua atomic) |   | (sync.Mutex)    |
                       +-------------+   +-----------------+
```

## Key extraction
The middleware selects a key in this order:
1. `X-API-Key: <key>` → bucket key `api:<key>`
2. `X-User-Id: <id>` → bucket key `user:<id>`
3. fallback → client IP (`RemoteAddr`, best-effort) → bucket key `ip:<ip>`

## Rate limit headers
On every response (when limit is known):
- `X-RateLimit-Limit`
- `X-RateLimit-Remaining`

When throttled (`429`):
- `Retry-After: <seconds>` (integer)
- JSON body: `{"error":"rate_limited","retry_after":<seconds>}`

## Endpoints
- `GET /api/v1/resource` — sample protected endpoint
- `GET /health` — reports Redis status (`connected|error|disconnected`)
- `GET /metrics` — plain-text counters:
  - `allowed_total`
  - `throttled_total`
  - `redis_fallback_total`

## Configuration (env)
- `ADDR` (default `:8080`)
- `REDIS_ADDR` (default `localhost:6379`)
- `REDIS_PASSWORD` (default empty)
- `REDIS_DB` (default `0`)
- `RL_CAPACITY` (default `10`) — bucket capacity (burst)
- `RL_REFILL_PER_SEC` (default `5`) — tokens added per second
- `REDIS_TIMEOUT_MS` (default `50`) — strict timeout for Redis calls
- `FAIL_MODE` (`FAIL_OPEN` default, or `FAIL_CLOSED`)

## Run locally (Go)
Requirements: Go 1.22+, Redis running.

```bash
# start redis (example)
redis-server

# run gateway
export REDIS_ADDR=localhost:6379
export RL_CAPACITY=10
export RL_REFILL_PER_SEC=5
export FAIL_MODE=FAIL_OPEN
go run ./cmd/server
```

## Run with Docker Compose
```bash
docker compose up --build
```
Gateway: `http://localhost:8080`, Redis: `localhost:6379`.

## API usage examples (curl)
```bash
# allowed request
curl -i http://localhost:8080/api/v1/resource \
  -H "X-API-Key: user123"

# health
curl -s http://localhost:8080/health

# metrics
curl -s http://localhost:8080/metrics
```

Example throttled response:
- HTTP `429 Too Many Requests`
- Headers include `Retry-After`, `X-RateLimit-Limit`, `X-RateLimit-Remaining: 0`

## Benchmarking (hey / wrk)
Using [hey](https://github.com/rakyll/hey):
```bash
hey -n 200 -c 20 http://localhost:8080/api/v1/resource \
  -H "X-API-Key: benchkey"
```

Using [wrk](https://github.com/wg/wrk):
```bash
wrk -t4 -c50 -d10s http://localhost:8080/api/v1/resource \
  -H "X-API-Key: benchkey"
```

## Trade-offs & notes
- **Redis Lua atomicity**: The token bucket update (read, refill, consume, write, TTL) is performed in a single Lua script in Redis, preventing race conditions from concurrent clients. This is the correct approach for distributed counters.
- **FAIL_OPEN vs FAIL_CLOSED**:
  - `FAIL_OPEN`: if Redis times out/errors, allow via in-memory fallback (availability first). Increments `redis_fallback_total`.
  - `FAIL_CLOSED`: if Redis times out/errors, deny requests (safety first). Still uses in-memory fallback logic to compute a retry hint, but returns `429`.
- **In-memory fallback drift**: The fallback is per-gateway-instance (not shared). Under Redis outage, each instance limits independently, so global limits become approximate (sum across instances). TTL/cleanup avoids unbounded memory growth.
- **Clock/time**: Lua uses Redis server time via `now_ms` passed from app (`time.Now().UnixMilli()`), so app clock skew can affect refill calculations slightly; keep hosts NTP-synced for best accuracy.
- **Strict Redis timeout**: Redis calls use a short context timeout (default 50ms) to keep request latency predictable.

## Tests
```bash
go test -race ./...
```
