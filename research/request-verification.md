# Request verification

Signature validity and identity attribution were tracked separately. The campaign found a case where a correctly signed request was credited to a different directory. That did not grant a signing key controlled by a different party the identity of the trusted test bot. Across the tested inputs, no verifier accepted such a key as the trusted bot.

## Format compatibility

| Result | Implementations |
|---|---:|
| Accepted both positive controls | 6 |
| Accepted the dictionary control only | 2 |
| Accepted the legacy control only | 2 |
| Accepted each control when the forms are counted separately | 8 of 10 |

The [per-verifier format table](formats.md) records valid-request controls. Some incompatibilities came from a failure to process one form, and others from how a verifier interpreted its signed fields. Changing the wire format alone could therefore change an otherwise valid request's outcome. These observations are about pinned versions and the two baselines.

## Multiple signatures

The same core suite exposed four ways to turn signature results into a request-level decision.

| Observed request policy | Implementations |
|---|---:|
| Refuse requests containing multiple signatures | 1 |
| Base the decision on the first signature | 3 |
| Accept if at least one signature checks out and is trusted | 4 |
| Require all signatures to check out | 2 |

The tests observed each adapter's final verdict. That output alone cannot establish which signatures were evaluated internally. The study treated independent signature validation and the operator's aggregate acceptance rule as separate questions.

## Time, nonce, and algorithms

- **Time.** The 1,104 comparable decisions cover 69 cases across 16 eligible adapter and format combinations. The tested future-clock tolerances ranged from 0 to 300 seconds. Even when two runs agreed on key and signature validity, time policy could change the verdict. The shared test clock makes this a measurement of comparison logic.
- **Replay.** Three of ten adapters refused the second copy of the same signed request in the measured profile. Seven accepted it. The separate nonce sequences assessed whether failed verification can change later decisions. These outcomes depend on the replay state and configuration used.
- **Algorithms.** Six implementations verified only Ed25519 in the tested configurations. Six trust sets yielded 884 signature verdicts and 60 key-load outcomes. The distinction matters because a key refused during loading never reaches the same verification step as a key the site elects to trust.

The directory path adds its own trust decisions. See [HTTPS discovery and key lifetime](key-discovery.md) for that experiment and [repeat runs](reproducibility.md) for the denominators behind the stability checks.
