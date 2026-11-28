#!/usr/bin/env bash
# Checks the RBAC in rendered chart output.
# Usage: bash scripts/check-chart-rbac.sh <helm template output>
#
# Every Role and ClusterRole must carry app.kubernetes.io/component server or
# controller. Rules for both:
# - No wildcards and no non-resource URLs.
# - Every binding points to a Role or ClusterRole defined in the chart, and
#   binds only the ServiceAccount of the Deployment with the same component.
#
# Server: read only and Secret free.
# - Only get, list and watch.
# - No secrets and no serviceaccounts/token.
# - watch only on core events and rotaseer.io resources.
# - When the server is enabled, a namespace Role must grant list and watch on core events.
#
# Server actions (only with server.actions.enabled): the dashboard changes
# objects as the signed in person, so the server itself gets no write verbs.
# - Only impersonate on core users and groups, in a ClusterRole. Groups always
#   with resourceNames, and never a system: group. Never serviceaccounts.
# - create on core events in a namespace Role, for the audit Event.
# - Bound only to the server ServiceAccount.
#
# Controller: only the verbs in the allow list below.
# - secrets: get, create, update, patch, and only in a namespaced Role. Never
#   list or watch: RBAC cannot scope them to the managed-by label, so the
#   controller reads Secrets by name.
# - Everything else is listed in $allowed.
set -euo pipefail

rendered="${1:?usage: check-chart-rbac.sh <rendered chart yaml>}"
for tool in yq jq; do
  command -v "$tool" >/dev/null 2>&1 || { echo "Missing required command: $tool" >&2; exit 1; }
done

problems="$(yq ea -o=json '[.]' "$rendered" | jq -r '
  def allowed: {
    "/secrets": ["get", "create", "update", "patch"],
    "/serviceaccounts": ["get"],
    "/serviceaccounts/token": ["create"],
    "/events": ["create", "patch"],
    "events.k8s.io/events": ["create", "patch"],
    "rotaseer.io/syncedsecrets": ["get", "list", "watch"],
    "rotaseer.io/secretsources": ["get", "list", "watch"],
    "rotaseer.io/clustersecretsources": ["get", "list", "watch"],
    "rotaseer.io/syncedsecrets/status": ["get", "update", "patch"],
    "rotaseer.io/secretsources/status": ["get", "update", "patch"],
    "rotaseer.io/clustersecretsources/status": ["get", "update", "patch"],
    "apps/deployments": ["list", "patch"],
    "apps/statefulsets": ["list", "patch"],
    "apps/daemonsets": ["list", "patch"],
    "coordination.k8s.io/leases": ["get", "create", "update"]
  };
  def component: .metadata.labels["app.kubernetes.io/component"] // "";

  [.[] | select(. != null)] as $docs
  | [$docs[] | select(.kind == "Role" or .kind == "ClusterRole")] as $roles
  | [$roles[] | .kind + "/" + .metadata.name] as $defined
  | ($roles | map({key: (.kind + "/" + .metadata.name), value: component}) | from_entries) as $roleComponent
  | ([$docs[] | select(.kind == "Deployment") | {key: component, value: .spec.template.spec.serviceAccountName}]
      | group_by(.key) | map({key: .[0].key, value: map(.value)}) | from_entries) as $accounts
  | (if ($roles | length) == 0 then "No Role or ClusterRole found in the rendered chart." else empty end),
    ($roles[] | (.kind + "/" + .metadata.name) as $role | .kind as $kind | component as $component |
      ((.metadata.annotations // {})["rotaseer.io/impersonate-any-user"] == "true") as $anyUser |
      (if ($component != "server" and $component != "controller" and $component != "server-actions")
        then "\($role) has no app.kubernetes.io/component label of server, server-actions or controller." else empty end),
      ((.rules // [])[] |
        (.apiGroups // []) as $groups | (.resources // []) as $resources | (.verbs // []) as $verbs |
        (if (($groups + $resources + $verbs) | index("*")) then "\($role) uses a wildcard." else empty end),
        (if .nonResourceURLs then "\($role) grants non-resource URLs." else empty end),
        (if $component == "server" then
          (if ($resources | index("secrets")) then "\($role) is a server role and grants access to Secrets." else empty end),
          (if ($resources | index("serviceaccounts/token")) then "\($role) is a server role and can create tokens." else empty end),
          ($verbs[] | select(. != "get" and . != "list" and . != "watch") | "\($role) is a server role and grants the \(.) verb. Only get, list and watch are allowed."),
          (if ($verbs | index("watch")) and (($groups == [""] and $resources == ["events"]) or $groups == ["rotaseer.io"] | not)
            then "\($role) grants watch on \($resources | join(",")). The server may watch only core events and rotaseer.io resources."
            else empty end)
        elif $component == "server-actions" then
          (if $kind == "ClusterRole" then
            (if ($groups == [""] and ($resources == ["users"] or $resources == ["groups"]) and $verbs == ["impersonate"]) | not
              then "\($role) may only grant impersonate on core users or groups." else empty end),
            (if $resources == ["groups"] and ((.resourceNames // []) | length) == 0
              then "\($role) grants impersonate on every group. List the groups in resourceNames." else empty end),
            (if $resources == ["users"] and ((.resourceNames // []) | length) == 0 and ($anyUser | not)
              then "\($role) grants impersonate on every user, built-in users included. List the users, or set server.actions.impersonate.anyUser on purpose." else empty end),
            ((.resourceNames // [])[] | select(ascii_downcase | startswith("system:")) | "\($role) may impersonate the reserved name \(.).")
          else
            (if ($groups == [""] and $resources == ["events"] and $verbs == ["create"]) | not
              then "\($role) is a server-actions Role and may only create core events." else empty end)
          end)
        elif $component == "controller" then
          (if ($resources | index("secrets")) and ($verbs | index("list")) then "\($role) grants list on Secrets. The controller reads Secrets by name only." else empty end),
          (if ($resources | index("secrets")) and ($verbs | index("watch")) then "\($role) grants watch on Secrets. RBAC cannot scope watch to the managed-by label, so it is not allowed." else empty end),
          (if ($resources | index("secrets")) and $kind == "ClusterRole" then "\($role) grants Secrets cluster wide. Use a Role per namespace." else empty end),
          ($groups[] as $group | $resources[] as $resource | ($group + "/" + $resource) as $key |
            if (allowed | has($key) | not) then "\($role) grants \($key), which the controller does not need."
            else ($verbs[] | select(. as $verb | allowed[$key] | index($verb) | not) | "\($role) grants \(.) on \($key). Allowed: \(allowed[$key] | join(", "))."
            ) end)
        else empty end)
      )
    ),
    (if ([$roles[] | select(component == "server")] | length) > 0 and
        ([$roles[] | select(.kind == "Role" and component == "server") | .rules[]? | select(.apiGroups == [""] and .resources == ["events"] and (.verbs | sort) == ["list", "watch"])] | length) == 0
      then "The server namespace Role must grant list and watch on core events." else empty end),
    ($docs[] | select(.kind == "RoleBinding" or .kind == "ClusterRoleBinding") |
      (.kind + "/" + .metadata.name) as $binding |
      (.roleRef.kind + "/" + .roleRef.name) as $ref |
      if ($defined | index($ref) | not) then "\($binding) binds \($ref), which the chart does not define."
      else
        ($roleComponent[$ref]) as $c |
        (if $c == "server-actions" then "server" else $c end) as $owner |
        (.subjects // [])[] |
        . as $subject |
        select($subject.kind != "ServiceAccount" or ((($accounts[$owner] // []) | index($subject.name)) | not)) |
        "\($binding) gives the \($c) role \($ref) to \(.kind)/\(.name), which is not the \($owner) ServiceAccount."
      end)
')"

if [[ -n "$problems" ]]; then
  echo "$problems" >&2
  exit 1
fi
echo "Chart RBAC passed: the server is read only and Secret free, dashboard actions only impersonate listed groups, and the controller has only the verbs it needs."
