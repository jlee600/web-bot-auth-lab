# Study findings

Counts refer to pinned versions and measured cases. Several rows share the same population.

| Measurement | Population | Observations | Outcome |
|---|---|---:|---|
| Dictionary positive control | all implementations | 8/10 | accepted |
| Legacy positive control | all implementations | 8/10 | accepted |
| Both positive controls | all implementations | 6/10 | accepted both |
| Multiple signatures | all implementations | 1/10 | rejected requests with multiple signatures |
| Multiple signatures | all implementations | 3/10 | based the decision on the first signature |
| Multiple signatures | all implementations | 4/10 | required at least one valid trusted signature |
| Multiple signatures | all implementations | 2/10 | required all signatures to verify |
| Repeated signed request | all implementations | 3/10 | rejected the second request |
| HTTPS discovery | all implementations | 7/10 | exercised |
| Identity attribution | discovery implementations | 1/7 | reported another identity in one measured case |
| Key removal and caching | discovery implementations | 6/7 | accepted the removed key until cache expiry |
| Directory fault controls | negative control requests | 1974/1974 | rejected |

See the [study guide](README.md) for methodology, full coverage counts, and repeat runs.
