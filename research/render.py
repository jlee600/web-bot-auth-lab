import csv
from pathlib import Path

root = Path(__file__).resolve().parent

print("# Study findings")
print()
print("Counts refer to pinned versions and measured cases. Several rows share the same population.")
print()
print("| Measurement | Population | Observations | Outcome |")
print("|---|---|---:|---|")
with (root / "results.csv").open() as stream:
    for row in csv.DictReader(stream):
        print("| {measurement} | {population} | {observed}/{eligible} | {outcome} |".format(**row))
print()
print("See the [study guide](README.md) for methodology, full coverage counts, and repeat runs.")
