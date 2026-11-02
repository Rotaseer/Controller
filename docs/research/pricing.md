# Rotaseer: business model, pricing and go-to-market research

Date: 2026-11-02. Prices are as published on the day I fetched them. Vendr numbers come from aggregated buyer contracts, not vendor list prices. Anything marked UNVERIFIED is my estimate or a figure I could not confirm from a source.

## 1. Bottom line

1. **Pure self-serve SaaS at 99 / 299 / 699 EUR per month is the weakest path for this team.** It needs SOC 2, a pen test and a hosted control plane before security buyers will trust it. That costs tens of thousands of EUR in year 1, against a budget of 300-850 EUR. There is also a price ceiling. External Secrets Inc., the company behind ESO, already sells on the exact first use case (AWS SM -> ESO -> K8s), at 150 USD per cluster per month with 5 clusters free.
2. **The category is consolidating into big platforms.** SailPoint completed its purchase of Entro Security on 2026-06-29. Cyera is acquiring Oasis Security (letter of intent announced 2026-07-28, deal described 2026-09-01). Large buyers will get "NHI + rotation" bundled into tools they already pay for. A 4-person part-time team cannot win the enterprise NHI-platform fight.
3. **Recommended model: services-led first, then open core, self-hosted only.**
   - Sell a fixed-price "Credential Rotation Readiness Audit", run with our own read-only in-cluster tool. Nothing leaves the customer.
   - Open-source the read-only scanner, which the POC mostly already is.
   - Sell a self-hosted annual licence for the paid layer: rotation plans, evidence reports, retire decisions.
   - Skip SOC 2 until a customer pays for it.
   - This is the only path where first revenue within 3-6 months is plausible.
4. **Realistic targets.**
   - 2k EUR MRR (or the equivalent in services) within 12 months is reachable with about 5-6 audits plus 1-2 licences.
   - 10k EUR MRR within 24 months is unlikely for a part-time team. It needs about 12-15 annual licences at about 8-10k EUR each, or close to full-time consulting work.
   - Treat 10k as a "go full-time or stop" decision point, not a plan.

## 2. Competitive price points

| Vendor | Billing unit | Public price | Source |
|---|---|---|---|
| **External Secrets Inc.** (ESO maintainers) | per cluster | Free up to 5 clusters (with registration). Professional 150 USD/month or 1,500 USD/year per cluster. Extra clusters 50 USD/month. Enterprise and Enterprise Plus by quote. Site claims "NHI Credential Rotation" and "Break Nothing, Ever" | https://www.externalsecrets.com/pricing, https://www.externalsecrets.com/ |
| Infisical | per identity | Free for 5 identities. Pro 20 USD/identity/month (annual). Advanced 40 USD. MIT self-host. Rotation on Pro (public DBs only) and Advanced. Approval workflows on Enterprise only | https://infisical.com/pricing |
| Infisical (buyer data) | contract | Median 17,059 USD/year | https://www.vendr.com/marketplace/infisical |
| Doppler | per user | Free for 3 users, then 8 USD per extra user. Team 21 USD/user/month. Rotation on Team and Enterprise (two-secret alternating) | https://www.doppler.com/pricing, https://docs.doppler.com/docs/secrets-rotation |
| Doppler (buyer data) | contract | Median 45,000 USD/year (range 24k-135k) | https://www.vendr.com/marketplace/doppler |
| Akeyless | clients, transactions | Free: 5 clients, 500 static secrets, 5 rotated secrets. Enterprise by quote | https://www.akeyless.io/pricing/ |
| Akeyless (buyer data) | contract | Median 180,393 USD/year | https://www.vendr.com/marketplace/akeyless |
| GitGuardian | per developer | Free up to 25 developers. Growth and Enterprise by quote. NHI Governance and self-hosting are Enterprise only | https://www.gitguardian.com/pricing |
| GitGuardian (buyer data) | contract | Median 45,195 USD/year. Self-hosted costs 15-30% more | https://www.vendr.com/marketplace/gitguardian |
| Nirmata (Kyverno) | clusters/nodes | Enterprise for Kyverno 1,233 USD/month (14,800/year). Control Hub from 1,800 and 4,500 USD/month | https://nirmata.com/pricing/ |
| Upbound (Crossplane) | per resource-month | Standard from 1,000 USD/month. Resources about 1.095 USD per resource-month at the first paid tier | https://www.upbound.io/pricing |
| Spacelift | users, workers | Free for 2 users. Starter 399 USD/month | https://spacelift.io/pricing |
| Spacelift (buyer data) | contract | Median 31,750 USD/year | https://www.vendr.com/marketplace/spacelift |
| env zero | runs/environments | Free: 250 runs/month. Paid by quote | https://www.envzero.com/pricing |
| Teleport | MAU + protected resources | No public prices | https://goteleport.com/pricing/guide/ |
| Teleport (buyer data) | contract | Median 50,950 USD/year | https://www.vendr.com/marketplace/teleport |
| Snyk | per contributing developer | Team from 25 USD/month. Enterprise is credit-based | https://snyk.io/plans/ |
| Kubecost (IBM) | cores | Free up to 250 cores. Enterprise by quote | https://www.apptio.com/pricing?src=kc-com |
| ARMO (Kubescape) | vCPU | Quote only | https://www.armosec.io/pricing/ |
| Sysdig (Falco) | per host | Quote only | https://sysdig.com/pricing/ |
| Komodor | unknown | UNVERIFIED (the site returned 403, and Vendr has no price data) | https://www.vendr.com/marketplace/komodor |
| Stakater Reloader Enterprise | unknown | Exists (signed CVE-free images, SLA). Price not public. 10.5k GitHub stars | https://github.com/stakater/Reloader |
| AWS Secrets Manager (baseline) | per secret | 0.40 USD/secret/month. Rotation versions are free. Managed rotation for RDS, Aurora, DocumentDB and Redshift | https://aws.amazon.com/secrets-manager/pricing/, https://docs.aws.amazon.com/secretsmanager/latest/userguide/rotate-secrets_managed.html |

What this tells us:
- **Low-end K8s tools sell for 400-1,800 USD per month.** Below that, the pattern is a free OSS tier. The real money is annual contracts of 15k-50k USD, sold by sales teams that already hold SOC 2 (Vendr lists SOC 2 and an annual pen test for Akeyless and Komodor).
- **Per-cluster pricing collides with ESO Inc.** It gives 5 clusters away free and charges 50 USD per extra cluster.
- **Per-identity pricing (Infisical, 20-46 USD) is the closest match to the real unit:** store + remoteRef.key. But it invites a direct comparison with secrets managers that already rotate (Infisical, Doppler, AWS managed rotation). The gap none of them clearly claim is cross-tool evidence that every consumer picked up the new value and the old one can be retired. That is the only thing to charge for. ESO Inc. does not describe consumer mapping or verification on its product page (https://www.externalsecrets.com/products), but it is best placed to add it.

## 3. Channels and patterns

- **Open core** (free agent, paid control plane): used by Kubecost, Infisical, Kyverno/Nirmata, Crossplane/Upbound and ESO/ESO Inc.
  - Paid tiers sit on governance, reporting, support and hardened images.
  - For Rotaseer, read-only discovery should be free and the paid tier should be the rotation plan, evidence report and retire decision.
- **AWS Marketplace:**
  - Fees are 3% for SaaS public offers.
  - Fees are 20% for container/AMI public offers.
  - Fees are 3% for private offers under 1M USD, and 1.5% on renewals (https://docs.aws.amazon.com/marketplace/latest/userguide/listing-fees.html).
  - A self-hosted Helm product should be sold through private offers, not a public container listing.
  - The benefit is that buyers can spend committed AWS budget. Lead generation from the listing alone: UNVERIFIED.
- **Self-hosted licence:** buyers pay more for it. GitGuardian self-hosted is reported at 15-30% more (Vendr link above). It also removes most data-processing questions.
- **Services-led:** fastest cash and no product trust barrier. It does not scale and competes with build time.

## 4. What security buyers ask for before installing a tool that touches production credentials

Evidence that the risk is real, useful in the pitch:
- Cloudflare failed to rotate 1 service token and 3 service accounts out of thousands after the Okta breach, which led to an intrusion (https://blog.cloudflare.com/thanksgiving-2023-security-incident/).
- CircleCI told all customers to rotate all secrets (https://circleci.com/blog/jan-4-2023-incident-report/).
- GitGuardian reports that 70% of secrets leaked in 2022 were still valid (https://www.gitguardian.com/state-of-secrets-sprawl-report-2025).

Typical buyer requirements and how each affects time to revenue:

| Requirement | Cost | Effect on time to revenue |
|---|---|---|
| SOC 2 Type II, if we host anything | Audit 10k-50k USD, first year all-in 10k-80k+ USD, observation window 3-12 months (https://www.vanta.com/collection/soc-2/soc-2-audit-cost). Vanta platform 12k-28k USD/year (https://www.vendr.com/marketplace/vanta) | Hosted SaaS for mid-market and enterprise: +6-12 months and well above the budget |
| Pen test report | 5k-30k USD for a SaaS (https://www.getastra.com/blog/security-audit/penetration-testing-cost/) | Needed for hosted SaaS. For a self-hosted tool it can wait for the first larger deal |
| Read-only by default, no secret values leave the cluster, self-hosted | Already true of the POC (it does not read Secret objects, see README) | This is what lets us avoid SOC 2 in year 1 |
| Signed images, SBOM, CVE posture | Low (CI work) | Expected. Stakater and ESO Inc. sell this as their paid tier |
| Security questionnaire, DPA, insurance certificate | Founder time, insurance cost UNVERIFIED | Weeks per deal. Shorter if no data processing happens |
| Regulated EU buyers | DORA applies since 2025-01-17 to financial entities and their ICT providers (https://www.eiopa.europa.eu/digital-operational-resilience-act-dora_en). PCI DSS v4.0 future-dated requirements are mandatory since 2025-03-31 (https://blog.pcisecuritystandards.org/countdown-to-pci-dss-v4.0) | Both create demand for rotation evidence. DORA also adds contract and register work if we become an ICT provider to a bank. Which PCI requirement covers system-account credential changes: UNVERIFIED |

My conclusion: anything that writes to production (Execute, Retire) adds 3-12 months to each enterprise sale, because of approvals, liability and certifications. That duration is UNVERIFIED. Read-only plus "evidence report" can be sold to an engineering manager, as a self-hosted tool or a consulting audit, without SOC 2.

## 5. Costs for a 4-person part-time team in Portugal (EUR per year, founders unpaid)

| Item | Year 1 | Source / status |
|---|---|---|
| Company setup (Empresa na Hora) | 360 one-off | https://registo.justica.gov.pt/Empresas/Empresa-na-Hora |
| Certified accountant (Lda) | 1,200-3,000 | UNVERIFIED |
| Professional liability + cyber insurance | 800-3,000 | UNVERIFIED. Expect buyers to ask for it |
| Legal templates (EULA, MSA, DPA) | 1,000-3,000 one-off | UNVERIFIED |
| Infra, domain, demo cluster, tools | 300-850 | Proposal |
| Corporate tax | 15% on the first 50k of profit, 19% above | https://taxsummaries.pwc.com/portugal/corporate/taxes-on-corporate-income |
| AWS Marketplace fee | 3% of private-offer value | AWS link above |
| Optional pen test | 5k-30k USD | Astra |
| Optional SOC 2 (platform + audit) | about 22k-78k USD in year 1 | Vendr + Vanta |
| Support load | founder time, UNVERIFIED | Design for async support only |

Baseline without SOC 2 or a pen test: about 4k-10k EUR in year 1 (UNVERIFIED). That is roughly 350-850 EUR of MRR just to break even before paying anyone. With SOC 2 it is 30k-80k EUR, so do not start with hosted SaaS.

## 6. Three revenue scenarios

Assumptions apply to all three: no paid marketing, sales by the founders (LinkedIn, CNCF and ESO community, Portuguese and EU platform teams), and part-time capacity of about 1 day per week per person. Conversion rates and sales cycles are UNVERIFIED planning assumptions.

### A. Self-serve SaaS, per cluster (the proposal's model)
- **Price:** 99 / 299 / 699. Average about 180 EUR per account.
- **Funnel:** free signup to paid at 2% (UNVERIFIED). Sales cycle 1-2 months for small teams.
- **Prerequisites:** a hosted control plane, auth, multi-tenancy and persistence. Mid-market buyers will block on SOC 2 and a pen test.
- **12 months:** 0-5 paying accounts, 0-900 EUR MRR. First revenue around month 6-9 (product build first).
- **24 months:** 8-20 accounts, 1.5k-3.6k EUR MRR. Needs 400-1,000 signups.
- **To reach 2k MRR:** about 11 accounts, so about 550 signups. **To reach 10k MRR:** about 55 accounts, so about 2,800 signups, plus SOC 2.
- **Verdict:** high cost, slow, and squeezed between ESO Inc.'s 5 free clusters and Infisical/Doppler, which already rotate.

### B. Open core, self-hosted annual licence
- **Free tier:** the OSS read-only readiness scanner (today's POC, fixed to model credentials as store + remoteRef.key).
- **Paid tier:** "Rotation Evidence" licence with dry-run plans, consumer pickup verification, retire recommendation, exportable audit report (PDF/JSON), and signed images with support.
- **Price:** flat per organisation, 400-1,000 EUR/month billed annually (4.8k-12k EUR/year), with a cluster cap per tier. This is under Nirmata's 1,233 USD and Upbound's 1,000 USD, and above ESO Inc. Professional.
- **Funnel:** OSS installs to qualified leads at 3%, leads to paid at 20% (UNVERIFIED). Sales cycle 3-6 months (UNVERIFIED).
- **12 months:** 1-2 licences, 0.4k-1.6k EUR MRR. First revenue around month 6-9.
- **24 months:** 5-10 licences, 3k-7k EUR MRR.
- **To reach 2k MRR:** 3 licences at 8k EUR/year. **To reach 10k MRR:** about 13 licences at 9k EUR/year, which means about 65 qualified leads and about 2,000 installs.
- **Verdict:** scalable and fits the trust model. But GitHub stars do not turn into revenue fast, and ESO Inc. could ship the same thing.

### C. Services-led: audit as a service, turning into B
- **Product:** "Credential Rotation Readiness Audit". Fixed price 3k-6k EUR for 1-3 clusters, about 5-8 person-days. Delivered with our read-only tool running in the customer cluster. Output: a dependency map, findings, a rotation runbook and evidence of one supervised rotation.
- **Upsell:** retainer or licence (scenario B) at 400-800 EUR/month.
- **Targets:** EU fintech, payments and insurance teams that face DORA and PCI DSS audits.
- **Funnel:** founders' network plus content. 1 audit per 8-10 conversations (UNVERIFIED). Sales cycle 1-2 months, because a consulting engagement under NDA avoids product security review (UNVERIFIED).
- **12 months:** 5-7 audits (about 25k-35k EUR, about 2.1k-2.9k EUR per month on average) plus 1-2 licences. First revenue around month 2-4.
- **24 months:** 8-10 audits per year plus 6-10 licences, roughly 6k-9k EUR per month combined.
- **To reach 2k MRR equivalent:** 5 audits per year at 5k EUR. **To reach 10k MRR:** 24 audits per year (about 150 person-days, close to all part-time capacity) or a mix like 10 audits plus 8 licences.
- **Verdict:** fastest first revenue and pays for the build. The risk is that the product never matures.

## 7. Recommended model

1. **Positioning:** "Evidence that a credential rotation was safe and complete" for teams on ESO + AWS SM, sold to platform and security leads at regulated EU companies. Not a secrets manager, and not an NHI platform.
2. **Product boundary:**
   - Free OSS: read-only discovery and readiness.
   - Paid self-hosted: plans, verification, evidence reports, retire decisions.
   - Write actions (Execute) stay manual and approval-gated, and come late.
3. **Pricing:** audit 3k-6k EUR fixed. Licence a flat 4.8k-12k EUR/year per organisation, per cluster tier, through a private offer on AWS Marketplace when a buyer wants to use AWS spend. Drop the 99 EUR tier, which is under ESO Inc. pricing and below what support costs.
4. **Trust:** in-cluster only, no secret values read, signed images and SBOM. Do SOC 2 only when one paying deal requires it and helps fund it.
5. **Company:** set up the Lda only when the first audit is agreed. That costs 360 EUR plus an accountant.
6. **Kill or continue checkpoints:**
   - Month 4: no paid audit after 15 interviews means stop or pivot.
   - Month 12: under 2k EUR MRR equivalent means stop.
   - Month 18: if ESO Inc. ships consumer verification and evidence, narrow to an audit consultancy or stop.

## 8. Open items and weak points

- Komodor, ARMO, Sysdig, Teleport and Akeyless list prices are not public. Vendr medians are aggregated buyer data.
- Cyera/Oasis and SailPoint/Entro deal prices were not disclosed. The 2026-07-28 Oasis date is the letter of intent, not completion.
- Portuguese accountant, insurance and legal costs are UNVERIFIED and need local quotes.
- All conversion rates, sales cycles and audit win rates are assumptions. Interviews must check them.
- ESO Inc.'s exact rotation and verification capabilities are not detailed on its site (https://www.externalsecrets.com/products). Run a hands-on trial of their free tier before committing.

Relevant local files:
- /Users/miguel.santos/Documents/Projects/rotaseer/repo/docs/reference/startup-proposal-en.pdf
- /Users/miguel.santos/Documents/Projects/rotaseer/repo/README.md