#!/bin/sh
set -eu

output=${1:?usage: deploy/measure-scale.sh OUTPUT_DIR [OFFERED_RPS] [DURATION_SECONDS]}
rate=${2:-3200}
duration=${3:-90}
namespace=${NAMESPACE:-web-bot-auth}
image=${GATEWAY_IMAGE:-web-bot-auth-gateway:local}

case "$(kubectl config current-context)" in
  kind-*) ;;
  *) echo "Select the kind context that hosts the local gateway chart." >&2; exit 1 ;;
esac
if [ -e "$output/hpa.csv" ] || [ -e "$output/traffic.csv" ]; then
  echo "Choose an output folder without existing results." >&2
  exit 1
fi
mkdir -p "$output"

pod=scale-load-$$
kubectl -n "$namespace" run "$pod" --restart=Never --image="$image" --image-pull-policy=IfNotPresent   --command -- lab -mode traffic -upstream http://gateway:8080 -rates "$rate" -duration "$duration"
trap 'kubectl -n "$namespace" delete pod "$pod" --ignore-not-found --wait=false >/dev/null' EXIT
printf 'elapsed_seconds,current,desired,ready,cpu_utilization\n' > "$output/hpa.csv"

start=$(date +%s)
while :; do
  data=$(kubectl -n "$namespace" get hpa gateway -o jsonpath='{.status.currentReplicas},{.status.desiredReplicas}')
  ready=$(kubectl -n "$namespace" get deploy gateway -o jsonpath='{.status.readyReplicas}')
  cpu=$(kubectl -n "$namespace" get hpa gateway -o jsonpath='{.status.currentMetrics[0].resource.current.averageUtilization}')
  elapsed=$(($(date +%s) - start))
  printf '%s,%s,%s,%s\n' "$elapsed" "$data" "$ready" "$cpu" >> "$output/hpa.csv"
  phase=$(kubectl -n "$namespace" get pod "$pod" -o jsonpath='{.status.phase}')
  case "$phase" in
    Succeeded) break ;;
    Failed) kubectl -n "$namespace" logs "$pod" >&2; exit 1 ;;
  esac
  if [ "$elapsed" -ge $((duration + 120)) ]; then
    kubectl -n "$namespace" describe pod "$pod" >&2
    exit 1
  fi
  sleep 5
done
kubectl -n "$namespace" logs "$pod" > "$output/traffic.csv"
