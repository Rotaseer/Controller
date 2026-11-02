#!/usr/bin/env bash
# Checks the RBAC in rendered chart output.
# Usage: bash scripts/check-chart-rbac.sh <helm template output>
#
# Rules:
# - No access to Secrets, no wildcards, no non-resource URLs.
# - Only the list and watch verbs.
# - watch only on the core events rule, which must be exactly apiGroups [""] and resources ["events"].
# - Every binding points to a Role or ClusterRole defined in the chart.
set -euo pipefail

rendered="${1:?usage: check-chart-rbac.sh <rendered chart yaml>}"
for tool in yq jq; do
  command -v "$tool" >/dev/null 2>&1 || { echo "Missing required command: $tool" >&2; exit 1; }
done

problems="$(yq ea -o=json '[.]' "$rendered" | jq -r '
  [.[] | select(. != null)] as $docs
  | [$docs[] | select(.kind == "Role" or .kind == "ClusterRole")] as $roles
  | [$roles[] | .kind + "/" + .metadata.name] as $defined
  | (if ($roles | length) == 0 then "No Role or ClusterRole found in the rendered chart." else empty end),
    ($roles[] | (.kind + "/" + .metadata.name) as $role | (.rules // [])[] |
      (.apiGroups // []) as $groups | (.resources // []) as $resources | (.verbs // []) as $verbs |
      (if ($resources | index("secrets")) then "\($role) grants access to Secrets." else empty end),
      (if (($groups + $resources + $verbs) | index("*")) then "\($role) uses a wildcard." else empty end),
      (if .nonResourceURLs then "\($role) grants non-resource URLs." else empty end),
      ($verbs[] | select(. != "list" and . != "watch") | "\($role) grants the \(.) verb. Only list and watch are allowed."),
      (if ($verbs | index("watch")) and ($groups != [""] or $resources != ["events"])
        then "\($role) grants watch on \($resources | join(",")). watch is allowed only on core events, in a rule of its own."
        else empty end)
    ),
    (if ([$roles[] | select(.kind == "Role") | .rules[]? | select(.apiGroups == [""] and .resources == ["events"] and (.verbs | sort) == ["list", "watch"])] | length) == 0
      then "The namespace Role must grant list and watch on core events." else empty end),
    ($docs[] | select(.kind == "RoleBinding" or .kind == "ClusterRoleBinding") |
      (.roleRef.kind + "/" + .roleRef.name) as $ref |
      select(($defined | index($ref)) | not) |
      "\(.kind)/\(.metadata.name) binds \($ref), which the chart does not define.")
')"

if [[ -n "$problems" ]]; then
  echo "$problems" >&2
  exit 1
fi
echo "Chart RBAC is read-only and Secret-free."
