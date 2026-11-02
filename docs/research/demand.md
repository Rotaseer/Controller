# Rotaseer: is there real demand, and who would buy it?

## Verdict

The general pain is real and well documented. Teams avoid rotating credentials because they are afraid of breaking production, and unrotated credentials then cause breaches. Two parts of the original plan do not hold up, though.

1. **Restarting pods when a secret changes is already free and widely used.** stakater/Reloader has 10,542 GitHub stars and 24.2 billion Docker Hub pulls (from the Docker Hub API). ESO's own maintainers point users to it.
2. **The exact product idea already exists, sold by the ESO maintainers' own company.** External Secrets Inc. sells credential rotation for ESO. It sends the new credential to every consumer, tracks which pods and VMs still use the old one, restarts workloads through a Reloader, and deletes the old credential only once nothing uses it. It is free up to 5 clusters, then $150 per cluster per month (https://www.externalsecrets.com/pricing). That undercuts our hypothetical €99 (1 cluster) and €299 (5 clusters) plans.

The gap that seems least covered is **proof**. Compliance tools check that the store rotated the secret. They do not check that every consumer picked up the new version and that the old one is retired. On public evidence alone, a rotation tool for ESO + AWS Secrets Manager + Kubernetes is not a good enough business for a 4-person side project with €300 to €850. An evidence and readiness report for regulated EU teams could be. It still needs interviews to confirm before we build more.

## 1. Evidence of pain, strongest first

| # | Evidence | What it shows | Source |
|---|---|---|---|
| 1 | Microsoft paused manual rotation of its consumer signing keys and "stopped the rotation entirely in 2021 following a major cloud outage linked to the manual rotation process". A key from 2016 was then used in the Storm-0558 intrusion. | Rotation causes an outage, so the team stops rotating, and that leads to a breach. This is the pain in its purest form, at a hyperscaler. | CSRB report, https://www.cisa.gov/sites/default/files/2025-03/CSRBReviewOfTheSummer2023MEOIntrusion508.pdf |
| 2 | GitGuardian 2026: "Teams can't rotate secrets without risking production outages—so they don't." Only 36% of secrets leaked in 2022 were rotated, and 64% are still valid. 28,649,024 new secrets found in 2025 (+34%). Internal repos are 6x more likely than public ones to contain hardcoded secrets. | A large survey from a vendor that names fear of outages as the blocker. Note GitGuardian sells in this space. | https://www.gitguardian.com/state-of-secrets-sprawl-report-2026 |
| 3 | Cloudflare, Thanksgiving 2023: after the Okta breach they rotated thousands of credentials but missed one service token and three service accounts, "because mistakenly it was believed they were unused". The attacker got in through those. | Not knowing where a credential is used is the actual failure. This maps directly to the Discover and Map steps. | https://blog.cloudflare.com/thanksgiving-2023-security-incident/ |
| 4 | Snowflake / UNC5537 (2024): 79.7% of the abused accounts had earlier exposure through infostealers, and "in many cases, the credentials had not been rotated for as long as four years." | Real damage from credentials that were never rotated. | https://cloud.google.com/blog/topics/threat-intelligence/unc5537-snowflake-data-theft-extortion |
| 5 | Internet Archive (Oct 2024): breached again through tokens it had not rotated after an earlier leak. A GitLab token had been exposed since Dec 2022. | Rotation after an incident is slow even once the team knows. | https://www.bleepingcomputer.com/news/security/internet-archive-breached-again-through-stolen-access-tokens/ |
| 6 | Datadog 2025: 59% of AWS IAM users have active access keys older than 1 year, 25% older than 3 years, 10% older than 5 years. | Wide telemetry showing that long-lived credentials are the norm. | https://www.datadoghq.com/state-of-cloud-security/ |
| 7 | CircleCI (Jan 2023) told every customer to rotate all secrets. It then shipped a discovery script and an `updated_at` field in its Contexts API so customers could check a rotation had happened. | Discover and verify are what customers needed when forced to rotate in bulk. | https://circleci.com/blog/jan-4-2023-incident-report/ |
| 8 | kubernetes/kubernetes#22368 ("Facilitate ConfigMap rollouts"), open since 2016: 1,892 reactions, 300 comments. ESO#3218 (restart on secret change): 74 reactions, closed with "use stakater/reloader". | Strong demand for propagation, already met by free tools. | https://github.com/kubernetes/kubernetes/issues/22368 , https://github.com/external-secrets/external-secrets/issues/3218 |
| 9 | Kubernetes docs: a Secret mounted with subPath "does not receive automated Secret updates". Volume updates are "eventually-consistent" and can lag by the kubelet sync period plus cache delay. | Confirms the POC finding rules are real, documented behaviour. | https://github.com/kubernetes/website/blob/main/content/en/docs/concepts/configuration/secret.md |
| 10 | AWS: with single-user rotation there is "a low risk of the database denying calls that use the rotated credentials". AWS recommends alternating users for high-availability apps. | AWS admits rotation risk on the store side. It says nothing about pods that cached the old value in an env var. | https://docs.aws.amazon.com/secretsmanager/latest/userguide/rotation-strategy.html |
| 11 | ESO#6911 (Sep 2026): there is no first-class way to keep the previous generated value for zero-downtime rotation. A maintainer called it "a real gap". | A current, specific gap, but with 0 reactions. | https://github.com/external-secrets/external-secrets/issues/6911 |
| 12 | Expired-certificate outages: Microsoft Teams (Feb 2020), O2/Ericsson (Dec 2018), Azure (2013). CA/B Forum ballot SC081 cuts the maximum TLS validity from 398 to 47 days between March 2026 and March 2029. | Rotation pressure is growing, but this is mostly cert-manager or ACME territory, not ESO. | https://news.ycombinator.com/item?id=22227266 , https://www.ericsson.com/en/press-releases/2018/12/update-on-software-issue-impacting-certain-customers , https://cabforum.org/2025/04/11/ballot-sc081v3-introduce-schedule-of-reducing-validity-and-data-reuse-periods/ |

Weak or missing signals (this matters):
- I found **no public postmortem** where rotating a secret in ESO or AWS Secrets Manager broke Kubernetes workloads. Stack Overflow has very little on it: the closest question has 130 views (https://stackoverflow.com/questions/78081417). Hacker News has no stories for "secret rotation outage". The pain may be real but private, or mostly handled with Reloader or restarts. UNVERIFIED either way.
- Reddit and CNCF Slack could not be reached from this environment (fetches blocked). UNVERIFIED.

## 2. Compliance drivers

| Framework | What it asks for | Does it need proof? | Source / status |
|---|---|---|---|
| AWS Security Hub (SecretsManager.1, .2, .4) | Rotation enabled, rotation succeeded, rotated within 90 days (default) | Yes, automated, but **store side only**. SecretsManager.2 passes when the rotation Lambda succeeds, even if pods still hold the old value. | https://docs.aws.amazon.com/securityhub/latest/userguide/secretsmanager-controls.html |
| PCI DSS v4.0.1, 8.3.9 and 8.6.3 | Periodic change of passwords. 8.6.3 covers application and system accounts, with frequency set by a targeted risk analysis. Mandatory since 31 Mar 2025. | Yes. A QSA assesses the evidence. | The mapping to these numbers is verified in AWS Security Hub (link above, and IAM.3 at https://docs.aws.amazon.com/securityhub/latest/userguide/iam-controls.html). The exact wording is UNVERIFIED because the PCI SSC PDF is gated. |
| CIS AWS Foundations (v3.0 1.14, v5.0 1.13) | IAM access keys rotated every 90 days or less | Yes, automated check | https://docs.aws.amazon.com/securityhub/latest/userguide/iam-controls.html |
| DORA RTS, Delegated Reg. (EU) 2024/1774, Art. 7 | Manage keys "through their whole lifecycle, including generating, renewing, ... retiring, revoking and destroying". Have methods to replace compromised keys. Keep a certificate register. Renew certificates promptly before they expire. | Yes. It must be documented, and supervisors can inspect it. It is about cryptographic keys, not app passwords in general. | Text from the ESAs final draft RTS (JC 2023 86), https://www.esma.europa.eu/sites/default/files/2024-01/JC_2023_86_-_Final_report_on_draft_RTS_on_ICT_Risk_Management_Framework_and_on_simplified_ICT_Risk_Management_Framework.pdf . That the adopted text is identical is UNVERIFIED (EUR-Lex blocked the fetch). |
| NIS2, Implementing Reg. (EU) 2024/2690 | Cryptography and key-management policies | Policy and evidence | UNVERIFIED (could not fetch) |
| ISO 27001:2022, A.5.17 and A.8.24 | Managing authentication information; cryptography and key management | Auditor wants evidence the controls run | UNVERIFIED (standard is paywalled) |
| SOC 2 (CC6.x) | No explicit rotation interval. The company defines the control, then proves it ran. | Evidence of the self-defined control | UNVERIFIED |
| NIST SP 800-63B-4 | **Against periodic rotation** of user passwords: "SHALL NOT require subscribers to change passwords periodically". Change is required only on evidence of compromise. | n/a | https://pages.nist.gov/800-63-4/sp800-63b.html |

Takeaway: the controls that come with automated evidence (Security Hub, CIS, and the PCI mapping) all measure the **store**. None measure whether consumers actually picked up the new version or whether the old one is unused. That is the real hook. But the cheapest way for a buyer to pass an audit today is a green Security Hub check, which they already get for free. NIST is moving away from periodic rotation for user passwords, which weakens the "rotate on a schedule" pitch. It does not weaken "rotate fast on compromise".

## 3. Who buys, and how big is the ESO base

- **Who feels the pain:** platform and SRE teams. They own the ESO, Reloader and rollout mechanics, and they get paged.
- **Who holds the budget:** security (the CISO or AppSec/NHI owner) and compliance or GRC, usually triggered by a PCI or DORA audit or a leak. The non-human-identity vendors (Oasis, Entro, GitGuardian) sell to security, not platform.
- **Best fit (my judgment, UNVERIFIED):** EU fintech, payments or insurance companies under PCI DSS and/or DORA, roughly 100 to 1,000 engineers, several EKS clusters, AWS Secrets Manager as the store, ESO for sync, Reloader for restarts, and an audit coming up. Smaller teams use Reloader and restart by hand. Larger ones buy Vault or Akeyless, or a security-team NHI platform.
- **Counter-trend:** IRSA, Pod Identity, RDS IAM auth and dynamic credentials remove static secrets altogether. ESO is also adding generators. Rotating static secrets is a shrinking share of the problem over time.

ESO adoption:
- 6,934 GitHub stars and 1,477 forks, against Reloader's 10,542 stars and HashiCorp VSO's 607 (GitHub API).
- 38 entries in ADOPTERS.md, including Elastic, Grafana Labs, Cisco, Mercedes-Benz Tech Innovation and OVHcloud (https://github.com/external-secrets/external-secrets/blob/main/ADOPTERS.md).
- The chart file for helm-chart-2.14.0 was downloaded 263,363 times in about 10 days, and the 100 most recent releases add up to about 80M asset downloads. CI pulls inflate these heavily, so they are not a company count (GitHub releases API).
- External Secrets Inc. says "50% of the Fortune 500 use External Secrets" and "5K+ deployments" (https://www.externalsecrets.com/). This is a vendor claim, UNVERIFIED.
- ESO entered the CNCF sandbox in Aug 2022 (https://news.ycombinator.com/item?id=32480410). Its current CNCF maturity level is UNVERIFIED because the CNCF page returned 404.
- How many ESO users run AWS Secrets Manager specifically: no public data, UNVERIFIED.
- Project risk: ESO paused releases in Aug 2025 because of maintainer burnout and resumed in Oct 2025 (https://www.externalsecrets.com/blog/external-secrets-operator-turning-point , https://news.ycombinator.com/item?id=45578045). It is now on v2.14.0, released 2026-10-23.

## 4. Competition found while researching demand

- **External Secrets Inc.** is the main finding. Its offer covers rotation, usage tracking, safe retirement, "Break Nothing. Ever.", and an audit module whose "Lineage" page says "Find out dependencies between your secrets" but is still marked "Coming soon". Pricing: free up to 5 clusters, Pro at $150 per cluster per month or $1,500 per year, Enterprise on request. Sources: https://www.externalsecrets.com/docs-sub/docs/enterprise/externalsecrets/credential-rotation and https://www.externalsecrets.com/docs-sub/docs/enterprise/audit/dashboard/lineage . Lineage being unfinished is the one opening I found, but they own the operator itself.
- **Stakater Reloader Enterprise:** signed images, SLA support, and "Artifact provenance for compliance audits". Sales contact only (https://github.com/stakater/Reloader).
- **HashiCorp VSO** has rollout-restart targets built in (referenced in ESO#3218).

## 5. Is it frequent and expensive enough to pay for?

- **Expensive per incident:** yes. Sources 1 to 5 above.
- **Frequent for one company:** probably not. Rotations are scheduled every 90 days or forced by an incident. In between, Reloader plus a manual restart is good enough for most teams. Public complaints specific to ESO and AWS Secrets Manager are rare.
- **Willingness to pay at €99 to €699 per month:** weak for execution, because the tool that owns the operator gives away 5 clusters for free. It is plausible for an **audit evidence package**: a per-credential report showing which consumers use it, which version each one runs, and that the old version is unused and retired, mapped to PCI 8.6.3, DORA Art. 7 and Security Hub. That is something security or GRC teams buy before an audit, and it stays read-only, which fits our risk appetite and budget.

**Recommendation:** first fix the data model so a credential is the store plus remoteRef.key, not each ExternalSecret. Then reposition the POC as "rotation readiness and proof" for regulated EU teams on EKS. Spend the next 4 to 6 weeks on 10 to 15 interviews aimed at security and GRC, not platform. Kill or pivot if fewer than 3 say they would pay for evidence that External Secrets Inc. and Security Hub do not already give them.