# Run the gateway locally

## Prometheus, Grafana, and traces

```sh
docker build -t web-bot-auth-gateway:local .
docker compose -f compose.yaml -f deploy/observability/compose.yaml up -d --no-build
docker compose -f compose.yaml -f deploy/observability/compose.yaml exec -T gateway \
  lab -mode traffic -upstream http://127.0.0.1:8080 -rates 150 -duration 20
```

Open [Grafana](http://localhost:3000/d/bot-gateway), [Prometheus](http://localhost:9092/targets), and [Jaeger](http://localhost:16686). Jaeger uses the service name `web-bot-auth-gateway`. The Compose demo uses anonymous traffic and a 100 requests/sec configured rate, shared between both replicas. The directory panel starts collecting data when the gateway has a bot registration and processes signed traffic. The native reliability and replay runs exercise that path.

The admin listener exposes `/metrics`, `/livez`, and `/readyz`. Only the catalog endpoints are published on ports 8180 and 8181. Prometheus scrapes both admin listeners on the internal network. Spans describe fixed stages and HTTP status without collecting signature headers, URLs, or bot identities. The local demo samples every request. Use a lower sample rate when sizing an actual deployment. [Grafana provisioning](https://grafana.com/docs/grafana/latest/administration/provisioning/) · [OpenTelemetry Go exporters](https://opentelemetry.io/docs/languages/go/exporters/)

```sh
docker compose -f compose.yaml -f deploy/observability/compose.yaml down
```

Run `python3 deploy/check-observability.py` to exercise the running stack. The [recorded check](../experiments/observability-check.json) found both Prometheus scrape targets, all four dashboard panels, and Jaeger traces with quota and upstream spans.

## Kubernetes and autoscaling

The Helm chart deploys the gateway, an in-cluster Redis instance, and a catalog fixture. The gateway's CPU request and HPA utilization target are configurable under `resources` and `autoscaling`. The Redis instance is ephemeral. Use it for the local experiment and supply durable infrastructure before relying on Redis state across Redis outages.

```sh
kind create cluster --name bot-gateway --image kindest/node:v1.33.1
docker build -t web-bot-auth-gateway:local .
kind load docker-image web-bot-auth-gateway:local --name bot-gateway
kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/download/v0.8.0/components.yaml
kubectl -n kube-system patch deployment metrics-server --type=json \
  -p='[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--kubelet-insecure-tls"}]'
kubectl -n kube-system rollout status deployment/metrics-server
helm upgrade --install gateway deploy/helm/gateway -n web-bot-auth --create-namespace --wait
kubectl -n web-bot-auth get hpa
```

If Docker's containerd image store reports a missing digest when kind imports the image, rebuild with `docker build --provenance=false --sbom=false -t web-bot-auth-gateway:local .` and try loading it again. This produces a single-platform image on the build host. [kind image import notes](https://kind.sigs.k8s.io/docs/user/known-issues/)

The kubelet TLS option above applies only to the disposable kind cluster. Use a properly trusted kubelet certificate chain in other environments. The HPA needs resource metrics from metrics-server and the chart's CPU requests. [kind quick start](https://kind.sigs.k8s.io/docs/user/quick-start/) · [Kubernetes HPA](https://kubernetes.io/docs/concepts/workloads/autoscaling/horizontal-pod-autoscale/)

Once two gateway pods are ready and the HPA reports CPU utilization, run `deploy/measure-scale.sh scale-results`. It generates anonymous requests from inside the cluster against the gateway Service and records replica counts, CPU utilization, and request outcomes. In-cluster traffic reaches the Service instead of going through a port-forward to a single pod. Run `deploy/measure-fixed.sh fixed-replicas.csv` to compare one, two, and four replicas at a common offered rate. The script restores autoscaling when it exits. Architecture, VM resources, and offered load affect these measurements.

### Local scaling result

In the [recorded HPA run](../experiments/kind-hpa.csv), the gateway started with two ready replicas and reached six at the first sample 26 seconds into the run. The in-cluster driver offered 3,200 requests/sec for 90 seconds and completed 287,999 of 288,000 requests inside the offered window. It recorded p99 of 3.328 ms and no dropped or unexpected requests. The other successful response completed after the window. [Traffic summary](../experiments/kind-hpa-traffic.csv)

A [separate stress run](../experiments/kind-fixed-replicas.csv) offered 8,000 requests/sec for 18 seconds at each fixed replica count. The Docker VM exposed eight CPUs and about 7.7 GiB of memory. The driver, origin, Redis, and gateway shared the VM.

| Gateway replicas | Successful responses in window | Successful responses/sec in window | Driver drops |
|---:|---:|---:|---:|
| 1 | 36,813 | 2,045 | 105,689 |
| 2 | 40,100 | 2,228 | 102,352 |
| 4 | 81,846 | 4,547 | 60,037 |

Four replicas delivered about 2.22 times the in-window throughput of one replica in this overload run. All three configurations dropped scheduled sends, and successful-response p99 exceeded two seconds in all three. The shared driver and dependencies limit what this comparison can say about replica efficiency. It is an overload observation, with the complete request counts and timings in the CSV.

```sh
kubectl -n web-bot-auth port-forward service/gateway 8180:8080
```

Visit [the fixture catalog](http://localhost:8180/catalog). To dispose of the local setup, run `kind delete cluster --name bot-gateway`.
