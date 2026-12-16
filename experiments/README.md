# Gateway measurements

The benchmark runs two independent proxy processes for the baseline and two gateway processes for each authenticated mode. All use the same local catalog origin and signed GET workload. Gateway replicas share Redis. The benchmark targets 75, 150, and 300 requests per second, with three two-second rounds at each rate. Each round starts fresh processes and rotates the order of the three modes. Client latency includes request signing and reading the full response.

```sh
make bench BENCH_ARGS='--rates 75,150,300 --rounds 3' > benchmark.csv
python3 experiments/summarize.py benchmark.csv
```

## Load sweeps

```sh
make bench BENCH_ARGS='--rates 300,750,1500,3000 --duration 10 --warmup 2 --rounds 3 --modes direct,proxy,cached --no-rotation' > sweep.csv
python3 experiments/summarize.py sweep.csv --slo-ms 20
```

Each mode uses the same signed workload and origin. The direct mode skips the proxy. The proxy and gateway modes run two separate processes. Select `uncached` to make the gateways fetch the directory on every request. Use zero warmup to count cold fetches.

The driver schedules requests independently of completions and times each successful response from its planned send time, including signing and reading the response. The CSV records scheduling lag, requests dropped when the driver hits its in-flight cap or misses the send window, and successful completions inside the measured window. The p50, p95, and p99 describe successful responses, including those that finish after the window. Gateway and proxy CPU seconds cover both child processes from startup through warmup and drain. Peak RSS is the highest sum sampled every 500 ms when `ps` is available. Both resource fields exclude Redis and the driver, which also hosts the origin and key directory.

The summary reports the highest sampled rate for which every round met the requested p99 target, completed at least 99% of scheduled requests within the window, and had zero drops and unexpected outcomes. Use nearby offered rates to narrow down the capacity at a given SLO. The achieved rate and scheduling lag help distinguish server delay from the load driver's own limits. Use `--require-clean` for a low-load CI run.

### CPU profiles

Run profiling separately from the timings used in a comparison. The directory must be new.

```sh
make bench BENCH_ARGS='--rates 1500 --duration 10 --warmup 2 --rounds 1 --modes cached --no-rotation --profile-dir profiles' > profile-run.csv
go tool pprof -top profiles/cached-1500-1-replica-1.pprof
go tool pprof -top profiles/driver.pprof
```

The driver profile includes request signing and the local origin. Each gateway replica writes its own profile when stopped. To profile a gateway started manually, pass `-cpu-profile FILE` to `gateway serve` and stop it with SIGINT or SIGTERM. These are CPU samples and do not capture time spent waiting on Redis or the network.

## Shared quota under concurrent load

```sh
make quota QUOTA_ARGS='--rounds 5 --window 3 --attempts 200 --bot-limit 100 --anonymous-limit 25' > quota.csv
```

Two independent gateways use the same Redis namespace. Each replica sends the same number of requests per identity from one concurrent burst. The bot signs with the local fixture key. Anonymous traffic uses its own counter. Between bursts the runner waits for both Redis keys to expire, then reuses the same namespace and bot identity.

Within each window, the runner checks the exact number of allowed and limited responses, the identity on allowed responses, and both Redis counter values. A burst that outlasts its quota window is an invalid measurement. The Redis script call count comes from the isolated Redis instance's `INFO commandstats` before and after the burst. It includes both identities and is repeated on their two CSV rows. Sum this field once per round.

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
