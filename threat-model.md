# Credential Rotation Readiness POC — Initial Threat Model

**Date:** 2 November 2026  
**Scope:** Read-only local/Kind POC for ESO and Kubernetes workload discovery.  
**Status:** Initial threat model for the implemented read-only POC; controls still require live cluster verification.

## 1. Security goals

- Never request Kubernetes `Secret` API objects in the normal POC.
- Never write Kubernetes resources, restart workloads, rotate credentials, or revoke credentials.
- Never return, log, or persist Secret values or raw Kubernetes objects.
- Use namespace-scoped read permissions wherever the resource is namespaced.
- Clearly distinguish ESO-reported sync state, inferred propagation, observed restart timing, and unverified application behavior.
- Default to local-only demo access and no outbound telemetry.

## 2. Assets and data classification

| Asset | Classification | Handling |
|---|---|---|
| Secret values in Kubernetes Secret objects | Highly sensitive | No `secrets` RBAC; no API calls. |
| ESO target/provider references and sync status | Sensitive metadata | Allowlist fields; in-memory normalized snapshot only. |
| Workload names, namespaces, references, status | Sensitive operational metadata | Configured namespace scope; normalized DTOs. |
| Finding evidence and change events | Sensitive operational metadata | In-memory only; bounded recent history; reset on restart. |
| Kubernetes API credentials | Highly sensitive | In-cluster service account or local kubeconfig; never logged or returned. |
| Frontend assets and API responses | Internal | Same-origin; read-only. No public ingress in the POC. |

## 3. Trust boundaries and data flow

```mermaid
flowchart LR
  User[Developer browser]
  UI[POC UI + read-only API]
  SA[POC service account]
  API[Kubernetes API]
  ESO[ESO CRDs]
  Workloads[Workload templates and Pods]

  User --> UI
  UI --> SA
  SA --> API
  API --> ESO
  API --> Workloads
```

The cluster API is the source of truth. The POC receives full authorized resource objects and reduces them to allowlisted metadata before making a snapshot or API response. The local browser is trusted only for the local demo; there is no user authentication in this POC.

## 4. Threats and controls

| Threat | Risk | Controls | Residual risk |
|---|---|---|---|
| Excessive Kubernetes permissions expose Secret values | Critical | Dedicated service account; no `secrets` rule; no writes; namespace-scoped Roles; only cluster-scoped `clustersecretstores` where required. Review rendered RBAC. | Cluster admins can independently grant broader access to the service account. |
| Full workload/ESO objects contain inline literals | High | Project only references/status; immediately discard raw objects; no raw caches, logs, responses, events, or persistence. Demo fixtures use Secret references only. Document policy forbidding credentials in inline env/template fields. | Kubernetes cannot authorize by object field. Full resource payloads still transit to the POC. This POC cannot guarantee zero receipt of inline literals if they exist in authorized objects. |
| API response leaks provider errors or configuration | High | DTO allowlist; do not return provider config or raw condition `message`; expose curated explanation, condition type/status/reason/timestamp only. | Resource names and status still reveal operational topology. |
| Debug logging accidentally records values | High | Structured logs contain resource identity and error category only. Redact client-go request/response bodies; no debug dump of structs. Add tests that sentinel values do not appear in logs or API output. | Unreviewed dependency logging or panic traces could still expose data. |
| Unauthorized browser access | High if remotely exposed | Local demo uses port-forward; Helm Service is ClusterIP only; no public Ingress/LoadBalancer. | No authentication means any principal able to reach the service can view metadata. Do not expose beyond a trusted development environment. |
| Malformed route/query input | Medium | Validate namespace/name syntax, bounded query params, JSON encoding, generic errors. | Input validation does not substitute for future authentication/authorization. |
| Stale or partial Kubernetes data appears healthy | High | Collection timestamps, degraded/partial status, explicit unknown states, failed-refresh state retains last-success time. UI displays observation time. | During API partitions, an old snapshot may still be useful but cannot represent current cluster state. |
| False confidence in rotation success | High | Keep sync, inferred propagation, restart observation, app reload, and authentication as separate stages. Levels 4 and 5 remain unverified by default. | Users may still overinterpret the dashboard; wording and evidence display need usability review. |
| Persistent or outbound data exposure | Medium | No database, no telemetry, bounded in-memory state, no external service calls in the POC. | Container/runtime logs and Kubernetes audit logs are controlled by the operator and may retain resource metadata. |
| SSRF or unexpected outbound access through integrations | Low in this POC | No AWS/ESO provider connections initiated by the POC; no configurable callback URLs; egress is not needed for normal operation. | Kubernetes image pulls and ESO itself have separate network needs. |

## 5. Kubernetes permissions

The initial polling collector needs `list` only:

- `external-secrets.io`: `externalsecrets`, `secretstores` in configured namespaces.
- `external-secrets.io`: `clustersecretstores` cluster-wide.
- `apps`: `deployments`, `statefulsets`, `daemonsets`, `replicasets` in configured namespaces.
- `batch`: `jobs`, `cronjobs` in configured namespaces.
- Core API: `pods` in configured namespaces.

Explicitly absent: `secrets`, `configmaps`, `events`, `nodes`, `serviceaccounts`, `get`, `watch`, and all write verbs. Namespace label reads are not included by default; ClusterSecretStore label-selector eligibility is shown as not evaluated unless a later design grants namespace metadata access.

## 6. Assumptions and open security decision

Kubernetes list/get/watch permissions return whole resource objects, not only selected fields. Workload environment entries may include ordinary `value` strings; ESO templates may also contain literal strings. The application can discard those fields before retaining a normalized snapshot, but cannot prevent the API server from sending the complete authorized object.

**POC assumption:** credentials are referenced through Secret objects and are not embedded literally in workload specs or ESO target templates in configured namespaces. If this is unacceptable, do not grant the proposed workload/ESO permissions until the discovery architecture or deployment policy is changed. An API field allowlist reduces exposure but is not a guarantee that such bytes never enter process memory.

## 7. Optional Secret metadata integration

The normal POC does not need Secret access. If a later feature needs to independently confirm target Secret existence, resourceVersion, or update time, Kubernetes RBAC cannot grant access only to metadata fields: a read returns the Secret data too. That integration must be separately documented and explicitly enabled, namespace-scoped, and reviewed. It must not be presented as “metadata-only” access. The safer default is to leave the evidence as ESO-reported synchronization and mark independent target verification unknown.

## 8. Security verification to implement

- Assert Helm RBAC has no `secrets` resource and no mutating verbs.
- Run unit/API tests with unique sentinel values in ignored `env[].value`, template, and condition-message fields; verify sentinels are absent from API responses and application logs.
- Test that no Secret client method is called by discovery/analyzer paths.
- Inspect built image user, filesystem permissions, exposed ports, and default Service type.
- Verify no outbound telemetry or external API calls in normal startup.
- Review all error paths for raw Kubernetes object/error formatting.
- Keep the policy/limitation above in README and SECURITY.md.
