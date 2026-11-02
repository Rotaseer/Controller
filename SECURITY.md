# Security policy

## Scope and safe use

This is a read-only local proof of concept. It has no authentication, authorization layer for browser users, or tenant boundary. Keep it bound to localhost during development. In a cluster, expose it only through a ClusterIP Service and a trusted port-forward or equivalent private path. Do not publish it through a public Ingress or LoadBalancer.

## Kubernetes access

The collector polls only explicitly configured namespaces and the cluster-scoped ESO `ClusterSecretStore` resource. The initial least-privilege policy uses `list` only for:

- `external-secrets.io`: `externalsecrets`, `secretstores` in each configured namespace.
- `external-secrets.io`: `clustersecretstores` cluster-wide.
- `apps`: `deployments`, `statefulsets`, `daemonsets`, `replicasets` in each configured namespace.
- `batch`: `jobs`, `cronjobs` in each configured namespace.
- Core API: `pods` in each configured namespace.

The service does not request `secrets`, `configmaps`, `events`, `nodes`, or `serviceaccounts`; it does not use `get` or `watch`, write verbs, cluster-admin, or cloud provider credentials.

## Data handling

- ESO and built-in Kubernetes objects are normalized into explicit DTOs.
- Raw objects are not retained in a shared cache or returned by the API.
- Provider configuration and condition `message` fields are not copied to API output or logs.
- Errors are mapped to generic categories before being logged or returned.
- Snapshots and a 50-entry recent-change history exist only in process memory.
- No telemetry, external callback, persistence layer, Secret lookup, rotation, or restart is implemented.

Kubernetes RBAC is resource-level. Listing a Deployment, Pod, or ExternalSecret returns the full authorized object, including any inline environment or template values. The collector ignores those fields, but cannot prevent their bytes from reaching the process. This POC assumes configured namespaces do not embed credentials as plain workload environment values or ESO template literals. If that assumption is unacceptable, do not deploy this discovery design until namespace policy or the architecture changes.

The application never asks Kubernetes for core Secret objects, because an API read would expose their data regardless of whether the application intended to use only metadata.

## Evidence limits

`Ready=True` means ESO reports successful reconciliation. It does not prove the target Secret contents, that a running workload received a changed value, that the application reloaded it, or that authentication with it succeeded. Pod start times after a refresh are temporal evidence only.

## Reporting

Do not commit kubeconfig files, service-account tokens, cloud credentials, real Secret values, or unredacted cluster dumps. Report suspected security issues privately to the repository maintainers.
