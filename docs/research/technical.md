# Rotaseer: technical feasibility and defensibility (track report)

Sources: the repo code at `/Users/miguel.santos/Documents/Projects/rotaseer/repo` (internal/, frontend/src, deploy/), the ESO `main` source read on 2026-11-02, and the public docs cited inline. Effort is in person-weeks (pw) of full-time work. With 4 people doing this on the side (roughly 1 FTE combined), 1 pw is about 1 calendar week.

## 0. What the code does today (verified in the repo)

- `internal/discovery/eso.go` reads only `spec.secretStoreRef`, `spec.target.name`, `refreshPolicy`, `refreshInterval`, `status.refreshTime`, `status.syncedResourceVersion` and conditions. **`spec.data[].remoteRef` and `spec.dataFrom` are never parsed.** So nothing in the code knows which remote credential an ExternalSecret points to.
- `internal/dependency/graph.go` joins by `namespace/targetSecretName` only, which gives one node per ExternalSecret. There is no node for the credential, and no grouping across namespaces.
- `collector.go` stores `LastObservedPodStart` as the **newest** pod start per workload. To prove every pod restarted you need the **oldest Ready pod** start, plus rollout completion.
- The collector polls with `list` only. It has no `watch` and no `events` permission, and it keeps nothing on disk (`state/store.go` is in memory). ClusterExternalSecret, PushSecret and generators are not collected.
- The Helm RBAC is read-only and has no `secrets` permission. That is a real trust asset and worth keeping.
- `architecture.md` itself says the runtime validation against a real ESO install (Stage 4) is still pending.

## 1. Facts that shape the design

| Fact | Source |
|---|---|
| ESO `status.refreshTime` is set on **every** successful reconcile, even when the data did not change. `syncedResourceVersion` comes from the ExternalSecret's own metadata (`GetResourceVersion(ObjectMeta)`), not from the provider version. So **neither field proves that a new provider version reached the Secret.** | ESO `pkg/controllers/externalsecret/externalsecret_controller.go` (`markAsDone`), https://github.com/external-secrets/external-secrets |
| ESO only emits an Event with reason `Updated` on the ExternalSecret when the target Secret actually changed (it returns early when the objects are equal). This is the best signal available without reading the Secret. | same file (early return when `DeepEqual`, then `recorder.Event(... ReasonUpdated ...)`) |
| Kubernetes Events are kept 1h by default (`--event-ttl` default `1h0m0s`). The `Updated` events have to be watched and saved, not polled now and then. | https://kubernetes.io/docs/reference/command-line-tools-reference/kube-apiserver/ |
| The target Secret carries `reconcile.external-secrets.io/data-hash`. Reading it needs Secret `get`/`list`, and that RBAC reveals the values. | ESO `apis/externalsecrets/v1/externalsecret_types.go`; https://kubernetes.io/docs/concepts/security/rbac-good-practices/ |
| The `refreshInterval` default is `1h0m0s`. `refreshPolicy` is one of `CreatedOnce`, `Periodic` or `OnChange`. Manual refresh works with the `force-sync` annotation. | ESO types file above; https://external-secrets.io/latest/api/externalsecret/ |
| The ESO AWS provider treats `remoteRef.version` as a VersionStage by default (`uuid/` prefix means a VersionId) and defaults to AWSCURRENT. It needs GetSecretValue, BatchGetSecretValue, DescribeSecret, ListSecrets and ListSecretVersionIds. | https://external-secrets.io/latest/provider/aws-secrets-manager/ |
| DescribeSecret does not return the value. It returns `RotationEnabled`, `LastRotatedDate`, `LastChangedDate`, `LastAccessedDate`, `NextRotationDate`, `RotationRules`, `RotationLambdaARN`, `VersionIdsToStages` and `Tags`. It needs `secretsmanager:DescribeSecret`. | https://docs.aws.amazon.com/secretsmanager/latest/apireference/API_DescribeSecret.html |
| `ListSecretVersionIds` gives a `LastAccessedDate` per version, but only to the day. | https://docs.aws.amazon.com/secretsmanager/latest/apireference/API_SecretVersionsListEntry.html |
| CloudTrail logs GetSecretValue and BatchGetSecretValue (both as `GetSecretValue`), plus the service events `RotationStarted`, `RotationSucceeded`, `RotationFailed` and `RotationAbandoned`. | https://docs.aws.amazon.com/secretsmanager/latest/userguide/cloudtrail_log_entries.html |
| Event history covers 90 days of management events. Whether GetSecretValue is classified as a management or a data event was not stated on the pages I fetched: **UNVERIFIED**. The exact `requestParameters` field names for versionStage and versionId: **UNVERIFIED** (no sample event fetched). | https://docs.aws.amazon.com/awscloudtrail/latest/userguide/logging-management-events-with-cloudtrail.html |
| Single-user rotation changes the DB password before the secret updates, and open connections are not dropped. Alternating-users rotation keeps both `user` and `user_clone` valid, and the username changes on each rotation. | https://docs.aws.amazon.com/secretsmanager/latest/userguide/rotation-strategy.html |
| Env vars and `subPath` mounts never get Secret updates. Full volume mounts update after the kubelet sync period plus cache TTL. | https://kubernetes.io/docs/concepts/configuration/secret/ |
| Metadata-only roles exist on every provider. Vault KV v2 has `GET <mount>/metadata/<path>`, which gives `current_version` and a versions map with `created_time` and `destroyed`. GCP `roles/secretmanager.viewer` gives `versions.list`/`get` but not `versions.access`. Azure `Key Vault Reader` reads metadata but "cannot read sensitive values". | https://developer.hashicorp.com/vault/api-docs/secret/kv/kv-v2, https://docs.cloud.google.com/secret-manager/docs/access-control, https://learn.microsoft.com/en-us/azure/key-vault/general/rbac-guide |
| ESO metrics include `externalsecret_sync_calls_total`, `externalsecret_sync_calls_error`, `externalsecret_status_condition` and `externalsecret_provider_api_calls_count`. | https://external-secrets.io/latest/api/metrics/ |

The main design consequence is the ESO default `refreshInterval` of 1h combined with single-user rotation. Without a force-sync, the cluster can hold a dead password for up to about an hour, plus kubelet propagation, plus the restart. Measuring that window per credential is something concrete Rotaseer can do that nobody shows today.

## 2. Feasibility table

| # | Capability | Effort (pw) | Risk | Value | Notes |
|---|---|---|---|---|---|
| 1a | Credential node = provider + region/account + `remoteRef.key` (+ property, + version pin), built from `data[]`, `dataFrom.extract` and per-entry `sourceRef.storeRef` overrides, grouped across namespaces | 1.5 | Low | **High**. It fixes the core model error. | Pure parsing. Resolve region and service from the SecretStore/ClusterSecretStore `spec.provider.aws` (already listed). Two stores pointing at the same account and region must collapse into one node: canonicalize with the ARN from DescribeSecret once AWS is connected. |
| 1b | `dataFrom.find` (regex, path, tags) | 1 | Medium | Medium | It cannot be resolved from the cluster alone. It needs `ListSecrets` with filters, so it is "unresolved" until AWS is connected. |
| 1c | ClusterExternalSecret as the parent of the generated ExternalSecrets | 0.5 | Low | Medium | Read `status.provisionedNamespaces` and `failedNamespaces` (https://external-secrets.io/latest/api/clusterexternalsecret/). Needs one ClusterRole `list`. |
| 1d | PushSecret as a **producer** edge (a K8s Secret or a generator writes `remoteKey`) | 1 | Medium | Medium-High | This matters because rotating the provider value by hand gets overwritten by the PushSecret (https://external-secrets.io/latest/api/pushsecret/). Flag it as a "rotate at source" finding. |
| 1e | Generators (Password, ECR, STS, VaultDynamicSecret, GitHub, etc.) classified as "ephemeral, rotated by refresh" | 0.5 | Low | Low-Medium | There is no shared remote key, so these are different from the main credential model (https://external-secrets.io/latest/api/generator/). |
| 2a | AWS SM read-only metadata: ListSecrets, DescribeSecret, ListSecretVersionIds, with stages, rotation fields, last-accessed per version | 2 | Low-Medium | **High** | IAM: `secretsmanager:ListSecrets`, `DescribeSecret`, `ListSecretVersionIds` on `*` or a tag-scoped set, plus an **explicit Deny** on `GetSecretValue` and `BatchGetSecretValue`. Use IRSA or Pod Identity. Cross-account means one assume-role per account (+1 pw). |
| 2b | Rotation events: EventBridge or CloudTrail `RotationStarted/Succeeded/Failed` and `PutSecretValue` | 1.5 | Medium | High | Gives T0, the "new version exists" moment. Simplest path is `cloudtrail:LookupEvents` on Event history (90 days). |
| 2c | Vault KV v2, GCP SM, Azure KV metadata adapters | 1.5 each | Medium | Low now | Each one is easy alone. The cost is test infrastructure per provider. Do this after paying users ask for it. |
| 3a | Secret-changed evidence: watch ExternalSecret Events with reason `Updated` and save them | 1.5 | Medium | **High** | Needs `events` list/watch, a long-running watch, and a small store (SQLite on a PVC). Without it the evidence is gone after 1h. |
| 3b | Fetched-after-rotation evidence: `refreshTime > T0` and the version is not pinned to an old stage | 0.3 | Low | Medium | This is the weaker fallback when the Event was missed. Label it as weaker in the UI. |
| 3c | Consumer evidence: oldest Ready pod start > Secret update time, rollout complete (`observedGeneration`, `updatedReplicas == replicas`, `availableReplicas`), Reloader `last-reloaded-from` annotation present | 1.5 | Low | **High** | Change the aggregation from newest to oldest start. Reloader annotations are documented at https://github.com/stakater/Reloader. Whether an in-place container restart re-reads env from the Secret: **UNVERIFIED**. |
| 3d | Volume consumers: "propagated" only after update time + kubelet window. The app reload is still unknown. | 0.3 | Low | Medium | Mark it "likely propagated, reload unproven". |
| 3e | Opt-in app check: annotation such as `rotaseer.io/verify: http://:port/path`. Rotaseer calls it and expects 2xx after T0. The app's own check authenticates with its current credential. | 2 | Medium | **High**. This is the only "it works" proof. | Needs pod network reachability, a NetworkPolicy and a timeout. The adoption cost is on the user, who has to write the endpoint. |
| 3f | Metric/log signal: PromQL query for auth failures after T0 (user supplies the query per credential) | 1.5 | Medium | Medium | Negative evidence only ("no failures seen"). |
| 3g | Retire evidence: CloudTrail GetSecretValue for AWSPREVIOUS after T0, grouped by principal, plus `LastAccessedDate` on the old version | 2 | **High** | Medium | Most traffic comes from **ESO's own role**, which hides the workloads behind it. It is only useful for direct SDK consumers outside ESO. Day-level resolution only. Volume and cost of read events: **UNVERIFIED**. |
| 3h | DB-side evidence with alternating users (which username is connected, from pg_stat_activity) | 3+ | High | High but niche | Needs DB monitoring credentials. Later. |
| 4a | Execute: force-sync annotation on the ExternalSecrets of one credential | 1 | Medium | High | Needs `patch` on externalsecrets. This crosses the read-only promise, so put it in a separate, optional, namespaced Role. |
| 4b | Execute: rollout restart for env/subPath consumers (`kubectl rollout restart` style pod-template annotation) | 1 | Medium-High | High | Needs `patch` on deployments, statefulsets and daemonsets. That is about as powerful as a deploy permission. Needs an approval step and a dry-run plan. Conflicts with GitOps self-heal: ArgoCD may revert it, or flag drift. |
| 4c | Execute: `RotateSecret` with a Lambda, then wait for staging, then sync, restart, verify | 3 | **High** | High | Adds `secretsmanager:RotateSecret` and `lambda:InvokeFunction` (for the AWS service). A bad single-user rotation is a production outage. Ship it only with alternating users, or after a passing 3e check, and with a rollback plan (move AWSCURRENT back to the previous version with `UpdateSecretVersionStage`). |
| 5 | Persistence and receipts (credential timeline, evidence grade, export as JSON/PDF) | 2 | Low | **High** for audits | This is the artifact customers would pay for. |
| 6 | Validation on a real ESO + EKS sandbox (the Stage 4 that is still pending) | 1.5 | Medium | Required | Nothing above is credible until this runs. |

## 3. Smallest technically credible MVP (end to end, about 13 pw, about 3 to 4 months part time)

Goal: one demo that answers the original promise for **one AWS secret**, using evidence only and without ever reading a value.

1. **Credential model** (1a, 1d flag): 1.5 pw. The dashboard groups by AWS secret, not by ExternalSecret.
2. **AWS metadata** (2a): 2 pw. Shows rotation enabled, last rotated, AWSCURRENT and AWSPREVIOUS version IDs and dates. The IAM policy includes the explicit GetSecretValue Deny as a selling point.
3. **T0 detection** (2b, simple form): 1 pw. Poll DescribeSecret and spot a `VersionIdsToStages` change, so CloudTrail is not needed yet.
4. **Watch and persist** (3a, 5 minimal): 2.5 pw. Save ESO `Updated` events and pod lifecycle to SQLite.
5. **Consumer verdict** (3b, 3c, 3d): 2 pw. Per workload: `restarted after update`, `still on pre-update pods`, `volume, reload unproven`, `subPath/env, needs restart`.
6. **Opt-in app check** (3e): 2 pw. A demo app with a `/verify` endpoint that calls a mock backend accepting only AWSCURRENT.
7. **Receipt** (5): included above. The page reads: "Credential X rotated at T0. 3 ExternalSecrets updated at T1..T3. 5 of 6 workloads verified. 1 workload (env) still on old pods. Evidence grades listed. Old version last accessed: date."
8. **Real-cluster validation** (6): 1.5 pw.

Demo script: a human runs `PutSecretValue` (no Lambda in the MVP). Rotaseer detects T0, shows the ESO lag up to `refreshInterval`, shows one env consumer failing `/verify`, and the operator restarts it by hand. The receipt then turns green. Execution buttons (4a, 4b) are optional and stay out of the read-only default install.

Not in the MVP: other providers, CloudTrail principal analysis, DB-side evidence, Lambda orchestration, multi-cluster, SaaS.

## 4. Moat assessment (skeptical)

**Competitors already doing parts of this**
- **External Secrets Inc.**, the company behind ESO, sells "Professional" at $150 per cluster per month, with a free tier up to 5 clusters (https://www.externalsecrets.com/pricing). It claims to "Track every secret—where it's used, how often it's rotated, and whether it's duplicated" and to do "Real-time secret rotation" (https://www.externalsecrets.com/products). How deep that goes in practice: **UNVERIFIED**. It also has an Apache-2.0 event-driven `reloader` (62 stars) that targets Deployments, ExternalSecrets and PushSecrets (https://github.com/external-secrets-inc/reloader). **This is the most direct threat.** They own the controller and can add a "verified" condition natively.
- **Stakater Reloader** has 10.5k stars and an enterprise tier, and already restarts on Secret change, including ESO-managed Secrets (https://github.com/stakater/Reloader). Adding "rollout done after change" reporting would be a small step for them.
- **GitGuardian NHI Governance** (ggscout) already inventories AWS SM, Vault, GCP, Azure KV and Kubernetes, sending hashes only, and claims to track "consumers, latest rotation dates" (https://docs.gitguardian.com/nhi-governance/integrate-your-sources, https://www.gitguardian.com/nhi-governance).
- **AWS** keeps adding rotation itself, for example managed external secrets with Lambda-free partner rotation (https://docs.aws.amazon.com/secretsmanager/latest/userguide/managed-external-secrets.html). It does not follow consumers into Kubernetes today.
- **Infisical** does dual-phase rotation and only says "monitor for applications still using credentials" (https://infisical.com/docs/documentation/platform/secret-rotation/overview). Consumer verification is a gap there.

**What is easy to copy:** everything in the current POC, the credential grouping, the AWS metadata reads, restart orchestration, and force-sync. Each of these is a few weeks of work for ESO Inc. or Reloader.

**What is harder to copy (weak to moderate defensibility):**
1. **Cross-layer evidence correlation with explicit evidence grades.** Provider version change, then ESO `Updated` event, then pod lifecycle, then app check, then old-version access, in one timeline. The integration is boring but fiddly, and the vendors above each own one layer.
2. **The receipt as an audit artifact**, plus the history that builds up per customer (rotation lag stats, credentials that are not rotation-safe). Switching cost grows with history.
3. **The "never reads values" trust position**, enforced by IAM Deny and no Secret RBAC. ESO and Reloader cannot claim this, because ESO reads values by design. ggscout hashes values locally, so it still reads them.

None of these is a hard moat. A plausible end state is being acquired or copied by ESO Inc. The realistic positioning is a narrow, trusted verification layer, not a platform.

**Open source split (for adoption):**
- **OSS (Apache-2.0):** the in-cluster collector, the credential graph, the readiness findings (subPath, env, refresh-lag window), AWS metadata reads, and a single-cluster receipt view. This is what platform engineers install from a Helm chart, and it is the funnel. ESO users (ESO repo: 6,934 stars, active on 2026-11-02, from the GitHub API) are the audience.
- **Paid:** multi-cluster and multi-account aggregation, long-term receipt history and audit export, CloudTrail principal analysis, approval-gated execution (4a to 4c), SSO/RBAC, and support.
- Do not open-source execution early. The risk and liability sit there, and so does the reason to pay.

**Where the team has to agree:** the technical promise is achievable in about 13 pw for AWS SM + ESO, read-only. Whether it pays depends on someone paying for **evidence of rotation** (audit or compliance) rather than for rotation itself. ESO Inc., Reloader and AWS cover rotation and restarts more cheaply. That buyer question belongs to the market track; nothing in this track proves it.