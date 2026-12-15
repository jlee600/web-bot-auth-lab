# Repeat runs and limits

The baseline is the CS 6262 team's study summarized at internal repository revision `16db4c1`. The [version manifest](verifiers.csv) records each adapter's upstream pin. The [coverage inventory](coverage.csv) lists the units and sample counts. The [repeat-run CSV](rechecks.csv) records comparisons rather than treating every re-run request as a new case.

## Did the results repeat?

| Check | Scope | Observed differences |
|---|---|---|
| Clean Windows 11 re-run | Core cases in both forms, time, nonce, algorithms, and discovery | Zero in the listed per-suite comparisons |
| Second machine on macOS arm64 | The same first five suites, with different toolchain versions | Zero in the listed per-suite comparisons |
| Egress repeat | Network stage, verdict, and control results | Same on the second Windows run |
| Key-lifecycle repeat | Case results and cache timelines | Same on the second Windows run |
| Directory faults | One committed campaign, with some sequences repeated within that run | Independent campaign repeat remains open |

For the first clean re-run, the time suite matched **1,104/1,104** case-level decisions and the algorithm suite matched **944/944** verdicts or key-load outcomes. The macOS discovery comparison tracked 109 case verdicts, while the Windows record counted 714 comparisons across additional observed fields. Those denominators measure different things. Dynamic text such as timestamps in error strings was excluded where required for snapshot comparison.

## How well do the pins carry forward?

The Cloudflare npm adapter was built again at `bbef2a82fe`, 57 commits after the study's pin. It matched **359 of 365** comparable decisions. All six changes were in the algorithm suite and came from a single policy change in the later build. The measured core, time, and nonce decisions matched.

The study also compared **106** cases from one historical run against Cloudflare Research's public demonstration endpoint. The endpoint agreed with the pinned adapter in **103** cases. The three differences involved directory resolution, which the local adapter did not perform. This was a black-box comparison against a demo with an unpinned implementation. It carries no evidence about the production service or other vendors.

## Scope

- Persisted results cover the study's pinned versions and the draft revision used in the paper. The later build check covers one implementation.
- Tests used bodyless GET requests in a controlled environment. The static-key suite included request-target variations. The discovery experiments did not cross every wire form with every static suite.
- The client and verifiers shared one clock. The network experiments used local listeners and mostly sequential requests. Their timings cannot stand in for internet latency, distributed clock drift, or saturated throughput.
- The published dataset contains normalized aggregates and valid-request compatibility results. The full snapshots include individual cases and were retained with the internal study. This repository can regenerate its tables and check its published arithmetic. The original eight-suite campaign remains tied to the study harness.

## Check the published data

```sh
python3 research/check.py
python3 research/render.py | diff - research/findings.md
```

The [gateway experiments](../experiments/README.md) are a separate set of measurements. They compare the behavior and cost of one local gateway design. They do not add observations to the ten-verifier study.
