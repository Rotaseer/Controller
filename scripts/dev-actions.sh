#!/usr/bin/env bash
# Turn dashboard actions on (up) or off (down) on the local k3d cluster rotaseer-e2e.
# Dex is the OIDC issuer, one dev user may sync and restart, nobody may read Secrets.
# Local use only. See docs/dev-actions.md.
set -euo pipefail

CONTEXT="k3d-rotaseer-e2e"
CLUSTER="rotaseer-e2e"
export KUBECONFIG="${KUBECONFIG:-/Users/miguel.santos/Documents/Projects/personal/side-projects/rotaseer/shots/kubeconfig}"

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
STATE="$ROOT/.dev-actions"
RELEASE="rotaseer"
NS="rotaseer"
DEX_IMAGE="ghcr.io/dexidp/dex:v2.44.0"
DEV_USER="dev@rotaseer.local"
DEV_PASSWORD="rotaseer"
ISSUER_HOST="dex.rotaseer.localhost"
NAMESPACES="checkout billing legacy"
SERVER_PORT=8080
DEX_PORT=5556

k() { kubectl --context "$CONTEXT" "$@"; }
h() { helm --kube-context "$CONTEXT" "$@"; }
say() { printf '==> %s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

preflight() {
  for tool in kubectl helm docker k3d openssl htpasswd curl; do
    command -v "$tool" >/dev/null || die "$tool is not installed"
  done
  [ -f "$KUBECONFIG" ] || die "kubeconfig not found: $KUBECONFIG"
  kubectl config get-contexts -o name | grep -qx "$CONTEXT" || die "context $CONTEXT not in $KUBECONFIG"
  [ "$(kubectl config view --minify --context "$CONTEXT" -o jsonpath='{.contexts[0].name}')" = "$CONTEXT" ] || die "wrong context"
  k get ns "$NS" >/dev/null || die "namespace $NS not found. Start the e2e cluster first."
  mkdir -p "$STATE"
  chmod 700 "$STATE"
}

port_busy() { lsof -nP -iTCP:"$1" -sTCP:LISTEN >/dev/null 2>&1; }

# Stop a port-forward only when this script started it.
stop_forward() {
  local name="$1" pidfile="$STATE/$1.pid" pid
  [ -f "$pidfile" ] || return 0
  pid="$(cat "$pidfile")"
  if kill -0 "$pid" 2>/dev/null && ps -p "$pid" -o command= | grep -q "port-forward"; then
    kill "$pid" 2>/dev/null || true
  fi
  rm -f "$pidfile"
}

start_forward() {
  local name="$1" port="$2" target_ns="$3" target="$4" remote="$5" i
  stop_forward "$name"
  # A forward from before a pod restart dies by itself. Give it a moment to free the port.
  for i in $(seq 1 15); do port_busy "$port" || break; sleep 1; done
  if port_busy "$port"; then
    # Not ours, so leave it alone. verify fails later if it does not reach the new pod.
    say "Port $port is held by another process, using it as is"
    return 0
  fi
  nohup kubectl --context "$CONTEXT" -n "$target_ns" port-forward "$target" "$port:$remote" \
    >"$STATE/$name.log" 2>&1 &
  echo $! >"$STATE/$name.pid"
  for i in $(seq 1 20); do
    port_busy "$port" && return 0
    sleep 1
  done
  die "port-forward $name did not start, see $STATE/$name.log"
}

gen_secrets() {
  [ -s "$STATE/client-secret" ] || openssl rand -hex 24 >"$STATE/client-secret"
  [ -s "$STATE/session-key" ] || openssl rand -base64 32 >"$STATE/session-key"
  [ -s "$STATE/password-hash" ] || htpasswd -bnBC 10 "" "$DEV_PASSWORD" | tr -d ':\n' | sed 's/^\$2y/$2a/' >"$STATE/password-hash"
  chmod 600 "$STATE"/client-secret "$STATE"/session-key "$STATE"/password-hash
}

import_dex_image() {
  if docker exec "k3d-$CLUSTER-server-0" crictl images 2>/dev/null | grep -q "dexidp/dex"; then
    say "Dex image already on the node"
    return
  fi
  docker image inspect "$DEX_IMAGE" >/dev/null 2>&1 || { say "Pulling $DEX_IMAGE"; docker pull "$DEX_IMAGE"; }
  say "Importing the Dex image into k3d"
  k3d image import "$DEX_IMAGE" -c "$CLUSTER"
}

apply_dex() {
  local rendered sum
  say "Applying Dex in namespace dex"
  rendered="$(sed -e "s|__CLIENT_SECRET__|$(/bin/cat "$STATE/client-secret")|" \
                  -e "s|__PASSWORD_HASH__|$(/bin/cat "$STATE/password-hash")|" \
                  "$ROOT/deploy/e2e/dex.yaml")"
  printf '%s\n' "$rendered" | k apply -f - | sed 's/^/    /'
  # Dex reads its config at start. Restart it when the rendered config changed.
  sum="$(printf '%s' "$rendered" | shasum | cut -d' ' -f1)"
  if [ -f "$STATE/dex.sum" ] && [ "$(/bin/cat "$STATE/dex.sum")" != "$sum" ]; then
    k -n dex rollout restart deployment/dex >/dev/null
  fi
  echo "$sum" >"$STATE/dex.sum"
  k -n dex rollout status deployment/dex --timeout=120s
}

apply_dns() {
  say "Adding the CoreDNS rewrite for $ISSUER_HOST"
  k apply -f - <<YAML
apiVersion: v1
kind: ConfigMap
metadata:
  name: coredns-custom
  namespace: kube-system
  labels:
    app.kubernetes.io/part-of: rotaseer-dev-actions
data:
  rotaseer-dex.override: |
    rewrite name $ISSUER_HOST dex.dex.svc.cluster.local
YAML
  say "Waiting for the name to resolve inside the cluster"
  local i out ip
  for i in $(seq 1 40); do
    out="$(k run dex-dns-check --rm -i --restart=Never --image=busybox:1.36.1 --image-pull-policy=IfNotPresent \
      --command -- nslookup "$ISSUER_HOST" 2>/dev/null || true)"
    # The answer for the name is the Address line after the Name line. It must be the Dex Service IP.
    ip="$(echo "$out" | awk '/^Name:/{f=1} f&&/^Address/{print $NF; exit}')"
    if [ -n "$ip" ] && [ "$ip" = "$(k -n dex get svc dex -o jsonpath='{.spec.clusterIP}')" ]; then
      echo "    $ISSUER_HOST -> $ip (Service dex)"
      return
    fi
    sleep 5
  done
  die "$ISSUER_HOST does not resolve in the cluster. Try: kubectl --context $CONTEXT -n kube-system rollout restart deployment/coredns"
}

apply_rbac() {
  say "Applying Roles for $DEV_USER in $NAMESPACES (no Secret rule)"
  k apply -f "$ROOT/deploy/e2e/dev-rbac.yaml" | sed 's/^/    /'
}

apply_dashboard_secret() {
  say "Creating Secret rotaseer-dashboard"
  k -n "$NS" create secret generic rotaseer-dashboard \
    --from-file=client-secret="$STATE/client-secret" \
    --from-file=session-key="$STATE/session-key" \
    --dry-run=client -o yaml | k apply -f - | sed 's/^/    /'
}

helm_up() {
  say "helm upgrade with dashboard actions on"
  h upgrade "$RELEASE" "$ROOT/deploy/helm/rotaseer" -n "$NS" --reuse-values \
    -f "$ROOT/scripts/dev-actions-values.yaml" >/dev/null
  k -n "$NS" rollout status deployment/rotaseer-server --timeout=180s
}

verify() {
  local ns me
  say "Checking /api/v1/me"
  for _ in $(seq 1 30); do
    me="$(curl -fsS "http://127.0.0.1:$SERVER_PORT/api/v1/me" 2>/dev/null || true)"
    [ -n "$me" ] && break
    sleep 1
  done
  echo "    $me"
  echo "$me" | grep -Eq '"actions" ?: ?true' || die "actions are not on"
  for ns in $NAMESPACES; do
    [ "$(k auth can-i patch syncedsecrets.rotaseer.io --as "$DEV_USER" -n "$ns" 2>/dev/null)" = yes ] || die "$DEV_USER cannot patch syncedsecrets in $ns"
    [ "$(k auth can-i patch deployments.apps --as "$DEV_USER" -n "$ns" 2>/dev/null)" = yes ] || die "$DEV_USER cannot patch deployments in $ns"
    [ "$(k auth can-i get secrets --as "$DEV_USER" -n "$ns" 2>/dev/null || true)" = no ] || die "$DEV_USER can read secrets in $ns"
  done
  echo "    $DEV_USER: patch syncedsecrets yes, patch deployments yes, get secrets no (checkout, billing, legacy)"
}

up() {
  preflight
  gen_secrets
  import_dex_image
  apply_dex
  apply_dns
  apply_rbac
  apply_dashboard_secret
  helm_up
  start_forward server "$SERVER_PORT" "$NS" svc/rotaseer-server 80
  start_forward dex "$DEX_PORT" dex svc/dex 5556
  verify
  cat <<MSG

Dashboard actions are on.
  Open      http://localhost:$SERVER_PORT
  Sign in   $DEV_USER / $DEV_PASSWORD
  Undo      scripts/dev-actions.sh down
Open it as localhost, not 127.0.0.1. Sign in sends the browser to http://$ISSUER_HOST:$DEX_PORT.
MSG
}

down() {
  preflight
  say "helm upgrade with dashboard actions off"
  h upgrade "$RELEASE" "$ROOT/deploy/helm/rotaseer" -n "$NS" --reuse-values \
    --set server.actions.enabled=false >/dev/null
  k -n "$NS" rollout status deployment/rotaseer-server --timeout=180s
  stop_forward dex
  stop_forward server
  say "Removing Dex, Roles, RoleBindings, the CoreDNS rewrite and the dashboard Secret"
  k delete namespace dex --ignore-not-found --timeout=120s
  local ns
  for ns in $NAMESPACES; do
    k -n "$ns" delete rolebinding,role rotaseer-dev-actions --ignore-not-found
  done
  k -n kube-system delete configmap coredns-custom --ignore-not-found
  k -n "$NS" delete secret rotaseer-dashboard --ignore-not-found
  rm -f "$STATE"/*.pid "$STATE"/*.log
  start_forward server "$SERVER_PORT" "$NS" svc/rotaseer-server 80
  say "Actions are off again. http://localhost:$SERVER_PORT is read only."
  curl -fsS "http://127.0.0.1:$SERVER_PORT/api/v1/me" | sed 's/^/    /'; echo
}

case "${1:-}" in
  up) up ;;
  down) down ;;
  *) echo "usage: scripts/dev-actions.sh up|down" >&2; exit 2 ;;
esac
