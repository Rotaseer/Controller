# Architecture

Rotaseer is one binary, `rotaseer`, built into one image. It replaces External Secrets Operator (ESO): it syncs secrets from cloud stores into Kubernetes Secrets, shows them in one dashboard, and encrypts secret files locally. The product decisions behind it are in [decision.md](decision.md). The security view is in [threat-model.md](threat-model.md).

## Components

| Component | Command | Runs as | Reads values | Writes |
|---|---|---|---|---|
| Sync controller | `rotaseer controller` | Deployment with its own ServiceAccount | Yes, from providers | Kubernetes Secrets it owns, status of its CRDs, events, and the pod template annotation of consumers with rollout Auto |
| Server (API and dashboard) | `rotaseer server` | Second Deployment, same image, its own ServiceAccount | No | Nothing, unless dashboard actions are on. Then it writes as the signed in person |
| CLI | `rotaseer keygen`, `encrypt`, `decrypt`, `edit`, `convert`, `get-versions`, `put` | Your laptop or CI | `decrypt` and `edit` read local files. `put` writes to a provider. `get-versions` reads metadata only | Local files, and remote versions with `put` |

`cmd/rotaseer/main.go` handles `controller` and `server`. The CLI is a separate binary in [Rotaseer/CLI](https://github.com/Rotaseer/CLI), described in its [cli.md](https://github.com/Rotaseer/CLI/blob/main/docs/cli.md).

```mermaid
flowchart LR
  subgraph Cloud
    P[AWS SM, Azure KV, Vault KV v2, GCP SM]
  end
  subgraph Cluster
    C[rotaseer controller]
    S[Kubernetes Secrets]
    W[Workloads]
    CR[SecretSource, ClusterSecretSource, SyncedSecret]
    E[Synced events]
    V[rotaseer server]
  end
  UI[Dashboard]
  CLI[rotaseer CLI]

  P -->|values and version ids| C
  CR --> C
  C -->|writes| S
  C -->|status and events| CR
  C --> E
  C -->|restarted-at, rollout Auto| W
  S --> W
  CR -->|metadata only| V
  E --> V
  W -->|pods and rollout state| V
  V --> UI
  CLI -->|put, get-versions| P
```

## CRDs

API group `rotaseer.io`, version `v1alpha1`. Go types are in `api/v1alpha1`, the CRD files in `deploy/helm/rotaseer/crds`. A Go test checks the CRD schemas against the Go types in both directions.

### SecretSource and ClusterSecretSource

`SecretSource` is namespaced. `ClusterSecretSource` is cluster scoped and can be used from any listed namespace. Both have `spec.provider` with exactly one provider and exactly one auth method, and `status.conditions` with `Ready`.

| Provider | Fields | Auth |
|---|---|---|
| `aws` | `region` | `serviceAccount: {name}` or `secretRef: {name, accessKeyIDKey, secretAccessKeyKey}` |
| `azure` | `vaultURL` (https) | `workloadIdentity: {serviceAccount}` or `clientSecretRef: {name, tenantIDKey, clientIDKey, clientSecretKey}` |
| `vault` | `server`, `mount` (KV v2 mount, default `secret`) | `kubernetes: {role, mountPath, serviceAccount}` or `tokenSecretRef: {name, key}` |
| `gcp` | `projectID` | `workloadIdentity: {serviceAccount}` or `serviceAccountKeyRef: {name, key}` |
| `fake` | `data: [{key, value, version}]` | None |

The auth Secrets and ServiceAccounts of a SecretSource live in its namespace. Refs have no namespace field, so those of a ClusterSecretSource live in the controller namespace (`--auth-namespace`, set from `POD_NAMESPACE` by the chart).

### SyncedSecret

| Field | Meaning |
|---|---|
| `spec.sourceRef` | `kind` (`SecretSource` or `ClusterSecretSource`) and `name` |
| `spec.refreshInterval` | Duration, default `1h`, at least `10s` |
| `spec.target.name` | The Secret to write. Defaults to the SyncedSecret name. It cannot change, because the old Secret would stay behind with a stale value |
| `spec.data[]` | `secretKey` and `remoteRef` with `key`, optional `property` (a top level field of a JSON value, or a dotted path into nested objects when no top level field has that name) and optional `version` (a pin) |
| `spec.dataFrom[]` | `key` of a JSON object. Each field becomes one Secret key |
| `spec.rollout.strategy` | `Auto` or `Manual`, default `Manual` |
| `status.conditions` | `Ready`, with a reason such as `Synced`, `TargetNotOwned` or a provider error category |
| `status.syncedVersions[]` | `key`, `version`, `syncedAt`: the provider version id held for each remote key |
| `status.lastSyncTime`, `lastChangeTime`, `observedGeneration` | When the last sync ran, when the data last changed, and the generation it ran for |
| `status.lastForceSync` | The last `rotaseer.io/force-sync` value handled, so a status write cannot cause a second sync |

The CRDs reject an object with no provider or two, no auth or two, a refresh under 10s, or neither `data` nor `dataFrom`.

## Sync

One sync of a SyncedSecret:

1. Read the source and the target Secret by name. A Secret that exists without the `rotaseer.io/managed-by=rotaseer` label and an owner reference to this SyncedSecret is never touched, and the SyncedSecret reports `TargetNotOwned`.
2. Skip the provider calls when nothing is due: same generation, no new `rotaseer.io/force-sync` value, Ready, the refresh interval has not passed, and the Secret and the source are as the last sync left them.
3. Build the provider from the source spec and its credentials. Read each remote key and version once. Apply `dataFrom` first, then `data`. `property` is applied after the read, the same way for every provider.
4. Create or update the Secret with the label, the owner reference and the annotation `rotaseer.io/synced-versions`, a JSON map of remote key to provider version id, for example `{"prod/orders-db":"v2"}`.
5. Write status. Requeue at the refresh interval, or within 30s after a failure.
6. On a value change, emit a `Synced` event with the version ids and the workloads it restarted. A new failure emits `SyncFailed` once.

Change detection compares the new data with the current Secret data in memory. Values and hashes of values never go into status, annotations, events or logs.

The controller never lists or watches Secrets. RBAC cannot scope those verbs to a label, so the chart grants only `get`, `create`, `update` and `patch`. A deleted or edited managed Secret is repaired on the next sync, not at once.

Force a sync now:

```sh
kubectl annotate syncedsecret NAME --namespace NS rotaseer.io/force-sync="$(date +%s)" --overwrite
```

Each source is checked every 5 minutes, or 30s after a failure. Ready is `Reachable` when the provider has a cheap check and it passed, `Configured` when it has none, or a reason from the error category.

## Rollout

With `spec.rollout.strategy: Auto`, a value change restarts the consumers of the target Secret:

- The controller lists Deployments, StatefulSets and DaemonSets in the SyncedSecret namespace and finds the ones that read the Secret, with the same extraction code the server uses (`internal/workloads`). Env, envFrom and volumes count. Image pull Secrets do not.
- It patches `rotaseer.io/restarted-at` (RFC3339) on each pod template, the same way `kubectl rollout restart` does.
- It names those workloads in the `Synced` event.
- A new Secret restarts nothing.

Each data change also sets `rotaseer.io/pending-change` on the managed Secret, in the same write as the new data. It holds `created` or the RFC3339 time of the change, never a value. The controller clears it only after the status write, the `Synced` event and, for `Auto`, every workload patch have worked. While it is set, the next pass runs at once, and a failed patch is tried again after 30s. A retry uses the same `restarted-at` time, so a workload that was already patched does not restart twice.

This needs the chart value `controller.rollout.auto=true`, the default. It adds `list` and `patch` on those three workload kinds in each listed namespace, and passes `--allow-rollout` to the controller. With it off, `Auto` emits a `RolloutDisabled` event and restarts nothing. The server does not know the controller setting, so the plan still drops the restart and wait steps for a workload whose SyncedSecrets all use `Auto`, and adds a note that names the `RolloutDisabled` fallback. Jobs, CronJobs and bare Pods are never restarted.

## Providers

Every provider implements one interface in `pkg/provider`:

```go
type Provider interface {
	Get(ctx context.Context, ref Ref) (Value, error)            // Value{Data, Version}
	Describe(ctx context.Context, key string) (Metadata, error) // versions and dates only
	Put(ctx context.Context, key string, data []byte) (version string, err error)
}
```

`Get` returns the raw value and a version id. `Describe` never reads a value. `Put` is used by the CLI only. `providers.Default()` registers all five providers. A credentials resolver reads the referenced auth Secret, ServiceAccount annotations and ServiceAccount tokens through the controller's client, without a cache.

| Provider | Get | Describe | Put | Version id | Check |
| --- | --- | --- | --- | --- | --- |
| `aws` | `GetSecretValue` | `DescribeSecret` and `ListSecretVersionIds` | `PutSecretValue`, or `CreateSecret` when the secret is missing | `VersionId` | STS `GetCallerIdentity` |
| `azure` | `GetSecret` | list secret versions | `SetSecret` | the version part of the secret id | get a Key Vault token |
| `vault` | `GET <mount>/data/<key>` | `GET <mount>/metadata/<key>` | `POST <mount>/data/<key>`, a JSON object | KV version number | `auth/token/lookup-self` |
| `gcp` | `versions/<v>:access` | `secrets.get` and `versions.list` | `addVersion`, or create with automatic replication | version number | get an access token |
| `fake` | from `spec.provider.fake.data` | same | appends to `spec.provider.fake.data` of the source in the cluster, see below | the `version` field | always passes |

Version pins in `remoteRef.version`:

- `aws`: `AWSCURRENT`, `AWSPREVIOUS`, `AWSPENDING` and anything that starts with `stage:` are stage labels. Anything else is a version id.
- `azure`: the 32 character version id.
- `vault`: the version number. Deleted and destroyed versions are not found.
- `gcp`: a version number, an alias or `latest`.

The plan treats `AWSCURRENT` on aws and `latest` on gcp as not pinned, because they follow the current version.

A fake source keeps its values in the source object. `rotaseer put` to a fake source by name appends the new version to that object in the cluster, which needs `update` on it. A put through a fake source file is refused, because the new version would be lost. Fake sources are for demos and tests only.

Auth:

- `aws.auth.secretRef` reads an access key pair from the Secret. `aws.auth.serviceAccount` reads the `eks.amazonaws.com/role-arn` annotation of that ServiceAccount, asks the API server for a token with audience `sts.amazonaws.com` and calls `AssumeRoleWithWebIdentity`. When the annotation is missing, a ClusterSecretSource uses the controller's own default chain (IRSA or EKS Pod Identity). A namespaced SecretSource gets an error instead, so a tenant cannot borrow the controller identity.
- `azure.auth.clientSecretRef` reads the tenant id, client id and client secret from the Secret. `azure.auth.workloadIdentity` reads `azure.workload.identity/client-id` and `azure.workload.identity/tenant-id` from the ServiceAccount (the tenant falls back to `AZURE_TENANT_ID` of the controller) and exchanges a token with audience `api://AzureADTokenExchange`.
- `vault.auth.tokenSecretRef` reads a token from the Secret. `vault.auth.kubernetes` logs in at `auth/<mountPath>/login` (default `kubernetes`) with a token for the named ServiceAccount. The token has audience `vault`, set by the chart value `controller.vault.audience`, so it is not valid against the Kubernetes API. Set the same `audience` on each Vault role. The audience is a controller setting and not part of the source, so a source author cannot ask for a token with the Kubernetes API audience. The Vault token from a login is reused for each source until two thirds of its lease have passed, or until Vault refuses it, so syncs do not pile up tokens and leases in Vault.
- `vault.server` must be https. The chart value `controller.vault.allowHTTP=true` (controller flag `--allow-http-vault`, CLI flag `--allow-http-vault`) accepts plain http for a dev Vault. Redirects are never followed, so the Vault token and the login body stay on the configured host.
- `gcp.auth.serviceAccountKeyRef` reads a service account key from the Secret. Only keys of type `service_account` that use the Google token endpoint are accepted, so a key cannot point the controller at another host or run a command. `gcp.auth.workloadIdentity` uses the controller's application default credentials and is only allowed on a ClusterSecretSource.

Errors have a category: `not_found`, `unauthorized`, `unavailable` or `invalid`. The message holds the provider, the operation, the key and at most a status or error code. Provider error text is never shown, because it can echo request data.

The four cloud providers are tested against fake HTTP servers and fake transports only. None has been run against the real service yet.

## Server data flow

```mermaid
flowchart LR
  K8s[Kubernetes API]
  C[Collector]
  S[In-memory snapshot]
  G[Credential grouping]
  P[Plan rules]
  VF[Verifier]
  API[Read-only REST API]
  UI[React dashboard]

  K8s --> C --> S --> G --> P --> API --> UI
  G --> VF --> API
```

1. The collector lists Rotaseer, ESO and workload objects on a timer (`--refresh-interval`, 30s by default), in the listed namespaces only. After a change applied from the dashboard it runs every 3s for 2 minutes, so the dashboard can follow the sync and the rollout. Two event trackers list and watch core events: one for `Synced` events on SyncedSecrets, one for ESO `Updated` events.
2. Each object is projected into a small internal type right away. Raw objects are not cached. From a source or store spec it keeps only the provider type, where it points (region, vault URL, server and mount, or project) and the auth method name. Fake data, auth Secret names and condition messages are never read.
3. The collector reads:
   - SecretSources and ClusterSecretSources: provider, location, auth method name, Ready state.
   - SyncedSecrets: source, target, `data` and `dataFrom` keys, refresh interval, rollout strategy, Ready state, `syncedVersions`, `lastSyncTime` and `lastChangeTime`. Also `managedBy` (Argo CD, Flux or Helm), read from the labels and annotations of the SyncedSecret or ExternalSecret itself.
   - ESO objects for the import view (see below).
   - Deployments, StatefulSets, DaemonSets, Jobs, CronJobs and bare Pods, with how they read each Secret (env, envFrom, volume, subPath).
   - Per workload: the oldest and newest Ready pod start, rollout completion, running Jobs, the `rotaseer.io/restarted-at` annotation.
   - Workload annotations: Reloader, `rotaseer.io/reload` (hot or restart) and `rotaseer.io/verify`.
4. Collection is degraded when the `rotaseer.io/v1alpha1` API is missing or partial. A cluster without ESO is healthy, and the import view is empty.
5. Credentials are grouped across namespaces, and each one gets a plan and, when a rotation was seen, a verification.

The dashboard shows the secrets that SyncedSecrets and ExternalSecrets reference in the listed namespaces. The server never calls a provider, so a remote key that nothing syncs does not appear.

The snapshot, a 50-entry change history, the latest `Updated` time per ExternalSecret, the last 4 `Synced` events per SyncedSecret and the versions seen on earlier passes live in memory. A restart clears them. Events expire from the API server after about 1h, so the trackers keep what they saw for as long as the process runs, up to 10000 entries, oldest dropped first.

## What a credential is

A credential is one remote value in one store. It is not a SyncedSecret or an ExternalSecret. Each credential has an origin.

- `rotaseer`: read by SyncedSecrets. The key is the provider type, its location (AWS region, Azure vault URL, Vault server and mount, or GCP project) and the remote key. SyncedSecrets in different namespaces that read the same key from the same place share one credential, even through different sources. Fake sources hold their own data, so each fake source is its own location.
- `eso`: read by ExternalSecrets. The key is provider, region, store reference and `remoteRef.key`.
- The ID is 16 lowercase base32 characters from a sha256 of the canonical key.
- Every SyncedSecret or ExternalSecret entry that reads the key is a binding. A binding leads to a target Secret name, and from there to the workloads that read that Secret. A SyncedSecret binding also carries its rollout strategy, the provider version it holds, when it synced that version, and the version it held before when that is known.
- Each consumer lists the pods of its workload, at most 50, with name, phase, readiness, restart count, start time and a waiting reason such as `CrashLoopBackOff`. The dashboard compares the start time with the time the Secret got its version, so it can show which pods still run with an older value.

## Plan rules

Rules run per binding and per consumer. The credential takes the worst verdict, in this order: BLOCKED, UNKNOWN, NEEDS_STEPS, SAFE.

| Rules | When | Result |
|---|---|---|
| R1 to R4 | Sync failing or source not Ready, `TargetNotOwned`, a version pin, and for ESO also `CreatedOnce`, a zero refresh interval or a PushSecret producer | BLOCKED, with a `fix` step |
| R5 | A missing source, a SyncedSecret with no status yet, `dataFrom.find`, an unknown sync state, or a CSI consumer | UNKNOWN |
| R6, R7 | Every SyncedSecret, and `Periodic` or `OnChange` ExternalSecrets | NEEDS_STEPS, with a `force_sync` step. For a SyncedSecret it sets `rotaseer.io/force-sync` |
| R8, R9, R11 | env, envFrom, subPath, or a volume with no hot hint | NEEDS_STEPS, with a `restart` step. A Deployment, StatefulSet or DaemonSet whose SyncedSecrets all use rollout Auto gets no restart and no wait step, only a note that names the `RolloutDisabled` fallback |
| R10 | Volume with `rotaseer.io/reload=hot` | NEEDS_STEPS, with `wait_propagation` then `verify` |
| R12 | Bare Pod or running Job that reads env or subPath | BLOCKED for that consumer |
| R13 | CronJob, or a finished Job | A note only |
| R15 | Consumers in several namespaces | Steps are ordered per namespace |
| R16 | No bindings | SAFE, with `rotate_remote` and `retire` only |

The step kinds run in this order: `fix`, `rotate_remote`, `force_sync`, `restart`, `wait_propagation`, `verify`, `retire`. Each step has a target, the exact command and a reason. Rotaseer prints the commands. A human runs them.

For a Rotaseer credential:

- `rotate_remote` is `rotaseer put --source <Kind>/<name> [--namespace <ns>] -f new-value.json <key>`.
- `force_sync` is `kubectl annotate syncedsecret <name> rotaseer.io/force-sync=$(date +%s) --overwrite -n <ns>`.
- `retire` uses the provider command that can be undone: remove the AWSPREVIOUS stage, disable the Azure or GCP version, or `vault kv delete -versions`.

## Verification

The verifier in `internal/verify` is a pure function. It takes T0, the sync evidence per binding, the pod observations and the soak time, and returns a rotation state, a proof per consumer and a retire decision.

| Grade | Meaning |
|---|---|
| A | Adopted, and the `rotaseer.io/verify` URL returned 2xx afterwards |
| B | The oldest Ready pod started after the sync and the rollout is complete. A `rotaseer.io/restarted-at` or Reloader restart after the sync also counts |
| C | Volume consumer, the propagation window has passed, the app reload is not proven |
| D | Pending sync, pending restart, a failed check, or only weak sync proof |

Rotation states are `PENDING_SYNC`, `SYNCED`, `CONSUMERS_PENDING`, `VERIFIED`, `RETIRE_READY` and `STALLED`.

Rotaseer credentials are graded from exact provider versions:

- Each binding holds one provider version, from SyncedSecret `status.syncedVersions`. The newest synced version is the new version. T0 is the earliest time a SyncedSecret synced it.
- A SyncedSecret on another version is `pending_sync`, and its proof says "still holds version X, not Y".
- The old version is the one a SyncedSecret held before, from its `Synced` events or from an earlier collection pass, or the version a lagging SyncedSecret still holds.
- A rotation exists only when some binding changed version, or bindings hold different versions. A first sync is not a rotation. For a provider without version ids, a `Synced` event marks the rotation.
- Consumers are graded with the same rules as before. The `rotaseer.io/restarted-at` annotation and the restarts named in `Synced` events are added as evidence.
- Retire is recommended when every consumer is at grade B or better and the soak time (24h by default) has passed since the last adoption. Access to the old version is a note, not a blocker, because the server knows the version every SyncedSecret holds. Readers outside the listed namespaces are not seen, and the note says so.

The `rotaseer.io/verify` URL is not called yet, so live grades stop at B. Rotaseer never deletes a version.

`GET /api/v1/credentials/{id}/rotation` returns the result. The public demo uses the same verifier to build its fixture.

## ESO import view

ESO objects stay visible while a cluster moves over. The server lists them read-only and marks their credentials with origin `eso`.

- It reads ExternalSecrets (`data[].remoteRef`, per-entry `sourceRef.storeRef`, `dataFrom.extract` and `dataFrom.find`, refresh policy and interval, sync state), SecretStores and ClusterSecretStores (provider type, region, Ready), ClusterExternalSecrets as parents, and PushSecrets as producers.
- `dataFrom.find` cannot be resolved without provider access, so those credentials are marked `unresolved_find`.
- A rotation is the group of latest ESO `Updated` events across the credential's ExternalSecrets within a window of the newest one: the largest refresh interval plus 15 minutes, with 1h for an empty or zero interval and 30 minutes as the floor. `status.syncedResourceVersion` is not used, because it did not change when the value changed in the day-30 trial.
- ESO gives no provider version, so `newVersion` and `oldVersion` are empty, and old version access blocks retire.
- For an ExternalSecret owned by a ClusterExternalSecret, the force sync and refresh fixes patch the parent once, because the parent removes annotations set on its children.
- Each ESO credential gets a note with the migration command: `kubectl get externalsecret <n> -n <ns> -o yaml | rotaseer convert eso -`.

`rotaseer convert eso` does the conversion offline. What it maps and what it reports is in [cli.md](https://github.com/Rotaseer/CLI/blob/main/docs/cli.md#convert-eso).

## Dashboard actions

With `--actions` (chart value `server.actions.enabled`) the server adds:

| Route | What it does |
|---|---|
| `GET /auth/login`, `GET /auth/callback` | OIDC authorization code flow with PKCE |
| `POST /auth/logout` | Clears the session. Needs the CSRF header |
| `GET /api/v1/me` | Whether actions are on, and the signed in user, groups and CSRF token |
| `POST /api/v1/actions` | `{"action": "sync", "restart" or "apply", "kind", "namespace", "name", "dryRun"}`, plus `manifest`, `resourceVersion` and `takeOver` for apply |
| `GET /api/v1/manifest?kind=&namespace=&name=` | An editable SyncedSecret or SecretSource as YAML, read as the person, without status |

`sync` sets `rotaseer.io/force-sync` on a SyncedSecret, or `force-sync` on an ExternalSecret. `restart` sets `kubectl.kubernetes.io/restartedAt` on the pod template of a Deployment, StatefulSet or DaemonSet, like `kubectl rollout restart`. Both are merge patches sent as the person, with field manager `rotaseer-dashboard`, and only in the watched namespaces. `apply` is a server-side apply of a SyncedSecret or SecretSource manifest; the dry run returns a line diff and the resource version, and the real apply must send that version back. The outcome is `allowed` (dry run passed), `applied`, `unchanged`, `conflict`, `forbidden`, `not_found`, `invalid` or `failed`. Without `--actions`, `/api/v1/me` answers `{"actions": false, "signedIn": false}` and the other routes do not exist.

## Read-only API

All routes are `GET`. List routes take `search`, `namespace`, `limit` (1 to 200) and `offset`, and return `items`, `count`, `total` and `observedAt`. The full table is in the [README](../README.md#api).

- `/api/v1/sources`: provider, location, mount, auth method name, `ready` (`True`, `False` or `Unknown`), reason and the number of SyncedSecrets that use it. Never auth material.
- `/api/v1/secrets`: source, source provider, target, `keyCount`, `dataFromCount`, remote keys, refresh interval, rollout, `ready`, reason, `lastSyncTime`, `lastChangeTime`, `syncedVersions` and `managedBy`. Version ids, never values.
- `/api/v1/credentials`, `/api/v1/credentials/{id}`, `/plan` and `/rotation`. Each item has `origin`.
- `/api/v1/credentials/details`: every credential in full, paged like the lists. The dashboard list pages read pods and rollout from it in one request instead of one per credential.
- `/api/v1/settings`, `/api/v1/health`, and the older ExternalSecret, workload, findings and dependency routes.

## Demo

`cmd/demo-fixture` runs the real grouping, plan, verifier, encryption and convert code on the fictional Northwind Pay cluster and writes `src/demo/fixture.json` in the Rotaseer/UI repo, which the frontend loads.

- Four sources: `aws-prod`, `gcp-analytics`, `vault-platform` and `ledger/ledger-keyvault` (Azure, not Ready with `Unauthorized`).
- 8 SyncedSecrets in 8 namespaces, and one credential imported from ESO, `legacy/partner-webhook`.
- The story rotates `prod/orders-db` with exact AWS versions:

| Step | State | checkout-api | invoice-worker |
|---|---|---|---|
| 1 plan | no rotation | | |
| 2 `rotaseer put` | PENDING_SYNC | D | D |
| 3 sync (checkout Auto, billing Manual) | CONSUMERS_PENDING | A | D, pending restart |
| 4 manual restart | VERIFIED | A | B |
| 5 retire | RETIRE_READY | A | B |

- The `cli` section encrypts and decrypts a sample file with a public demo age key, and converts sample ESO manifests.

## Built now and next

Built now:

- The sync controller, the five providers, the CRDs and the chart with separate RBAC for the controller and the server.
- The CLI: keygen, encrypt, decrypt, edit, convert eso, get-versions and put.
- Inventory, plans and verification over SyncedSecrets, with the ESO import view.
- The demo fixture.

Next:

1. Run each cloud provider against the real service, starting with Vault on k3d.
2. Keep one provider client per source between syncs, so AWS STS and Vault logins do not happen on every sync.
3. Vault TLS and Enterprise namespace settings, GCP regional endpoints.
4. Persistence of rotations, events and pod observations.
5. The opt-in app check for grade A, and signed receipts.

## Versions

The ESO import view reads `external-secrets.io/v1` and PushSecret as `v1alpha1`, tested against ESO v2.14.0. If the expected ESO API is missing, the API reports a partial capability instead of guessing.
