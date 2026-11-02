# Position: an open-source first wedge for Rotaseer, with a paid "Rotation Evidence" tier

All sources below come from the research dossier (fetched 2026-11-02) or were fetched again today. Anything marked UNVERIFIED is an assumption or something I could not confirm.

## 1. The argument in one paragraph

Rotaseer cannot win on rotation execution or as a non-human identity (NHI) platform. That market is now owned by Palo Alto, Cisco, SailPoint, Cyera and Snowflake through 2026 acquisitions (dossier table: https://news.google.com/rss/search?q=SailPoint+Entro+acquire, https://news.google.com/rss/search?q=Cyera+Oasis+Security+acquisition). Infisical, Doppler and AWS also give rotation away cheaply.

A team of four with 300 to 850 EUR has three real assets:
- **A trust position.** The tool is read-only, has no Secret RBAC, and the AWS IAM policy has an explicit Deny on GetSecretValue.
- **A narrow gap nobody has documented closing.** The gap is per-consumer proof that every workload picked up the new version before the old one is retired.
- **Engineering time.**

Open source is the only distribution we can afford. Platform engineers install a Helm chart without procurement, and the free tool builds the credibility that a paid evidence product needs. We monetize what only an organisation needs: history, multi-cluster views, audit receipts and support. We do not charge for the question an engineer asks: "what breaks if I rotate this key".

## 2. Evidence that supports this position

- **The gap is real and documented.**
  - Infisical's dual-phase rotation only says apps "should have transitioned" (https://infisical.com/docs/documentation/platform/secret-rotation/overview).
  - The HashiCorp Vault Secrets Operator (VSO) `rolloutRestartTargets` only patches an annotation. Nothing confirms the rollout worked (https://developer.hashicorp.com/vault/docs/deploy/kubernetes/vso/api-reference).
  - AWS testSecret checks the new credential against the database, not against the consumers (https://docs.aws.amazon.com/secretsmanager/latest/userguide/rotate-secrets_lambda-functions.html).
  - GitGuardian's "verification" checks that the old secret is dead (https://www.gitguardian.com/nhi-governance).
- **Fear of outages is the reason teams do not rotate.**
  - GitGuardian 2026: "Teams can't rotate secrets without risking production outages—so they don't." (https://www.gitguardian.com/state-of-secrets-sprawl-report-2026)
  - Microsoft stopped rotating signing keys after a rotation-linked outage, and that led to Storm-0558 (https://www.cisa.gov/sites/default/files/2025-03/CSRBReviewOfTheSummer2023MEOIntrusion508.pdf).
  - Cloudflare missed credentials "because mistakenly it was believed they were unused" (https://blog.cloudflare.com/thanksgiving-2023-security-incident/).
- **Verification is done by hand today, even on a vendor's own blog.** "Only the owner could confirm that their downstream jobs still ran." (https://blog.gitguardian.com/rotating-1-000-service-account-passwords-with-zero-outages-why-the-inventory-comes-first/)
- **The audience reaches tools through open source.**
  - External Secrets Operator (ESO) has 6.9k stars, Reloader 10.5k stars and 24.2B Docker Hub pulls.
  - kubernetes#22368 has 1,892 reactions (https://github.com/kubernetes/kubernetes/issues/22368).
  - Open core is how this category monetizes: Kubecost, Infisical, Kyverno/Nirmata, Crossplane/Upbound, and ESO/ESO Inc. (pricing track).
- **ESO Inc. keeps tracking and audit behind expensive tiers.** I fetched their pages again today:
  - Free and Professional cover compatible APIs, generators, patches and "three workflows per cluster".
  - "Credential scanning" is listed only in Enterprise.
  - "Audits" are listed only in Enterprise Plus, which is custom quote (https://www.externalsecrets.com/pricing).
  - Their rotation doc describes tracking "which Kubernetes Pods are using specific credentials" through a "Pod Webhook with esi-cli" and by "actively scanning secret stores and targets" (https://www.externalsecrets.com/docs-sub/docs/enterprise/externalsecrets/credential-rotation).
  - So their consumer tracking appears to need their enterprise runtime injection, and their scanning reads stores. Both are invasive, and neither is free. Their tier mapping and mechanism are UNVERIFIED until we trial it hands-on.
  - This leaves room for a free, read-only, metadata-only tool that works on plain upstream ESO.
- **Evidence is what auditors check, and nobody measures it on the consumer side.**
  - AWS Security Hub SecretsManager.2 passes when the rotation Lambda succeeds, even if pods still hold the old value (https://docs.aws.amazon.com/securityhub/latest/userguide/secretsmanager-controls.html).
  - The DORA RTS asks for key lifecycle management "including ... retiring, revoking" (https://www.esma.europa.eu/sites/default/files/2024-01/JC_2023_86_-_Final_report_on_draft_RTS_on_ICT_Risk_Management_Framework_and_on_simplified_ICT_Risk_Management_Framework.pdf).
  - DORA has applied since 2025-01-17 (https://www.eiopa.europa.eu/digital-operational-resilience-act-dora_en).
- **We can build it.** The technical track puts a read-only MVP at about 13 person-weeks for AWS Secrets Manager plus ESO. The repo's Helm RBAC already has no `secrets` permission.

## 3. Evidence that hurts this position

- **ESO Inc. owns the operator and markets "Break Nothing. Ever."** (https://www.externalsecrets.com/). It could ship a free "verified" condition at any time. This is the single biggest threat.
- **Stars do not turn into revenue fast.**
  - The pricing track's own open-core scenario gives only 1 to 2 licences and 0.4k to 1.6k EUR MRR at 12 months, with first revenue around months 6 to 9.
  - The conversion assumptions behind it (3% install to lead, 20% lead to paid) are UNVERIFIED.
- **There is no public postmortem of an ESO or AWS Secrets Manager rotation breaking pods.** The closest Stack Overflow question has 130 views (https://stackoverflow.com/questions/78081417). The pain may be private, or Reloader may be good enough for most teams.
- **The free tool could become a commodity upstream.** ESO#3218 was closed with "use stakater/reloader" (https://github.com/external-secrets/external-secrets/issues/3218). One upstream PR could cover our free tier.
- **The long-term trend works against static secrets.** IRSA, Pod Identity, RDS IAM auth and generators all reduce them. NIST 800-63B-4 also argues against periodic rotation of user passwords (https://pages.nist.gov/800-63-4/sp800-63b.html).
- **Open source costs support time,** and a part-time team of four has very little to spare.

## 4. Target customer

- **Free user:** platform or SRE engineers running EKS, ESO and AWS Secrets Manager, usually with Reloader. They feel the pain, get paged, and install Helm charts without asking anyone.
- **Paying customer:** the platform lead or security/GRC owner at an EU fintech, payments or insurance company with 100 to 1,000 engineers, several clusters, and a PCI DSS 4.0.1 or DORA audit coming up. This fit is my judgment and is UNVERIFIED.
- **Who we do not target:** CISOs who buy NHI platforms, and small teams that are happy with Reloader.

## 5. What is free and what is paid

**Free (Apache-2.0), single cluster:**
- The credential model is store plus `remoteRef.key`, grouped across namespaces. This fixes the POC's main error.
- Readiness findings: env vars and subPath mounts need a restart, plus the refresh-lag window.
- AWS metadata through DescribeSecret and ListSecretVersionIds, with GetSecretValue explicitly denied.
- A live "rotation readiness" view and CLI: `rotaseer plan <aws-secret>` lists every consumer and what breaks.
- The current-rotation verdict, so the free tool is useful on its own.

**Paid "Rotation Evidence" (self-hosted licence, no SaaS, no SOC 2 in year 1):**
- Saved evidence timeline: ESO `Updated` events persisted beyond the 1-hour event TTL, pod lifecycle, and the opt-in `/verify` app check.
- Signed receipts per rotation (PDF/JSON), mapped to PCI 8.6.3, DORA RTS Art. 7 and Security Hub controls.
- Retire gate: "AWSPREVIOUS has had no consumers since T". Month-12 stretch: last-access data for old versions from CloudTrail.
- Multi-cluster and multi-account aggregation, SSO, signed images and SBOM, and email support during business hours.

## 6. Price

- **Team:** 3,600 EUR/year (300 EUR/month equivalent), up to 5 clusters. This is just above ESO Inc. Professional per cluster, but it is per organisation and sells evidence, which ESO Inc. keeps in Enterprise Plus.
- **Regulated:** 9,000 EUR/year, unlimited clusters, audit report pack, and a DPA. This sits under Nirmata at 14,800 USD/year and Upbound at about 12,000 USD/year (https://nirmata.com/pricing/, https://www.upbound.io/pricing).
- **Paid pilot or "Rotation Readiness Audit":** 3,000 EUR fixed. We run the open-source tool with the customer on one cluster and deliver one supervised, evidenced rotation. The fee is credited against the first licence. It brings cash forward, but the product stays the deliverable.
- **Pricing changes from the proposal:**
  - Drop the 99 EUR tier. It sits below ESO Inc.'s free 5 clusters and costs more in support than it brings in.
  - Bill annually, with no monthly self-serve plan.
  - Use an AWS Marketplace private offer (3% fee) only when a buyer asks (https://docs.aws.amazon.com/marketplace/latest/userguide/listing-fees.html).

## 7. Path to the first 10 customers

1. **Build in the open, months 0 to 4.**
   - Fix the credential model (1.5 pw), add AWS metadata (2 pw), persistence (2.5 pw) and the consumer verdict (2 pw).
   - Validate on a real ESO plus EKS sandbox (1.5 pw). That stage is still pending in `architecture.md`.
2. **Launch, month 4.**
   - Publish the Helm chart and CLI.
   - Write a launch post: "Your rotation passed Security Hub. Three of your pods still have the old password." Use a reproducible demo with an ESO `refreshInterval` of 1h and an env-var consumer.
   - Post to Hacker News (Show HN), r/kubernetes and CNCF Slack #external-secrets. The Reddit and Slack reach is UNVERIFIED.
3. **Go where the pain is already written down.**
   - Comment usefully, not with spam, on ESO#6911 ("a real gap", https://github.com/external-secrets/external-secrets/issues/6911), ESO#3218 and kubernetes#22368.
   - Offer a ready-made Rotaseer integration with the Reloader `last-reloaded-from` annotation, so Reloader users see us as additive.
4. **Use the ADOPTERS lists.** ESO lists 38 adopters (https://github.com/external-secrets/external-secrets/blob/main/ADOPTERS.md). Filter for EU companies and ask platform engineers for a 30-minute "run it on staging" session.
5. **Use our own network.**
   - Portuguese and EU fintech and payments platform teams.
   - Lisbon and Porto Kubernetes and DevOps meetups.
   - One conference talk proposal (KubeCon EU or a local CNCF event; the CFP timing is UNVERIFIED).
6. **Use opt-in telemetry and a "get your audit pack" form** in the dashboard. Every free installation that shows more than 20 credentials, or an AWS account tagged prod, becomes a lead.
7. **Turn leads into money.** Offer a 3k EUR paid pilot, then a licence. Target 10 paying organisations, either pilots or licences, by month 15.

## 8. Twelve-month numbers (all conversion rates are UNVERIFIED)

| Month | Milestone |
|---|---|
| 0-4 | Build. 0 EUR revenue. Spend about 400 EUR on a demo cluster and domain. |
| 4 | Open-source launch. Target 300 GitHub stars in the first 60 days. |
| 4-12 | 400 distinct installations, counted by opt-in telemetry or chart downloads with CI pulls filtered out. 3% become qualified leads, about 12. 25 interviews, aimed at security and GRC as well as platform. |
| 6-9 | First 2 paid pilots at 3k EUR, so 6k EUR. Set up the Lda only then: 360 EUR (https://registo.justica.gov.pt/Empresas/Empresa-na-Hora). |
| 9-12 | 1 more pilot (3k), 2 Team licences (7.2k ARR) and 1 Regulated licence (9k ARR). |
| **Month 12** | **Cash in about 25k EUR** (9k pilots plus 16.2k licences invoiced annually up front). **ARR about 16k EUR, so about 1.35k EUR MRR from licences.** Costs about 4k to 10k EUR (accountant, insurance, legal templates; pricing-track estimates, UNVERIFIED). Cash-positive with founders unpaid. |
| Month 24 (stretch) | 10 to 12 licences at an average of 6.5k EUR, about 70k ARR, about 6k EUR MRR. The 10k MRR full-time decision is not reached in year 2. |

This plan is more optimistic than the pricing track's open-core scenario (1 to 2 licences in 12 months). The difference comes from the paid-pilot bridge and from a narrow ICP with an audit trigger. If the pilots do not land, the honest year-1 number is about 0.5k to 1.6k EUR MRR. That would make this a reputation project, not a business.

## 9. Biggest risk

ESO Inc. ships free consumer verification in upstream ESO, for example a `ConsumersSynced` condition, or Reloader adds rollout-completion status. Our free tier then becomes a commodity before it has built a lead pipeline.

**Mitigation:**
- Move fast on the parts they do not own: cross-layer evidence grades, receipts mapped to audit controls, and the read-only "never reads values" guarantee. ESO reads values by design.
- Stay complementary to ESO and Reloader, never a fork.
- If they ship it anyway, the endgame is a niche evidence product, or an acqui-hire or contribution story with ESO Inc. Not a standalone company.

## 10. Kill criteria I would accept

1. **Month 4 (launch):** the MVP cannot produce a correct receipt on a real ESO plus EKS cluster. Then stop. The technical premise has failed.
2. **Month 7:** fewer than 150 distinct installations, or fewer than 5 of 15 interviewed teams say they would pay for evidence beyond Security Hub and ESO Inc. Then stop the paid tier, keep the open-source tool as a portfolio piece, and spend no more money.
3. **Month 9:** zero paid pilots or signed LOIs. Then stop building the paid tier.
4. **Month 12:** under 1k EUR licence MRR, or under 15k EUR total cash in. Then stop as a business. This is lower than the pricing track's 2k EUR MRR checkpoint, because open-source revenue lags. I would accept the 2k bar at month 15.
5. **Any time:** ESO Inc. or Reloader ships per-consumer adoption verification in a free tier. Re-evaluate within 30 days, and either narrow to receipts only or stop.

## 11. Must happen first, whatever position wins

- **Fix the data model:** a credential is the store plus `remoteRef.key`. Today `internal/discovery/eso.go` never parses `spec.data[].remoteRef` or `dataFrom`.
- **Trial ESO Inc.'s free and Enterprise tiers hands-on** before writing any code for the paid tier. Find out whether "tracks which Kubernetes Pods are using specific credentials" is real, free, and read-only. That trial alone could decide this debate.

Sources fetched again today: https://www.externalsecrets.com/pricing, https://www.externalsecrets.com/docs-sub/docs/enterprise/externalsecrets/credential-rotation

Local repo: /Users/miguel.santos/Documents/Projects/rotaseer/repo (see `internal/discovery/eso.go` and `architecture.md`)