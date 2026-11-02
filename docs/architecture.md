# Architecture

Rotaseer is a read-only service that runs in one Kubernetes cluster. It answers one question for one production credential: can I rotate it now, and did every consumer pick up the new version? It never reads secret values. The product decision behind this design is in [decision.md](decision.md).

## What a credential is

A credential is one remote value in one store. It is not an ExternalSecret.

- The key is provider, region, store reference and `remoteRef.key`.
- The ID is 16 lowercase base32 characters from a sha256 of `provider|region|storeRef|key`. Once AWS metadata is connected, the ARN will replace this.
- Every ExternalSecret data entry that reads the key is a binding. A binding leads to a target Secret name, and from there to the workloads that read that Secret.
- A PushSecret that writes the key is a producer.
- `dataFrom.find` cannot be resolved without AWS, so those credentials are marked `unresolved_find`.

## Data flow

```mermaid
flowchart LR
  K8s[Kubernetes API]
  C[Collector]
  S[In-memory snapshot]
  G[Credential grouping]
  P[Plan rules]
  API[Read-only REST API]
  UI[React dashboard]

  K8s --> C --> S --> G --> P --> API --> UI
```

1. The collector lists ESO and workload objects on a timer, in the configured namespaces only. It uses the `list` verb and nothing else.
2. Each object is projected into a small internal type right away. Raw objects are not cached. From a store spec it keeps only the provider type and the AWS region.
3. The collector reads:
   - ExternalSecrets: `data[].remoteRef`, per-entry `sourceRef.storeRef`, `dataFrom.extract` and `dataFrom.find`, refresh policy and interval, sync state.
   - SecretStores and ClusterSecretStores: provider type, region, Ready state.
   - ClusterExternalSecrets as the parent of the ExternalSecrets they create.
   - PushSecrets as producers.
   - Deployments, StatefulSets, DaemonSets, Jobs, CronJobs and bare Pods, with how they read each Secret (env, envFrom, volume, subPath).
   - Per workload: the oldest and newest Ready pod start, rollout completion, running Jobs.
   - Workload annotations: Reloader, `rotaseer.io/reload` (hot or restart) and `rotaseer.io/verify`.
4. If the ClusterExternalSecret or PushSecret CRDs are missing, collection still succeeds.
5. Credentials are grouped across namespaces, and each one gets a plan.

The snapshot and a 50-entry change history live in memory. A restart clears them.

## Plan rules

Rules run per binding and per consumer. The credential takes the worst verdict, in this order: BLOCKED, UNKNOWN, NEEDS_STEPS, SAFE.

| Rules | When | Result |
|---|---|---|
| R1 to R4 | Sync failing or store not Ready, `CreatedOnce` or a zero refresh interval, a version pin, a PushSecret producer | BLOCKED, with a `fix` step |
| R5 | `dataFrom.find`, a missing store, an unknown sync state, or a CSI consumer | UNKNOWN |
| R6, R7 | `Periodic` or `OnChange` refresh | NEEDS_STEPS, with a `force_sync` step |
| R8, R9, R11 | env, envFrom, subPath, or a volume with no hot hint | NEEDS_STEPS, with a `restart` step. With Reloader it is marked automatic |
| R10 | Volume with `rotaseer.io/reload=hot` | NEEDS_STEPS, with `wait_propagation` then `verify` |
| R12 | Bare Pod or running Job that reads env or subPath | BLOCKED for that consumer |
| R13 | CronJob, or a finished Job | A note only |
| R15 | Consumers in several namespaces | Steps are ordered per namespace |
| R16 | No bindings | SAFE, with `rotate_remote` and `retire` only |

R14 (single-user rotation warning) needs AWS metadata and is skipped for now.

Each step has an order, a kind, a target, the exact command and a reason. The kinds run in this order: `fix`, `rotate_remote`, `force_sync`, `restart`, `wait_propagation`, `verify`, `retire`. Rotaseer prints the commands. A human runs them.

With these rules SAFE only happens when nothing reads the credential, because every binding needs a force sync.

## Verifier and grades

The verifier in `internal/verify` is a pure function. It takes T0, the ESO `Updated` time per ExternalSecret, the pod observations and the old version's last access, and returns a rotation state, a proof per consumer and a retire decision.

| Grade | Meaning |
|---|---|
| A | Adopted, and the `rotaseer.io/verify` URL returned 2xx afterwards |
| B | The oldest Ready pod started after the update and the rollout is complete. A Reloader restart after the update also counts |
| C | Volume consumer, the propagation window has passed, the app reload is unproven |
| D | Pending sync, pending restart, a failed check, or only weak sync proof (`refreshTime` with no `Updated` event) |

Rotation states are `PENDING_SYNC`, `SYNCED`, `CONSUMERS_PENDING`, `VERIFIED`, `RETIRE_READY` and `STALLED`.

Retire is recommended only when every consumer is at grade B or better, the soak time (24h by default) has passed since the last adoption, and the old version was not accessed after the adoption day. Rotaseer never deletes a version.

The verifier is not wired to live data yet. It needs the event watcher. The public demo uses it to build its fixture.

The demo does not use `ROTASEER_DEMO` or the `/api/v1/demo` endpoints from decision.md. `cmd/demo-fixture` runs the real plan and verifier code and writes `frontend/src/demo/fixture.json`, which the frontend loads. There is no `make demo-live` target yet.

## Built now and next

Built now:

- Credential inventory, plans and the three `/api/v1/credentials` endpoints.
- The verifier and the demo fixture (`cmd/demo-fixture`).
- The older ExternalSecret, workload, findings and dependency endpoints. They work as before, and the dashboard no longer shows them.

Next, in the order of decision.md section 9:

1. AWS metadata through `ListSecrets`, `DescribeSecret` and `ListSecretVersionIds`, with GetSecretValue denied. This fills `remote`, resolves `dataFrom.find`, collapses keys by ARN and enables R14.
2. The ESO event watcher. It needs `events` list and watch, so the CI chart check must change with it.
3. Persistence of rotations, events and pod observations in SQLite on a PVC.
4. Live verification and signed receipts.

## Versions

The local demo pins ESO v2.14.0 (`external-secrets.io/v1`) and Kubernetes 1.37. PushSecret is read as `v1alpha1`. If the expected ESO API is missing, the API reports a partial capability instead of guessing.
