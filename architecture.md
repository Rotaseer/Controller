# Credential Rotation Readiness POC — Proposed Architecture

**Stage:** 1 — technical design  
**Date:** 2 November 2026  
**Status:** Stages 2–3 implemented; Docker, Helm, and Kind/ESO demo configuration added. Live Kind/ESO validation remains pending because this workspace has no Docker runtime.

## 1. Product interpretation

The pasted build request is the implementation authority. The two proposal PDFs and the two screenshots are product and visual references. Where the older proposal material describes AWS Secrets Manager access, PostgreSQL, dry-run rotation plans, or credential execution, the pasted request narrows this POC to read-only discovery and verification of observable evidence. The POC will not change a Secret, trigger a restart, rotate or revoke a credential, or claim that an application authenticated with a new value.

The screenshots suggest a dark navy, blue, and restrained purple enterprise dashboard, with an overview, a dependency graph, and clear evidence panels. The visual design will follow that direction while keeping uncertainty and limitations visible.

## 2. POC scope

The first demonstrable flow will:

1. Connect to a configured Kubernetes cluster using in-cluster credentials or a local kubeconfig.
2. Discover ESO `ExternalSecret`, `SecretStore`, and `ClusterSecretStore` resources.
3. Discover supported workload templates and the live Pods belonging to those workloads.
4. Build namespace-qualified links from an ExternalSecret target name to workloads referencing that Kubernetes Secret.
5. Analyze ESO sync state, refresh timing, consumption mechanism, subPath usage, and observed workload state.
6. Serve a read-only REST API and a React/TypeScript dashboard.
7. Run locally with Kind and ESO's static fake provider, without AWS credentials.

It will not connect to AWS APIs, inspect Kubernetes `Secret.data`, execute rotations, perform authentication checks, manage users, or provide a hosted control plane.

## 3. ESO version and schema review

There is no existing repository or development cluster in the workspace, so an installed CRD could not be inspected. I reviewed the versioned ESO v2.14.0 CRD bundle and API documentation and recommend pinning the local demo to ESO **v2.14.0** and Kubernetes **1.37**. ESO's versioned support table lists that combination. Stage 4 must verify the actual installed CRDs in Kind before the demo is declared compatible.

The v2.14.0 CRD bundle defines the core resources under `external-secrets.io/v1`:

- `ExternalSecret` is namespaced. The fields used by the POC are `spec.secretStoreRef`, `spec.target.name`, `spec.refreshPolicy`, and `spec.refreshInterval`. A missing target name defaults to the ExternalSecret's name. The relevant status fields are `refreshTime`, `syncedResourceVersion`, and `conditions` with `type`, `status`, optional `reason`, optional `message`, and optional `lastTransitionTime`.
- `SecretStore` is namespaced and `ClusterSecretStore` is cluster-scoped. Their relevant status fields are `conditions` with the same condition shape and optional `capabilities`. Store specs also include provider configuration and may include namespace eligibility conditions for a ClusterSecretStore.
- These fields are tied to the pinned v2.14.0 schema. The backend will not assume identical fields for every ESO release. It will expose a detected API/version capability state and show an unsupported or partial state if the expected served API is unavailable.

References: [ESO v2.14.0 CRD bundle](https://raw.githubusercontent.com/external-secrets/external-secrets/v2.14.0/deploy/crds/bundle.yaml), [ESO v2.14.0 API specification](https://external-secrets.io/v2.14.0/api/spec/), [ESO v2.14.0 support matrix](https://external-secrets.io/v2.14.0/introduction/stability-support/), [ExternalSecret refresh and status docs](https://external-secrets.io/v2.14.0/api/externalsecret/).

## 4. Architecture

```mermaid
flowchart LR
  K8s[Kubernetes API]
  ESO[ExternalSecret + SecretStore CRDs]
  W[Workload templates + Pods]
  C[Go collector and normalizer]
  S[In-memory normalized snapshot]
  A[Dependency mapper and rules engine]
  API[Read-only REST API]
  UI[React + TypeScript SPA]

  K8s --> ESO
  K8s --> W
  ESO --> C
  W --> C
  C --> S --> A --> API --> UI
```

### Backend

- Go service using `client-go`: typed Kubernetes clients for built-in workload APIs, and a dynamic client for ESO custom resources so versioned fields can be read without returning raw custom objects.
- A periodic collector lists only configured namespaces for namespaced objects and the required cluster-scoped ESO stores. It projects resources immediately into explicit internal types. It does not retain raw resource objects in a shared informer cache.
- The last normalized snapshot, fingerprints of normalized resources, and a bounded 50-entry recent-change list live in process memory only. A process restart clears the event history. No PostgreSQL, Redis, or other persistence is needed for the live POC.
- The collector uses timeouts and publishes a new snapshot only after a successful collection pass. On collection errors, the API reports the last successful observation time and a degraded state instead of silently presenting stale data as current.
- Structured logs contain operation, resource kind/name/namespace, and error category only. Never log raw Kubernetes objects, raw provider condition messages, request/response bodies, or environment variable values.

### Frontend and delivery

- React, TypeScript, Vite, and reusable components. The Go service serves the built static frontend in the Helm deployment; Vite proxies `/api` to Go during local development. This keeps deployment to one POC container and one same-origin service.
- The dependency view is small enough for a hand-built SVG/HTML graph; no graph library is proposed for this POC.
- Desktop-first responsive layout: overview, ExternalSecrets inventory/detail, workloads, findings, and settings/capabilities. The UI distinguishes observed, inferred, and unverified states.
- The local cluster service is exposed with `kubectl port-forward` for the demo. The POC has no authentication, so it must not be exposed as a public or shared service.

### Repository proposal

```text
credential-rotation-readiness/
  cmd/credential-rotation-readiness/
  internal/
    config/
    kube/
    eso/
    discovery/
    workloads/
    dependency/
    analyzer/
    evidence/
    api/
  frontend/
    src/
  deploy/
    helm/credential-rotation-readiness/
    kind/
    samples/
  docs/
  test/
    integration/
  Dockerfile
  Makefile
  README.md
  SECURITY.md
  CONTRIBUTING.md
  .github/workflows/ci.yml
```

## 5. Discovery and graph semantics

A dependency key is `(namespace, secretName)`. An ExternalSecret creates an edge from its own namespaced resource to its configured target Secret name. Workloads create edges to Secret names in the same namespace. The graph presents these as metadata relationships; it does not inspect the target Secret object or claim to know the secret's contents.

Supported workload sources:

- Deployments, StatefulSets, DaemonSets, Jobs, and CronJobs.
- Container and init-container `env[].valueFrom.secretKeyRef` and `envFrom[].secretRef`.
- `imagePullSecrets`.
- Secret volumes and projected Secret sources.
- CSI `nodePublishSecretRef` where present in a Pod volume.
- Volume mounts using `subPath` or `subPathExpr` are recorded against the volume source.

A Secrets Store CSI Driver `SecretProviderClass` is a separate integration and will be reported as unsupported/unmapped in this POC. It is not treated as an ESO target. Direct references without a discovered ExternalSecret remain visible as workload dependencies with an “ExternalSecret not discovered” finding. Relationships are never inferred across namespaces.

The current POC does not evaluate ClusterSecretStore namespace eligibility conditions or selectors. It reports discovered ClusterSecretStores and validates store references by kind/name only; namespace-selector evaluation is a later enhancement.

## 6. Rotation evidence and rules

Each finding includes severity, explanation, affected resource, evidence, recommendation, confidence, and observation time. The API also reports these evidence stages separately:

1. **ESO synchronization:** confirmed only when the ESO `Ready` condition is `True`; failed when it is `False`; otherwise unknown. `refreshTime` and the condition transition time are shown when present.
2. **Synchronization overdue:** a heuristic for `Periodic` with a positive interval, based on `refreshTime` older than the configured interval plus a small documented grace. It is not treated as proof of provider failure. `CreatedOnce`, `OnChange`, missing timestamps, and zero intervals are not judged stale by a timer.
3. **Configuration propagation:** inferred from Kubernetes consumption mechanism. Environment-variable consumers require a Pod restart to obtain a changed value; normal Secret-volume updates are eventually propagated by Kubernetes; an application still has to reread the file. A `subPath` mount does not receive automated Secret updates.
4. **Workload restart:** reported only as an observed Pod/workload timestamp or rollout change after the recorded ESO refresh time. It is temporal evidence, not proof that ESO caused the restart or that the Pod loaded the new value.
5. **Application reload and authentication:** unverified in this POC. They require an application-specific signal or explicit test integration.

Kubernetes documents that Secret-backed environment variables in a running container do not update without restart, normal Secret volumes update eventually, and `subPath` mounts do not receive automated updates: [Kubernetes Secrets](https://kubernetes.io/docs/concepts/configuration/secret/) and [distributing credentials securely](https://kubernetes.io/docs/tasks/inject-data-application/distribute-credentials-secure/).

Initial rule families:

| Rule | Severity | Evidence / interpretation |
|---|---|---|
| ESO Ready=False | High | Explicit failed synchronization condition; provider message is not returned verbatim. |
| ESO state absent or unrecognized | Medium | Synchronization cannot be established from available condition fields. |
| Periodic refresh overdue | Medium | Derived from configured interval and ESO `refreshTime`; labeled heuristic. |
| Secret consumed through env/envFrom | Medium | Secret reference is static for the life of the process; restart likely required after change. |
| Secret mounted with subPath | High | Kubernetes does not automatically propagate Secret updates to this mount. |
| Secret mounted as a normal volume | Informational | Files may update eventually; application reload is unknown. |
| Workload reference has no discovered ExternalSecret | Medium | The workload reference exists, but its producer is outside the discovered ESO graph. |
| Workload restart observed after refresh | Informational | Timeline correlation only. |
| App reload/authentication | Informational | Explicitly marked unverified unless a test integration supplies proof. |

Severity and confidence are independent. A high-confidence finding can still be informational; severity expresses risk, confidence expresses the strength of the evidence.

## 7. REST API proposal

All routes are read-only `GET` endpoints. Responses use POC DTOs and never contain raw Kubernetes objects.

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/health` | Process, Kubernetes connection, last successful collection, and ESO API capability. |
| `GET /api/v1/overview` | Counts, synchronization states, workload risks, finding severities, and recent normalized changes. |
| `GET /api/v1/externalsecrets` | Filterable inventory with target, store ref, refresh policy/interval, sync state, last observed refresh, and dependent workload count. |
| `GET /api/v1/externalsecrets/{namespace}/{name}` | One ExternalSecret's normalized details, evidence, dependents, and findings. |
| `GET /api/v1/workloads` | Supported workloads and normalized Secret references. |
| `GET /api/v1/findings` | Searchable/filterable findings with evidence and confidence. |
| `GET /api/v1/dependencies/{namespace}/{externalsecret}` | Nodes and edges for a selected ExternalSecret. |
| `GET /api/v1/settings` | Namespace scope, ESO capability, supported resources, and read-only permission posture. |

Inputs are validated as Kubernetes names/namespaces; malformed input receives a generic 400. Errors shown to the browser are categorized and do not include raw API payloads or provider condition messages.

## 8. Permissions and data handling

The service uses a dedicated service account and `list` permissions only because the first collector polls on a timer:

- In configured namespaces: ESO `externalsecrets`, `secretstores`; `apps` deployments, statefulsets, daemonsets, replicasets; `batch` jobs and cronjobs; core Pods.
- Cluster-wide: ESO `clustersecretstores` only.
- No `secrets` permission, no `get` or `watch` verbs, no write verbs, no events permission, no AWS identity, and no cluster-admin.

A local demo can install ESO's documented Fake provider, which returns static configured values and requires no external account: [ESO v2.14.0 Fake provider](https://external-secrets.io/v2.14.0/provider/fake/). The sample application will consume a Secret via references; The POC will never read that generated Secret.

### Important read boundary

Kubernetes RBAC is resource-level, not field-level. Listing a Deployment, Pod, or ExternalSecret returns the whole object. Such a spec could contain plaintext in an ordinary `env[].value` or an ExternalSecret target template, even though the POC only needs reference fields. The collector will project only an allowlist of fields, discard each raw object, avoid raw-object caches, and never return or log unrelated values. However, this does **not** prove that arbitrary inline values never cross the process memory/network boundary.

The POC assumption is that configured namespaces do not put credentials directly into workload environment literals or ESO template literals. If the security requirement means no credential-like literal can ever be transmitted to or parsed by the POC, ordinary Kubernetes API discovery cannot provide that guarantee; a different architecture or an enforced manifest policy is required. This is a review decision before implementation.

## 9. Known limitations

- Target Secret existence/content/resourceVersion is not independently verified. ESO status is used as synchronization evidence; no core Secret is read.
- `Ready=True` means ESO reports successful reconciliation; it does not prove a workload loaded or authenticated with the new credential.
- A restart after `refreshTime` is temporal correlation, not causal evidence.
- Process restart loses the recent-change list.
- Application reload behavior and custom CSI providers are outside scope.
- No live cluster exists yet, so the pinned CRD bundle must be checked against the Kind installation in Stage 4.

## 10. Design decisions

1. **No database:** the first POC is a live discovery dashboard; in-memory normalized snapshots avoid adding infrastructure and avoid durable inventory retention.
2. **No Secret GET/LIST/WATCH:** use ESO status and workload references; target Secret content is not needed to build the graph.
3. **Dynamic ESO client:** custom resources are normalized against one pinned ESO schema and checked for API capabilities instead of serializing raw resources.
4. **Local fake provider:** demonstrate a real ESO reconcile without AWS credentials or external secret values.
5. **Read-only UI/API:** findings are recommendations and evidence; no rotation or restart button is present.
6. **Single-container POC:** Go serves the Vite build; the local Kind demo still uses separate Vite and Go processes for developer convenience.
