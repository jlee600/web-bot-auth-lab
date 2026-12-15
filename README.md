# Web Bot Auth Lab

How consistently do verifiers identify a signed bot request? The [study](research/README.md) compares ten implementations across eight sets of local measurements. The [Go gateway](gateway) puts the result to work on a catalog endpoint: registered bots get their own quota, shared across gateway replicas.

## Verifier study

- [Compare the ten pinned versions](research/verifiers.csv) and [supported request formats](research/formats.md).
- Seven implementations participated in HTTPS key discovery. One attributed a correctly signed request to another identity in a measured case.
- During directory faults, the seven rejected all **1,974 negative controls**. The [results table](research/findings.md) includes denominators and outcomes.

## Run the demo

Install Go 1.23 or later, Redis, Make and Python 3. From the repository root:

```sh
make demo
```

This starts a temporary Redis instance, a catalog origin and an HTTPS key directory on loopback. Two independent gateway processes share a two-request quota. The first two signed requests reach the catalog. The third returns HTTP 429. The demo also checks shadow mode, key rotation, directory failure and Redis failure. Temporary keys, processes and state are cleaned up on normal exit.

With Docker Compose, run `docker compose run --rm demo` and then `docker compose down`.

## Measurements

With two replicas at **300 offered requests per second**, caching cut key directory fetches from **1,800 to 6** across three rounds. Median round-level p99 was **5.98 ms** for the cached gateway and **5.51 ms** for the matched proxy baseline. See the [raw measurements and method](experiments/README.md) for all three load levels and the rotation run.

```sh
make test
make bench
```

## Request flow

```mermaid
flowchart LR
    Client[Client] --> Gateway[Gateway instance]
    Registry[Bot registry] --> Gateway
    Gateway -->|Fetch configured public keys| Directory[HTTPS key directory]
    Gateway -->|Count requests by identity| Redis[(Shared Redis)]
    Gateway -->|Forward allowed request| Origin[Catalog origin]
```

The signature check establishes which registered identity signed the request. Redis then applies that identity's quota across all gateway instances. See the [study findings](research/findings.md) for the observations that informed this design.

## Gateway policy

`bin/gateway -config demo/gateway.example.json` starts the standalone proxy after building it and configuring a reachable upstream, Redis and trusted directory. Registry entries specify the agent identity, HTTPS key source and quota. Anonymous traffic shares its own bucket. The origin receives a gateway-written `X-Verified-Bot` header for a verified request. Deploy the origin behind the gateway if you rely on that header.

The lab accepts a narrow Ed25519 signature profile for bodyless GET requests. It signs the method, request target, authority and the selected agent dictionary member. The fixed label is `sig1`. Signatures expire within 60 seconds and can be reused inside their validity window. The demo uses opaque local key identifiers and a configured directory URL. See [the signature profile](gateway/auth.go) and [RFC 9421](https://www.rfc-editor.org/rfc/rfc9421.html).

Each process caches a registered directory for a configured interval. Publish the next key before switching signers. After expiry, lookup failure drops the request to the anonymous quota. Redis failures return HTTP 503. Shadow mode forwards over-quota requests and marks them with `X-Bot-Decision: would-limit`.
