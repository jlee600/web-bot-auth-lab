# Web Bot Auth Gateway

[![Checks](https://github.com/jlee600/web-bot-auth-gateway/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/jlee600/web-bot-auth-gateway/actions/workflows/ci.yml)

A Go reverse proxy that verifies signed bot requests and enforces per-bot quotas across replicas using Redis. For example, a storefront can give its registered crawler 100 product-page requests per minute and share a quota of 20 per minute across anonymous traffic. The gateway decides which quota to apply by checking the signature against a key source registered by the operator.

| Local result | Conditions |
|---|---|
| **1,500 signed requests/sec below 20 ms p99** | Two replicas, three 10-second rounds, zero dropped or unexpected requests. |
| **99.7% fewer HTTPS key fetches** | 1,800 down to 6 in a separate cold-cache experiment at 300 offered requests/sec. |
| **Zero quota overruns across 4,000 requests** | Five concurrent bursts with both signed and anonymous traffic hitting both replicas. |
| **Two to six ready Kubernetes replicas** | A local kind cluster under 3,200 offered anonymous requests/sec. |

## Run the signed demo

```bash
docker compose run --build --rm demo
docker compose down
```

The demo starts Redis, a catalog origin, an HTTPS key directory with a temporary key, and two gateway replicas. It alternates signed requests between the replicas. A bot with a quota of two gets **`200`, `200`, then `429`** across both processes. The same demo checks shadow mode, key rotation, and the behavior when a dependency goes down.

You can also run `make demo` with Go 1.23+, Redis, Python 3, and Make. The demo provisions its own fixture keys and needs no bot account or cloud service.

## How a request gets to the origin

```mermaid
flowchart LR
    Client["Client"] --> Gateway["Go gateway replicas"] --> Origin["Origin"]
    Gateway --> Keys["Registered HTTPS directory"]
    Gateway --> Redis[("Redis")]
```

1. **Verify the bot.** The gateway looks up the claimed agent in its operator-supplied registry. It loads that agent's public keys from the configured HTTPS directory and checks the Ed25519 signature. A request cannot choose its own directory.
2. **Apply the quota.** A verified request uses its bot's quota. An unverified request uses the anonymous quota. Each replica makes an atomic Redis decision in the same namespace, so adding a replica leaves the configured quota per identity unchanged.
3. **Forward or reject.** The proxy strips incoming identity headers and sets `X-Verified-Bot` for verified traffic that it forwards. Over-limit requests return `429`. In shadow mode they reach the origin with a `would-limit` response marker. Keep origins that rely on this header behind the gateway.

Each replica caches its directory snapshot, including absent keys, and shares an in-flight refresh across concurrent lookups. A successful refresh applies key removals immediately. The default Redis outage response is `503`. The optional anonymous fallback strips the verified identity before forwarding.

### Use your own origin and bot

```bash
make build
cp demo/gateway.example.json gateway.json
# Set Upstream, Redis, and the bot's real HTTPS key directory in gateway.json.
bin/gateway validate -config gateway.json
bin/gateway serve -config gateway.json
```

Start the origin and Redis before serving traffic. `validate` checks local configuration, including any configured CA file. It makes no network calls.

| Configuration | What it controls |
|---|---|
| `Bots` | Registered identities, their HTTPS key directories, and their individual quotas. |
| `Anonymous`, `WindowSeconds` | The shared anonymous allowance and the quota window or refill period. |
| `Redis`, `Namespace` | Shared state. Replicas serving one policy use the same Redis address and namespace. |
| `QuotaAlgorithm` | `fixed-window`, `token-bucket`, or `gcra`. Fixed Window is the default. |
| `ReplayProtection` | Requires a signed nonce for a verified request. Redis atomically reserves it. A missing nonce returns `401` and reuse returns `409`. |
| `CacheSeconds`, `StaleCacheSeconds` | Fresh cache lifetime and optional grace for previously known keys during refresh failure. Stale serving is off by default. |

## What we measured

### Signed traffic and key caching

The load driver sent signed GETs directly to a fixture origin, through two plain proxies, and through two gateways using cached keys. Each rate ran three 10-second rounds after a two-second warmup on an eight-core Apple M1 Pro. Latency starts at the scheduled send time, so it includes driver delays as well as the response path.

| Offered req/s | Cached gateway median p99 | Worst round p99 | Driver drops |
|---:|---:|---:|---:|
| 750 | 6.40 ms | 6.45 ms | 0 |
| 1,500 | 5.15 ms | 19.80 ms | 0 |
| 3,000 | 0.70 ms | 23.09 ms | 0 |
| 5,000 | 70.80 ms | 116.49 ms | 0 |
| 8,000 | 1.02 ms | 1.21 ms | 2 |

<img src="experiments/load-sweep.png" alt="Response p99 and on-time completion rates for the origin, plain proxy, and cached gateway" width="560">

*Lines show median p99 or on-time completion across rounds. Shading shows the range.*

The 20 ms target had to hold in every round, with at least 99% of requests completing in the window and zero dropped or unexpected requests. **1,500 req/s** was the highest sampled rate that met all three conditions. Tail latency varied across rounds, and the load driver itself missed scheduled sends at higher rates. Those counts help separate driver limits from gateway latency.

The separate key-fetch comparison used three two-second rounds with empty replica caches. At 300 offered req/s, each gateway mode handled 1,800 requests. Fetching the directory on every request made 1,800 HTTPS calls. With caching enabled, each replica fetched once per round, for six calls total.

```bash
make bench BENCH_ARGS='--rates 300,750,1500,3000,5000,8000 --duration 10 --warmup 2 --rounds 3 --modes direct,proxy,cached --no-rotation' > benchmark.csv
python3 experiments/summarize.py benchmark.csv --slo-ms 20
```

### Shared quotas, replay, and recovery

The limiter comparison sent bursts of 120 signed requests across two replicas with a quota of 40 requests per two seconds. All three policies admitted 40 at the start. Halfway through the window, Fixed Window admitted zero while Token Bucket and GCRA had already refilled part of their allowance. Once Redis loaded the scripts, each policy used one script call per decision.

<img src="experiments/limiter-bursts.png" alt="At the halfway burst, Fixed Window admitted 0, Token Bucket 20, and GCRA 19" width="520">

| Test | What happened |
|---|---|
| Shared quota | Across 4,000 mixed requests, 625 passed and 3,375 returned `429`. Every window admitted exactly 100 signed and 25 anonymous requests across both replicas. |
| Replay protection | For 300 pairs of identical signed requests sent concurrently to different replicas, exactly one request per pair passed and its duplicate returned `409`. |
| Cache and rotation | Both replicas verified 48 concurrent requests with one directory fetch each. Sixteen requests for an absent key caused zero additional fetches while the snapshot was fresh. Recovery admitted the replacement key and retired the old one. |
| Redis outage | During an injected 1.8-second pause, the closed policy returned `503` and the optional fallback forwarded as anonymous. The first verified response after recovery arrived about 1.83 seconds after the pause began. |

```bash
make quota QUOTA_ARGS='--rounds 5 --window 3 --attempts 200 --bot-limit 100 --anonymous-limit 25'
make limiters LIMITER_ARGS='--rounds 2 --window 2 --attempts 120 --bot-limit 40'
make replay REPLAY_ARGS='--rounds 3 --attempts 100'
make reliability
```

## Deploy and observe

### Run the observability stack

```bash
docker build -t web-bot-auth-gateway:local .
docker compose -f compose.yaml -f deploy/observability/compose.yaml up -d --no-build
python3 deploy/check-observability.py
```

The check sends traffic through both gateways, looks for allowed and rate-limited responses, and confirms that the telemetry arrived.

| Open locally | What to look for |
|---|---|
| `http://localhost:3000/d/bot-gateway` | Grafana panels for request rate, p99 latency, policy decisions, and directory events. Directory events appear after a registered bot sends signed traffic. |
| `http://localhost:9092/targets` | Both gateway replicas healthy as Prometheus scrape targets. |
| `http://localhost:16686` | Jaeger traces for the `web-bot-auth-gateway` service, including quota decisions and upstream forwarding. |

The admin listener serves `/metrics`, `/livez`, and `/readyz` separately from application traffic. The Compose profile exposes the gateway and observability UIs on loopback. Stop the stack with `docker compose -f compose.yaml -f deploy/observability/compose.yaml down`.

### Run the Kubernetes experiment

The Helm chart deploys the gateway, Redis, and a catalog fixture. The gateway requests 100 millicores per pod and the CPU-based Horizontal Pod Autoscaler targets 60% utilization with two to six replicas.

<img src="experiments/kind-autoscaling.png" alt="Ready replicas increased from two to six, first observed at 26 seconds, during the local kind run" width="560">

At **3,200 offered anonymous requests/sec** over 90 seconds, six ready pods were first observed at **26 seconds**. The driver completed 287,999 of 288,000 requests inside the window at **3.33 ms p99**. In a separate 8,000 req/s overload test, four replicas completed about **4,547 req/s** inside the window, up from **2,045 req/s** with one. All tested replica counts experienced driver drops and p99 above two seconds in that overload run.

```bash
kind create cluster --name bot-gateway --image kindest/node:v1.33.1
docker build --provenance=false --sbom=false -t web-bot-auth-gateway:local .
kind load docker-image web-bot-auth-gateway:local --name bot-gateway
kubectl --context kind-bot-gateway apply -f \
  https://github.com/kubernetes-sigs/metrics-server/releases/download/v0.8.0/components.yaml
kubectl --context kind-bot-gateway -n kube-system patch deployment metrics-server --type=json \
  -p='[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--kubelet-insecure-tls"}]'
kubectl --context kind-bot-gateway -n kube-system rollout status deployment/metrics-server
helm upgrade --install gateway deploy/helm/gateway --kube-context kind-bot-gateway \
  -n web-bot-auth --create-namespace --wait
```

The kubelet TLS flag is for this disposable kind cluster. Once two pods are ready and the HPA reports CPU utilization, use the kind context and run `deploy/measure-scale.sh scale-results`. Use `deploy/measure-fixed.sh fixed-replicas.csv` for the one-, two-, and four-replica comparison. Both scripts send traffic through the in-cluster Service and save CSV results.

## Research behind the gateway

The original study compared **39 behaviors across 10 pinned open-source verifiers**. Seven verifiers were tested with HTTPS key discovery. The study tracked both the acceptance decision and the identity reported by the verifier.

- Eight verifiers accepted each of the two valid wire-format baselines, and six accepted both.
- One of seven HTTPS discovery verifiers attributed a correctly signed request to the wrong identity in one case. None accepted an unrelated signing key as the trusted test bot in the measured cases.
- All 1,974 negative controls were rejected during directory faults. The verifiers still differed in cache expiry, refresh failures, and key removal.

This is why the gateway ties the signing key to an operator-registered identity before selecting the quota. The gateway supports a defined Web Bot Auth profile for bodyless GETs using Ed25519 and HTTP Message Signatures (RFC 9421). The benchmarks characterize a Mac and its local kind cluster. The Compose fixtures and Helm Redis instance are for local testing.

## Source data and reference

- [Experiment notes and CSVs](experiments/) for load, quota, replay, reliability, and scaling. Regenerate the figures from the checked-in CSVs with `experiments/plot.py` and `experiments/plot_operations.py`.
- [Verifier study](research/README.md) for the methodology, revision pins, and aggregate outcomes.
- [CLI reference](docs/gateway-cli.md) for configuration fields, response behavior, and CPU profiling.
