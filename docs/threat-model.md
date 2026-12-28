# Threat model

Scope: Rotaseer as built now, in one cluster. That is the sync controller, the server with the dashboard, and the CLI. See [architecture.md](architecture.md) for the data flow.

## What changed

The first version of Rotaseer never read a secret value and had no write access, and that was its main trust argument. That no longer holds.

- The controller now reads every value it syncs from the providers, and writes Kubernetes Secrets.
- It holds cloud credentials, or can mint ServiceAccount tokens that are exchanged for them.
- With rollout Auto it can restart workloads.
- With dashboard actions on (`server.actions.enabled`, off by default), the server can change objects too, always as the signed in person. See [Dashboard actions](#dashboard-actions).

The read-only promise now applies to the server only, and only while dashboard actions are off. A team that adopts Rotaseer gives it the same trust it gives ESO today. The rest of this document says where that trust sits and how it is limited.

## Security goals

- Only the controller reads values and writes Secrets. The server never does.
- The controller writes only Secrets it owns, and only in the listed namespaces.
- Values and hashes of values never go into status, annotations, events, logs or the API.
- Every permission is namespace scoped where the resource is namespaced, and every namespace is listed by hand.
- Sync, restart and app evidence stay separate, and consumers get grades instead of a green tick.
- Plans print commands. With dashboard actions on, a person can run the sync, restart and edit steps from the dashboard, as themselves. Writing a new value always stays in the CLI.
- No telemetry.

## Assets

| Asset | Class | Where it lives | Handling |
|---|---|---|---|
| Secret values in providers | Highly sensitive | AWS SM, Azure KV, Vault, GCP SM | Read by the controller only |
| Secret values in Kubernetes Secrets | Highly sensitive | Managed Secrets | Written by the controller. Read by workloads and anyone with Secret RBAC |
| Provider credentials | Highly sensitive | Auth Secrets, ServiceAccount tokens, the controller's own cloud identity | Read by the controller at sync time, never cached across syncs, never logged |
| Values in memory | Highly sensitive | Controller process | Held for one sync, compared in memory, then dropped |
| Plaintext of encrypted files | Highly sensitive | The user's machine | `decrypt` prints to stdout. `edit` uses a 0600 temp file |
| age identities | Highly sensitive | The user's machine or CI | Created with mode 0600 by `keygen -o` |
| Version ids, remote keys, source locations | Sensitive metadata | CRD status, annotations, events, API | Shown to the server and in the dashboard |
| Workload names, references, pod start times | Sensitive operational metadata | Server snapshot | Listed namespaces only, in memory |

## Trust boundaries

```mermaid
flowchart LR
  User[Browser]
  Dev[CLI user]
  V[rotaseer server]
  C[rotaseer controller]
  K8s[Kubernetes API]
  P[Cloud providers]
  F[Encrypted files]

  User --> V -->|get, list, watch, no Secrets| K8s
  C -->|Secrets get, create, update, patch| K8s
  C -->|values| P
  Dev -->|put, get-versions| P
  Dev --> F
```

The controller and the server run from the same image, in separate Deployments with separate ServiceAccounts. A bug in the server cannot use the controller's RBAC, and a compromised server pod cannot read Secrets.

## Blast radius

If the controller pod or its ServiceAccount token is compromised, the attacker can:

- Read every value that any source in the cluster can reach, through the cloud identities and auth Secrets the sources name. For a ClusterSecretSource that falls back to the controller's own cloud identity, that is everything the identity can read.
- Read and overwrite any Secret by name in the listed namespaces. RBAC grants `get` and `update` on all Secrets there, not only managed ones. The ownership check is in code, not in RBAC.
- Read auth Secrets by name in the controller namespace.
- Mint ServiceAccount tokens for any ServiceAccount in the listed namespaces and the controller namespace, when `controller.serviceAccountTokens` is on.
- Patch Deployments, StatefulSets and DaemonSets in the listed namespaces, when `controller.rollout.auto` is on. The code only sets one pod template annotation, but RBAC `patch` allows any field, including the image.

It cannot list or watch Secrets, so it has to know or guess names. It has no access outside the listed namespaces, except the ClusterSecretSource objects and its own namespace.

If the server pod is compromised, the attacker gets what the dashboard shows: names, references, version ids, pod times and plans in the listed namespaces. Kubernetes returns whole objects on `list`, so any literal written in a workload env or an ESO template also reaches the server process.

## Kubernetes permissions

Rendered from the chart and checked by `scripts/check-chart-rbac.sh` in CI.

**Controller, Role in each listed namespace:**

- core `secrets`: `get`, `create`, `update`, `patch`
- `rotaseer.io` `syncedsecrets` and `secretsources`: `get`, `list`, `watch`. Their `/status`: `get`, `update`, `patch`
- `events.k8s.io` `events`: `create`, `patch`
- With `controller.serviceAccountTokens=true` (default): core `serviceaccounts` `get`, and `serviceaccounts/token` `create`
- With `controller.rollout.auto=true` (default): `apps` `deployments`, `statefulsets`, `daemonsets`: `list`, `patch`

**Controller, Role in the release namespace:** `secrets` `get` (ClusterSecretSource auth), the optional token rules, and, with `controller.leaderElection=true` (default), `coordination.k8s.io` `leases` `get`, `create`, `update` and core `events` `create`, `patch` for leader election.

**Controller, ClusterRole:** `clustersecretsources` `get`, `list`, `watch`, and their `/status`.

**Server, Role in each listed namespace:** `list` on ESO objects, apps workloads, replicasets, jobs, cronjobs and pods; `list` and `watch` on core `events`; `get`, `list` and `watch` on `syncedsecrets` and `secretsources`.

From each pod the server keeps only the name, phase, readiness, restart count, start time and a waiting reason, at most 50 per workload. It never keeps the pod spec, env values, container messages or logs.

**Server, ClusterRole:** `list` on ESO cluster objects; `get`, `list`, `watch` on `clustersecretsources`.

The check fails the build on:

- wildcards and non-resource URLs;
- Secret `list` or `watch` for anyone, and Secrets in any ClusterRole;
- any controller verb outside its allow list;
- any server verb other than `get`, `list` or `watch`, and any server rule on Secrets;
- a binding that gives a role to the ServiceAccount of the other component.

## Threats and controls

| Threat | Controls | Residual risk |
|---|---|---|
| Values leak through status, events, annotations or logs | Status and the `rotaseer.io/synced-versions` annotation hold version ids only. `rotaseer.io/pending-change` holds `created` or a time. Change detection is in memory. Provider errors keep a category and fixed text, never the provider's error text. Tests put sentinel values in fake server errors and check they never reach a message | A bug in a future provider can still log too much. Review provider code for this |
| Hash of a value used to confirm a guess | No hashes are stored anywhere. Providers without versions are compared in memory | None known |
| The controller overwrites a Secret it does not own | It writes a Secret only when it has the managed-by label and an owner reference to this SyncedSecret. Otherwise `TargetNotOwned` | The check is in code. RBAC still allows `update` on every Secret in a listed namespace |
| A tenant borrows the controller's cloud identity | A namespaced SecretSource cannot fall back to the controller's default chain (AWS without a role annotation, GCP workload identity). Only a ClusterSecretSource can | Anyone who can create a SyncedSecret in a listed namespace can read any key a ClusterSecretSource reaches. Limit who can create SyncedSecrets, and keep ClusterSecretSource identities narrow |
| A tenant uses another ServiceAccount's identity | Tokens are minted for ServiceAccounts in the source's own namespace, or in the controller namespace for a ClusterSecretSource. Every token has a fixed provider audience: `sts.amazonaws.com`, `api://AzureADTokenExchange`, or the chart value `controller.vault.audience` (default `vault`). The source cannot change it, so the token is not valid against the Kubernetes API | Anyone who can create a SecretSource in a namespace can mint tokens for any ServiceAccount there and use its cloud or Vault identity. Allow SecretSource creation only to users you would trust with those ServiceAccounts |
| A source points the controller at another host | Azure `vaultURL` must be https. Vault `server` must be https unless `controller.vault.allowHTTP` is set for dev, and redirects are not followed. GCP keys must be `service_account` with the Google token URL. Vault paths reject `..` and empty segments, and responses are capped at 4 MiB | Vault `server` can still be any https host. A SecretSource author can make the controller send a ServiceAccount token with the Vault audience, or with `tokenSecretRef` any key of any Secret in that namespace, to a host they choose. Allow SecretSource creation only to trusted users |
| Fake sources hold values in the open | The fake provider keeps values in `spec.provider.fake.data`, and `rotaseer put` to a fake source writes new values there. Use fake sources for demos and tests only | Anyone with `get` on SecretSources or ClusterSecretSources reads those values, and that includes the server ServiceAccount. Discovery drops them, but the bytes reach the process |
| Vault fills up with tokens | Vault logins are cached per source and reused until two thirds of the lease have passed, or until Vault refuses the token | Each controller restart logs in again for each source. Old tokens live until their TTL ends |
| Rollout Auto restarts the wrong workloads | Only Deployments, StatefulSets and DaemonSets in the same namespace that read the target Secret, and only after a value change | A value change restarts every consumer at once. Use `Manual` where that is not acceptable |
| Too much access for the server | No Secret RBAC, read verbs only, separate ServiceAccount. CI enforces it | A cluster admin can grant more by hand |
| Inline literals reach the server | Only references and status are projected. Raw objects are dropped at once | Kubernetes cannot authorize by field. The bytes still reach the process |
| Unauthorized dashboard access | The server binds to `127.0.0.1:8080` when run by hand, but the chart sets `--listen=:8080`, so the pod listens on all interfaces. The chart creates a ClusterIP Service and no Ingress or LoadBalancer. With `--actions`, changes need an OIDC sign in | The read routes need no sign in, even with actions on. Anyone who can reach the Service or the pod reads the metadata. Use a NetworkPolicy or an authenticating proxy if the cluster is shared |
| Plan commands run by mistake | Commands are printed, never run | A human can still run the wrong command |
| False confidence in a rotation | Exact versions per SyncedSecret, grades A to D, retire only as a recommendation | Readers outside the listed namespaces are not seen |
| Stale data looks healthy | Collection times, degraded state, last success time | An old snapshot cannot show the current cluster |

## Dashboard actions

Off by default. With them on, a person signs in with OIDC and can sync a SyncedSecret or an ExternalSecret, restart a Deployment, StatefulSet or DaemonSet, and create or edit a SyncedSecret or SecretSource from the dashboard. The rotation plan puts these buttons on its steps.

- The person's RBAC decides, not Rotaseer's. The server calls the Kubernetes API with `Impersonate-User` and `Impersonate-Group` set to the person. The server ServiceAccount itself gets no write verb on any workload or Rotaseer resource.
- What the server may impersonate is bounded. Users: only the list in `server.actions.impersonate.users`; the chart refuses an empty list unless `server.actions.impersonate.anyUser=true` is set on purpose, and the RBAC check refuses unrestricted users without that choice. Groups: only the names in `server.actions.impersonate.groups`, through RBAC `resourceNames`. The chart refuses `system:` groups, never grants impersonation of service accounts, and `scripts/check-chart-rbac.sh` fails on either. The server also drops any group that is not on the list and refuses `system:` users and groups from the ID token, so nobody signs in as `system:masters`.
- Nothing changes without a check and a confirm. Every action is first sent as a server-side dry run (`dryRun=All`) as the person. The dashboard shows what would change and whether their access allows it, and applies only after they confirm. A refused dry run offers no confirm.
- Edits apply exactly what was checked. Create is a plain create, so an object someone made after the check is a conflict, not a merge. Edit uses server-side apply as the person, field manager `rotaseer-dashboard`, never forced. The dry run returns a diff of the object before and after, and the resource version it saw. The apply carries that version as a precondition, so it fails with a conflict if anyone changed the object in between. A field owned by another manager, such as an earlier `kubectl apply`, is a conflict too. The person can then ask to take over those fields, which runs a new forced dry run with its own diff and confirm, and is logged with `take_over`. Status, uid, managedFields and other server fields in the manifest are dropped. Only SyncedSecret and SecretSource can be edited; workloads, Secrets and ClusterSecretSources stay with Git and kubectl.
- GitOps stays the source of truth. When an object carries Argo CD (annotation or label tracking), Flux or Helm tracking, the server allows only the dry run, to show the diff, and refuses the apply and any take over. The dashboard shows no confirm and says to change it in Git. Otherwise the tool would revert the edit on its next sync.
- Every change is recorded. One JSON audit line per request, dry run or not, with user, groups, action, target and outcome. One Kubernetes Event on the object per applied change, written by the server ServiceAccount (it may only create events in the listed namespaces). The Kubernetes audit log also shows the impersonation.
- Sign in uses the authorization code flow with PKCE, state and nonce. The session is an AES-256-GCM sealed, HttpOnly, SameSite Strict cookie that expires after 8 hours. Every change needs the `X-Rotaseer-Csrf` header from the session. The client secret and session key are read from a mounted Secret, never from flags or env.

What a compromised server could still do with actions on: act as any user it may impersonate, inside that user's RBAC. With `anyUser=true` that includes built-in users such as `system:kube-controller-manager`, which have wide access; only use it with `server.actions.oidc.prefix` set, or keep actions off. Sessions are not revoked on the server: sign out clears the cookie, and a stolen cookie works until it expires (8 hours). Values still never pass through the server: `rotaseer put` stays in the CLI.

## CLI and the encrypted file format

The format is in [cli.md](https://github.com/Rotaseer/CLI/blob/main/docs/cli.md#file-format).

| Threat | Controls | Residual risk |
|---|---|---|
| Ciphertext is changed, moved to another key, or a value is removed or added | Each value is sealed with AES-256-GCM and its key path and type as additional data. An HMAC-SHA256 over every value, the path, kind and length of every map and list, every null, the settings and the recipient list is checked before any output. So an added `null`, `{}`, `[]` or trailing `- {}` fails too | None known |
| A recipient is swapped so that `edit` encrypts to an attacker | The recipient list is covered by the MAC, so the swap fails the check | Someone with a valid identity can still add a recipient and write a new MAC. Review recipient changes in git |
| Plaintext injected into a file encrypted with `--encrypted-regex` | Decrypt rejects a plaintext value under a key that should be encrypted. The MAC covers plaintext fields | None known |
| Value length leaks | None. Ciphertext length follows plaintext length, as with sops | Lengths are visible |
| Plaintext left on disk by `edit` | Private temp folder, 0600 file, filled with zeros and removed, editor stopped on a terminate signal | Editor swap and backup files, filesystem and SSD copies, and SIGKILL are out of reach |
| `put` reads the cluster with the user's kubeconfig | The client is built only when a source by name or an auth Secret needs it. Values are never printed | The user's own RBAC applies |
| An encrypted manifest is applied as is | The top-level `rotaseer` block makes it an invalid Secret | Decrypt before `kubectl apply` |

## The demo key is public

The demo fixture contains an age identity (`AGE-SECRET-KEY-1RLPH...`) and its recipient, so the demo can show encrypt and decrypt with real code. That identity is public. Never use it, or the demo recipient, for real data. Anything encrypted to it can be read by anyone.

## Assumptions

- Only trusted users can create SecretSources, ClusterSecretSources and SyncedSecrets in the listed namespaces.
- Credentials in listed namespaces are referenced through Secrets, not written as literals in workload env values or ESO templates.
- The cloud identities used by sources are scoped to the keys they need.
- None of the cloud providers has been run against the real service yet. The error mapping and the auth flows are tested against fakes only.

## Checks

- CI renders the chart and runs `scripts/check-chart-rbac.sh`.
- Provider tests put the word `s3cr3t` in fake server errors and check it never reaches a message.
- Server tests put sentinel values in ignored fields and check they never reach the snapshot or the API.
- The k3d run checked that no value appeared in events, status or logs, and used `kubectl auth can-i` to confirm the controller cannot list Secrets and the server cannot get them.
