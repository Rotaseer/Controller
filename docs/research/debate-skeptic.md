# Skeptic position: do not build Rotaseer as a standalone product

## Verdict

Do not build Rotaseer as a standalone SaaS or as a licensed product. The only version that holds up is much narrower and has two parts:

1. **A paid audit.** A fixed-price, read-only "rotation readiness and evidence" engagement for regulated EU teams on EKS + ESO + AWS Secrets Manager.
2. **A free scanner.** A small OSS read-only scanner, used as the tool for those audits. Where it makes sense, upstream it into ESO or Reloader rather than guarding it as a moat.

This is a consulting side income with a sell-by date. It is not a startup. If the audit cannot find 3 paying buyers in 4 months, stop.

## Attack 1: the exact product already exists, sold by the people who own the operator

The proposal's first use case is AWS SM -> ESO -> Kubernetes Secret -> workloads. External Secrets Inc., the ESO maintainers' company, already documents the full Discover / Execute / Verify / Retire loop for that chain. I re-fetched their docs today (2026-11-02):

- **Usage tracking:** "tracks which Kubernetes Pods are using specific credentials, which files on which VMs contain credential data".
- **Restarts:** they restart workloads through their Reloader ("Deployment rollouts, StatefulSet updates, DaemonSet refreshes, External Secrets reconciliation").
- **Retire:** "Old credentials are only deleted when two conditions are met: a new credential has been successfully distributed AND the old credential is no longer in use by any application".
- **Providers:** AWS Secrets Manager and Vault are both named.
- Source: https://www.externalsecrets.com/docs-sub/docs/enterprise/externalsecrets/credential-rotation

That is the Rotaseer promise, sentence for sentence, from the vendor who controls the CRD we read.

They can add a native "verified" condition to the controller. We can only infer it from the outside. Their pricing is free up to 5 clusters, then $150 per cluster per month or $1,500 per year, with extra clusters at $50 per month (https://www.externalsecrets.com/pricing). Our 99 EUR (1 cluster) and 299 EUR (5 clusters) tiers sit under a free tier.

How deep their implementation goes is UNVERIFIED. Nobody on the team has trialled it. But a POC team cannot bet a company on the incumbent's docs being vapourware.

## Attack 2: "verification" is a feature, and three funded players are one sprint away from it

The competitor track already concluded: "Honestly, it looks like a feature. Every piece of it sits next to something an incumbent already ships."

- **GitGuardian** already shows consumers ("Consumers: services, scripts, or jobs that authenticate using these secrets", https://docs.gitguardian.com/nhi-governance/discover-your-nhis). It has Kubernetes and AWS SM collectors and raised a $50M Series C in Feb 2026 (Google News RSS, cited in the dossier).
- **Infisical** owns a dual-phase rotation engine and a K8s operator, and raised a $40M Series B at a $600M valuation on 27 Oct 2026 (https://news.google.com/rss/search?q=Infisical+Series+B+%2440M). Today it only says apps "should have transitioned" (https://infisical.com/docs/documentation/platform/secret-rotation/overview). Closing that gap is one release for them.
- **Stakater Reloader** (10.5k stars, enterprise tier, https://github.com/stakater/Reloader) is a single "rollout completed after change" status field away from the cheapest part of our value.

The technical track's own moat assessment: "None of these is a hard moat. A plausible end state is being acquired or copied by ESO Inc." I agree, and it decides the question. A 4-person part-time team cannot out-ship the controller owner on its own CRDs.

## Attack 3: the budget holder is not who we can reach, and NHI demand is being absorbed by platforms

- **The 2026 exits are platform consolidation, not proof of a market for a verification layer:**
  - Palo Alto / CyberArk, $25B
  - Cyera / Oasis, $1B
  - SailPoint / Entro, about $200M
  - Cisco / Astrix
  - Snowflake / Natoma, $128.3M
  - Sources: the dossier's Google News RSS citations, plus https://www.sailpoint.com/products/agentic-ai-security and https://astrix.security/ ("standalone sales ended June 30, 2026").
- **Wrong buyer.** These deals sell to enterprise CISOs on an AI-agent story. The demand track names security and GRC as the budget holder, and platform/SRE as the people who feel the pain. We can reach platform engineers through GitHub, but they already have Reloader for free (24.2 billion Docker Hub pulls, Docker Hub API per the dossier).
- **The automated audit check is free and stops at the store.** AWS Security Hub SecretsManager.2 passes when the rotation Lambda succeeds (https://docs.aws.amazon.com/securityhub/latest/userguide/secretsmanager-controls.html). For most auditors that green check is the evidence today. Whether an auditor will ever demand per-pod proof is UNVERIFIED. Nobody in the dossier found a regulator or QSA asking for it.

## Attack 4: the pain is real in general, but not in this exact shape

- **The strongest evidence is about something else.** Storm-0558 (https://www.cisa.gov/sites/default/files/2025-03/CSRBReviewOfTheSummer2023MEOIntrusion508.pdf), Cloudflare 2023 (https://blog.cloudflare.com/thanksgiving-2023-security-incident/), Snowflake/UNC5537 (https://cloud.google.com/blog/topics/threat-intelligence/unc5537-snowflake-data-theft-extortion) and Internet Archive (https://www.bleepingcomputer.com/news/security/internet-archive-breached-again-through-stolen-access-tokens/) are inventory failures or never-rotated failures. None is an ESO consumer that kept a stale value.
- **No public case of the exact failure.** The demand track found "no public postmortem where rotating a secret in ESO or AWS Secrets Manager broke Kubernetes workloads". The closest Stack Overflow question has 130 views (https://stackoverflow.com/questions/78081417).
- **The closest gap has no visible demand.** ESO#6911 is real but has 0 reactions (https://github.com/external-secrets/external-secrets/issues/6911).
- **Frequency is low.** Rotations come every 90 days or after an incident. Low-frequency, high-severity pain gets bought as a one-off service, not as a monthly subscription.
- **The problem is shrinking.** IRSA, Pod Identity, RDS IAM auth and ESO generators remove static secrets. NIST 800-63B-4 says "SHALL NOT require subscribers to change passwords periodically" (https://pages.nist.gov/800-63-4/sp800-63b.html). That weakens the scheduled-rotation pitch.

## Attack 5: the POC is further from the product than it looks

- **The data model is wrong.** `internal/discovery/eso.go` never parses `spec.data[].remoteRef` or `dataFrom`, so the POC cannot answer "all consumers of this key". That join is the whole premise.
- **The aggregation is wrong.** It stores the newest pod start per workload. Proof needs the oldest Ready pod.
- **The status fields prove nothing.** `status.refreshTime` is set on every reconcile, and `syncedResourceVersion` is the ExternalSecret's own version, not the provider's. The only real signal is the ESO `Updated` Event, which is gone after 1h (`--event-ttl`, https://kubernetes.io/docs/reference/command-line-tools-reference/kube-apiserver/).
- **Getting to a real MVP needs a lot:** a watch, persistence, AWS IAM, and an opt-in app endpoint that customers must write themselves. The technical track estimates about 13 person-weeks, which is 3 to 4 months part time, before one honest demo.
- **The "never reads values" trust asset has a ceiling.** It also means we can never see whether an env var actually holds the new value. Without the opt-in `/verify` endpoint (3e), a "proof" is circumstantial ("restarted after update"). A competitor with a pod webhook, which ESO Inc. has, sees more than we do.

## Attack 6: the economics do not close for this team

- **Hosted SaaS** needs SOC 2: 10k-80k+ USD in year 1 (https://www.vanta.com/collection/soc-2/soc-2-audit-cost), Vanta at 12k-28k USD/yr (https://www.vendr.com/marketplace/vanta), and a pen test at 5k-30k USD (https://www.getastra.com/blog/security-audit/penetration-testing-cost/). The budget is 300-850 EUR.
- **Fixed costs** without SOC 2 run about 4k-10k EUR in year 1 (UNVERIFIED), so roughly 350-850 EUR MRR just to break even, unpaid.
- **The pricing track's own self-serve scenario** gives 0-900 EUR MRR at 12 months and needs about 550 signups to reach 2k MRR. That is negative after costs.
- **Open-core licence** gives 1-2 licences in 12 months, a 3-6 month sales cycle (UNVERIFIED), and needs about 2,000 installs for 10k MRR. That is out of reach for a side project.

## Evidence that hurts my position (named honestly)

- **Real verification gaps at incumbents.** Infisical admits apps only "should have transitioned". Doppler, VSO and the 1Password operator only restart. AWS testSecret checks the DB, not the consumers. If ESO Inc.'s "tracks which Pods" turns out to be shallow, a real gap exists.
- **ESO Inc. gates audits higher up.** Its pricing page lists "Audits" only on Enterprise Plus, which is custom-quote (https://www.externalsecrets.com/pricing). Its Lineage page is "Coming soon" (https://www.externalsecrets.com/docs-sub/docs/enterprise/audit/dashboard/lineage). An affordable, self-hosted evidence report has an opening below that tier, for now.
- **Verification is done by hand today.** The GitGuardian guest post of 28 Oct 2026: "Only the owner could confirm that their downstream jobs still ran" (https://blog.gitguardian.com/rotating-1-000-service-account-passwords-with-zero-outages-why-the-inventory-comes-first/).
- **The Cloudflare R2 incident** (21 Mar 2025) is exactly the verify-before-retire failure. It is sourced only via Oasis marketing (https://www.oasis.security/blog/dont-look-back-in-anger-how-cloudflares-outage-highlights-the-need-for-safer-rotations); the primary postmortem is UNVERIFIED.
- **Regulation does require lifecycle management with documented evidence.** DORA RTS Art. 7 requires key lifecycle management "including generating, renewing, ... retiring, revoking and destroying" (https://www.esma.europa.eu/sites/default/files/2024-01/JC_2023_86_-_Final_report_on_draft_RTS_on_ICT_Risk_Management_Framework_and_on_simplified_ICT_Risk_Management_Framework.pdf). PCI DSS 4.0 future-dated items have been mandatory since 31 Mar 2025 (https://blog.pcisecuritystandards.org/countdown-to-pci-dss-v4.0).

None of this shows that anyone pays for consumer-side proof. It shows that a consulting deliverable might have a buyer.

## The version that survives

**"Rotation Readiness Audit".** A fixed-price engagement delivered with a free, Apache-2.0, read-only scanner. No hosted product, no Execute or Retire buttons, no SOC 2, no Lda until the first signed deal.

- **Target customer:**
  - EU (start with Portugal and Iberia) fintech, payments and insurance companies, roughly 100-1,000 engineers.
  - Several EKS clusters, AWS SM + ESO, and a PCI DSS or DORA audit within 6 months.
  - The buyer is the platform lead or head of security, using services budget and not software budget, which avoids the vendor security review. That shorter cycle is UNVERIFIED.
- **What they pay for:**
  - A per-credential map (store + remoteRef.key -> ExternalSecrets -> workloads -> consumption mode).
  - Findings: env and subPath consumers, refresh-lag window, PushSecret overwrite risk, unrotatable credentials.
  - One supervised rotation with a written evidence receipt, mapped to PCI 8.3.9/8.6.3, DORA RTS Art. 7 and Security Hub SecretsManager.1/.2/.4.
  - A runbook. The output is a document, not a subscription.
- **Price:**
  - 3k-6k EUR fixed for 1-3 clusters, about 5-8 person-days, in line with the pricing track.
  - Optional quarterly re-run retainer at 300-500 EUR per month.
  - No 99 EUR tier.
- **What gets built:** only items 1a, 2a, 3a, 3c and 5 from the technical track (about 8-9 pw), enough to run the audit. The fixed model, AWS metadata and pod-adoption verdict go upstream as ESO or Reloader contributions where they fit. That gives credibility with the exact buyer and costs nothing to give away, because ESO Inc. would copy it anyway.
- **Path to the first 10 customers:**
  1. Customers 1-3: warm intros through the team's own employers' networks and ex-colleagues at Portuguese and Iberian fintechs and banks. Avoid conflicts of interest with the day jobs; check employment contracts first. The first one is a discounted design-partner audit.
  2. Customers 4-6: a public write-up of a real rotation-lag measurement ("your ESO default refreshInterval of 1h means up to 1h of dead password after single-user rotation"), plus talks at KubeCon EU, Lisbon DevOps or Cloud Native meetups, plus the ESO community channels.
  3. Customers 7-10: referrals from customers 1-6, plus partnering with one or two PCI QSA or DORA compliance consultancies who resell the audit as a technical add-on.
- **12-month numbers (planning assumptions, UNVERIFIED):**

  | Case | Audits | Gross revenue | After fixed costs (4-10k EUR) |
  |---|---|---|---|
  | Realistic | 4 at about 4.5k EUR | about 18k EUR | about 8k-14k EUR |
  | Good | 7 audits + 2 retainers | about 35k EUR | |

  - Realistic: 4 audits at about 6 days each use about 24 person-days, which fits roughly 1 day per week per person after the build. The net is roughly 2-3k EUR per founder per year. That is pocket money, not a business.
  - Good: equivalent to the pricing track's 2k-2.9k EUR per month.
  - No path to 10k MRR in this model without going full-time.
- **Biggest risk:** ESO Inc. or Infisical ships cheap consumer verification plus an evidence export. The audit then becomes "configure the vendor's tool", and a QSA or the AWS Security Hub check is enough for auditors. A close second: nobody pays for proof beyond a green Security Hub check, because demand for consumer-side proof is unproven in every track.

## Kill criteria I would accept

1. **Before any build (weeks 0-3):** one person runs the ESO Inc. free tier on a sandbox EKS cluster with AWS SM. If it already gives per-pod adoption plus safe retire for that chain, kill the product idea. Keep at most the consulting offer, and sell ESO Inc. setup as part of it.
2. **Month 2:** 12-15 interviews with security, GRC and platform leads at the target profile. Fewer than 3 who say they would pay 3k+ EUR for evidence that Security Hub and ESO Inc. do not give them means kill.
3. **Month 4:** no signed paid audit (a discounted design partner counts only if money changes hands) means kill.
4. **Month 12:** under 15k EUR cumulative revenue, or under 3 paying customers, means kill or hand the scanner to the ESO community as an OSS contribution and stop.
5. **At any time:** ESO Inc. moves audit or evidence export into Free or Professional, or Infisical ships pod-adoption-gated revocation. Then narrow to pure consulting or stop.

Relevant files: /Users/miguel.santos/Documents/Projects/rotaseer/repo/internal/discovery/eso.go, /Users/miguel.santos/Documents/Projects/rotaseer/repo/internal/dependency/graph.go, /Users/miguel.santos/Documents/Projects/rotaseer/repo/docs/reference/startup-proposal-en.pdf