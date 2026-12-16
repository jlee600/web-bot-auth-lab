"""Plot median and range of per-round results from a load sweep."""

import argparse
import csv
import statistics
from collections import defaultdict

import matplotlib.pyplot as plt

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("source")
parser.add_argument("output")
parser.add_argument("--slo-ms", type=float, default=20)
args = parser.parse_args()

modes = {
    "direct": ("Direct to origin", "#767676"),
    "proxy": ("Plain proxy", "#12737a"),
    "cached": ("Gateway with cached keys", "#143b68"),
    "uncached": ("Gateway without caching", "#a35c00"),
}
groups = defaultdict(lambda: defaultdict(list))
with open(args.source) as stream:
    for row in csv.DictReader(stream):
        if row["mode"] not in modes:
            continue
        groups[row["mode"]][int(row["offered_rps"])].append(row)
if not groups:
    parser.error("no load-sweep rows found")

fig, (latency, completed) = plt.subplots(2, 1, figsize=(8.2, 6), sharex=True, layout="constrained")
completion_values = []
for mode, (label, color) in modes.items():
    if mode not in groups:
        continue
    rates = sorted(groups[mode])
    with_latency = {
        rate: [float(row["p99_ms"]) for row in groups[mode][rate] if row["p99_ms"]]
        for rate in rates
    }
    latency_rates = [rate for rate in rates if with_latency[rate]]
    if latency_rates:
        samples = [with_latency[rate] for rate in latency_rates]
        latency.plot(latency_rates, [statistics.median(values) for values in samples],
                     color=color, label=label, marker="o", markersize=4)
        latency.fill_between(latency_rates, list(map(min, samples)), list(map(max, samples)), color=color, alpha=0.12)

    shares = [
        [100 * int(row["completed_in_window"]) / int(row["requests"]) for row in groups[mode][rate]]
        for rate in rates
    ]
    completion_values.extend(value for sample in shares for value in sample)
    completed.plot(rates, [statistics.median(values) for values in shares], color=color, marker="o", markersize=4)
    completed.fill_between(rates, list(map(min, shares)), list(map(max, shares)), color=color, alpha=0.12)

latency.axhline(args.slo_ms, color="#454545", ls="--", lw=1, label=f"{args.slo_ms:g} ms target")
latency.set_yscale("log")
latency.set_ylabel("Response p99 (ms, log scale)")
latency.set_title("Signed GET workload on one host", loc="left", fontweight="bold")
latency.legend(frameon=False, ncols=2, loc="upper left")
completed.axhline(99, color="#454545", ls="--", lw=1)
completed.set_ylabel("Successful in window (%)")
completed.set_xlabel("Offered requests per second")
completed.set_ylim(max(0, min(98, min(completion_values) - 2)), 101)
for axis in (latency, completed):
    axis.grid(axis="y", color="#dcdcdc")
    axis.spines[["top", "right"]].set_visible(False)
    axis.set_axisbelow(True)
fig.savefig(args.output, dpi=180)
