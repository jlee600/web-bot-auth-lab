# From the study to the gateway

The main result was a distinction between cryptographic validity and the decisions around it. A service still needs to choose which identity to record, which key source to consult, when to refresh it, and what to do when its dependencies fail. The gateway is one concrete implementation of those choices.

| Study observation | Gateway decision | How to check it here |
|---|---|---|
| A correctly signed request could be attributed to another identity. | Grant the registered bot quota only after a signature verifies for that identity under its configured key source. | The demo catalog reports the gateway's verified identity. Requests without an eligible signature use the anonymous quota. |
| Fetching a directory introduces a separate trust boundary. | Fetch registered HTTPS directories with explicit time and response size limits. | The local demo serves an ephemeral directory with its own certificate. |
| A removed key can remain usable during the cache window. | Set the cache interval and publish replacement keys before switching signers. A failed refresh falls back to anonymous policy. | The demo checks both overlap and removal. The load experiment measures a scheduled signer switch. |
| Operators need predictable enforcement across instances. | Count per-identity usage in shared Redis. Shadow mode reports over-quota decisions, while enforcement mode returns a rejection. | Two gateway processes share one two-request quota. The demo also checks behavior during a Redis outage. |

The gateway supports a deliberately narrow request profile. The study's format and policy diversity is a reason to document that choice and test it explicitly. See the [gateway policy](../README.md#gateway-policy) and [matched-replica measurements](../experiments/README.md).
