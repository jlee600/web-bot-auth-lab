"""Print median per-round p99 and directory traffic for each mode."""
import csv
import statistics
import sys
from collections import defaultdict
from pathlib import Path

source = Path(sys.argv[1]) if len(sys.argv) == 2 else Path(__file__).with_name("local.csv")
groups = defaultdict(list)
with source.open() as stream:
    for row in csv.DictReader(stream):
        groups[row["mode"], int(row["offered_rps"])].append(row)

print("| Mode | Offered RPS | Requests | Median p99 (ms) | Key fetches | Unexpected |")
print("|---|---:|---:|---:|---:|---:|")
for (mode, rate), rows in groups.items():
    total = sum(int(row["requests"]) for row in rows)
    latency = statistics.median(float(row["p99_ms"]) for row in rows)
    fetches = sum(int(row["key_fetches"]) for row in rows)
    errors = sum(int(row["unexpected"]) for row in rows)
    print(f"| {mode} | {rate} | {total} | {latency:.3f} | {fetches} | {errors} |")
