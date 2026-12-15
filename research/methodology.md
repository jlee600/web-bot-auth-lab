# Study design

The study asks three questions. Do implementations accept the same correctly signed request? Do they assign it to the same bot? What changes when the key comes from a live HTTPS directory instead of a configured key set?

The source survey reviewed about 34 repositories associated with Web Bot Auth. It selected ten verifiers across TypeScript, Rust, Go, Python, PHP, and Elixir. Eight provided their own verification implementation. Two added a profile layer over a third-party HTTP Message Signatures library. Wrappers around the same already selected verifier were excluded. The [manifest](verifiers.csv) links each upstream source and records its tested revision. Each had a small adapter that invoked its verification path and normalized the output. The signer was built independently of the verifiers. The harness kept the decision, reported identity, and observable directory activity as separate fields. A transport or adapter failure was an experiment error.

```mermaid
flowchart LR
    Signer[Independent signer and runner] --> Adapter[Adapter per verifier]
    Adapter --> Verifier[Pinned verifier]
    Verifier -->|Discovery mode| Directory[Controlled HTTPS directory]
    Verifier -->|Decision and reported identity| Snapshot[Result snapshot]
    Directory -->|Observed directory activity| Snapshot
    Snapshot --> Comparison[Comparison across verifiers and repeat runs]
```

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

## Related work

The original report drew on conformance testing for Web Bot Auth and differential studies of other security protocols. Existing Web Bot Auth work includes [the IETF test-vector discussion](https://github.com/webbotauth/draft-ietf-webbotauth-httpsig-protocol/issues/11) and [wbactl](https://github.com/dtduc-git/wbactl). [Frankencerts](https://doi.org/10.1109/SP.2014.15) and [Token Time Bomb](https://www.ndss-symposium.org/wp-content/uploads/2026-f697-paper.pdf) illustrate the broader approach of feeding comparable inputs to independent implementations. This study applied that approach to both signature checking and key discovery, then revisited selected results across machines and versions.
