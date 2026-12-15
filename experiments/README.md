# Gateway measurements

macOS 26.6.2, arm64, Go 1.27.5 and Redis 8.12.2. All traffic stayed on loopback. Run `make build && python3 demo/run.py bench > fresh.csv` to collect another sample.

The client schedules 150 GETs per second for two seconds per round. It signs each request and checks the response status and the identity seen by the origin. Latency runs from client request construction through reading the response. The baseline uses Go's reverse proxy. Each gateway configuration uses two processes sharing Redis, a fresh namespace and initially empty caches. Mode order rotates between rounds. The three p99 values below are medians of the per-round p99s. This short run measures behavior at one offered load. It does not measure saturation throughput.

| Mode | Requests | Median p99 | Directory fetches | Unexpected outcomes |
|---|---:|---:|---:|---:|
| Proxy | 900 | 2.857 ms | 0 | 0 |
| Gateway, uncached | 900 | 5.718 ms | 900 | 0 |
| Gateway, 60-second cache | 900 | 5.585 ms | 6 | 0 |

The cache reduced directory fetches by 99.3%. The cached gateway's median p99 was 2.728 ms above the proxy baseline, including signature verification and a Redis round trip. See [all rounds](local.csv).

The rotation run used a one-second cache. The directory published the next key alongside the first after 30 requests. Signing switched after request 225, allowing both replicas to refresh. All 300 requests reached the origin under the expected identity. The separate demo checks removal after cache expiry and behavior during an outage.
