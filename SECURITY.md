# Security policy

## What reads values

Rotaseer has two cluster components from one image, each with its own ServiceAccount.

- **The controller reads secret values.** It calls the providers, writes Kubernetes Secrets in the listed namespaces, and can restart workloads with rollout Auto. On Secrets it has `get`, `create`, `update` and `patch`, never `list` or `watch`. It writes only Secrets that carry its `rotaseer.io/managed-by=rotaseer` label and an owner reference to the SyncedSecret. Treat it with the same care as ESO or any other sync engine.
- **The server never sees values.** It has no RBAC on Secrets and uses `get`, `list` and `watch` only.

The full list of permissions and the blast radius are in [docs/threat-model.md](docs/threat-model.md).

## Safe use

- List only the namespaces that need sync. There is no all namespaces mode.
- Allow only trusted users to create SecretSources, ClusterSecretSources and SyncedSecrets. A SyncedSecret can read any key its source reaches, and a SecretSource can use the cloud identity of any ServiceAccount in its namespace.
- Scope the cloud identities used by sources to the keys they need.
- Set `controller.rollout.auto=false` if the controller must not touch workloads.
- The dashboard and the read API have no login, even with dashboard actions on. Sign in protects only the changes. Reach the server through `kubectl port-forward` or another private path, and add a NetworkPolicy on a shared cluster. Do not put it behind a public Ingress or LoadBalancer.
- The age identity in the public demo is public. Never encrypt real data to it.

## Data handling

- Values and hashes of values never go into status, annotations, events, logs or the API. The `rotaseer.io/synced-versions` annotation and `status.syncedVersions` hold provider version ids only.
- Provider errors keep the category, the provider, the operation, the key and fixed text written by Rotaseer. The provider's error text is never shown.
- The server projects objects into small internal types and drops raw objects. From a source spec it keeps only the provider type, where it points and the auth method name.
- Snapshots and change history live in memory only.

Kubernetes RBAC works per resource, not per field. Listing a Deployment, Pod or ExternalSecret returns the whole object, including any inline env or template values. The server ignores those fields but cannot stop the bytes from reaching it. Do not deploy it in namespaces that write credentials as literals.

## Evidence limits

`Ready=True` on a SyncedSecret means the controller wrote the version in `status.syncedVersions`. It does not prove that a workload loaded the new value or that the app authenticated with it. That is why consumers get grades, and only grade A includes an app check.

## Testing status

The AWS, Azure, Vault and GCP providers are tested against fake servers only. Run them in a test environment before you rely on them.

## Reporting

Do not commit kubeconfigs, service account tokens, cloud credentials, age identities, real secret values or cluster dumps. Report security issues privately through the Security tab of this repo.
