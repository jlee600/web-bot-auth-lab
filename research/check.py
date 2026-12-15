"""Check the published tables for inconsistent counts."""
import csv
from pathlib import Path

ROOT = Path(__file__).resolve().parent


def rows(name):
    with (ROOT / name).open(newline="") as stream:
        return list(csv.DictReader(stream))


def require(condition, problem):
    if not condition:
        raise SystemExit(problem)


verifiers = rows("verifiers.csv")
names = {row["verifier"] for row in verifiers}
discovery = sum(row["https_discovery"] == "true" for row in verifiers)
require(len(verifiers) == len(names) == 10 and discovery == 7, "Unexpected verifier inventory")

coverage = {(row["suite"], row["metric"]): int(row["count"]) for row in rows("coverage.csv")}
require(len({suite for suite, _ in coverage}) == 8, "Expected eight measurement suites")
controls = sum(coverage["Directory faults", metric] for metric in (
    "Corrupted-signature controls per verifier", "Unpublished-key controls per verifier"
))
total = coverage["Directory faults", "Negative controls across seven verifiers"]
require(total == controls * discovery, "Directory control count disagrees with coverage")

results = rows("results.csv")
require(all(0 <= int(row["observed"]) <= int(row["eligible"]) for row in results),
        "Observation count exceeds its denominator")
faults, = (row for row in results if row["measurement"] == "Directory fault controls")
require(int(faults["eligible"]) == int(faults["observed"]) == total,
        "Directory control table disagrees with coverage")
signature_policies = [row for row in results if row["measurement"] == "Multiple signatures"]
require(len(signature_policies) == 4 and sum(int(row["observed"]) for row in signature_policies) == len(verifiers),
        "Multiple-signature policies do not account for all verifiers")

checks = rows("rechecks.csv")
require(all(0 <= int(row["different"]) <= int(row["compared"]) for row in checks),
        "Difference count exceeds its denominator")
for run, expected in {"Later cf-npm local build": (365, 6), "Cloudflare public demo": (106, 3)}.items():
    series = [row for row in checks if row["run"] == run]
    counts = tuple(sum(int(row[key]) for row in series) for key in ("compared", "different"))
    require(counts == expected, f"Inconsistent totals for {run}")

print("Study tables are consistent.")
