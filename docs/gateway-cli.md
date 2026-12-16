# Gateway CLI and configuration

Build the binaries with `make build`. The gateway reads `gateway.json` from the working directory by default. Set `-config PATH` to use another file.

| Command | Behavior |
|---|---|
| `bin/gateway help` | Lists the available commands. |
| `bin/gateway validate -config PATH` | Parses the file and checks local configuration. Invalid configuration produces a diagnostic and a nonzero exit code. |
| `bin/gateway serve -config PATH` | Loads the same configuration, listens for GET requests, and forwards traffic according to the quota policy. |

Validation checks names, required values, URL schemes, quotas, duplicate registrations, and the optional CA file. It does not contact Redis, the origin, or the directory. Use `make demo` to exercise those dependencies together locally.

## Configuration

Start with [the example](../demo/gateway.example.json). Field names are shown as they appear in JSON.

| Field | Meaning |
|---|---|
| `Listen` | Listener address and port, such as `127.0.0.1:8080`. |
| `Upstream` | HTTP or HTTPS origin to which the gateway forwards allowed requests. |
| `Redis` | Redis address in host and port form. |
| `Namespace` | Prefix for quota counters. All replicas serving the same policy need the same Redis and namespace. |
| `WindowSeconds` | Duration of a quota window, beginning when the identity's first request is counted. |
| `Anonymous` | Maximum number of anonymous requests per window, shared by anonymous traffic in the namespace. |
| `CacheSeconds` | How long each replica caches a successful directory fetch. Set it to zero to fetch on every lookup. Failed fetches are held for one second. |
| `Shadow` | When true, allow over-quota requests and report them in logs and the response marker. Shadow and enforcement counters use separate namespaces. |
| `CA` | Optional path to a PEM CA bundle for directory TLS. Relative paths are resolved from the working directory. Omit the field to use the system trust store. |
| `Bots[].Agent` | Registered HTTPS identity matched against the signed agent field. |
| `Bots[].Directory` | Operator-configured HTTPS URL that supplies the bot's public keys. |
| `Bots[].Limit` | Maximum requests that identity can send in one window across the replicas. |

The directory URL comes from the registration, so an incoming request cannot supply a new key source. The example uses a reserved hostname. Replace it with your directory before sending signed traffic through a standalone instance.

## Response behavior

| Condition | Gateway action |
|---|---|
| A registered signature verifies and its quota allows it | Forward the request and attach the gateway's `X-Verified-Bot` header to the origin request. |
| The request has no eligible signature, or key verification fails | Use the anonymous quota. |
| The selected quota is exhausted | Return HTTP 429 in enforcement mode. In shadow mode, forward the request and return the `X-Bot-Decision: would-limit` marker. |
| Redis is unavailable | Return HTTP 503. |
| The request uses an unsupported method or has a body | Return HTTP 405. |

Keep the origin behind the gateway when it relies on `X-Verified-Bot`. The gateway owns that header on forwarded requests.

### Profile CPU usage

Start the gateway with `bin/gateway serve -config demo/gateway.example.json -cpu-profile gateway.pprof`. Stop it with SIGINT or SIGTERM to flush the profile, then inspect it with `go tool pprof -top gateway.pprof`.
