import csv
from pathlib import Path

root = Path(__file__).resolve().parent
with (root / 'results.csv').open() as stream:
    rows = csv.DictReader(stream)
    print('| Measurement | Population | Observations | Outcome |')
    print('|---|---|---:|---|')
    for row in rows:
        print('| {measurement} | {population} | {observed}/{eligible} | {outcome} |'.format(**row))
