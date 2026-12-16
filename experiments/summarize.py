"""Summarize benchmark rows. Historical CSVs can still be read."""

import argparse
import csv
import statistics
from collections import defaultdict
from pathlib import Path

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("source", nargs="?", type=Path, default=Path(__file__).with_name("local.csv"))
parser.add_argument("--require-clean", action="store_true", help="fail on dropped or unexpected requests")
parser.add_argument("--slo-ms", type=float, help="report the highest tested rate meeting this p99 in every round")
args = parser.parse_args()

groups = defaultdict(list)
with args.source.open() as stream:
    for row in csv.DictReader(stream):
        groups[row["mode"], int(row["offered_rps"])].append(row)
if not groups:
    parser.error("benchmark CSV contains no results")


def median(rows, column, decimals=3):
    values = [float(row[column]) for row in rows if row.get(column)]
    return f"{statistics.median(values):.{decimals}f}" if values else "—"


def total(rows, column):
    return sum(int(row.get(column) or 0) for row in rows)


print("| Mode | Offered RPS | Median achieved RPS | Requests | Median p50 (ms) | Median p95 (ms) | Median p99 (ms) | Median dispatch p99 (ms) | Key fetches | Dropped | Unexpected | Median proxy CPU (s) | Median peak RSS (KiB) |")
print("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
clean = True
passing = defaultdict(list)
for (mode, rate), rows in groups.items():
    requests = total(rows, "requests")
    fetches = total(rows, "key_fetches")
    dropped = total(rows, "dropped")
    errors = total(rows, "unexpected")
    clean &= not (dropped or errors)
    values = [
        mode, rate, median(rows, "achieved_rps", 1), requests, median(rows, "p50_ms"),
        median(rows, "p95_ms"), median(rows, "p99_ms"), median(rows, "dispatch_p99_ms"),
        fetches, dropped, errors, median(rows, "proxy_cpu_seconds"), median(rows, "proxy_peak_rss_kib", 0),
    ]
    print("| " + " | ".join(map(str, values)) + " |")
    if args.slo_ms is not None and mode != "rotation":
        passing[mode]
        if not (dropped or errors) and all(
            row.get("duration_seconds")
            and row["p99_ms"]
            and float(row["p99_ms"]) <= args.slo_ms
            and int(row["completed_in_window"]) >= 0.99 * int(row["requests"])
            for row in rows
        ):
            passing[mode].append(rate)

if args.slo_ms is not None:
    print(f"\nHighest tested rate with p99 ≤ {args.slo_ms:g} ms, at least 99% on-time completions, "
          "and zero dropped or unexpected requests in every round")
    for mode, rates in passing.items():
        print(f"- {mode}: {str(max(rates)) + ' req/s' if rates else 'none'}")

if args.require_clean and not clean:
    raise SystemExit("benchmark reported dropped or unexpected requests")
