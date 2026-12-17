# Gateway measurements

## Load sweeps

```sh
make bench BENCH_ARGS='--rates 300,750,1500,3000,5000,8000 --duration 10 --warmup 2 --rounds 3 --modes direct,proxy,cached --no-rotation' > sweep.csv
python3 experiments/summarize.py sweep.csv --slo-ms 20
```

Each mode uses the same signed workload and origin. The direct mode skips the proxy. The proxy and gateway modes run two separate processes. Select `uncached` to make the gateways fetch the directory on every request. Use zero warmup to count cold fetches.

The driver schedules requests independently of completions and times each successful response from its planned send time, including signing and reading the response. The CSV records scheduling lag, requests dropped when the driver hits its in-flight cap or misses the send window, and successful completions inside the measured window. The p50, p95, and p99 describe successful responses, including those that finish after the window. Gateway and proxy CPU seconds cover both child processes from startup through warmup and drain. Peak RSS is the highest sum sampled every 500 ms when `ps` is available. Both resource fields exclude Redis and the driver, which also hosts the origin and key directory.

The summary reports the highest sampled rate for which every round met the requested p99 target, completed at least 99% of scheduled requests within the window, and had zero drops and unexpected outcomes. Use nearby offered rates to narrow down the capacity at a given SLO. The achieved rate and scheduling lag help distinguish server delay from the load driver's own limits. Use `--require-clean` for a low-load CI run.

### December 16 load sweep

Measured on one Apple M1 Pro with eight cores and 16 GB RAM, macOS 26.6.2, Go 1.27.5, and Redis 8.12.2. Each mode ran three 10-second rounds per offered rate with a two-second warmup. The [CSV](load-sweep.csv) has all 54 rows.

| Offered req/s | Direct median p99 | Plain proxy median p99 | Cached gateway median p99 | Cached gateway worst round p99 | Cached gateway drops across rounds |
|---:|---:|---:|---:|---:|---:|
| 300 | 6.819 ms | 8.578 ms | 10.297 ms | 11.127 ms | 0 |
| 750 | 7.319 ms | 7.497 ms | 6.395 ms | 6.454 ms | 0 |
| 1,500 | 3.716 ms | 40.332 ms | 5.147 ms | 19.801 ms | 0 |
| 3,000 | 0.351 ms | 0.761 ms | 0.695 ms | 23.086 ms | 0 |
| 5,000 | 0.277 ms | 0.524 ms | 70.796 ms | 116.490 ms | 0 |
| 8,000 | 0.313 ms | 0.858 ms | 1.022 ms | 1.209 ms | 2 |

The cached gateway passed the 20 ms criterion at up to 1,500 requests/sec. At 8,000 offered requests/sec it returned approximately 8,000 successful responses/sec within the measurement window, but the driver missed two scheduled sends across three rounds. The direct baseline missed 1,908 sends in one round at that rate. Some slower rounds had high dispatch lag. The sweep establishes observed performance on this host. It cannot establish a saturation point or a single authentication-only overhead from the p99 differences.

![Response p99 and on-time completion rate across offered loads](load-sweep.png)

With Matplotlib installed, rebuild the chart using `python3 experiments/plot.py experiments/load-sweep.csv load-sweep.png`. Lines are medians, with shading from the minimum to the maximum across rounds.

### CPU profiles

Run profiling separately from the timings used in a comparison. The directory must be new.

```sh
make bench BENCH_ARGS='--rates 8000 --duration 10 --warmup 2 --rounds 1 --modes cached --no-rotation --profile-dir profiles' > profile-run.csv
go tool pprof -top profiles/cached-8000-1-replica-1.pprof
go tool pprof -top profiles/driver.pprof
```

The driver profile includes request signing and the local origin. Each gateway replica writes its own profile when stopped. To profile a gateway started manually, pass `-cpu-profile FILE` to `gateway serve` and stop it with SIGINT or SIGTERM. These are CPU samples and do not capture time spent waiting on Redis or the network.

At 8,000 offered requests/sec in a separate [profiled round](profile-run.csv), the Redis quota path accounted for 20.0% and 19.5% of sampled CPU across the two gateway processes. Signature verification accounted for 10.3% and 8.9%, respectively. Both are cumulative stack percentages for each process. The driver also spent substantial CPU in the Go scheduler and in socket I/O. In this run, the Redis client path used about twice as much gateway CPU as signature verification. Measuring Redis wait time and separating the driver and origin onto their own host would help explain the observed tail latency.

## Shared quota under concurrent load

```sh
make quota QUOTA_ARGS='--rounds 5 --window 3 --attempts 200 --bot-limit 100 --anonymous-limit 25' > quota.csv
```

Two independent gateways use the same Redis namespace. The driver sends the same number of requests per identity to each replica in one concurrent burst. The bot signs with the local fixture key. Anonymous traffic uses its own counter. Between bursts the runner waits for both Redis keys to expire, then reuses the same namespace and bot identity.

Within each window, the runner checks the exact number of allowed and limited responses, the identity on allowed responses, and both Redis counter values. A burst that outlasts its quota window is an invalid measurement. The Redis script call count comes from the isolated Redis instance's `INFO commandstats` before and after the burst. It includes both identities and is repeated on their two CSV rows. Sum this field once per round.

Across [five measured windows](quota-run.csv), 625 of 4,000 requests passed and 3,375 returned HTTP 429. Each window allowed exactly 100 signed and 25 anonymous requests across both replicas. The quota was never exceeded. The first window recorded 825 Redis script calls for 800 requests, while each of the four subsequent windows recorded 800. Both Redis counters matched the number of attempts in every window.

## Matched replicas

This earlier cold-cache experiment ran three two-second rounds per rate. Latency was measured from the start of each dispatched request, including signing and reading the response. The two-proxy baseline and both gateway modes used the same local catalog and signed GET workload. Measured over loopback on macOS 26.6.2 (arm64) with Go 1.27.5 and Redis 8.12.2. Each p99 below is the median of the three round-level p99 values.

| Offered req/s | Requests per mode | Proxy p99 | Uncached gateway p99 | Cached gateway p99 | Key fetches, uncached to cached |
|---:|---:|---:|---:|---:|---:|
| 75 | 450 | 5.184 ms | 5.847 ms | 6.036 ms | 450 to 6 |
| 150 | 900 | 3.929 ms | 5.996 ms | 5.626 ms | 900 to 6 |
| 300 | 1,800 | 5.509 ms | 5.637 ms | 5.977 ms | 1,800 to 6 |

At 300 offered requests per second, caching cut directory fetches by 99.7%. All 9,450 requests returned the expected status and identity. Round-level latency varied, and the short runs characterize this machine at the stated loads. See [the matched-replica CSV](matched-replicas.csv) for every round.

## Key rotation

A separate run feeds two gateway processes 300 requests at 150 requests per second. With a one-second cache, the directory publishes both keys after request 30 and the client switches signers at request 225. All 300 requests reached the origin under the registered identity. The demo separately checks removal after cache expiry and behavior during a directory outage.

The [initial run](local.csv) used an in-process, single-proxy baseline. It is kept here as a record of the original experiment.

## Rate limiter comparison

```sh
make limiters LIMITER_ARGS='--rounds 2 --window 2 --attempts 120 --bot-limit 40'
```

The driver sends 120 signed requests across two replicas in each burst, with a quota of 40 requests per two seconds. It probes the initial allowance, the halfway point, and a fully refilled window. The gateway uses one atomic Redis script per decision after the script is loaded. Token Bucket and GCRA use Redis time for refill and pacing.

In the [local comparison](limiter-comparison.csv), all three admitted 40 requests initially and after full refill in both rounds. Halfway through the window, Fixed Window admitted zero, Token Bucket admitted 20, and GCRA admitted 19. A refill decision depends on the arrival time of each request. After Redis had loaded the scripts, every burst used 120 script calls. Redis reported about 150 bytes for the Token Bucket hash and 96–99 bytes for the other keys under these key names and this Redis build. The CSV also records request p99 across allowed and denied responses. Treat the short burst comparison as a behavioral check.

![Comparing how many requests Fixed Window, Token Bucket, and GCRA admit on each of three bursts](limiter-bursts.png)

Regenerate this figure and the [kind autoscaling figure](kind-autoscaling.png) from the checked-in CSVs with `python3 experiments/plot_operations.py` and Matplotlib.

## Replay protection

```sh
make replay REPLAY_ARGS='--rounds 3 --attempts 100'
```

The local driver uses the same logical authority for both replicas. It submits a pair of identical, correctly signed requests concurrently and checks that the nonce can succeed only once with protection enabled. In the [recorded run](replay-check.csv), every fresh nonce succeeded and all 300 simultaneous duplicates were rejected. The protected and unprotected runs are alternated. Their fresh-request p99 values are loopback observations and do not isolate the cost of the extra Redis operation.

## Cache and dependency recovery

```sh
make reliability
```

The [recorded run](reliability-check.csv) sent 48 concurrent cold-cache requests to two replicas. Both replicas verified all assigned requests with one HTTPS fetch each. Sixteen requests naming an absent key caused zero extra fetches while the directory snapshot was fresh. An opt-in two-second stale allowance kept a known key usable during a brief outage, then fell back to anonymous when that allowance expired. A successful refresh admitted the replacement key and retired the old one.

The Redis exercise pauses the temporary Redis server for 1.8 seconds. The default closed policy returned 503. The configurable fallback returned 200 under the anonymous identity, while a request requiring the nonce store still got 503. The first verified recovery response occurred about 1.83 seconds after the pause began.
