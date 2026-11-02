# Threat model

Scope: the read-only Rotaseer service in one cluster, as built now, plus the planned AWS metadata access. See [architecture.md](architecture.md) for the data flow.

## Security goals

- Never read Kubernetes Secret objects or secret values.
- Never write Kubernetes resources, restart workloads, rotate or revoke credentials.
- Never return, log or persist secret values or raw Kubernetes objects.
- Use namespace-scoped permissions wherever the resource is namespaced.
- Keep sync, propagation, restart and app evidence separate, and show grades instead of a green tick.
- Send no telemetry.

## Assets

| Asset | Class | Handling |
|---|---|---|
| Secret values in Kubernetes Secrets | Highly sensitive | No `secrets` RBAC and no API calls |
| Secret values in AWS Secrets Manager | Highly sensitive | Not connected now. When it is, the IAM policy denies GetSecretValue |
| ESO references, store identity, sync status | Sensitive metadata | Allowlisted fields, in-memory snapshot only |
| Workload names, references, pod start times | Sensitive operational metadata | Configured namespaces only, normalized types |
| Findings, plans and change history | Sensitive operational metadata | In memory, bounded, cleared on restart |
| Kubernetes API credentials | Highly sensitive | Service account or local kubeconfig, never logged or returned |

## Trust boundaries

```mermaid
flowchart LR
  User[Browser]
  UI[Rotaseer UI and API]
  SA[Service account]
  API[Kubernetes API]
  AWS[AWS Secrets Manager metadata, planned]

  User --> UI --> SA --> API
  UI -.-> AWS
```

The Kubernetes API is the source of truth. Rotaseer receives full authorized objects and reduces them to allowlisted fields before they reach the snapshot or the API. There is no user authentication, so anyone who can reach the service can read the metadata.

## Threats and controls

| Threat | Controls | Residual risk |
|---|---|---|
| Too much Kubernetes access exposes Secret values | No `secrets` rule, `list` only plus `watch` on `events`, no writes, namespace Roles. CI fails the build if the chart grants `secrets`, a wildcard, any other verb, or `watch` on anything but events | A cluster admin can grant more to the service account |
| Workload or ESO objects contain inline literals | Only references and status are projected. Raw objects are dropped at once and never cached, logged or returned. From store specs only provider type and AWS region are kept | Kubernetes cannot authorize by field. The bytes still reach the process if they exist |
| AWS access reads values (planned) | Allow only ListSecrets, DescribeSecret and ListSecretVersionIds. Add an explicit Deny on GetSecretValue and BatchGetSecretValue. Use IRSA or Pod Identity, no static keys | A wider policy attached elsewhere is still blocked by the explicit Deny |
| API leaks provider errors or config | Condition messages and provider config are not copied. Errors are mapped to generic categories | Names and status still reveal topology |
| Unauthorized browser access | Binds to localhost by default. The chart uses a ClusterIP Service. No Ingress or LoadBalancer | No authentication. Keep it on a trusted network path |
| Malformed input | Namespace and name syntax, bounded query parameters, credential ID format checks, generic 400s | Validation is not authorization |
| Stale data looks healthy | Collection times, degraded state, last success time | An old snapshot cannot show the current cluster |
| False confidence in a rotation | Evidence grades A to D, weak sync labelled weak, retire only as a recommendation with blockers listed | Users can still overread the dashboard |
| Plan commands run by mistake | Commands are printed, never executed. The default install has no write permission | A human can still run the wrong command |

## Kubernetes permissions

Namespace Role in each configured namespace:

- `external-secrets.io`: `externalsecrets`, `secretstores`, `pushsecrets`, `list`
- `apps`: `deployments`, `statefulsets`, `daemonsets`, `replicasets`, `list`
- `batch`: `jobs`, `cronjobs`, `list`
- core: `pods`, `list`
- core: `events`, `list` and `watch`, in a rule of its own. Rotaseer keeps only the time of the latest ESO `Updated` event per ExternalSecret. Event messages can carry provider errors, so they are never kept.

ClusterRole, `list` only: `external-secrets.io` `clustersecretstores` and `clusterexternalsecrets`.

Not granted: `secrets`, `configmaps`, `nodes`, `serviceaccounts`, `get`, `watch` on anything but events, and every write verb. `scripts/check-chart-rbac.sh` checks this on the rendered chart in CI.

## Planned IAM policy

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": [
        "secretsmanager:ListSecrets",
        "secretsmanager:DescribeSecret",
        "secretsmanager:ListSecretVersionIds"
      ],
      "Resource": "*"
    },
    {
      "Effect": "Deny",
      "Action": [
        "secretsmanager:GetSecretValue",
        "secretsmanager:BatchGetSecretValue"
      ],
      "Resource": "*"
    }
  ]
}
```

## Assumption

Credentials in configured namespaces are referenced through Secrets, not written as literals in workload env values or ESO templates. Kubernetes returns whole objects, so the collector cannot stop those bytes from reaching it. If that is not acceptable, do not grant these permissions until namespace policy enforces it.

## Checks

- CI greps the rendered chart for `secrets` and for any verb other than `list`.
- Tests put sentinel values in ignored fields and check they never reach the snapshot or the findings.
- The Kind smoke test checks that no provider value appears in any response.
