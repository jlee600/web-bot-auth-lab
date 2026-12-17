#!/bin/sh
set -eu

output=${1:?usage: deploy/measure-fixed.sh OUTPUT_CSV [OFFERED_RPS] [DURATION_SECONDS]}
rate=${2:-8000}
duration=${3:-18}
namespace=${NAMESPACE:-web-bot-auth}
image=${GATEWAY_IMAGE:-web-bot-auth-gateway:local}
chart=$(CDPATH= cd -- "$(dirname -- "$0")/helm/gateway" && pwd)
pod=fixed-load-$$

case "$(kubectl config current-context)" in
  kind-*) ;;
  *) echo "Select the kind context that hosts the local gateway chart." >&2; exit 1 ;;
esac
if [ -e "$output" ]; then
  echo "Choose a new output CSV." >&2
  exit 1
fi

restore() {
  kubectl -n "$namespace" delete pod "$pod" --ignore-not-found --wait=true >/dev/null 2>&1 || true
  helm upgrade gateway "$chart" -n "$namespace" --reuse-values --set autoscaling.enabled=true     --set replicaCount=2 --wait --timeout 90s >&2
}
trap restore EXIT
printf 'replicas,offered_rps,duration_seconds,requests,completed_in_window,dropped,unexpected,p99_ms\n' > "$output"
for replicas in 1 2 4; do
  helm upgrade gateway "$chart" -n "$namespace" --reuse-values --set autoscaling.enabled=false     --set replicaCount="$replicas" --wait --timeout 90s >&2
  kubectl -n "$namespace" rollout status deploy/gateway --timeout=90s >&2
  kubectl -n "$namespace" run "$pod" --restart=Never --image="$image" --image-pull-policy=IfNotPresent     --command -- lab -mode traffic -upstream http://gateway:8080 -rates "$rate" -duration "$duration" >&2
  kubectl -n "$namespace" wait --for=jsonpath='{.status.phase}'=Succeeded "pod/$pod" --timeout="$((duration + 120))s" >&2
  result=$(kubectl -n "$namespace" logs "$pod" | tail -n 1)
  printf '%s,%s\n' "$replicas" "$result" >> "$output"
  kubectl -n "$namespace" delete pod "$pod" --wait=true >&2
done
