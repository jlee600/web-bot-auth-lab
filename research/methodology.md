# Study design

The study asks three questions. Do implementations accept the same correctly signed request? Do they assign it to the same bot? What changes when the key comes from a live HTTPS directory instead of a configured key set?

Ten open-source verifiers were built from pinned revisions across TypeScript, Rust, Go, Python, PHP, and Elixir. Each had a small adapter that invoked its verification path and normalized the output. The signer was built independently of the verifiers. The harness kept the decision, reported identity, and observable directory activity as separate fields. A transport or adapter failure was an experiment error.

## Keys and controls

All ten adapters ran with preconfigured keys. Seven also ran request-driven HTTPS discovery against four controlled directories. The other three received keys through their caller or adapter. Their static-key results provide no observation about request-driven fetching. Discovery used a local CA and test hostnames. The egress suite used separate configurations to check the libraries' own network guards, with adapter-specific caveats.

Before recording a case, the relevant adapter and wire format had to accept a known-valid request and reject the applicable corrupted-signature and untrusted-key controls. Eight implementations accepted the dictionary-form baseline, eight accepted the legacy baseline, and six accepted both. A failing format baseline excludes that adapter and format from the corresponding case comparisons. Independent cases reset replay state where the implementation maintains it.

## Measurement scope

| Suite | What the runner measured |
|---|---|
| Core corpus | Decisions across both header formats, including signature handling, identity coverage, and replay. The attribution steps that needed a live directory were deferred to discovery. |
| Time | 69 cases across 16 eligible adapter and format combinations. Nine observations per case produced 9,936 samples and 1,104 comparable decisions. |
| Nonce | Eight sequences measuring how verification decisions interact with replay state. Runs kept the observations in sequence. |
| Algorithms | Signature decisions across six configured trust sets, with key-load outcomes recorded separately. |
| Discovery | Decisions, reported identities, and directory activity from seven adapters using HTTPS key discovery. |
| Egress | The furthest network stage observed, including resolution, connection, and HTTP delivery. Earlier stages and accepted requests were counted separately. |
| Key lifecycle | Eighteen cases and two timelines covering changes to directory contents and cache behavior. |
| Directory faults | 137 fault scenarios. The suite distinguishes a previously trusted cached key from a request with no valid signature under a trusted key. |

The sweep covers **39 behaviors**. The [coverage data](coverage.csv) preserves the measurement units. A raw time sample, a nonce sequence, a key load, and an HTTP request are different observations.

## Interpreting differences

The original analysis read the code at the tested pin and compared the observed behavior with RFC 9421 and Web Bot Auth draft revision -01. It distinguished a clear requirement, a choice the text permits, and a gap in the text. Among the twelve disagreements classified in detail, four fell into each category. That count applies to the classified subset.

Start with the [request results](request-verification.md) or [directory results](key-discovery.md). See [repeat runs and caveats](reproducibility.md) for the boundaries of the measurements.
