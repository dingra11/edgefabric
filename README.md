# EdgeFabric
A real HTTP reverse proxy and health-aware load balancer written in Go using standard-library HTTP networking. Local lab, not an internet-facing appliance.

## Quick start
`docker compose up --build`; open http://localhost:8080. The gateway forwards `/proxy/*` to two demo origins. Native: in three terminals run `MODE=upstream NAME=origin1 ADDR=127.0.0.1:8081 go run .`, `MODE=upstream NAME=origin2 ADDR=127.0.0.1:8082 go run .`, then `go run .`.

## Architecture
```mermaid
flowchart LR
 Client --> Gateway --> TokenBucket --> Selector
 Selector -->|Least active or round robin| Origin1
 Selector --> Origin2
 HealthProbe --> Origin1
 HealthProbe --> Origin2
 HealthProbe --> Selector
 Gateway --> Counters --> Dashboard
```
`main.go`: bounded per-IP token buckets, pooled upstream transport, atomic counters, passive connection-error ejection, active HTTP health probes, approximate least-connections routing or round robin. `web/`: dark network operations console with live origins and real request generator. `main_test.go`: token refill, least connections, failover, all origins unavailable, invalid URLs.

## API and settings
GET `/api/status`; any supported HTTP method `/proxy/<path>`; `UPSTREAMS` comma-separated configured trusted origins, `POLICY=round-robin` or default least-connections. Optional `TLS_CERT` / `TLS_KEY` enable server TLS; Go negotiates HTTP/2 when available. Incoming forwarded headers are reconstructed, not trusted. Body capped at 2 MiB.

## Test and fault injection
`go test -race ./...` and `go vet ./...`. Stop origin1 with `docker compose stop origin1`, wait for probes, send requests from dashboard, restart origin. A failed in-flight request returns 502; no unsafe transparent retry. No distributed rate limiting, HTTP/3, dynamic discovery, weighted canaries, Prometheus exporter or circuit-breaker cooldown. Passive ejection is not a full circuit breaker. Only exposes localhost in compose. No auth; add access control and security review before any public deployment.
