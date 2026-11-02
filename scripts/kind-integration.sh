#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CLUSTER_NAME="crr-integration"
IMAGE="rotaseer:0.1.0"
PORT="18080"
PF_PID=""

for tool in docker kind kubectl helm curl jq; do
  command -v "$tool" >/dev/null 2>&1 || { echo "Missing required command: $tool" >&2; exit 1; }
done

cleanup() {
  if [[ -n "$PF_PID" ]]; then kill "$PF_PID" >/dev/null 2>&1 || true; fi
  kind delete cluster --name "$CLUSTER_NAME" >/dev/null 2>&1 || true
}
trap cleanup EXIT

kind create cluster --name "$CLUSTER_NAME" --config "$ROOT/deploy/demo/kind.yaml" --wait 120s
helm repo add external-secrets https://charts.external-secrets.io --force-update
helm repo update external-secrets
helm upgrade --install external-secrets external-secrets/external-secrets \
  --version 2.14.0 --namespace external-secrets --create-namespace \
  --set installCRDs=true --wait --timeout 5m
kubectl apply -f "$ROOT/deploy/demo/sample.yaml"
kubectl wait --for=condition=Ready externalsecret/demo-database-credentials \
  --namespace demo --timeout=180s
kubectl wait --for=condition=Ready externalsecret/demo-database-credentials \
  --namespace demo-other --timeout=180s

docker build --tag "$IMAGE" "$ROOT"
kind load docker-image "$IMAGE" --name "$CLUSTER_NAME"
helm upgrade --install crr "$ROOT/deploy/helm/credential-rotation-readiness" \
  --namespace crr-system --create-namespace \
  --set image.repository=rotaseer \
  --set image.tag=0.1.0 --set refreshInterval=10s \
  --set 'namespaces={demo,demo-other}' --wait --timeout=5m
kubectl rollout status deployment/crr-credential-rotation-readiness \
  --namespace crr-system --timeout=180s

kubectl port-forward --namespace crr-system \
  service/crr-credential-rotation-readiness "$PORT:80" >/tmp/crr-port-forward.log 2>&1 &
PF_PID="$!"
for _ in $(seq 1 60); do
  if curl --silent --fail "http://127.0.0.1:$PORT/api/v1/health" >/tmp/crr-health.json; then break; fi
  sleep 1
done
jq -e '.status == "healthy"' /tmp/crr-health.json >/dev/null
curl --silent --fail "http://127.0.0.1:$PORT/api/v1/externalsecrets" >/tmp/crr-externalsecrets.json
jq -e '.items | any(.namespace == "demo" and .name == "demo-database-credentials" and .targetSecret == "demo-database-credentials")' /tmp/crr-externalsecrets.json >/dev/null
curl --silent --fail "http://127.0.0.1:$PORT/api/v1/dependencies/demo/demo-database-credentials" >/tmp/crr-dependencies.json
jq -e 'any(.items[].workloads[]; .name == "demo-api" and .namespace == "demo")' /tmp/crr-dependencies.json >/dev/null
curl --silent --fail "http://127.0.0.1:$PORT/api/v1/dependencies/demo/demo-service-credentials" >/tmp/crr-multiple-dependencies.json
jq -e 'any(.items[].workloads[]; .name == "demo-api" and .namespace == "demo")' /tmp/crr-multiple-dependencies.json >/dev/null
curl --silent --fail "http://127.0.0.1:$PORT/api/v1/dependencies/demo-other/demo-database-credentials" >/tmp/crr-other-dependencies.json
jq -e '.items | any(.workloads | length == 0)' /tmp/crr-other-dependencies.json >/dev/null
curl --silent --fail "http://127.0.0.1:$PORT/api/v1/findings" >/tmp/crr-findings.json
jq -e '.items | any(.resourceName == "demo-api" and (.title | contains("subPath")))' /tmp/crr-findings.json >/dev/null
jq -e '.items | any(.resourceName == "demo-api" and (.title | contains("without a discovered ExternalSecret")))' /tmp/crr-findings.json >/dev/null
jq -e '.items | any(.resourceName == "demo-failing-credentials" and .title == "ExternalSecret synchronization failed")' /tmp/crr-findings.json >/dev/null
curl --silent --fail "http://127.0.0.1:$PORT/api/v1/credentials?namespace=demo" >/tmp/crr-credentials.json
CREDENTIAL_ID="$(jq -r '.items[] | select(.displayName == "/demo/database-password" and .key.storeRef == "SecretStore/demo/demo-fake-provider") | .id' /tmp/crr-credentials.json)"
[[ -n "$CREDENTIAL_ID" ]] || { echo "The demo credential is missing from /api/v1/credentials." >&2; exit 1; }
jq -e --arg id "$CREDENTIAL_ID" '.items | any(.id == $id and .bindingCount == 1 and .consumerCount == 1)' /tmp/crr-credentials.json >/dev/null
curl --silent --fail "http://127.0.0.1:$PORT/api/v1/credentials/$CREDENTIAL_ID/plan" >/tmp/crr-plan.json
# The sample pins remoteRef.version, so the plan must block and still list the restart of demo-api.
jq -e --arg id "$CREDENTIAL_ID" '.credentialId == $id and .plan.verdict == "BLOCKED"' /tmp/crr-plan.json >/dev/null
jq -e 'any(.plan.reasons[]; contains("pinned to version v1"))' /tmp/crr-plan.json >/dev/null
jq -e 'any(.plan.steps[]; .kind == "restart" and .target.name == "demo-api")' /tmp/crr-plan.json >/dev/null
if grep -E 'safe-local-demo-value|another-safe-local-demo-value' /tmp/crr-*.json; then
  echo "The API returned a fake provider value." >&2
  exit 1
fi

echo "Kind + ESO end-to-end smoke test passed."
