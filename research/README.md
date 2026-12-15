# Web Bot Auth verifier study

**Ten pinned verifiers, eight experimental suites, and two ways to obtain keys.** The CS 6262 study started with a simple question: would verifiers agree on the identity of the same correctly signed request? The answer depends on which wire format they accept, how they associate a signature with a bot, and what they do when they have to fetch or refresh a public key.

## What we found

- **Neither valid wire format worked across all ten.** Eight passed the dictionary baseline, eight passed the legacy baseline, and six passed both. The request corpus also exposed four different policies for handling multiple signatures.
- **Signature validity and identity attribution came apart.** One of the seven discovery verifiers credited a correctly signed request to another identity in a measured case. None accepted a differently controlled signing key as the trusted test bot.
- **Failures around the directory still matter.** All 1,974 negative controls were rejected during directory faults. The measurements also show different behavior at cache expiry, after a failed fetch, and when a directory removes a key.

## Read the study

| Page | What it covers |
|---|---|
| [Methodology](methodology.md) | Adapter selection, two key modes, control requests, all eight suites, and how a disagreement was classified |
| [Request verification](request-verification.md) | Valid-request format matrix, multiple signatures, time, nonce, and algorithm policy |
| [Key discovery and lifecycle](key-discovery.md) | HTTPS identity attribution, egress stages, cache and removal timelines, and the 137 fault scenarios |
| [Repeat runs and limitations](reproducibility.md) | Windows and macOS re-runs, later Cloudflare npm build, the demonstration endpoint, and coverage limits |
| [Gateway design notes](design-notes.md) | Which study observations informed the Go gateway and how the demo checks those decisions |

## Data and provenance

| File | Contents |
|---|---|
| [Verifier revisions](verifiers.csv) | The ten implementations, upstream revision pins, and discovery eligibility |
| [Coverage](coverage.csv) | Case, request, and comparison counts with explicit units |
| [Headline outcomes](results.csv) | Public aggregates used in the [generated findings table](findings.md) |
| [Repeat comparisons](rechecks.csv) | Agreement and disagreement counts by platform and follow-up run |
| [Valid request formats](formats.md) | The ten verifiers' positive controls for the two baseline formats |

The repository author's work on the original study included the differential runner's preflight checks and replay-state isolation, the local HTTPS directory, and HTTPS discovery integration for two adapters. The published counts describe the team's full campaign. The [local key directory script](key_directory.py) illustrates the test fixture used for discovery.

The conformance review used [RFC 9421](https://www.rfc-editor.org/rfc/rfc9421.html) and [Web Bot Auth draft revision -01](https://datatracker.ietf.org/doc/html/draft-ietf-webbotauth-httpsig-protocol-01).
