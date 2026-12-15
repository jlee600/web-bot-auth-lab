# Gateway measurements

The benchmark runs two independent proxy processes for the baseline and two gateway processes for each authenticated mode. All use the same local catalog origin and signed GET workload. Gateway replicas share Redis. The benchmark targets 75, 150, and 300 requests per second, with three two-second rounds at each rate. Each round starts fresh processes and rotates the order of the three modes. Client latency includes request signing and reading the full response.

```sh
make bench BENCH_ARGS='--rates 75,150,300 --rounds 3' > benchmark.csv
python3 experiments/summarize.py benchmark.csv
```

## Matched replicas

Measured over loopback on macOS 26.6.2 (arm64) with Go 1.27.5 and Redis 8.12.2. Each p99 below is the median of the three round-level p99 values.

| Offered req/s | Requests per mode | Proxy p99 | Uncached gateway p99 | Cached gateway p99 | Key fetches, uncached to cached |
|---:|---:|---:|---:|---:|---:|
| 75 | 450 | 5.184 ms | 5.847 ms | 6.036 ms | 450 to 6 |
| 150 | 900 | 3.929 ms | 5.996 ms | 5.626 ms | 900 to 6 |
| 300 | 1,800 | 5.509 ms | 5.637 ms | 5.977 ms | 1,800 to 6 |

At 300 offered requests per second, caching cut directory fetches by 99.7%. All 9,450 requests returned the expected status and identity. Round-level latency varied, and the short runs characterize this machine at the stated loads. See [the matched-replica CSV](matched-replicas.csv) for every round.

## Key rotation

A separate run feeds two gateway processes 300 requests at 150 requests per second. With a one-second cache, the directory publishes both keys after request 30 and the client switches signers at request 225. All 300 requests reached the origin under the registered identity. The demo separately checks removal after cache expiry and behavior during a directory outage.

The [initial run](local.csv) used an in-process, single-proxy baseline. It is kept here as a record of the original experiment.
