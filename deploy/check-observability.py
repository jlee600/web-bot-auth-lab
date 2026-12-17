"""Check the local Compose dashboard, Prometheus scrapes, and Jaeger spans."""

import concurrent.futures
import json
import time
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode
from urllib.request import urlopen


def fetch(port, path):
    with urlopen(f"http://127.0.0.1:{port}{path}", timeout=3) as stream:
        return stream.read()


def document(port, path):
    return json.loads(fetch(port, path))


def wait_for(description, read, valid):
    deadline = time.monotonic() + 45
    while time.monotonic() < deadline:
        try:
            result = read()
        except (URLError, TimeoutError):
            result = None
        if result is not None and valid(result):
            return result
        time.sleep(1)
    raise RuntimeError(f"Timed out waiting for {description}")


def query(expression):
    payload = document(9092, "/api/v1/query?" + urlencode({"query": expression}))
    return payload["data"]["result"]


def charge_quota(index):
    try:
        body = fetch(8180 + index % 2, "/catalog")
        if body != b"anonymous":
            raise RuntimeError(f"Unexpected catalog response {body!r}")
        return 200
    except HTTPError as error:
        if error.code != 429:
            raise
        return error.code


for port in (8180, 8181):
    wait_for(f"gateway on {port}", lambda: fetch(port, "/catalog"), lambda body: body == b"anonymous")

with concurrent.futures.ThreadPoolExecutor(max_workers=40) as pool:
    statuses = list(pool.map(charge_quota, range(350)))
if 200 not in statuses or 429 not in statuses:
    raise RuntimeError("Expected allowed and quota-limited requests from the shared allowance")

targets = wait_for(
    "both Prometheus scrape targets",
    lambda: query('up{job="gateway"}'),
    lambda rows: len(rows) == 2 and all(row["value"][1] == "1" for row in rows),
)
for expression, label in [
    ('gateway_http_requests_total{status="200"}', "successful responses"),
    ('gateway_decisions_total{decision="rate_limited"}', "rate-limited decisions"),
    ("gateway_http_request_duration_seconds_count", "latency histogram"),
]:
    wait_for(label, lambda: query(expression), lambda rows: bool(rows))

dashboard = wait_for(
    "provisioned Grafana dashboard",
    lambda: document(3000, "/api/dashboards/uid/bot-gateway"),
    lambda response: len(response.get("dashboard", {}).get("panels", [])) == 4,
)
wait_for("quota refill", lambda: charge_quota(0), lambda status: status == 200)
path = "/api/traces?" + urlencode({"service": "web-bot-auth-gateway", "limit": 30})
traces = wait_for(
    "Jaeger trace with a forwarded request",
    lambda: document(16686, path),
    lambda response: any(
        {"gateway.request", "quota.check", "origin.forward"} <= {span["operationName"] for span in entry["spans"]}
        for entry in response.get("data", [])
    ),
)
print(json.dumps({
    "prometheus_targets": len(targets),
    "grafana_panels": len(dashboard["dashboard"]["panels"]),
    "jaeger_traces_checked": len(traces["data"]),
    "allowed_requests": statuses.count(200),
    "rate_limited_requests": statuses.count(429),
}, sort_keys=True))
