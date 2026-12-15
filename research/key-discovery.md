# HTTPS discovery and key lifetime

Seven adapters participated in request-driven HTTPS discovery. The study recorded the decision, the identity reported, and which directory was consulted. Fetching a directory, verifying a signature, and attributing the request are separate events. No directory controlled by a different signing key was able to claim the trusted bot in the tested cases. One verifier reported the wrong identity for a correctly signed request.

## Directory trust and network stages

Six of seven accepted a correctly signed request when the named directory published the public key without a separate proof of possession by that directory. One required that additional proof. This comparison concerns what evidence the verifier requires from the directory. In each accepted case, the request still had a valid signature under the corresponding key.

The outbound measurements covered 87 inputs across 13 adapter and form combinations, under two certificate conditions. That produced **2,262 network-stage observations**. All **65 controls** passed. The runner distinguished reaching name resolution, opening a connection, and delivering an HTTP request. Certificate conditions matter when interpreting the last step. These observations came from a controlled network setup with local listeners. They do not measure reachability in a production network.

## Removal and cache expiry

The key-lifecycle suite recorded **1,015 case requests** and **1,764 timeline requests**. Six of seven adapters continued to accept a removed key until the cached copy expired. In one case, an adapter continued to accept a request under a removed key after a successful fetch omitted it. Even a healthy signature system therefore needs a clear cache policy if an operator relies on removal to stop accepting a key.

The removal timeline stopped after 620 seconds. Source-level defaults beyond the end of that timeline were kept separate from observed expiry. The directory failure timeline ended after about 320 seconds. Responses using a previously trusted cache entry were tracked separately from acceptance without a usable trusted key.

## Fault controls

| Control | Per verifier | Across seven | Rejected |
|---|---:|---:|---:|
| Corrupted signature | 145 | 1,015 | 1,015 |
| Signature by an unpublished key | 137 | 959 | 959 |
| **Total** | **282** | **1,974** | **1,974** |

The **137 fault scenarios** led to **8,715 requests** across the suite, including controls and repeated steps in stateful cases. All 1,974 negative controls were rejected. This supports the claim that the tested faults did not produce an observed unverified acceptance. The test also measured differences in cache behavior, response handling, and fetch cost. Those outcomes have different consequences for operators and are not counted as successful signature bypasses.

The controls cover requests naming the directory while it is faulty in the selected states. Coverage across healthy origins during another origin's outage, and coverage after recovery, are limited. See [how the study was run](methodology.md) and [how the results held up](reproducibility.md).
