# Rotaseer: product decision

Date: 2026-11-02. This document is built from the research dossier (competitors, demand, pricing and technical tracks) and the three debate positions (oss-first, compliance, skeptic). Every factual claim cites a URL. The source list is in section 11. Anything marked UNVERIFIED is a planning assumption or a claim we could not confirm.

---

## Update 2026-11-28: the dashboard can change the cluster

Signed in people can sync a SyncedSecret and restart workloads from the dashboard, as themselves, like the Sync and Restart buttons in ArgoCD. It is off by default. Login is OIDC; every change runs through Kubernetes impersonation, is checked with a server-side dry run, needs a confirm, and leaves an audit line and an Event. The design and its limits are in [threat-model.md](threat-model.md#dashboard-actions).

Next, in this order: create and edit SecretSources and SyncedSecrets with a server-side apply diff; run the rotation steps (plan, sync, restart, retire) from the dashboard. Two things stay out on purpose: the new value in a rotation is still written with `rotaseer put` from the CLI, so values never pass through the server; and installing or upgrading Rotaseer itself is left to Helm or ArgoCD.

## Update 2026-11-02 (later): direction changed

The owner chose to build Rotaseer as a full replacement for External Secrets Operator, with its own sync controller, a dashboard and a CLI that encrypts files locally. This goes against the research recommendation, which was a narrow, read-only tool next to ESO and a paid audit. The rotation plan, the verifier with grades A to D, the resource map, the brand and the demo approach stay. The current design is in [architecture.md](architecture.md) and [threat-model.md](threat-model.md).

The main risks the research named for this direction:

- ESO is free, Apache-2.0, a CNCF project and actively maintained, with about 6.9k GitHub stars and a list of known adopters. Teams have little reason to switch a working sync engine.
- A funded company, External Secrets Inc., tried to sell a superset of ESO and wound down on 2025-11-28, about two years in. See [trial-2026-11-02.md](trial-2026-11-02.md).
- Rotaseer now reads secret values and writes Kubernetes Secrets. The trust position of the first plan, never reading a value, no longer holds, and buyers will review it as they review ESO.
- Each provider has to be kept working as cloud APIs, SDKs and auth methods change. ESO spreads that load across many maintainers.

The sections below are kept as history. Where they conflict with this update, this update applies.

## Update 2026-11-02: day-30 trial done

External Secrets Inc. wound down on 2025-11-28. Its product can no longer be installed, its code is MIT on GitHub, and none of the consumer tracking was merged into ESO. Their consumer tracking also read and hashed secret values and only covered their own pushes. Details in [trial-2026-11-02.md](trial-2026-11-02.md).

What this changes:
- The day-30 kill test passes. Nobody ships per-consumer adoption proof and a proof-based retire gate for ESO-synced AWS SM secrets.
- The main competitor in this document is gone. Read every "ESO Inc." below as history.
- It is also a warning. A venture-backed company working on this exact chain shut down within about two years. That supports the narrow, audit-first plan over a standalone product, and it makes the day-60 buyer and auditor interviews the real test.
- The new watch item is upstream: ESO, external-secrets/reloader, GitGuardian and Infisical.
- Live verification uses the ESO Updated event as T0 until AWS metadata exists; syncedResourceVersion is not a sync signal.

## 1. Verdict

**Narrow the product. Do not build the original one.** The original product was self-serve SaaS at 99 / 299 / 699 EUR covering rotation execution. External Secrets Inc. already documents usage tracking, restarts and retire-only-when-unused for the same AWS SM to ESO to Kubernetes chain. Its pricing page has a free tier up to 5 clusters and charges $150 per cluster after that (https://www.externalsecrets.com/docs-sub/docs/enterprise/externalsecrets/credential-rotation, https://www.externalsecrets.com/pricing). Hosted SaaS would also need SOC 2, which costs about 10k to 80k USD in year 1 against a budget of 300 to 850 EUR (https://www.vanta.com/collection/soc-2/soc-2-audit-cost).

**Checked 2026-11-02:** the pricing page lists generators, workflows and audits per tier, but it does not list credential usage tracking or rotation in Free or Professional. The rotation doc presents the feature under External Secrets Enterprise and gives no release status. So the day-30 trial must confirm which tier includes it and whether it ships at all.

The version with the best odds has three parts:
- A **free, Apache-2.0, read-only scanner**. It never reads secret values.
- A **paid fixed-price "Rotation Readiness and Evidence Audit"** for regulated EU teams on EKS + ESO + AWS SM, run with that scanner.
- A **self-hosted evidence licence**, offered only after audits prove that someone pays for consumer-side proof.

Honest expectation: this is a side income with a sell-by date, roughly 15k to 30k EUR in year 1 if it works. It is not a venture-scale company. Everything stops if the ESO Inc. trial or the interviews in section 9 fail.

## 2. Positioning and problem statement

**Positioning (one sentence):** Rotaseer tells you, for one production credential, which workloads use it, what breaks if you rotate it now, and gives you a signed receipt that proves every consumer picked up the new version before the old one was retired, without ever reading a secret value.

**Problem in plain words:**
- Teams avoid rotating credentials because they cannot see who uses them and are afraid of breaking production. GitGuardian 2026: "Teams can't rotate secrets without risking production outages—so they don't." (https://www.gitguardian.com/state-of-secrets-sprawl-report-2026)
- When they do rotate, the only automated checks look at the store. AWS Security Hub SecretsManager.2 passes when the rotation Lambda succeeds (https://docs.aws.amazon.com/securityhub/latest/userguide/secretsmanager-controls.html). AWS testSecret checks the new credential against the database, not against the consumers (https://docs.aws.amazon.com/secretsmanager/latest/userguide/rotate-secrets_lambda-functions.html).
- Infisical only says apps "should have transitioned" (https://infisical.com/docs/documentation/platform/secret-rotation/overview).
- Checking that each consumer moved over is done by hand. From the GitGuardian blog: "Only the owner could confirm that their downstream jobs still ran." (https://blog.gitguardian.com/rotating-1-000-service-account-passwords-with-zero-outages-why-the-inventory-comes-first/)

## 3. Ideal customer profile and buyer

**ICP (judgment, UNVERIFIED until interviews):**
- EU fintech, payments or insurance companies with 100 to 1,000 engineers. Start with Portugal and Iberia through our own network.
- 2 to 10 EKS environments, AWS Secrets Manager as the store, ESO for sync, usually Reloader for restarts.
- A PCI DSS, DORA, ISO 27001 or SOC 2 audit due within 6 months.

**Who uses it:** platform and SRE engineers. They feel the pain and install Helm charts without procurement. Reloader has about 10.5k stars and 24.2B Docker Hub pulls, so restarts are a solved and free problem for them (https://github.com/stakater/Reloader).

**Who pays:** the Head of Security, the GRC lead or a vCISO, out of audit or services budget. Evidence that this is where the money sits:
- **DORA** has applied to financial entities since 2025-01-17 (https://www.eiopa.europa.eu/digital-operational-resilience-act-dora_en). Its RTS Art. 7 requires key lifecycle management "including generating, renewing, ... retiring, revoking and destroying" (https://www.esma.europa.eu/sites/default/files/2024-01/JC_2023_86_-_Final_report_on_draft_RTS_on_ICT_Risk_Management_Framework_and_on_simplified_ICT_Risk_Management_Framework.pdf). Caveats: Art. 7 is about cryptographic keys, and whether the adopted text matches the draft is UNVERIFIED.
- **PCI DSS v4.0** future-dated requirements have been mandatory since 2025-03-31 (https://blog.pcisecuritystandards.org/countdown-to-pci-dss-v4.0). Security Hub maps account credential changes to 8.6.3 (https://docs.aws.amazon.com/securityhub/latest/userguide/iam-controls.html). The exact PCI wording is UNVERIFIED.
- **NHI money goes to security buyers.** SailPoint bought Entro for about $200M and Cyera bought Oasis for $1B (https://news.google.com/rss/search?q=SailPoint+Entro+acquire, https://news.google.com/rss/search?q=Cyera+Oasis+Security+acquisition). This shows where the budget is. These deals are not comparable exits for us.

**Not our customer:**
- CISOs buying NHI platforms.
- Small teams that are happy with Reloader.
- Teams that already moved to IRSA, Pod Identity or RDS IAM auth.

**Biggest unknown:** whether auditors accept the free store-side Security Hub check as enough evidence. No track found a QSA or regulator asking for per-consumer proof (UNVERIFIED). This is the first thing the interviews must test.

## 4. Competitive gap

**What we can own, which nobody documents end to end:**
1. **Evidence keyed on the real credential, correlated across layers.** The chain is provider version change (T0), then the ESO `Updated` event per ExternalSecret, then per-workload pod lifecycle and rollout completion, then an optional app check, then old-version access. The receipt shows evidence grades, not a green tick.
   - The vendors each own one layer and stop there. GitGuardian verifies that the *old* secret is dead (https://docs.gitguardian.com/nhi-governance/discover-your-nhis).
   - VSO `rolloutRestartTargets` only patches an annotation (https://developer.hashicorp.com/vault/docs/deploy/kubernetes/vso/api-reference).
   - Oasis claims "verified" but documents no mechanism (https://www.oasis.security/blog/stop-worrying-start-rotating, UNVERIFIED).
2. **The "never reads values" trust position.** There is no Secret RBAC and the IAM policy has an explicit Deny on GetSecretValue. ESO reads values by design. ESO Inc. tracks pods through a "Pod Webhook with esi-cli" and by "actively scanning secret stores and targets" (credential-rotation doc above), which is more invasive.
3. **An audit artifact priced below the incumbents' audit tiers.** ESO Inc. lists "Audits" only on Enterprise Plus, which is custom quote (https://www.externalsecrets.com/pricing). Its Lineage page is still "Coming soon" (https://www.externalsecrets.com/docs-sub/docs/enterprise/audit/dashboard/lineage).

**How long it lasts:** 6 to 18 months at best. It is weak to moderate defensibility, not a moat.
- ESO Inc. owns the CRDs and can add a native "verified" condition.
- GitGuardian ($50M Series C, Feb 2026, https://news.google.com/rss/search?q=GitGuardian+funding+OR+acquisition+2026) already maps consumers.
- Infisical ($40M Series B, Oct 2026, https://news.google.com/rss/search?q=Infisical+Series+B+%2440M) owns the dual-credential state machine.
- Plan for being copied. The plausible endings are a niche evidence and consulting business, an upstream contribution story, or an acqui-hire.

## 5. Business model and pricing

| Offer | Price | What is in it | Why |
|---|---|---|---|
| **OSS scanner** (Apache-2.0) | Free | Single cluster: credential inventory (store + remoteRef.key), readiness plan per credential, live rotation verdict, AWS metadata reads with GetSecretValue denied | Distribution we can afford. Must be useful alone, otherwise nobody installs it |
| **Design-partner audit** (first 3) | 1,500 EUR, paid | Same as the full audit, in exchange for their auditor reviewing the receipt | Money must change hands for it to count as validation |
| **Rotation Readiness and Evidence Audit** | 4,500 EUR fixed, up to 3 clusters, about 5 to 8 person-days | Credential map, findings, runbook, one supervised rotation with a full receipt, control-mapping memo (PCI 8.3.9/8.6.3, DORA RTS Art. 7, Security Hub SecretsManager.1/.2/.4) | Fastest cash. A services engagement under NDA should avoid a product security review (UNVERIFIED). Pricing track range is 3k to 6k |
| **Evidence licence** (self-hosted, only after 3 or more audits sold) | 250 EUR per production environment per month, billed annually (3,000 EUR/yr), minimum 2 environments. Non-prod free | Persisted timeline beyond the 1h event TTL, signed JSON/PDF receipts per rotation, retire gate, history and lag statistics, multi-cluster, email support | A different buyer and artifact from ESO Inc.'s paid tiers ($150 per cluster), which may not include rotation tracking at all. Below Nirmata at $1,233/mo (https://nirmata.com/pricing/) and Upbound at $1,000/mo (https://www.upbound.io/pricing) |
| **Quarterly re-run retainer** (alternative to the licence) | 400 EUR/month | We re-run the audit and receipts each quarter | For customers who will not run the tool themselves |

**Dropped from the proposal:**
- The 99, 299 and 699 EUR monthly self-serve plans. They would compete with ESO Inc.'s free tier of 5 clusters if that tier includes rotation tracking, which is not confirmed, and they would need SOC 2.
- Hosted SaaS.
- Any Execute or Retire buttons in the default install.

**Other rules:**
- **AWS Marketplace:** use a private offer (3% fee) only when a buyer asks for it (https://docs.aws.amazon.com/marketplace/latest/userguide/listing-fees.html).
- **Company:** no Lda until the first audit is agreed. Setup is 360 EUR (https://registo.justica.gov.pt/Empresas/Empresa-na-Hora).

## 6. Revenue path

**First 10 customers:**
1. **Customers 1 to 3:** design-partner audits through our own network of Portuguese and Iberian fintech, payments and insurance contacts. Check employment contracts for conflicts of interest first.
2. **Customers 4 to 6:**
   - A public write-up with a reproducible measurement: "your ESO default refreshInterval of 1h plus single-user rotation means up to about 1h of dead password". The 1h default is from https://external-secrets.io/latest/api/externalsecret/, and the single-user behaviour from https://docs.aws.amazon.com/secretsmanager/latest/userguide/rotation-strategy.html.
   - A talk at Lisbon or Porto meetups, and helpful (not spammy) answers on ESO#6911 (https://github.com/external-secrets/external-secrets/issues/6911) and ESO#3218 (https://github.com/external-secrets/external-secrets/issues/3218).
3. **Customers 7 to 10:**
   - One or two PCI QSA or DORA consultancies that resell the audit, for a 15% referral fee.
   - Referrals from earlier customers.
   - OSS installs that hit an audit.

**12-month MRR range (all UNVERIFIED planning assumptions):**

| Case | Audits | Licences at month 12 | Year-1 cash | MRR-equivalent at month 12 |
|---|---|---|---|---|
| Fail | 0 to 1 | 0 | 0 to 1.5k | 0 (killed at day 90) |
| Realistic | 3 design partners + 2 full | 1 (2 environments) | about 13.5k | about 0.5k licence MRR, about 1.1k MRR-equivalent including audits |
| Good | 3 + 5 | 3 (8 environments) | about 31k | about 2k licence MRR |

**Costs and break-even:**
- **Year-1 costs** without SOC 2 or a pen test: about 4k to 10k EUR. That covers the accountant, insurance, legal templates and a demo cluster (pricing-track estimate, UNVERIFIED, needs local quotes). Founders are unpaid.
- **Break-even condition:** 2 full audits, or 1 audit plus 1 two-environment licence, covers fixed costs. That is roughly 8k EUR of revenue.
- **Ceiling:** 10k EUR MRR needs about 40 production environments (about 13 customers) or about 24 audits per year, which is all of our part-time capacity. That is the point where we decide to go full-time or stop. It is not a plan.

## 7. Product scope

| Stage | MVP now (read-only, about 8 to 9 pw core plus a demo) | Later (only if paid for) | Never |
|---|---|---|---|
| **Discover** | Parse `spec.data[].remoteRef`, `dataFrom.extract`, per-entry `sourceRef.storeRef`. Model ClusterExternalSecret as the parent. AWS ListSecrets/DescribeSecret/ListSecretVersionIds | `dataFrom.find` resolution, Vault, GCP and Azure metadata adapters | Reading secret values. Secret RBAC |
| **Map** | Credential node (store identity + key) grouped across namespaces, mapped to ExternalSecrets, then K8s Secrets, then workloads and their consumption mode. Flag PushSecret as a producer | Multi-cluster and multi-account aggregation | Becoming a secrets manager |
| **Assess** | Per-credential rotation plan with a verdict and ordered steps (section 8) | Policy packs per framework | Risk scoring that is not explainable |
| **Execute** | **Human-driven.** The plan prints the exact commands (`aws secretsmanager put-secret-value`, the force-sync annotation, `kubectl rollout restart`). The demo runs them by script | Opt-in, separate namespaced Role for force-sync and rollout restart, with an approval step and dry-run | Running rotation Lambdas or `RotateSecret` in prod without alternating users and a rollback plan. Default install with write permissions |
| **Verify** | T0 from a `VersionIdsToStages` change. Watch and persist the ESO `Updated` event. Oldest Ready pod start vs Secret update. Rollout completion. Opt-in `rotaseer.io/verify` app check | PromQL "no auth failures since T0". CloudTrail per-principal GetSecretValue | DB-side probing with customer DB credentials |
| **Retire** | Retire **recommendation**: all consumers adopted with grade B or better, a minimum soak time, and old version not accessed since adoption | CloudTrail old-version access analysis | Deleting or deprecating versions automatically |

**MVP demo requirement:** the demo must show the original promise end to end. It answers "Can I rotate now?" with a plan, then a human executes, then Rotaseer verifies per consumer, then gives a retire recommendation and a receipt.

## 8. Build spec for the next engineering step

The repo state this spec was written against, before the MVP. It is kept for history. The current state is in [architecture.md](architecture.md).
- `internal/discovery/eso.go` never reads `remoteRef` or `dataFrom`.
- `internal/dependency/graph.go` joins only on `namespace/targetSecretName`.
- `Workload.LastObservedPodStart` in `internal/model/types.go` holds the newest pod start.
- The API serves only `/api/v1/externalsecrets`, `/workloads`, `/findings` and `/dependencies/{ns}/{es}` (`internal/api/server.go`).
- Storage is in memory (`internal/state/store.go`).

### 8.1 Data model (add to `internal/model/types.go`)

```go
// A credential is one remote value in one store, not an ExternalSecret.
type CredentialKey struct {
    Provider string `json:"provider"`           // "aws-secretsmanager"
    Account  string `json:"account,omitempty"`  // filled once AWS is connected
    Region   string `json:"region"`             // from store spec.provider.aws.region
    Key      string `json:"key"`                // remoteRef.key (name or ARN)
    StoreRef string `json:"storeRef"`           // kind/ns/name, used until ARN is known
}
// ID = base32(sha256(canonical)) where canonical = ARN if known,
// else provider|region|storeRef|key. Collapse nodes by ARN after DescribeSecret.

type Credential struct {
    ID          string            `json:"id"`
    Key         CredentialKey     `json:"key"`
    DisplayName string            `json:"displayName"`
    Properties  []string          `json:"properties"`  // remoteRef.property values used
    Remote      *RemoteMetadata   `json:"remote,omitempty"`
    Bindings    []Binding         `json:"bindings"`    // one per ExternalSecret data entry
    Producers   []ProducerRef     `json:"producers"`   // PushSecrets writing this key
    Plan        RotationPlan      `json:"plan"`
    Resolution  string            `json:"resolution"`  // resolved | unresolved_find | missing_store
}

type RemoteMetadata struct {          // DescribeSecret + ListSecretVersionIds, never values
    ARN               string              `json:"arn"`
    RotationEnabled   bool                `json:"rotationEnabled"`
    LastRotatedDate   *time.Time          `json:"lastRotatedDate,omitempty"`
    LastChangedDate   *time.Time          `json:"lastChangedDate,omitempty"`
    NextRotationDate  *time.Time          `json:"nextRotationDate,omitempty"`
    Versions          []RemoteVersion     `json:"versions"`
}
type RemoteVersion struct {
    VersionID        string     `json:"versionId"`
    Stages           []string   `json:"stages"`          // AWSCURRENT, AWSPREVIOUS, AWSPENDING
    CreatedDate      *time.Time `json:"createdDate,omitempty"`
    LastAccessedDate *time.Time `json:"lastAccessedDate,omitempty"` // day resolution only
}

type Binding struct {                 // ExternalSecret -> Secret -> consumers
    ExternalSecret   ObjectRef        `json:"externalSecret"`
    Parent           *ObjectRef       `json:"parent,omitempty"` // ClusterExternalSecret
    TargetSecret     string           `json:"targetSecret"`
    VersionPin       string           `json:"versionPin,omitempty"` // remoteRef.version
    RefreshPolicy    string           `json:"refreshPolicy"`   // Periodic|OnChange|CreatedOnce
    RefreshInterval  string           `json:"refreshInterval"`
    SyncState        string           `json:"syncState"`
    LastUpdatedEvent *time.Time       `json:"lastUpdatedEvent,omitempty"` // persisted ESO Updated event
    Consumers        []Consumer       `json:"consumers"`
}

type Consumer struct {
    Workload        ObjectRef  `json:"workload"`        // kind/ns/name
    Mode            string     `json:"mode"`            // env | envFrom | volume | subPath
    Container       string     `json:"container"`
    ReloadHint      string     `json:"reloadHint"`      // reloader | rotaseer.io/reload=hot|restart | none
    VerifyURL       string     `json:"verifyUrl,omitempty"` // rotaseer.io/verify annotation
    OldestReadyPodStart *time.Time `json:"oldestReadyPodStart,omitempty"` // replaces newest
    RolloutComplete bool       `json:"rolloutComplete"`
}

type RotationPlan struct {
    Verdict  string     `json:"verdict"`  // SAFE | NEEDS_STEPS | BLOCKED | UNKNOWN
    Reasons  []string   `json:"reasons"`
    Steps    []PlanStep `json:"steps"`
    MaxStaleWindow string `json:"maxStaleWindow"` // e.g. "up to 1h (refreshInterval) + restart"
}
type PlanStep struct {
    Order   int      `json:"order"`
    Kind    string   `json:"kind"`    // rotate_remote | force_sync | restart | wait_propagation | verify | retire
    Target  ObjectRef `json:"target"`
    Command string   `json:"command"` // exact human command, not executed by default
    Reason  string   `json:"reason"`
}

type Rotation struct {               // one rotation event, persisted in SQLite
    ID           string          `json:"id"`
    CredentialID string          `json:"credentialId"`
    T0           time.Time       `json:"t0"`            // new AWSCURRENT detected
    NewVersion   string          `json:"newVersion"`
    OldVersion   string          `json:"oldVersion"`
    State        string          `json:"state"`         // PENDING_SYNC|SYNCED|CONSUMERS_PENDING|VERIFIED|RETIRE_READY|STALLED
    Consumers    []ConsumerProof `json:"consumers"`
    Retire       RetireDecision  `json:"retire"`
}
type ConsumerProof struct {
    Workload   ObjectRef `json:"workload"`
    Mode       string    `json:"mode"`
    Status     string    `json:"status"`  // adopted | pending_restart | propagated_reload_unproven | failed_check | unknown
    Grade      string    `json:"grade"`   // A | B | C | D
    Evidence   []string  `json:"evidence"`
    ObservedAt time.Time `json:"observedAt"`
}
type RetireDecision struct {
    Recommended bool     `json:"recommended"`
    Blockers    []string `json:"blockers"`
    OldVersionLastAccessed *time.Time `json:"oldVersionLastAccessed,omitempty"`
}
```

### 8.2 API endpoints (add to `internal/api/server.go`, keep the existing ones)

- `GET /api/v1/credentials?verdict=&namespace=&search=&limit=&offset=` returns the list with verdict, binding count and consumer count.
- `GET /api/v1/credentials/{id}` returns the credential, remote metadata, bindings and consumers.
- `GET /api/v1/credentials/{id}/plan` returns the RotationPlan. This answers "Can I rotate this now?".
- `GET /api/v1/credentials/{id}/rotations` returns the rotation history.
- `GET /api/v1/rotations/{id}` returns the live verification state.
- `GET /api/v1/rotations/{id}/receipt?format=json` returns the receipt. JSON is signed with an ed25519 key from a K8s Secret the operator creates. PDF comes later.
- `GET /api/v1/settings` gains `aws.connected`, `eventsWatch.enabled` and `persistence.path`.
- `GET /api/v1/demo/state` and `POST /api/v1/demo/advance` exist only when `ROTASEER_DEMO=1`. They step the fixture timeline.

Keep the existing validation rules (namespace regex, limit up to 200, search up to 100 characters). Build the existing `/externalsecrets` view from bindings.

### 8.3 Plan logic: verdict and step rules (`internal/analyzer/plan.go`)

The rules are evaluated per binding and per consumer. The credential takes the worst verdict, in the order BLOCKED > UNKNOWN > NEEDS_STEPS > SAFE.

| # | Condition | Verdict impact | Step emitted |
|---|---|---|---|
| R1 | Any binding SyncState is failing, or the store is not Ready | BLOCKED | "Fix sync first" |
| R2 | `refreshPolicy: CreatedOnce` | BLOCKED | Recreate the ExternalSecret, because it never re-syncs |
| R3 | `remoteRef.version` pinned to a VersionId (`uuid/`) or a non-AWSCURRENT stage | BLOCKED | Unpin, or bump the pin in Git |
| R4 | A PushSecret writes this key | BLOCKED | "Rotate at source; a manual PutSecretValue will be overwritten" |
| R5 | `dataFrom.find`, or a missing ExternalSecret/Secret | UNKNOWN | Connect AWS or fix references |
| R6 | `refreshPolicy: Periodic` | NEEDS_STEPS | `force_sync`: `kubectl annotate es <n> force-sync=$(date +%s) --overwrite` per binding. When a ClusterExternalSecret owns the ExternalSecret, patch spec.externalSecretMetadata.annotations on the parent instead (child annotations are removed, see [trial-2026-11-02.md](trial-2026-11-02.md)). maxStaleWindow = refreshInterval |
| R7 | `refreshPolicy: OnChange` | NEEDS_STEPS | `force_sync`, required because the remote change alone does not trigger a sync |
| R8 | Mode env or envFrom | NEEDS_STEPS | `restart`, after the binding's Updated event. If a Reloader annotation is present, mark it "automatic if Reloader runs"; verification confirms it and the command stays as a fallback |
| R9 | Mode subPath | NEEDS_STEPS. The file never updates, so a hot reload is impossible | `restart`. If a Reloader annotation is present, mark it "automatic if Reloader runs"; verification confirms it and the command stays as a fallback |
| R10 | Mode volume without subPath, `rotaseer.io/reload=hot` | NEEDS_STEPS | `wait_propagation` (kubelet sync period + cache TTL), then `verify`. The app re-read is unproven unless there is a verify URL |
| R11 | Mode volume, no hot hint | NEEDS_STEPS | Treat as R8 (restart), because the app reload is unknown |
| R12 | Consumer is a bare Pod, or a running Job, with env or subPath | BLOCKED for that consumer | "No controller to restart; wait for completion or delete manually" |
| R13 | CronJob consumer | No impact | Note "next run picks up the new value after sync" |
| R14 | Any env or subPath consumer and AWS rotation is single-user (RotationLambdaARN present; strategy not detectable from metadata, so this is a warning) | Warning only | Recommend alternating users (https://docs.aws.amazon.com/secretsmanager/latest/userguide/rotation-strategy.html) |
| R15 | Consumers across N namespaces | No impact | Order the steps per namespace. force_sync comes before restart, and verify comes last |
| R16 | No bindings and no consumers | SAFE | Only `rotate_remote` and `retire` |

SAFE only means that every consumer is either a volume with the hot hint and a verify URL, or a CronJob, and that no other rule fired.

### 8.4 Verification signals and grades

| Grade | Signal | Source |
|---|---|---|
| T0 | Poll DescribeSecret every 60s and detect a change of the version holding AWSCURRENT | https://docs.aws.amazon.com/secretsmanager/latest/apireference/API_DescribeSecret.html |
| Sync proof | ESO Event `reason=Updated` on the ExternalSecret after T0. It is emitted only when the target Secret changed. It has to be watched and persisted, because events expire after 1h | ESO controller source (https://github.com/external-secrets/external-secrets); https://kubernetes.io/docs/reference/command-line-tools-reference/kube-apiserver/ |
| Weak sync | `status.refreshTime > T0` with no Updated event. Label it weak, because refreshTime is set on every reconcile | same ESO source |
| **A** | Verify URL returns 2xx after the consumer is adopted (the app authenticated with its current credential) | Rotaseer annotation |
| **B** | Oldest Ready pod started after the Updated event, and the rollout is complete (`observedGeneration` current, `updatedReplicas == replicas == availableReplicas`). Or a Reloader `last-reloaded-from` annotation after the event plus rollout complete | https://github.com/stakater/Reloader |
| **C** | Volume consumer: time since the Updated event is greater than the propagation window, and the reload is unproven | https://kubernetes.io/docs/concepts/configuration/secret/ |
| **D** | Only weak sync, or no data | |
| Retire gate | All consumers at grade B or better, AND soak time of 24h or more since the last adoption (configurable), AND the old version's `LastAccessedDate` is not later than the adoption day. Day resolution only, and ESO's own role hides workloads, so state this in the receipt | https://docs.aws.amazon.com/secretsmanager/latest/apireference/API_SecretVersionsListEntry.html |

**RBAC and IAM additions:**
- Kubernetes: `events` list/watch, and `clusterexternalsecrets` and `pushsecrets` list. Still no `secrets`.
- IAM: `secretsmanager:ListSecrets`, `DescribeSecret`, `ListSecretVersionIds`, plus an explicit Deny on `GetSecretValue` and `BatchGetSecretValue`, through IRSA or Pod Identity.

**Persistence:** SQLite on a PVC. Tables are `rotations`, `events` and `pod_observations`.

**Collector change:** compute the oldest Ready pod start per workload, plus rollout status.

### 8.5 Public demo story (fictional data based on the proposal example)

- The fictional company is "Northwind Pay". The credential is AWS SM `prod/orders-db` in `eu-west-1`.
- The single-user rotation strategy is assumed.
- The ClusterSecretStore is `aws-prod`, with `refreshInterval: 1h`.
- Consumers:
  - `checkout/checkout-api` (Deployment, 3 replicas) reads `DB_PASSWORD` from **env**, has a Reloader annotation and a verify URL.
  - `billing/invoice-worker` (Deployment, 2 replicas) reads it from a **volume subPath** `/etc/db/password`, with no Reloader.

The demo runs in five steps:

1. **"Can I rotate now?"** The plan shows NEEDS_STEPS. The steps are force-sync the ClusterExternalSecret that owns both ExternalSecrets, restart invoice-worker (subPath never updates), check that Reloader restarts checkout-api or restart it yourself, then verify. Max stale window: up to 1h without force-sync.
2. **Execute (human).** A scripted `put-secret-value`. Rotaseer detects T0 at 10:00.
3. **Verify.**
   - 10:01 Updated event in `checkout`. 10:03 checkout-api rollout complete, verify 200, grade A.
   - The `billing` ExternalSecret has synced too, but invoice-worker pods are still from before the update. Its status is "pending_restart" and the receipt is red.
4. **The operator restarts invoice-worker.** At 10:09 the rollout is complete and the grade is B.
5. **Retire.** After the soak, the old version shows no access, so retire is recommended. The signed receipt reads: "Rotation of prod/orders-db started at 10:00. 2 of 2 ExternalSecrets updated. 2 of 2 workloads adopted (A, B). Retiring the old version (AWSPREVIOUS) is recommended."

**Two ways to run it:**
- **Fixture mode** (`ROTASEER_DEMO=1`, a timeline in `deploy/demo/`) for the website.
- **A reproducible kind + ESO + LocalStack script** (`make demo-live`) for talks. Whether ESO's AWS provider works against a LocalStack endpoint is UNVERIFIED and must be tested first.

**Real-cluster validation** on a sandbox EKS cluster with real ESO is still mandatory before any customer audit. It has not been done yet. The Kind + ESO smoke test is not a substitute.

## 9. Validation plan

**Days 0 to 30:**
- **ESO Inc. trial.** One person runs ESO Inc. on a sandbox EKS cluster with AWS SM, the same chain. Confirm which tier includes credential usage tracking and rotation, and whether it has shipped. Document what "tracks which Kubernetes Pods are using specific credentials" really does, and what it costs.
- **Engineering.** Build the credential model (1a), the plan rules (8.3) and fixture demo mode, about 3 pw.
- **Interview list.** Build a list of 30 target contacts.

**Days 31 to 60:**
- **Interviews.** 12 to 15 in total: about 8 security or GRC owners, about 5 platform leads, plus 3 to 5 auditors (PCI QSA, ISO 27001 lead auditor, DORA consultant).
- **Engineering.** Add AWS metadata (2a) and the event watch plus persistence (3a).

**Days 61 to 90:**
- **Sales.** Pitch the design-partner audit to every qualified yes.
- **Engineering.** Build the consumer verdict (3c/3d) and validate on a real cluster.
- **Launch.** Publish the OSS repo and the "refreshInterval" write-up.

**Interview script outline:**
1. Walk me through the last production credential you rotated. Who decided, how long did it take, and what broke or nearly broke?
2. How do you find every consumer of a credential today? How long does that take for one database password?
3. After a rotation, how do you confirm each service picked up the new value before you revoke the old one?
4. What does your auditor accept today as rotation evidence? Is a Security Hub check or a Lambda log enough? Has anyone asked for consumer-side proof? (For auditors: would a per-consumer receipt close or prevent a finding that Security Hub does not?)
5. Do you use ESO Inc., Reloader, Infisical, Doppler or GitGuardian for this? What is missing?
6. Which credentials do you avoid rotating because you are afraid to, and how many are there?
7. If a receipt like this one (show the demo) were in your audit pack, would you pay 4,500 EUR for an audit, or 3,000 EUR per production environment per year? Which budget would it come from?
8. What would block installing a read-only in-cluster tool that never reads secret values?

**Kill criteria (all must pass to continue):**

| When | Pass condition | If it fails |
|---|---|---|
| Day 30 | **Passed 2026-11-02.** ESO Inc. shut down and nothing equivalent ships upstream, see [trial-2026-11-02.md](trial-2026-11-02.md) | Kill the product. At most, sell ESO setup as consulting |
| Day 60 | At least 3 of 10 to 15 buyers say they would pay 3k EUR or more per year, AND at least 2 of 5 auditors say consumer-side evidence would close or prevent a finding | Kill the paid thesis. Keep the OSS repo as a portfolio piece and spend nothing more |
| Day 90 | At least 1 paid design-partner audit (1,500 EUR or more, invoiced) | Kill |
| Month 6 | At least 3 paid audits, and at least 1 receipt reviewed by a real auditor | Stop the build, consulting only |
| Month 12 | At least 15k EUR cumulative revenue and at least 3 paying customers | Stop as a business, offer the scanner upstream |
| Any time | ESO or external-secrets/reloader merges consumer adoption tracking, or Infisical or GitGuardian ships pod-adoption-gated revocation | Re-decide within 30 days: narrow to auditor services, or stop |

## 10. Where the positions disagreed and how this was resolved

| Topic | oss-first | compliance | skeptic | Resolution |
|---|---|---|---|---|
| Lead motion | OSS launch first, paid pilots later | Auditor channel and design partners first | Paid audit only, OSS as a tool | **Audit first, OSS in parallel.** Every track shows OSS conversion is slow: 1 to 2 licences in 12 months (pricing track). Audits are the only path to cash within 3 to 4 months. OSS still ships at day 90, because the audit tool and the funnel are the same code |
| Paid unit | 3,600 or 9,000 EUR per organisation per year | 250 EUR per production environment per month | Retainer, no licence | **Compliance's per-environment licence, but gated.** Offer it only after 3 audits prove willingness to pay. The retainer is the fallback |
| Build size before selling | 13 pw full MVP before launch | 13 pw while interviewing | 8 to 9 pw, only what the audit needs | **Skeptic's scope plus the demo.** About 3 pw before the interviews start, about 9 pw by day 90. The opt-in verify check and signed receipts come only if the day-60 gate passes |
| Execute | Later, paid | Out of scope | Never | **Human-driven in the MVP.** The plan prints commands and the demo runs them by script. Opt-in write Role later. Never in the default install |
| 12-month target | About 1.35k licence MRR, 25k cash | Base 3k MRR, 27k revenue | About 18k revenue, "pocket money" | **Realistic case is about 13.5k cash and about 1.1k MRR-equivalent; good case is about 31k and about 2k.** The compliance base case relies on unverified conversion rates (60% Pack to licence) |
| First action | Trial ESO Inc. | Interview auditors | Trial ESO Inc. before any build | **Both, in the first 30 days.** The ESO Inc. trial is the cheapest test that could end the debate |
| Company or feature | Niche company, possible acqui-hire | Company if auditors bite | Feature, consulting with a sell-by date | **Treat it as a feature plus consulting until the day-90 gate.** Decide on going full-time or stopping only at 10k MRR |

## 11. Sources

- https://www.externalsecrets.com/pricing
- https://www.externalsecrets.com/docs-sub/docs/enterprise/externalsecrets/credential-rotation
- https://www.externalsecrets.com/docs-sub/docs/enterprise/audit/dashboard/lineage
- https://www.externalsecrets.com/products
- https://github.com/external-secrets-inc/reloader
- https://external-secrets.io/latest/api/externalsecret/
- https://external-secrets.io/latest/api/clusterexternalsecret/
- https://external-secrets.io/latest/api/pushsecret/
- https://external-secrets.io/latest/provider/aws-secrets-manager/
- https://github.com/external-secrets/external-secrets
- https://github.com/external-secrets/external-secrets/issues/6911
- https://github.com/external-secrets/external-secrets/issues/3218
- https://github.com/external-secrets/external-secrets/blob/main/ADOPTERS.md
- https://github.com/stakater/Reloader
- https://github.com/kubernetes/kubernetes/issues/22368
- https://kubernetes.io/docs/concepts/configuration/secret/
- https://kubernetes.io/docs/reference/command-line-tools-reference/kube-apiserver/
- https://docs.aws.amazon.com/secretsmanager/latest/apireference/API_DescribeSecret.html
- https://docs.aws.amazon.com/secretsmanager/latest/apireference/API_SecretVersionsListEntry.html
- https://docs.aws.amazon.com/secretsmanager/latest/userguide/rotation-strategy.html
- https://docs.aws.amazon.com/secretsmanager/latest/userguide/rotate-secrets_lambda-functions.html
- https://docs.aws.amazon.com/securityhub/latest/userguide/secretsmanager-controls.html
- https://docs.aws.amazon.com/securityhub/latest/userguide/iam-controls.html
- https://aws.amazon.com/secrets-manager/pricing/
- https://docs.aws.amazon.com/marketplace/latest/userguide/listing-fees.html
- https://developer.hashicorp.com/vault/docs/deploy/kubernetes/vso/api-reference
- https://infisical.com/pricing
- https://infisical.com/docs/documentation/platform/secret-rotation/overview
- https://www.doppler.com/pricing
- https://docs.gitguardian.com/nhi-governance/discover-your-nhis
- https://www.gitguardian.com/state-of-secrets-sprawl-report-2026
- https://blog.gitguardian.com/rotating-1-000-service-account-passwords-with-zero-outages-why-the-inventory-comes-first/
- https://www.oasis.security/blog/stop-worrying-start-rotating
- https://www.oasis.security/blog/dont-look-back-in-anger-how-cloudflares-outage-highlights-the-need-for-safer-rotations
- https://blog.cloudflare.com/thanksgiving-2023-security-incident/
- https://www.cisa.gov/sites/default/files/2025-03/CSRBReviewOfTheSummer2023MEOIntrusion508.pdf
- https://stackoverflow.com/questions/78081417
- https://pages.nist.gov/800-63-4/sp800-63b.html
- https://www.eiopa.europa.eu/digital-operational-resilience-act-dora_en
- https://www.esma.europa.eu/sites/default/files/2024-01/JC_2023_86_-_Final_report_on_draft_RTS_on_ICT_Risk_Management_Framework_and_on_simplified_ICT_Risk_Management_Framework.pdf
- https://blog.pcisecuritystandards.org/countdown-to-pci-dss-v4.0
- https://news.google.com/rss/search?q=SailPoint+Entro+acquire
- https://news.google.com/rss/search?q=Cyera+Oasis+Security+acquisition
- https://news.google.com/rss/search?q=GitGuardian+funding+OR+acquisition+2026
- https://news.google.com/rss/search?q=Infisical+Series+B+%2440M
- https://nirmata.com/pricing/
- https://www.upbound.io/pricing
- https://www.vanta.com/collection/soc-2/soc-2-audit-cost
- https://registo.justica.gov.pt/Empresas/Empresa-na-Hora

Repo files this spec is based on:
- /Users/miguel.santos/Documents/Projects/rotaseer/repo/internal/model/types.go
- /Users/miguel.santos/Documents/Projects/rotaseer/repo/internal/discovery/eso.go
- /Users/miguel.santos/Documents/Projects/rotaseer/repo/internal/dependency/graph.go
- /Users/miguel.santos/Documents/Projects/rotaseer/repo/internal/api/server.go
- /Users/miguel.santos/Documents/Projects/rotaseer/repo/internal/state/store.go
- /Users/miguel.santos/Documents/Projects/rotaseer/repo/docs/architecture.md