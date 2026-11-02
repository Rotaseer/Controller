# Credential Rotation Readiness POC — Implementation Plan

**Date:** 2 November 2026  
**Current stage:** Stages 2–3 implemented; Helm, container, Kind/ESO fixtures, and CI added. Live cluster integration remains to be verified.

## 1. Stage 1 findings

- The workspace is empty apart from `outputs/` and `work/`; there is no existing codebase or Git repository.
- The PDFs describe a broader AWS + Kubernetes product and mention PostgreSQL and rotation workflows. The pasted build request is more specific and takes precedence: first prove ESO-backed discovery and readiness evidence without rotation or persistence.
- The screenshots provide UI direction: dark navy/blue/purple, clear dashboard cards, dependency graph, and product-quality typography.
- No Kind cluster or installed ESO CRD is present. The proposed local target is ESO v2.14.0 on Kubernetes 1.37. The versioned CRD bundle for ESO v2.14.0 serves `external-secrets.io/v1`; Stage 4 will inspect the CRDs actually installed in Kind.
- A local fake provider is available in ESO v2.14.0 and supports the no-AWS-credentials demo.
- Security boundary: the POC can avoid core Secret objects, but Kubernetes returns full authorized workload/ESO objects; it cannot guarantee no literal values transit the process if manifests include them. The POC design assumes no credentials are embedded directly in those specs.

## 2. Proposed repository layout

```text
credential-rotation-readiness/
  cmd/credential-rotation-readiness/                 # process startup and flags
  internal/
    config/                     # kubeconfig, namespaces, refresh interval
    kube/                       # client construction and API discovery
    eso/                        # ESO v1 normalized resource readers
    discovery/                  # periodic snapshot collection
    workloads/                  # workload secret reference extraction
    dependency/                 # namespaced graph construction
    analyzer/                   # risk rules and confidence
    evidence/                   # normalized evidence stages and DTOs
    api/                        # GET handlers, validation, response models
  frontend/                     # React, TypeScript, Vite
  deploy/
    helm/credential-rotation-readiness/              # Deployment, ClusterIP Service, scoped RBAC
    kind/                       # pinned local cluster setup
    samples/                    # fake store, ExternalSecret, sample app
  docs/                         # architecture and operating notes
  test/
    integration/                # Kind + ESO end-to-end tests
  Dockerfile                    # multi-stage Go + Vite build
  Makefile
  README.md
  SECURITY.md
  CONTRIBUTING.md
  .github/workflows/ci.yml
```

## 3. Staged implementation

### Stage 2 — Go discovery, graph, findings, and API

1. Create the Go module, config flags, structured logger, health endpoint, and cluster client initialization. Support kubeconfig for local runs and in-cluster auth for Helm.
2. Implement version/capability detection for the ESO API and a version-pinned v1 reader for ExternalSecret, SecretStore, and ClusterSecretStore. Normalize only selected names, target/store refs, refresh fields, status fields, and safe metadata.
3. Implement workload extraction for Deployment, StatefulSet, DaemonSet, Job, CronJob, and Pods. Cover env, envFrom, imagePullSecrets, Secret volumes, projected sources, CSI nodePublishSecretRef, subPath, and subPathExpr.
4. Implement the namespace-qualified graph and orphan/missing-store relationships. Do not read Secret objects.
5. Add rules for failed/unknown/overdue synchronization, env refresh requirements, mounted volume uncertainty, subPath, missing ExternalSecret, observed restart timing, and unverified app reload/authentication.
6. Implement GET-only API routes and safe response DTOs. Add generic error mapping, request validation, collection freshness, and degraded-state reporting.
7. Add unit tests for each reference type, graph edge, ESO condition, refresh-policy case, namespace boundary, confidence/severity, and sanitized output.

**Implemented:** Go module/configuration, scoped typed and dynamic clients, workload Secret-reference extraction, namespaced graph, findings, normalized REST GET routes, in-memory change history, and unit tests. The React dashboard, frontend tests, static UI serving, Helm chart, multi-stage Dockerfile, fake-provider sample, Kind configuration, and CI workflow are also present. Helm RBAC uses namespaced list-only Roles plus a minimal cluster-scoped ClusterSecretStore reader. The real Kind/ESO smoke test is defined but has not run in this workspace.

### Stage 3 — React dashboard (implemented locally)

1. Build the shell and responsive navigation in the navy, blue, and purple visual direction.
2. Add Overview, Secrets inventory/details, Workloads, Findings, and Settings pages.
3. Render a small dependency graph with evidence labels and confidence; avoid a graph dependency until the data model warrants one.
4. Add loading, empty, partial-data, unsupported-ESO, stale-snapshot, and API-error states.
5. Add frontend tests for severity filters, evidence-stage labels, and the unverified application/authentication states.

### Stage 4 — local deployment and real ESO demo (configuration implemented; runtime validation pending)

1. Add a pinned Kind cluster configuration matching the chosen ESO support target.
2. Install ESO chart/image v2.14.0 with CRDs; inspect served API versions, CRD scopes, status subresources, and schema fields using Kubernetes API discovery and the installed OpenAPI schema.
3. Create `rotation-readiness-demo` with a Fake SecretStore, an ExternalSecret, and a sample Deployment that consumes the resulting target Secret through env and a projected volume. Keep all demo values synthetic.
4. Deploy the POC with namespaced Role/RoleBinding plus the minimal ClusterRole/ClusterRoleBinding for ClusterSecretStore discovery. Keep the Service ClusterIP-only.
5. Document `make kind-up`, `make eso-install`, `make demo-install`, `make port-forward`, and `make kind-down` (names may be adjusted during implementation).
6. Add integration checks for discovery, mapping, failed sync, multiple dependencies, cross-namespace non-linking, and no Secret reads.

### Stage 5 — quality and delivery review

1. Run Go unit/API tests, frontend tests, linters, build, and Kind/ESO integration tests.
2. Review Helm RBAC for no Secret access and no write verbs.
3. Search logs/API output for test sentinel values; inspect API DTOs and error paths.
4. Review Docker image and default Service exposure.
5. Complete README, SECURITY.md, threat model, limitations, version compatibility, demo steps, and troubleshooting.

## 4. API and core model boundaries

The backend owns normalized DTOs for `ExternalSecret`, `Store`, `Workload`, `Dependency`, `Finding`, `EvidenceStage`, `CollectionStatus`, and `RecentChange`. API handlers must never encode `unstructured.Unstructured`, core Kubernetes types, or raw error messages. The in-memory snapshot contains only normalized values and a bounded event list; it clears on restart.

## 5. Proposed developer workflow

- `make kind-up`: create local Kind cluster.
- `make eso-install`: install pinned ESO and wait for CRDs/controllers.
- `make demo-install`: apply synthetic sample store, ExternalSecret, and workload.
- `make dev`: run Go API and Vite dev server locally against kubeconfig.
- `make port-forward`: expose the Helm service locally for the deployed demo.
- `make test`, `make lint`, `make integration`: validate the backend, frontend, and full flow.

The repository currently provides a Windows interactive demo script, a Linux/CI Kind + ESO smoke test, and a Makefile for backend/frontend/chart/image checks.

## 6. Stage 1 exit criteria

- Architecture, threat model, and staged plan are written.
- Product scope and conflict resolution are explicit.
- ESO schema target is pinned from versioned documentation/CRD source, with live cluster inspection deferred because no cluster exists yet.
- Security limitations, assumptions, and non-goals are explicit.
- Main application implementation remains unstarted, as requested.

## 7. Decisions and assumptions for Stage 2

1. **Security assumption for this POC:** configured namespaces do not put credentials directly in workload environment literals or ESO templates. The collector projects only selected fields, never requests core Secret objects, and never logs or returns those literals. Kubernetes still transmits the full authorized workload/ESO objects to the process; this is not a guarantee that such bytes never enter memory.
2. **Version target selected:** ESO v2.14.0 with Kubernetes 1.37, matching ESO's versioned support table. Stage 4 will inspect the installed CRDs in Kind.
3. **Repository:** Stage 1 planning files are already in the RiseAgain Digital repository. Implementation will be added in reviewable increments.
