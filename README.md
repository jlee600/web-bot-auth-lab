# Web Bot Auth Gateway

A Go gateway that verifies signed bot requests and gives registered bots their own rate limits. The gateway sits in front of a site, checks the bot's signature against a configured HTTPS key directory, and counts requests in Redis so the same limit applies across replicas.

The repository also includes the research that led to the gateway. The study compared **10 open-source verifiers across 8 experiments**, including how they identify the signer and how they behave when a key directory fails. [Read the study](research/README.md).

## Why put a gateway in front of a site?

Say you run a product catalog. You want a registered crawler to read 100 pages a minute, while anonymous traffic gets 20. A client can choose its own `User-Agent` string, so that header alone cannot establish who gets the higher quota. A signature gives the site a way to check whether a request came from a holder of the registered key.

The site still needs to answer three questions. Which bot should this request be credited to? Which key source should the site trust? What happens when two replicas receive requests for the same bot? This gateway keeps those decisions in one place. In the original study, one verifier reported the wrong identity for a correctly signed request. That matters to a site using the reported identity for rate limits or activity logs.

## How a request moves through the gateway

```mermaid
flowchart LR
    Client[Signed or anonymous GET] --> Gateway[Gateway replica]
    Registry[Operator's bot registry] --> Gateway
    Gateway -->|Fetch keys for a registered agent| Directory[Configured HTTPS directory]
    Gateway -->|Count requests under the selected quota| Redis[(Shared Redis)]
    Gateway -->|Forward allowed request| Origin[Catalog origin]
    Gateway -->|Return 429| Client
```

1. The operator registers a bot identity, its HTTPS key directory, and its quota. Each replica uses the same registration and Redis namespace.
2. The gateway checks the signed request against the registered bot's keys. A verified request uses that bot's quota. A request that cannot be verified uses the anonymous quota.
3. Redis counts requests under that quota across all replicas. The gateway forwards allowed requests to the origin and attaches `X-Verified-Bot` when it has a verified identity. In enforcement mode, an over-quota request returns HTTP 429.

Keys are cached in each replica for a configured interval. The demo shows a rotation with overlapping keys, then checks what happens when the old key disappears or the directory becomes unavailable. See [the decisions behind the gateway](research/design-notes.md).

## Try it locally

With Go 1.23 or later, Redis, Python 3, and Make installed:

```sh
make demo
```

This starts a temporary Redis instance, two gateway processes, a catalog origin, and an HTTPS directory on loopback. The demo client sends signed requests with a temporary key. No external bot registration or credentials are needed.

| Demo step | What you see |
|---|---|
| Send three requests to alternating replicas | `200`, `200`, then `429`. The bot gets two requests total. |
| Repeat in shadow mode | Over-quota traffic reaches the origin with the `would-limit` response marker. |
| Replace the signing key | The replacement key is verified. After cache expiry, a request signed with the retired key uses the anonymous quota. |
| Make a dependency unavailable | A failed key lookup falls back to the anonymous quota. An unavailable quota store returns `503`. |

The same demo runs with Docker Compose.

```sh
docker compose run --build --rm demo
docker compose down
```

## Configure or run the gateway from the CLI

```sh
make build
bin/gateway help
bin/gateway validate -config demo/gateway.example.json
```

`validate` checks the JSON, URLs, registered bots, quotas, and optional CA file without dialing services. Use it before starting a server or changing a deployment configuration.

To run the gateway on its own, copy the example, point it at a reachable origin and Redis instance, and register the HTTPS directory for a bot you operate.

```sh
cp demo/gateway.example.json gateway.json
# Edit the origin, Redis address, and bot registration in gateway.json.
bin/gateway validate -config gateway.json
bin/gateway serve -config gateway.json
```

See the [CLI and configuration reference](docs/gateway-cli.md) for field definitions and the policy used by each command.

## Research results

The study evaluated **39 behaviors** across ten pinned implementations. Seven participated in request-driven HTTPS key discovery.

| Question | What the study found |
|---|---|
| Would valid requests work across all verifiers? | Eight accepted each wire-format baseline. Six accepted both. Multiple signatures produced four request-level policies. |
| Did verifiers agree on the bot identity? | One reported the wrong identity for a correctly signed request. None accepted an unrelated signing key as the trusted test bot in the measured cases. |
| What happened under directory faults? | All 1,974 negative controls were rejected. Cache lifetime and directory handling still differed across implementations. |
| Did the results carry forward? | The comparisons recorded in the Windows and macOS re-runs agreed. A later Cloudflare npm build matched 359 of 365 measured cases. |

[Methods, results, and repeat runs](research/README.md) · [Version manifest](research/verifiers.csv) · [Published result counts](research/results.csv)

## Gateway measurements

The cached gateway handled **1,500 requests/sec with p99 below 20 ms in all three 10-second local rounds**, with no dropped or unexpected requests. Both replicas verified signatures and shared a Redis quota. See the [load sweep](experiments/README.md#load-sweeps) for the direct and plain proxy baselines, tail latency at higher offered rates, and CPU and memory measurements.

In a separate cold-cache comparison, caching reduced HTTPS key lookups from **1,800 to 6** across three rounds at 300 offered requests/sec. The [quota check](experiments/README.md#shared-quota-under-concurrent-load) runs simultaneous signed and anonymous traffic through both replicas and verifies exact quotas and Redis counters.

```sh
make test
make quota
make bench BENCH_ARGS='--rates 300,750,1500 --duration 10 --warmup 2 --rounds 3 --modes direct,proxy,cached --no-rotation' > benchmark.csv
python3 experiments/summarize.py benchmark.csv --slo-ms 20
```

## Operations

The gateway supports Fixed Window, Token Bucket, and GCRA through Redis. Operators can enable the shared nonce guard, and an explicit stale-key allowance can retain previously verified keys through a brief directory outage. The default Redis outage response is 503. A configured anonymous fallback discards the bot identity when a quota check fails.

[Gateway settings](docs/gateway-cli.md) · [Rate limiter, replay, and reliability measurements](experiments/README.md) · [Compose observability and the Kubernetes chart](deploy/README.md)

## Scope

The gateway supports a defined Ed25519 profile for bodyless GET requests, covering the method, request target, authority, and selected agent dictionary member. It uses the label `sig1` and a signature lifetime of at most 60 seconds. With `ReplayProtection` enabled, verified requests must carry a signed nonce and Redis admits each nonce only once per identity. The default profile accepts signed requests without a nonce, subject to the shared quota. The positive path is exercised by the local demo. The [study](research/README.md) evaluates a wider range of verifier behavior.
