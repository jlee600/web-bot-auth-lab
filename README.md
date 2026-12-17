# Web Bot Auth Gateway

[![Checks](https://github.com/jlee600/web-bot-auth-gateway/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/jlee600/web-bot-auth-gateway/actions/workflows/ci.yml)

A Go reverse proxy that verifies signed bot requests and enforces per-bot rate limits across replicas using Redis. A storefront can give a registered crawler a higher quota while keeping anonymous traffic on a separate limit. The origin receives a verified identity only after the gateway checks the request against the bot's registered key source.

[Run the demo](#run-the-demo) · [Benchmarks](#benchmarks) · [Deploy and observe](#deploy-and-observe) · [Verifier study](research/README.md)

| Local result | What was measured |
|---|---|
| **1,500 signed requests/sec** | Two replicas stayed below **20 ms p99** in all three 10-second rounds, with zero dropped or unexpected requests. |
| **1,800 → 6 HTTPS key fetches** | A separate cold-cache comparison at 300 offered requests/sec measured a **99.7% reduction** in directory traffic. |
| **0 quota overruns in 4,000 requests** | Concurrent signed and anonymous requests hit both replicas across five windows. Both identities received exactly their configured allowance. |
| **2 → 6 ready replicas** | The CPU-based HPA scaled during a 90-second kind run at **3,200 offered anonymous requests/sec**. |

## Run the demo

```bash
docker compose run --build --rm demo
docker compose down
```

The demo starts two gateway replicas, Redis, a catalog origin, and an HTTPS key directory. Three signed requests sent across the two replicas return **`200`, `200`, `429`** under one shared quota. The demo also exercises shadow mode, key rotation, and dependency failures.

Run `make demo` for the same flow locally with Go 1.23+, Redis, Python 3, and Make.

## How requests are handled

```mermaid
flowchart LR
    Client["Crawler or AI agent"] --> Gateway["Go gateway replicas"]
    Config["Operator's bot registry"] --> Gateway
    Gateway -->|"Refresh cached keys"| Keys["Registered HTTPS key directory"]
    Gateway -->|"Quota and optional nonce check"| Redis[("Shared Redis")]
    Gateway -->|"Forward allowed traffic"| Origin["Upstream application"]
    Gateway -.->|"Metrics and traces"| Ops["Prometheus and OpenTelemetry"]
```

- **Establish identity.** The gateway checks the Ed25519 signature against the registered bot's keys. Requests that cannot be verified normally use the anonymous quota. Before forwarding, the proxy removes incoming identity headers and sets `X-Verified-Bot` only when it has established the bot's identity.
- **Enforce one quota across replicas.** Redis evaluates each quota decision atomically. Operators can choose Fixed Window, Token Bucket, or GCRA. The optional nonce guard reserves signed nonces in Redis after verification so a duplicate cannot succeed on another replica.
- **Handle dependency failures.** Each replica shares in-flight key fetches among concurrent requests. A successful refresh applies key removal immediately. Redis failure returns `503` by default. An operator can allow anonymous forwarding during a quota-store outage.

[Configuration and CLI reference](docs/gateway-cli.md) · [Design decisions](research/design-notes.md) · [Reliability measurements](experiments/README.md#cache-and-dependency-recovery)

## Benchmarks

### Signed traffic on two replicas

![Median and range of p99 response times and on-time completions for the direct origin, plain proxy, and signed gateway](experiments/load-sweep.png)

The sweep compared direct-to-origin traffic, two plain proxies, and two gateways with key caching. At 1,500 requests/sec, the gateway's per-round p99 values ranged from **0.79 to 19.80 ms**. At 8,000 offered requests/sec, the driver missed scheduled sends in some rounds. The sweep records behavior on one Mac, with CPU, memory, and dispatch delay reported alongside response latency.

```bash
make bench BENCH_ARGS='--rates 300,750,1500 --duration 10 --warmup 2 --rounds 3 --modes direct,proxy,cached --no-rotation' > benchmark.csv
python3 experiments/summarize.py benchmark.csv --slo-ms 20
```

[Full load sweep and profiling notes](experiments/README.md#load-sweeps) · [Raw CSV](experiments/load-sweep.csv)

### Autoscaling on kind

![Ready gateway replicas increased from two to six during a local 90-second Kubernetes load test, with average CPU utilization plotted below](experiments/kind-autoscaling.png)

Six ready pods were first observed **26 seconds** into the experiment. The driver completed **287,999 of 288,000** anonymous requests within the measured window at **3.33 ms p99**. A separate 8,000 req/s overload test showed higher throughput with four replicas than with one, alongside substantial driver drops and multi-second tail latency.

[Scaling methods and fixed-replica results](deploy/README.md#local-scaling-result) · [HPA samples](experiments/kind-hpa.csv) · [Traffic CSV](experiments/kind-hpa-traffic.csv)

### Policy checks beyond throughput

| Check | Observed behavior |
|---|---|
| [Rate limiter comparison](experiments/README.md#rate-limiter-comparison) | Halfway through a two-second window, Fixed Window admitted 0 requests, Token Bucket 20, and GCRA 19. |
| [Replay protection](experiments/README.md#replay-protection) | Exactly one request in each pair succeeded with protection enabled. All **300 duplicate requests** were rejected across two replicas. |
| [Concurrent key lookup](experiments/README.md#cache-and-dependency-recovery) | All 48 concurrent requests were verified with one HTTPS fetch per replica. The absent-key follow-up made zero extra fetches while the snapshot was fresh. |

## Deploy and observe

- **Run the binary.** Use `gateway validate` to check a config and `gateway serve` to start the proxy. The [CLI reference](docs/gateway-cli.md) includes an example bot registration.
- **Inspect live traffic in Docker Compose.** Prometheus scrapes both replicas. The Grafana dashboard shows request rate, p99, policy decisions, and directory events. Jaeger shows quota and upstream spans from real requests.
- **Run on Kubernetes.** The Helm chart includes readiness probes, resource requests, and a CPU-based HPA. Scripts record both autoscaling and fixed-replica runs against the in-cluster Service.

[Compose instructions and Helm quick start](deploy/README.md) · [Grafana dashboard source](deploy/observability/grafana/dashboards/gateway.json) · [Observability check](experiments/observability-check.json)

## Research behind the gateway

The study compared **39 behaviors across 10 pinned open-source verifiers**. Seven verifiers took part in HTTPS key discovery. In one measured case, a verifier credited a correctly signed request to the wrong identity. That finding informed the gateway's design. It verifies the signature using an operator-registered key source before passing a bot identity to the origin.

[Study and reproducibility notes](research/README.md) · [Verifier revisions](research/verifiers.csv) · [Aggregate results](research/results.csv)

## Scope

The gateway supports a defined Web Bot Auth profile for bodyless `GET` requests using Ed25519 and HTTP Message Signatures (RFC 9421). It checks the method, request target, authority, and selected agent dictionary member. Replay protection and stale-key serving are opt-in. The Compose and Helm configurations use local fixtures, and the reported benchmarks were run on a Mac or its local kind cluster.
