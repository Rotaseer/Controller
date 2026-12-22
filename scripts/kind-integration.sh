#!/usr/bin/env bash
# End to end test of the controller, the server and the CLI on a throwaway
# cluster. CI runs it with kind. E2E_RUNTIME=k3d runs the same steps on k3d.
#
# Environment:
#   E2E_RUNTIME     kind (default) or k3d
#   E2E_CLUSTER     cluster name, rotaseer-e2e by default
#   E2E_SKIP_BUILD  1 to use an existing rotaseer:e2e image instead of docker build
#   E2E_K3D_ARGS    extra arguments for k3d cluster create
#   E2E_KEEP        1 to keep the cluster after the run
#   UI_DIR          clone of Rotaseer/UI, ../UI by default
#   CLI_DIR         clone of Rotaseer/CLI, ../CLI by default
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
UI_DIR="${UI_DIR:-$ROOT/../UI}"
CLI_DIR="${CLI_DIR:-$ROOT/../CLI}"
RUNTIME="${E2E_RUNTIME:-kind}"
CLUSTER="${E2E_CLUSTER:-rotaseer-e2e}"
IMAGE_REPO="rotaseer"
IMAGE_TAG="e2e"
IMAGE="$IMAGE_REPO:$IMAGE_TAG"
EXTRA_IMAGES=("hashicorp/vault:1.21.1" "busybox:1.36.1")
RELEASE_NS="rotaseer"
PORT="${E2E_PORT:-18080}"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/rotaseer-e2e.XXXXXX")"
KCFG="$WORK/kubeconfig"
DUMPS="$WORK/dumps"
BIN="$WORK/rotaseer"
API="http://127.0.0.1:$PORT/api/v1"
PF_PID=""
mkdir -p "$DUMPS"

# Values that must never show up outside the Secrets themselves.
V1="e2e-vault-first-$RANDOM$RANDOM"
V2="e2e-vault-second-$RANDOM$RANDOM"
FAKE1="e2e-fake-token-first"
FAKE2="e2e-fake-token-second-$RANDOM$RANDOM"

case "$RUNTIME" in
  kind) CTX="kind-$CLUSTER" ;;
  k3d) CTX="k3d-$CLUSTER" ;;
  *) echo "E2E_RUNTIME must be kind or k3d." >&2; exit 2 ;;
esac

for tool in docker "$RUNTIME" kubectl helm curl jq go; do
  command -v "$tool" >/dev/null 2>&1 || { echo "Missing required command: $tool" >&2; exit 1; }
done

# Every call names the context and the kubeconfig of this run, so the
# default kubeconfig and its current context are never touched.
kctl() { kubectl --kubeconfig "$KCFG" --context "$CTX" "$@"; }
vault_cli() {
  kctl --namespace vault exec -i deploy/vault -- \
    env VAULT_ADDR=http://127.0.0.1:8200 VAULT_TOKEN=root vault "$@"
}
step() { printf '\n== %s\n' "$*"; }
fail() { echo "FAILED: $*" >&2; exit 1; }

# wait_until <description> <command...> retries the command for about 3 minutes.
wait_until() {
  local what="$1"
  shift
  for _ in $(seq 1 90); do
    if "$@" >/dev/null 2>&1; then return 0; fi
    sleep 2
  done
  fail "timed out waiting for $what"
}

diagnostics() {
  echo "--- diagnostics" >&2
  kctl get syncedsecrets,secretsources -A -o wide >&2 || true
  kctl get clustersecretsources -o wide >&2 || true
  kctl get pods -A >&2 || true
  kctl --namespace "$RELEASE_NS" logs deploy/rotaseer-controller --tail=60 >&2 || true
  # API answers are metadata only, so they are safe to print.
  for dump in "$DUMPS"/rotation-*.json; do
    [[ -f "$dump" ]] || continue
    echo "--- $(basename "$dump")" >&2
    jq -c '.rotation | {state, t0, consumers: [.consumers[]? | {workload: .workload.name, status, grade, evidence}]}' "$dump" >&2 || true
  done
  kctl --namespace checkout get pods -o wide >&2 || true
}

cleanup() {
  local code=$?
  if [[ $code -ne 0 ]]; then diagnostics; fi
  if [[ -n "$PF_PID" ]]; then kill "$PF_PID" >/dev/null 2>&1 || true; fi
  if [[ "${E2E_KEEP:-0}" != "1" ]]; then
    case "$RUNTIME" in
      kind) kind delete cluster --name "$CLUSTER" >/dev/null 2>&1 || true ;;
      k3d) k3d cluster delete "$CLUSTER" >/dev/null 2>&1 || true ;;
    esac
    rm -rf "$WORK"
  else
    echo "Kept cluster $CLUSTER, kubeconfig $KCFG"
  fi
  exit "$code"
}
trap cleanup EXIT

api_get() { curl --silent --fail "$API/$1" >"$2"; }

step "Create the $RUNTIME cluster $CLUSTER"
case "$RUNTIME" in
  kind)
    kind create cluster --name "$CLUSTER" --config "$ROOT/deploy/demo/kind.yaml" \
      --kubeconfig "$KCFG" --wait 120s
    ;;
  k3d)
    # shellcheck disable=SC2086
    k3d cluster create "$CLUSTER" --kubeconfig-update-default=false \
      --kubeconfig-switch-context=false --no-lb --wait ${E2E_K3D_ARGS:-}
    k3d kubeconfig get "$CLUSTER" >"$KCFG"
    ;;
esac
kctl get nodes

step "Build the image and the CLI"
if [[ "${E2E_SKIP_BUILD:-0}" != "1" ]]; then
  docker build --build-context ui="$UI_DIR" --tag "$IMAGE" "$ROOT"
fi
# Build the CLI against this checkout of the controller, not the released module.
GOWORK_FILE="$(mktemp -d)/go.work"
(cd "$(dirname "$GOWORK_FILE")" && go work init "$CLI_DIR" "$ROOT")
(cd "$CLI_DIR" && GOWORK="$GOWORK_FILE" go build -o "$BIN" ./cmd/rotaseer)
for image in "${EXTRA_IMAGES[@]}"; do
  docker image inspect "$image" >/dev/null 2>&1 || docker pull "$image"
done
case "$RUNTIME" in
  # kind cannot load pulled multi-platform images, so its nodes pull public images themselves.
  kind) kind load docker-image "$IMAGE" --name "$CLUSTER" ;;
  k3d) k3d image import --cluster "$CLUSTER" "$IMAGE" "${EXTRA_IMAGES[@]}" ;;
esac

step "Install the chart"
# The chart puts Roles in every listed namespace, so they must exist first.
for ns in checkout billing legacy; do kctl create namespace "$ns"; done
helm upgrade --install rotaseer "$ROOT/deploy/helm/rotaseer" \
  --kubeconfig "$KCFG" --kube-context "$CTX" \
  --namespace "$RELEASE_NS" --create-namespace \
  --set image.repository="$IMAGE_REPO" --set image.tag="$IMAGE_TAG" \
  --set image.pullPolicy=Never --set server.refreshInterval=10s \
  --set logLevel=debug --set controller.vault.allowHTTP=true \
  --set 'namespaces={checkout,billing,legacy}' --wait --timeout 5m
kctl --namespace "$RELEASE_NS" rollout status deployment/rotaseer-controller --timeout=180s
kctl --namespace "$RELEASE_NS" rollout status deployment/rotaseer-server --timeout=180s

step "Start Vault in dev mode and set up Kubernetes auth"
kctl apply -f "$ROOT/deploy/e2e/vault.yaml"
kctl --namespace vault rollout status deployment/vault --timeout=180s
vault_cli auth enable kubernetes
vault_cli write auth/kubernetes/config kubernetes_host=https://kubernetes.default.svc
printf 'path "secret/data/orders-db" { capabilities = ["read"] }\npath "secret/metadata/orders-db" { capabilities = ["read"] }\n' |
  vault_cli policy write orders-read -
vault_cli write auth/kubernetes/role/orders-reader \
  bound_service_account_names=vault-auth \
  bound_service_account_namespaces=checkout,billing,legacy audience=vault \
  policies=orders-read ttl=10m
vault_cli kv put secret/orders-db password="$V1" >/dev/null

step "Reject invalid objects"
if kctl apply --dry-run=server -f - >/dev/null 2>&1 <<'EOF'
apiVersion: rotaseer.io/v1alpha1
kind: SyncedSecret
metadata:
  name: bad
  namespace: checkout
spec:
  sourceRef: {kind: SecretSource, name: vault}
  refreshInterval: 1s
  data: [{secretKey: a, remoteRef: {key: a}}]
EOF
then fail "a refreshInterval of 1s was accepted"; fi

step "Apply the scenario"
kctl apply -f "$ROOT/deploy/e2e/scenario.yaml"

ready() { # ready <kind> <namespace or -> <name> <reason>
  local ns=()
  [[ "$2" != "-" ]] && ns=(--namespace "$2")
  kctl get "$1" "$3" ${ns[@]+"${ns[@]}"} -o json |
    jq -e --arg reason "$4" '.status.conditions | any(.type == "Ready" and .reason == $reason)'
}
wait_until "SecretSource checkout/vault Ready" ready secretsource checkout vault Reachable
wait_until "SecretSource billing/vault Ready" ready secretsource billing vault Reachable
wait_until "ClusterSecretSource demo-fake Ready" ready clustersecretsource - demo-fake Reachable
wait_until "SyncedSecret checkout/orders-db Ready" ready syncedsecret checkout orders-db Synced
wait_until "SyncedSecret billing/orders-db Ready" ready syncedsecret billing orders-db Synced
wait_until "SyncedSecret billing/api-token Ready" ready syncedsecret billing api-token Synced
wait_until "SyncedSecret checkout/takeover refused" ready syncedsecret checkout takeover TargetNotOwned
kctl --namespace checkout rollout status deployment/checkout-api --timeout=180s
kctl --namespace billing rollout status deployment/invoice-worker --timeout=180s

step "Reject a change of the target name"
if kctl --namespace checkout patch syncedsecret orders-db --dry-run=server --type merge \
  -p '{"spec":{"target":{"name":"orders-db-renamed"}}}' >/dev/null 2>&1; then
  fail "spec.target.name of checkout/orders-db could be changed"
fi
kctl --namespace checkout patch syncedsecret orders-db --dry-run=server --type merge \
  -p '{"spec":{"target":{"name":"orders-db"}}}' >/dev/null ||
  fail "setting spec.target.name to the SyncedSecret name was rejected"

step "Check the managed Secrets"
# check_secret <namespace> <name> <secret key> <remote key> <version> <value>
check_secret() {
  kctl --namespace "$1" get secret "$2" -o json >"$WORK/secret.json"
  jq -e --arg owner "$2" --arg k "$3" --arg rk "$4" --arg ver "$5" --arg v "$6" '
    .metadata.labels["rotaseer.io/managed-by"] == "rotaseer"
    and (.metadata.ownerReferences | any(.kind == "SyncedSecret" and .apiVersion == "rotaseer.io/v1alpha1"))
    and ((.metadata.annotations["rotaseer.io/synced-versions"] | fromjson) == {($rk): $ver})
    and (.data[$k] | @base64d) == $v' "$WORK/secret.json" >/dev/null
}
check_secret checkout orders-db password orders-db 1 "$V1" || fail "checkout/orders-db is wrong"
check_secret billing orders-db password orders-db 1 "$V1" || fail "billing/orders-db is wrong"
check_secret billing api-token token api-token 1 "$FAKE1" || fail "billing/api-token is wrong"
kctl --namespace checkout get secret hand-made -o json |
  jq -e '(.metadata.labels // {} | has("rotaseer.io/managed-by") | not) and (.metadata.ownerReferences == null) and (.data.note | @base64d) == "not managed by rotaseer"' >/dev/null ||
  fail "the hand made Secret was changed"
kctl --namespace checkout get syncedsecret orders-db -o json |
  jq -e '.status.syncedVersions == [.status.syncedVersions[0]] and .status.syncedVersions[0].key == "orders-db" and .status.syncedVersions[0].version == "1"' >/dev/null ||
  fail "status.syncedVersions of checkout/orders-db is wrong"

step "Check RBAC of the two ServiceAccounts"
SERVER_SA="system:serviceaccount:$RELEASE_NS:rotaseer-server"
CONTROLLER_SA="system:serviceaccount:$RELEASE_NS:rotaseer-controller"
can() { kctl auth can-i "$@" 2>/dev/null || true; }
for ns in checkout billing "$RELEASE_NS"; do
  for verb in get list watch; do
    [[ "$(can "$verb" secrets --namespace "$ns" --as "$SERVER_SA")" == "no" ]] || fail "the server can $verb secrets in $ns"
  done
done
[[ "$(can get secrets --namespace checkout --as "$CONTROLLER_SA")" == "yes" ]] || fail "the controller cannot get secrets in checkout"
[[ "$(can list secrets --namespace checkout --as "$CONTROLLER_SA")" == "no" ]] || fail "the controller can list secrets"
[[ "$(can watch secrets --namespace checkout --as "$CONTROLLER_SA")" == "no" ]] || fail "the controller can watch secrets"
[[ "$(can get secrets --namespace kube-system --as "$CONTROLLER_SA")" == "no" ]] || fail "the controller can read secrets outside its namespaces"
[[ "$(can list secrets --all-namespaces --as "$CONTROLLER_SA")" == "no" ]] || fail "the controller can list secrets cluster wide"
echo "Server: no get, list or watch on secrets. Controller: get only, in listed namespaces."

step "Open the API"
kctl --namespace "$RELEASE_NS" port-forward service/rotaseer-server "$PORT:80" >"$WORK/port-forward.log" 2>&1 &
PF_PID="$!"
wait_until "the API" api_get health "$WORK/health.json"
health_ok() { api_get health "$DUMPS/health.json" && jq -e '.status == "healthy"' "$DUMPS/health.json"; }
wait_until "a healthy API" health_ok
synced_seen() {
  api_get "secrets?search=orders-db" "$DUMPS/secrets.json" &&
    jq -e '[.items[] | select(.name == "orders-db" and .ready == "True")] | length == 2' "$DUMPS/secrets.json"
}
wait_until "both orders-db SyncedSecrets in /secrets" synced_seen
api_get sources "$DUMPS/sources.json"
jq -e '.items | any(.kind == "ClusterSecretSource" and .name == "demo-fake" and .provider == "fake" and .ready == "True")' "$DUMPS/sources.json" >/dev/null ||
  fail "/sources does not show demo-fake"
jq -e '.items | any(.namespace == "checkout" and .name == "vault" and .provider == "vault" and .authMethod == "kubernetes" and .mount == "secret" and .syncedSecretCount == 1)' "$DUMPS/sources.json" >/dev/null ||
  fail "/sources does not show checkout/vault"
api_get "credentials?search=orders-db" "$DUMPS/credentials.json"
CREDENTIAL_ID="$(jq -r '[.items[] | select(.key.provider == "vault" and .key.key == "orders-db")][0].id // empty' "$DUMPS/credentials.json")"
[[ -n "$CREDENTIAL_ID" ]] || fail "the Vault orders-db credential is missing from /credentials"
jq -e --arg id "$CREDENTIAL_ID" '.items | any(.id == $id and .origin == "rotaseer" and .bindingCount == 2 and .consumerCount == 2)' "$DUMPS/credentials.json" >/dev/null ||
  fail "the orders-db credential does not join both namespaces"
api_get "credentials/$CREDENTIAL_ID/plan" "$DUMPS/plan.json"
jq -e '.plan.verdict == "NEEDS_STEPS"' "$DUMPS/plan.json" >/dev/null || fail "the plan verdict is not NEEDS_STEPS"
jq -e 'any(.plan.steps[]; .kind == "restart" and .target.name == "invoice-worker")' "$DUMPS/plan.json" >/dev/null ||
  fail "the plan has no restart step for the Manual consumer"
jq -e 'all(.plan.steps[]; (.kind == "restart" and .target.name == "checkout-api") | not)' "$DUMPS/plan.json" >/dev/null ||
  fail "the plan restarts checkout-api by hand, but its rollout is Auto"

step "Rotate the value in Vault and force a sync"
kctl --namespace checkout get deployment checkout-api -o json |
  jq -e '.spec.template.metadata.annotations["rotaseer.io/restarted-at"] == null' >/dev/null ||
  fail "checkout-api was restarted before any change"
vault_cli kv put secret/orders-db password="$V2" >/dev/null
for ns in checkout billing; do
  kctl annotate syncedsecret orders-db --namespace "$ns" rotaseer.io/force-sync="$(date +%s)" --overwrite
done
wait_until "checkout/orders-db at version 2" check_secret checkout orders-db password orders-db 2 "$V2"
wait_until "billing/orders-db at version 2" check_secret billing orders-db password orders-db 2 "$V2"
restarted() {
  kctl --namespace checkout get deployment checkout-api -o json |
    jq -e '.spec.template.metadata.annotations["rotaseer.io/restarted-at"] | strings | test("^[0-9]{4}-[0-9]{2}-[0-9]{2}T")'
}
wait_until "the controller to restart checkout-api" restarted
kctl --namespace checkout rollout status deployment/checkout-api --timeout=180s
kctl --namespace billing get deployment invoice-worker -o json |
  jq -e '.spec.template.metadata.annotations["rotaseer.io/restarted-at"] == null' >/dev/null ||
  fail "the controller restarted invoice-worker, but its rollout is Manual"
kctl --namespace checkout get events -o json >"$WORK/checkout-events.json"
jq -e '.items | any(.reason == "Synced" and .involvedObject.kind == "SyncedSecret" and .involvedObject.name == "orders-db"
  and ((.note // .message) | contains("2")) and ((.note // .message) | contains("checkout-api")))' "$WORK/checkout-events.json" >/dev/null ||
  fail "no Synced event with the version and the restarted workload"

pending() {
  api_get "credentials/$CREDENTIAL_ID/rotation" "$DUMPS/rotation-pending.json" &&
    jq -e '.rotation.consumers | any(.workload.name == "invoice-worker" and .status == "pending_restart" and .grade == "D")' "$DUMPS/rotation-pending.json"
}
wait_until "invoice-worker pending restart with grade D" pending
jq -e '.rotation.newVersion == "2" and .rotation.oldVersion == "1" and .rotation.state == "CONSUMERS_PENDING"' "$DUMPS/rotation-pending.json" >/dev/null ||
  fail "the rotation does not report version 1 to 2, consumers pending"
auto_adopted() {
  api_get "credentials/$CREDENTIAL_ID/rotation" "$DUMPS/rotation-auto.json" &&
    jq -e '.rotation.consumers | any(.workload.name == "checkout-api" and .status == "adopted" and .grade == "B"
      and any(.evidence[]; startswith("Rotaseer restarted it")))' "$DUMPS/rotation-auto.json"
}
# Grade A needs a verify URL, so a restart by the controller is grade B.
wait_until "checkout-api adopted with grade B after the controller restart" auto_adopted
jq -c '.rotation.consumers[] | {workload: .workload.name, status, grade}' "$DUMPS/rotation-auto.json"

step "Restart the Manual consumer"
kctl --namespace billing rollout restart deployment/invoice-worker
kctl --namespace billing rollout status deployment/invoice-worker --timeout=180s
adopted() {
  api_get "credentials/$CREDENTIAL_ID/rotation" "$DUMPS/rotation-adopted.json" &&
    jq -e '.rotation.consumers | any(.workload.name == "invoice-worker" and .status == "adopted" and .grade == "B")' "$DUMPS/rotation-adopted.json"
}
wait_until "invoice-worker adopted with grade B" adopted
jq -e '.rotation.state == "VERIFIED" or .rotation.state == "RETIRE_READY"' "$DUMPS/rotation-adopted.json" >/dev/null ||
  fail "the rotation is not verified after both consumers moved"
jq -c '{state: .rotation.state, consumers: [.rotation.consumers[] | {workload: .workload.name, status, grade}]}' "$DUMPS/rotation-adopted.json"

step "Write a new fake version with rotaseer put"
printf '%s' "$FAKE2" >"$WORK/new-token"
"$BIN" put --kubeconfig "$KCFG" --context "$CTX" --source ClusterSecretSource/demo-fake -f "$WORK/new-token" api-token |
  tee "$DUMPS/put.txt"
grep -q "Wrote version 2 of api-token" "$DUMPS/put.txt" || fail "rotaseer put did not write version 2"
rm -f "$WORK/new-token"
"$BIN" get-versions --kubeconfig "$KCFG" --context "$CTX" --source ClusterSecretSource/demo-fake api-token | tee "$DUMPS/versions.txt"
grep -q "Current version: 2" "$DUMPS/versions.txt" || fail "get-versions does not show version 2"
kctl annotate syncedsecret api-token --namespace billing rotaseer.io/force-sync="$(date +%s)" --overwrite
wait_until "billing/api-token at version 2" check_secret billing api-token token api-token 2 "$FAKE2"

step "Show ESO objects in the import view"
kctl apply -f "$ROOT/deploy/e2e/eso-crds.yaml"
kctl wait --for=condition=Established crd --all --timeout=60s >/dev/null
kctl apply -f "$ROOT/deploy/e2e/eso-legacy.yaml"
eso_seen() {
  api_get "externalsecrets?namespace=legacy" "$DUMPS/externalsecrets.json" &&
    jq -e '[.items[] | select(.namespace == "legacy")] | length == 2' "$DUMPS/externalsecrets.json" &&
    api_get "credentials?namespace=legacy" "$DUMPS/credentials-legacy.json" &&
    jq -e '.items | any(.origin == "eso" and .key.key == "partner/webhook")' "$DUMPS/credentials-legacy.json"
}
wait_until "the ESO objects in the import view" eso_seen

step "Convert the ESO manifest and apply the result"
"$BIN" convert eso --strict "$ROOT/deploy/e2e/eso-legacy.yaml" >"$WORK/converted.yaml"
kctl apply --dry-run=server -f "$WORK/converted.yaml"
kctl apply -f "$WORK/converted.yaml"
wait_until "SyncedSecret legacy/partner-db Ready" ready syncedsecret legacy partner-db Synced
wait_until "SyncedSecret legacy/partner-webhook Ready" ready syncedsecret legacy partner-webhook Synced
check_secret legacy partner-db password orders-db 2 "$V2" || fail "legacy/partner-db is wrong"
kctl --namespace legacy get secret partner-webhook -o json |
  jq -e '(.data | keys) == ["signing", "url"] and (.data.url | @base64d) == "https://partner.example.com/hook"' >/dev/null ||
  fail "dataFrom did not split the JSON object"

step "Look for values where they must not be"
kctl get syncedsecrets,secretsources -A -o yaml >"$DUMPS/rotaseer-objects.yaml"
kctl get clustersecretsources -o yaml >"$DUMPS/cluster-sources.yaml"
kctl get events -A -o yaml >"$DUMPS/events.yaml"
kctl get secrets -A -o json | jq '[.items[] | {namespace: .metadata.namespace, name: .metadata.name, labels: .metadata.labels, annotations: .metadata.annotations}]' >"$DUMPS/secret-metadata.json"
kctl --namespace "$RELEASE_NS" logs deploy/rotaseer-controller >"$DUMPS/controller.log"
kctl --namespace "$RELEASE_NS" logs deploy/rotaseer-server >"$DUMPS/server.log"
for path in overview credentials secrets sources workloads findings settings "credentials/$CREDENTIAL_ID" "credentials/$CREDENTIAL_ID/rotation"; do
  api_get "$path" "$DUMPS/api-$(echo "$path" | tr '/' '_').json"
done
grep -q '"msg"' "$DUMPS/controller.log" || fail "the controller log is empty"
# The fake values live in the source objects by design, so those files are
# left out for the fake values only.
for value in "$V1" "$V2"; do
  for form in "$value" "$(printf '%s' "$value" | base64)"; do
    if grep -rlF -- "$form" "$DUMPS"; then fail "a Vault value shows up in the files above"; fi
  done
done
for value in "$FAKE1" "$FAKE2"; do
  for form in "$value" "$(printf '%s' "$value" | base64)"; do
    if grep -rlF -- "$form" "$DUMPS" | grep -v -e rotaseer-objects.yaml -e cluster-sources.yaml; then
      fail "a fake value shows up in the files above"
    fi
  done
done
echo "No values in status, events, Secret metadata, logs or API responses."

echo
echo "End to end test passed on $RUNTIME."
