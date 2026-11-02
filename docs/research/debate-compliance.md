# Position: sell audit evidence that a rotation finished safely, priced per environment

## 1. The claim

Rotaseer should not compete on rotating credentials. It should sell proof that a rotation finished: every consumer picked up the new version, and the old version was retired safely. The buyer is the security or compliance owner with an audit coming up. The product stays read-only, runs inside the customer cluster, and never reads secret values.

Rotating and restarting are already cheap or free, so they are not the product:
- **Restarts are free.** Reloader has 10,542 stars and 24.2B pulls (https://github.com/stakater/Reloader).
- **Rotation is bundled in secrets managers.** Infisical charges $40 per identity per month for full rotation (https://infisical.com/pricing). Doppler charges $21 per user per month (https://www.doppler.com/pricing). AWS rotation itself is free (https://aws.amazon.com/secrets-manager/pricing/).
- **The ESO company sells rotation itself.** External Secrets Inc. offers 5 clusters free, then $150 per cluster per month (https://www.externalsecrets.com/pricing).

The part nobody documents is proof. Each existing control stops short of the consumer:

| Control | What it actually checks | Source |
|---|---|---|
| AWS Security Hub SecretsManager.2 | Passes when the rotation Lambda succeeds, "even if pods still hold the old value". This is store side only. | https://docs.aws.amazon.com/securityhub/latest/userguide/secretsmanager-controls.html |
| AWS testSecret | Checks that the new credential works against the database, not that consumers use it | https://docs.aws.amazon.com/secretsmanager/latest/userguide/rotate-secrets_lambda-functions.html |
| Infisical | Apps "should have transitioned" by day 60. This is a timer, not proof. | https://infisical.com/docs/documentation/platform/secret-rotation/overview |
| GitGuardian | Checks that the old secret is invalid, not that consumers adopted the new one | https://docs.gitguardian.com/nhi-governance/discover-your-nhis |
| Oasis | Claims credentials "aren't just replaced, but verified", but documents no mechanism (UNVERIFIED) | https://www.oasis.security/blog/stop-worrying-start-rotating |

Today, validation is done by hand by each owner: "Validation belonged to the owners... Only the owner could confirm that their downstream jobs still ran" (https://blog.gitguardian.com/rotating-1-000-service-account-passwords-with-zero-outages-why-the-inventory-comes-first/).

## 2. Why the audit buyer, and why now

**Regulation creates recurring demand for evidence.**
- **PCI DSS v4.0.** The future-dated requirements have been mandatory since 31 Mar 2025 (https://blog.pcisecuritystandards.org/countdown-to-pci-dss-v4.0). Security Hub maps password change for application and system accounts to 8.6.3 (https://docs.aws.amazon.com/securityhub/latest/userguide/iam-controls.html). A QSA assesses the evidence. The exact wording of 8.6.3 is UNVERIFIED because the PCI document is gated.
- **DORA.** It has applied to financial entities since 17 Jan 2025 (https://www.eiopa.europa.eu/digital-operational-resilience-act-dora_en). RTS Art. 7 requires key management "through their whole lifecycle, including generating, renewing, ... retiring, revoking and destroying" (https://www.esma.europa.eu/sites/default/files/2024-01/JC_2023_86_-_Final_report_on_draft_RTS_on_ICT_Risk_Management_Framework_and_on_simplified_ICT_Risk_Management_Framework.pdf). "Retiring" and "revoking" are exactly what we would prove.
- **SOC 2 and ISO 27001.** The company defines the control and must then prove that it ran. Both are UNVERIFIED (paywalled or not fetched).

**The pain is expensive when it happens.**
- **Rotation broke production.** In the Cloudflare R2 outage of 21 Mar 2025, the old key was deleted while production still used it (https://www.oasis.security/blog/dont-look-back-in-anger-how-cloudflares-outage-highlights-the-need-for-safer-rotations). The details are second-hand; the primary postmortem is UNVERIFIED.
- **Fear of outages stopped rotation, then caused a breach.** Microsoft "stopped the rotation entirely in 2021 following a major cloud outage linked to the manual rotation process", and an old key was later used in Storm-0558 (https://www.cisa.gov/sites/default/files/2025-03/CSRBReviewOfTheSummer2023MEOIntrusion508.pdf).
- **Missed credentials were the attack path.** Cloudflare missed 1 service token and 3 accounts "because mistakenly it was believed they were unused" (https://blog.cloudflare.com/thanksgiving-2023-security-incident/).

**The budget sits with security and GRC, not with platform teams.**
- The NHI vendors sell to security buyers.
- The acquisitions show security budgets in this space: Cyera bought Oasis for $1B, and SailPoint bought Entro for about $200M (https://news.google.com/rss/search?q=Cyera+Oasis+Security+acquisition , https://news.google.com/rss/search?q=SailPoint+Entro+acquire).
- These are not comparable exits for us. They are only evidence of where the budget is.

**A read-only product avoids the SOC 2 wall.**
- First-year SOC 2 costs 10k-80k+ USD (https://www.vanta.com/collection/soc-2/soc-2-audit-cost).
- A self-hosted, read-only tool that holds no secret RBAC, with an explicit IAM Deny on GetSecretValue, can be sold without SOC 2 in year 1.
- Not reading values is also a trust claim that ESO cannot make, because ESO reads values by design (technical track).

## 3. Target customer

**Who:**
- EU payments, fintech or insurance companies with roughly 100-1,000 engineers.
- 2-10 EKS environments, AWS Secrets Manager as the store, ESO for sync, Reloader for restarts.
- A PCI DSS assessment, a DORA supervisory review, or a SOC 2 or ISO 27001 surveillance audit within 6 months.
- This profile is my judgment (UNVERIFIED), consistent with the demand track.

**Who signs:** the Head of Security, the GRC lead, or a vCISO.

**Who installs:** the platform team. They like it because it is read-only and removes the manual "did every owner confirm" spreadsheet.

## 4. What they pay for

They do not pay for the dashboard. They pay for the **Rotation Receipt**, generated per credential (store plus `remoteRef.key`) for each rotation event. It records:
1. **T0:** when the new version appeared (a change in DescribeSecret `VersionIdsToStages`).
2. **Sync:** the ESO `Updated` event for each ExternalSecret, across every namespace that references the key.
3. **Consumers:**
   - For each workload, whether the oldest Ready pod started after the Secret update and whether the rollout completed.
   - The consumption mode, with an evidence grade: env, volume or subPath.
4. **App check:** an optional authenticated health check (`rotaseer.io/verify`).
5. **Old version:** the last-accessed date of the old version, then the retire decision.

Around the receipts we add:
- Signed JSON and PDF export mapped to PCI 8.6.3, DORA RTS Art. 7, ISO A.5.17 and A.8.24, and SOC 2 CC6.
- A history per credential, with rotation lag statistics and a list of credentials that are not safe to rotate.
- An exceptions register.

Two technical constraints keep the product honest (technical track, ESO controller source):
- `refreshTime` alone is not proof, because ESO updates it on every reconcile. Only the `Updated` event shows that the target Secret changed.
- Events expire after 1 hour (https://kubernetes.io/docs/reference/command-line-tools-reference/kube-apiserver/). So a watch plus persistence is mandatory.

The receipt must show evidence grades, never a single green tick. An auditor will trust graded evidence more than a checkmark.

## 5. Price, per environment

One environment means one production cluster plus its AWS account and region. Non-production environments are free, because auditors scope production.

| Item | Price | Notes |
|---|---|---|
| Evidence Pack (onboarding) | 4,500 EUR fixed | Covers up to 3 environments. Includes install, credential inventory, readiness findings, one supervised rotation with a full receipt, and a control-mapping memo for the auditor. |
| Evidence licence | 250 EUR per production environment per month, billed annually (3,000 EUR per year) | Minimum 2 environments, so at least 6,000 EUR per year |
| Auditor-ready export plus SSO, multi-account | included from 4 environments | |
| Through AWS Marketplace | private offer, 3% fee | Fee from https://docs.aws.amazon.com/marketplace/latest/userguide/listing-fees.html |

**How this compares:**
- The licence is above ESO Inc.'s $150 per cluster on purpose. It is a different buyer and a different artifact, and that gap is the bet.
- It is below the Kubernetes tools: Nirmata starts at $1,233 per month (https://nirmata.com/pricing/) and Upbound at $1,000 per month (https://www.upbound.io/pricing).
- It is far below Vendr's buyer-data medians for adjacent tools: GitGuardian about $45k per year, Doppler about $45k per year (https://www.vendr.com/marketplace/gitguardian , https://www.vendr.com/marketplace/doppler).
- A typical customer with 3 production environments pays 4,500 EUR in year 1 plus 9,000 EUR per year. That is cheaper than one day of a QSA's remediation follow-up (UNVERIFIED rate).

The 99 EUR tier is dropped. It is below ESO Inc.'s pricing and below our support cost.

## 6. Path to the first 10 customers

1. **Weeks 0-6: MVP and interviews in parallel.**
   - Fix the credential model (1.5 pw) and the AWS metadata reads (2 pw).
   - Interview 15 people: 10 security or GRC owners and 5 auditors (PCI QSAs, ISO 27001 lead auditors, DORA consultants).
   - The auditors are the key channel. If an auditor says "this receipt closes my rotation finding", they will recommend it to every client.
2. **Months 2-4: design partners (customers 1-3).**
   - Recruit 3 design partners from our own network of Portuguese and EU fintech and insurance contacts. A named target list is still to be built (UNVERIFIED).
   - Discounted Evidence Pack at 1,500 EUR, in exchange for their auditor reviewing the receipt.
   - Finish the full 13 pw MVP (technical track), including the real-cluster validation that is still pending.
3. **Months 4-8: auditor referrals (customers 4-7).**
   - Partner with 2 compliance consultancies or QSA firms, paying a 15% referral fee on the Evidence Pack.
   - Publish an anonymized sample receipt, plus a "DORA Art. 7 rotation evidence" write-up.
4. **Months 6-12: open-source funnel (customers 8-10).**
   - Release the read-only scanner under Apache-2.0 to the ESO community. The ESO repo has 6,934 stars and lists adopters such as Elastic, Grafana and OVHcloud (https://github.com/external-secrets/external-secrets/blob/main/ADOPTERS.md).
   - Free users who hit an audit upgrade to the licence.

## 7. Numbers for the first 12 months

Planning assumptions, all UNVERIFIED: 1 Evidence Pack per 6-8 qualified conversations, a 60% conversion from Pack to licence, an average of 3 production environments per customer, and founders unpaid at about 1 FTE combined.

| | Low | Base | High |
|---|---|---|---|
| Evidence Packs sold (3 design partners at 1.5k, the rest at 4.5k) | 2 (3k) | 6 (3x1.5k + 3x4.5k = 18k) | 9 (31.5k) |
| Licences active at month 12 | 0 | 4 (12 environments) | 6 (18 environments) |
| Licence MRR at month 12 | 0 | 3,000 EUR | 4,500 EUR |
| Licence revenue recognized in year 1 (staggered starts from months 7-11) | 0 | about 9k | about 18k |
| Total year-1 revenue | about 3k | about 27k | about 49k |
| Year-1 costs: setup 360, accountant, insurance, legal templates, infrastructure (pricing track, mostly UNVERIFIED) | about 5k | about 8k | about 10k |
| Year-1 result before founder pay | about -2k | about +19k | about +39k |
| Annual recurring revenue entering year 2 | 0 | 36k | 54k |

**Break-even.** Covering about 8k EUR of fixed cost needs 2 Evidence Packs, or 1 Pack plus 1 two-environment licence. The base case reaches the 2k EUR MRR checkpoint from the pricing track by around month 10.

**What 10k EUR MRR needs.** About 40 production environments, roughly 13 customers. This is year 2 and is only realistic if auditor referrals work. It is the point to decide on going full-time or stopping, not a plan.

## 8. Evidence that hurts this position

1. **External Secrets Inc. owns the operator and has already announced a lineage feature.**
   - Its "Lineage" page says "Find out dependencies between your secrets" and is marked "Coming soon" (https://www.externalsecrets.com/docs-sub/docs/enterprise/audit/dashboard/lineage).
   - It sells usage tracking and safe retirement ("Break Nothing. Ever.") at $150 per cluster (https://www.externalsecrets.com/docs-sub/docs/enterprise/externalsecrets/credential-rotation).
   - If it adds an audit export, my price premium disappears.
2. **A green Security Hub check is free and may satisfy most auditors.** If QSAs accept the store-side SecretsManager.2 check, nobody pays for consumer-side proof. This is the single most important thing to test in interviews.
3. **NIST SP 800-63B-4 "SHALL NOT require" periodic password changes** (https://pages.nist.gov/800-63-4/sp800-63b.html). This weakens the scheduled-rotation compliance story. It does not weaken rotation after a compromise.
4. **DORA Art. 7 covers cryptographic keys, not application passwords in general.** The mapping is arguable, and the adopted text is UNVERIFIED. NIS2, ISO 27001 and SOC 2 rotation requirements are all UNVERIFIED.
5. **There is no public postmortem of an ESO or AWS SM rotation breaking Kubernetes workloads**, and Stack Overflow has a 130-view question at most (https://stackoverflow.com/questions/78081417). The pain may be rare.
6. **The trend is away from static secrets.** IRSA, Pod Identity, RDS IAM auth and dynamic credentials shrink the set of credentials that need rotating.
7. **"It is a feature, not a company"** (competitors track). GitGuardian already maps consumers and raised $50M (https://news.google.com/rss/search?q=GitGuardian+funding+OR+acquisition+2026). Infisical raised $40M and owns the dual-credential state machine.
8. **Selling to banks may make us an ICT provider under DORA**, with contract and register obligations (pricing track). Security questionnaires take weeks per deal.

## 9. Biggest risk

Auditors may not ask for consumer-side proof. Then the GRC buyer has no reason to pay, and the platform buyer gets rotation and restarts for free from ESO Inc. and Reloader. This is a buyer risk, not a technical one: the MVP is about 13 pw and feasible (technical track). A secondary risk is that ESO Inc. ships lineage plus a verified condition plus an export within 12 months.

## 10. Kill criteria I would accept

- **Month 2, auditor test:** at least 2 of 5 auditors or QSAs must say that consumer-side rotation evidence would close or prevent a finding that Security Hub does not. If not, stop. The audit thesis is dead.
- **Month 4, buyer test:** at least 3 of 10 security or GRC owners must say they would pay 3k EUR or more per year, and at least 1 must sign a paid design-partner Pack. If not, stop or pivot to pure consulting.
- **Month 8:** at least 3 paid Evidence Packs, and at least 1 receipt accepted in a real audit. If not, stop.
- **Month 12:** at least 2k EUR MRR in licences, or at least 25k EUR total revenue. If not, stop.
- **Any time:** if ESO Inc. ships consumer verification with an audit export in its free or 150 USD tier, narrow within 1 month to multi-store, cross-cluster receipts plus auditor services, or stop.

The prerequisite before any of this is credible: change the POC so a credential is the store plus `remoteRef.key`, and validate it on a real ESO and EKS cluster. Today the POC treats each ExternalSecret as a credential (`/Users/miguel.santos/Documents/Projects/rotaseer/repo/internal/discovery/eso.go`, `/Users/miguel.santos/Documents/Projects/rotaseer/repo/internal/dependency/graph.go`).