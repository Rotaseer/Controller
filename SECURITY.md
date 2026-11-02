# Security policy

## Safe use

Rotaseer has no authentication and no tenant boundary. Keep it on localhost during development. In a cluster, expose it only through the ClusterIP Service and a port-forward or another private path. Do not put it behind a public Ingress or LoadBalancer.

## Access

Rotaseer uses the `list` verb, and `watch` only on `events`. It has no access to `secrets`, `configmaps`, `nodes` or `serviceaccounts`, no `get`, and no write verbs. From events it keeps only the time of the latest ESO `Updated` event per ExternalSecret, never the message. The full list of resources is in [docs/threat-model.md](docs/threat-model.md).

It does not call AWS today. When AWS metadata is added, the IAM policy will allow only ListSecrets, DescribeSecret and ListSecretVersionIds, with an explicit Deny on GetSecretValue and BatchGetSecretValue.

## Data handling

- Objects are projected into small internal types. Raw objects are not cached or returned.
- From store specs only the provider type and AWS region are kept.
- Provider config and condition messages never reach the API or the logs.
- Errors are mapped to generic categories before they are logged or returned.
- Snapshots and a 50-entry change history live in memory only.

Kubernetes RBAC works per resource, not per field. Listing a Deployment, Pod or ExternalSecret returns the whole object, including any inline env or template values. Rotaseer ignores those fields but cannot stop the bytes from reaching it. Do not deploy it in namespaces that write credentials as literals.

## Evidence limits

`Ready=True` means ESO reconciled. It does not prove that a workload loaded the new value or that the app authenticated with it. That is why consumers get grades, and only grade A includes an app check.

## Reporting

Do not commit kubeconfigs, service account tokens, cloud credentials, real secret values or cluster dumps. Report security issues privately to the maintainers.
