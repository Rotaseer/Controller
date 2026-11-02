# Competitive landscape: credential rotation impact analysis and verification (Rotaseer track)

Research date: 2026-11-02. Sources are linked inline. Anything I could not confirm against a primary or press source is marked UNVERIFIED. For news items I cite the Google News RSS search I used, together with the outlet and date it listed. Bing and DuckDuckGo searches returned nothing usable.

## 1. The market changed in 2026: consolidation

Most of the NHI startups the proposal names as adjacent players have been bought this year.

| Deal | Amount | Date | Source |
|---|---|---|---|
| Palo Alto Networks completes CyberArk | $25B | closed 11 Feb 2026 | https://news.google.com/rss/search?q=Palo+Alto+Networks+CyberArk+acquisition+completed (Palo Alto Networks, CRN, Reuters). CyberArk is now rebranded **Idira**: https://www.paloaltonetworks.com/idira |
| Cisco to acquire Astrix | reported $250M to $400M | announced 4 May 2026 | https://news.google.com/rss/search?q=Cisco+Astrix+Security+acquisition (Cisco Blogs, CTech, CRN). Astrix site: "standalone sales ended June 30, 2026" https://astrix.security/ |
| Snowflake buys Natoma | $128.3M (Dealroom, from an SEC filing) | May to Jun 2026 | https://news.google.com/rss/search?q=Aembit+OR+%22Token+Security%22+OR+%22Clutch+Security%22+OR+Natoma+funding+2026 (Forbes, Dealroom) |
| SailPoint acquires Entro | reported ~$200M | announced 15 Jun, closed 29 Jun 2026 | https://news.google.com/rss/search?q=SailPoint+Entro+acquire (SecurityWeek, GlobeNewswire). entro.security now redirects to https://www.sailpoint.com/products/agentic-ai-security |
| Cyera acquires Oasis | $1B | announced 28 Jul, closed about 3 Sep 2026 | https://news.google.com/rss/search?q=Cyera+Oasis+Security+acquisition (TechCrunch, WSJ, SecurityWeek, Yahoo Finance) |

Independents that raised money in this period:
- **GitGuardian:** $50M Series C, 11 Feb 2026. https://news.google.com/rss/search?q=GitGuardian+funding+OR+acquisition+2026
- **Infisical:** $40M Series B at a $600M valuation, 27 Oct 2026 (Forbes, Axios, FinSMEs). https://news.google.com/rss/search?q=Infisical+Series+B+%2440M
- **Token Security:** $20M Series A, Jan 2025. https://news.google.com/rss/search?q=%22Token+Security%22+raises
- **Clutch:** $20M Series A, Jan 2025 (same search as Token).
- **Aembit:** $25M Series A, Sep 2024. https://news.google.com/rss/search?q=Aembit+raises+OR+Akeyless+raises+OR+%22Clutch+Security%22+raises

What this means: NHI is now a feature of big identity and data security platforms (Palo Alto, Cisco, SailPoint, Cyera, Snowflake). Their buyers are large-enterprise CISOs. Every story about these deals is framed around AI agents, not rotation.

## 2. What each player actually does about rotation

Legend for the stages:
- **Disc** = discovers consumers
- **Plan** = impact or plan before rotating
- **Exec** = executes the rotation
- **Verif** = verifies that consumers picked up the new value
- **Retire** = revokes the old value

| Player | Disc | Plan | Exec | Verif | Retire | Buyer | Price | Funding / status | OSS |
|---|---|---|---|---|---|---|---|---|---|
| GitGuardian NHI Governance | Yes. Exploration Map shows "Consumers: services, scripts, or jobs that authenticate using these secrets". Sources include Kubernetes, AWS SM, Vault, CyberArk, Akeyless | Yes, claimed: "quickly assess the impact of revoking a secret and identify all affected systems" | Partial: "Semi-automate rotation", push-to-vault | **No.** It rechecks that the *old* credential is invalid ("Closed but valid incident view"), not that consumers adopted the new one | Partial: "provider-specific revocation where available" | Security / AppSec | NHI governance is Enterprise only, custom price. Free tier up to 25 devs | $50M Series C, Feb 2026 | No (ggscout collector is "auditable") |
| Oasis (now Cyera) | Claimed: "complete knowledge of the context - consumer, resources, and owners" | Claimed | Yes: manual guided, one-click, or policy-based | **Marketing claim only:** "credentials aren't just replaced, but verified". No mechanism documented. UNVERIFIED | Claimed: lifecycle includes "Decommission" | Fortune 500 security | Not public | Acquired by Cyera for $1B | No |
| Entro (now SailPoint) | Ownership attribution, discovery in code, CI, SaaS | UNVERIFIED | Not documented on the current page | No evidence | Lifecycle "to decommissioning" | IAM / identity governance | Not public | Acquired by SailPoint, ~$200M | No |
| Astrix (now Cisco) | NHI inventory | UNVERIFIED | JIT short-lived creds ("Deploy") | No evidence | Remediation of excessive privilege | Enterprise security | No standalone sales after 30 Jun 2026 | Acquired by Cisco | No |
| Clutch | Yes: "Identity Lineage Graph... where it's stored, what consumes it, and the resources it reaches" | Implied ("contextual remediation") | Workflows for "remediation, rotation" | No evidence | UNVERIFIED | Enterprise security | Not public | $20M Series A, Jan 2025 | No |
| Token Security | Discovery, "blast radius" | Implied | AI-driven remediation workflows | No evidence | Decommissions orphaned identities | Enterprise security | Not public | $20M Series A, Jan 2025; RSAC 2026 Innovation Sandbox finalist | No |
| Aembit | n/a | n/a | n/a | n/a | n/a | Platform / security | Not public (free tenant CTA) | $25M Series A, Sep 2024 | No |
| Natoma (now Snowflake) | AI agent / MCP access governance. Rotation features UNVERIFIED | | | | | | | Acquired by Snowflake | No |
| CyberArk / Idira (Conjur, Secrets Hub) | "discovery, risk analytics... governance and reporting for all vaults and workloads" | UNVERIFIED | Yes, rotation by the CyberArk vault, synced to AWS SM by Secrets Hub. Exact mechanics UNVERIFIED (docs URLs 404) | No evidence | Yes on the vault side | Large enterprise PAM | Not public | Part of Palo Alto Networks | Conjur OSS edition exists (UNVERIFIED in this pass) |
| HashiCorp Vault + VSO | No consumer discovery | No | Yes: dynamic secrets, rotation | **No.** `rolloutRestartTargets` only patches a `restartedAt` annotation; no status field confirms the rollout worked | Lease revocation | Platform teams | Not checked | IBM. HCP Vault Secrets end-of-life status UNVERIFIED | VSO repo has 607 stars, license NOASSERTION (BSL family) |
| Doppler | No | No | Yes: two instances, one active and one inactive | **No.** Relies on "Kubernetes Automatic Restarts, Webhook Triggers, Integration Syncs" that you configure | Inactive instance is invalidated on the next rotation | Dev / platform teams | Developer is free for 3 users, Team is $21/user/mo (rotation from Team up) | Not checked | No |
| Infisical | No | No | Yes: dual-phase Active / Inactive / Revoked; for DBs, two pre-created users | **No.** Apps "should have transitioned" by day 60; time-based only | Yes, time-based | Dev / platform teams | Pro $20 per identity/mo (DB only), Advanced $40 for "full secret rotation" | $40M Series B, Oct 2026 | Yes, MIT core, 30.2k stars |
| Akeyless | No | No | Yes: rotated secrets for 12 target types | No evidence | Rotation resets the target | Enterprise | Free tier includes 5 rotated secrets; Enterprise custom | Not checked | No |
| 1Password Operator | No | No | No (sync only) | No: auto-restart annotation `operator.1password.io/auto-restart` only | No | Dev teams | n/a | n/a | MIT, 627 stars |
| AWS Secrets Manager native rotation | No | No | Yes: createSecret, setSecret, testSecret, finishSecret | **No.** testSecret checks the *new* credential works against the DB ("read access"), not the consumers. LastAccessedDate is per secret, not per version | AWSPREVIOUS is kept; old DB creds stay valid in alternating-users mode | AWS customers | $0.40 per secret/month, $0.05 per 10k API calls, rotation itself free | AWS | No |
| External Secrets Operator | No (does not track pods) | No | Syncs the K8s Secret on `refreshInterval`; generators and PushSecret exist | No | No | Platform teams | Free | CNCF project, 6.9k stars | Apache-2.0 |
| Stakater Reloader | Annotation-based only | No | Triggers rollouts on Secret change | No: does not confirm the rollout succeeded or that the app uses the new value | No | Platform teams | OSS (enterprise edition exists, UNVERIFIED) | Stakater | Apache-2.0, 10.5k stars |
| Wave (wave-k8s) | Annotation-based | No | Triggers rollouts on hash change | No | No | Platform teams | Free | | Apache-2.0, 776 stars |

Sources for the table, in row order:
- **GitGuardian:** https://www.gitguardian.com/pricing, https://www.gitguardian.com/nhi-governance, https://docs.gitguardian.com/nhi-governance/integrate-your-sources, https://docs.gitguardian.com/nhi-governance/discover-your-nhis, https://blog.gitguardian.com/credential-layer-security-in-practice/
- **Oasis:** https://www.oasis.security/blog/stop-worrying-start-rotating (updated 1 May 2026), https://www.oasis.security/blog/dont-look-back-in-anger-how-cloudflares-outage-highlights-the-need-for-safer-rotations, https://www.oasis.security/product
- **Entro / SailPoint:** https://www.sailpoint.com/products/agentic-ai-security
- **Astrix:** https://astrix.security/
- **Clutch:** https://www.clutch.security/
- **Token Security:** https://www.token.security/
- **Aembit:** https://aembit.io/
- **CyberArk / Idira:** https://www.paloaltonetworks.com/idira
- **Vault Secrets Operator:** https://developer.hashicorp.com/vault/docs/deploy/kubernetes/vso/api-reference
- **Doppler:** https://docs.doppler.com/docs/secrets-rotation, https://www.doppler.com/pricing
- **Infisical:** https://infisical.com/docs/documentation/platform/secret-rotation/overview, https://infisical.com/pricing
- **Akeyless:** https://docs.akeyless.io/docs/rotated-secrets, https://www.akeyless.io/pricing/
- **1Password Operator:** https://www.1password.dev/k8s/operator/
- **AWS Secrets Manager:** https://docs.aws.amazon.com/secretsmanager/latest/userguide/rotate-secrets_lambda-functions.html, https://docs.aws.amazon.com/secretsmanager/latest/apireference/API_DescribeSecret.html, https://aws.amazon.com/secrets-manager/pricing/
- **ESO:** https://external-secrets.io/latest/api/externalsecret/
- **Reloader:** https://github.com/stakater/Reloader
- **Star counts and licenses:** GitHub API, fetched 2026-11-02.

## 3. Incident evidence for the problem

**Cloudflare R2, 21 Mar 2025.** The outage lasted 1h07m. A new key was deployed to dev instead of production (`--env production` was left out), and the old key was then deleted while production was still using it. Source, as summarised by Oasis: https://www.oasis.security/blog/dont-look-back-in-anger-how-cloudflares-outage-highlights-the-need-for-safer-rotations. Cloudflare's own postmortem was not fetched, so treat the details as UNVERIFIED until checked against the primary.

This is exactly the "verify consumers before you retire" failure. Note that a vendor is already using it as its own marketing.

**GitGuardian guest post, 28 Oct 2026.** The author ran a program to rotate 1,000 service account passwords. On validation: "Validation belonged to the owners... Only the owner could confirm that their downstream jobs still ran." Rollback meant reverting to the old credential. https://blog.gitguardian.com/rotating-1-000-service-account-passwords-with-zero-outages-why-the-inventory-comes-first/

This is good evidence that verification is done by hand today, even on GitGuardian's own blog.

## 4. Gap verdict

**Is "verify every consumer picked up the new credential before revoking the old one" covered by anyone?**

No, not with a documented mechanism, in anything I could find.
- **Dual-credential vendors** (Doppler, Infisical, AWS alternating users) cover the overlap window with a timer, not with proof. Infisical says apps "should have transitioned".
- **Reloaders** (Reloader, VSO `rolloutRestartTargets`, the 1Password and Doppler operators, Wave) trigger a restart. None of them report whether the rollout finished or whether the running process holds the new version.
- **AWS testSecret** checks that the new credential works against the target DB, not that the consumers use it.
- **GitGuardian** maps consumers and assesses revocation impact. Its "verification" checks that the *old* secret is dead, which is the opposite end.
- **Oasis** is the only one claiming consumer-side verification ("not just replaced, but verified"). I found no documented mechanism, so that claim is UNVERIFIED and may be marketing.

**Where exactly is the gap?**

It is narrow and specific: per-consumer proof of adoption in the Kubernetes delivery chain, keyed on the real credential. The chain is AWS SM remote key, then N ExternalSecrets across namespaces, then K8s Secrets, then workloads. The evidence comes from things only someone in the cluster can see together:

1. The ESO sync status and the synced version, compared with AWSCURRENT.
2. Consumption mode per pod: an env var needs a restart, a volume updates eventually, a subPath never updates.
3. Pod or container start time compared with the Secret's update time.
4. Rollout completion.
5. Optionally, usage signals on the old version before retiring it: CloudTrail GetSecretValue, or DB auth logs for the old user. DescribeSecret's LastAccessedDate is per secret, so it cannot do this alone.

The NHI platforms work from the inventory and identity-graph angle and stop at "known consumers". The secrets managers stop at the K8s Secret.

**Is it a company or a feature?**

Honestly, it looks like a feature. Every piece of it sits next to something an incumbent already ships. The buyers in this space pay for broad NHI platforms (the $200M to $1B exits) or for secrets managers. Nobody shows a market for a standalone verification layer.

There is also a price tension. The proposal plans 99 / 299 / 699 EUR per month. Infisical charges $40 per identity per month for full rotation, and Doppler $21 per user per month, so a small team can get rotation plus restarts cheaply and would have to be convinced that proof is worth paying for on top.

**Which incumbents could close the gap fastest?**

1. **GitGuardian.** It already has a Kubernetes source, AWS SM and Vault collectors, an Exploration Map with consumers, "safely revoke without production disruption" messaging, and $50M of fresh money. Adding a "consumers on new version" check is a short step. This is the biggest threat.
2. **Infisical.** It owns the rotation engine, the K8s operator and the dual-credential state machine, and has a $40M raise from Oct 2026 and an MIT core with 30k stars. Gating "revoke inactive" on operator-reported pod adoption is natural for them.
3. **External Secrets Operator or Stakater Reloader upstream.** One OSS PR adding consumer and rollout status would turn the core of Rotaseer's free tier into a commodity. ESO has 6.9k stars and Reloader 10.5k.
4. **Doppler and HashiCorp VSO.** Both already restart workloads, so adding a status field is cheap.
5. **The acquired platforms** (Cyera/Oasis, SailPoint/Entro, Palo Alto/Idira, Cisco/Astrix) will be slower. They are busy integrating and selling to the AI-agent story, and they sell to enterprises Rotaseer cannot reach anyway.

**What Rotaseer could defensibly own** (opinion, not verified market data)

- An open-source, ESO-native "rotation readiness and proof" tool: a CLI or controller that answers "can I retire AWSPREVIOUS for remote key X now?" with per-pod evidence. It would be a wedge for platform and DevOps engineers, not CISOs.
- Revenue is plausible only as a small add-on: signed audit evidence for ISO 27001, SOC 2 or DORA rotation controls, plus history and multi-cluster views. Whether EU buyers will pay for rotation evidence is UNVERIFIED, and I did not research the regulations in this track.
- The realistic upside for a team of four is an OSS reputation or an acqui-hire. The acquisition wave shows NHI demand, but those exits went to funded teams with full platforms, so do not use them as a comparable.

**Prerequisite in the POC:** the credential model has to change to store plus `remoteRef.key` before any of this is credible. Today the POC treats each ExternalSecret as a credential, so it cannot answer "all consumers of this key". That consumer-to-key mapping is exactly what GitGuardian and Clutch already show.

## 5. Items left UNVERIFIED
- Whether Oasis's consumer verification actually exists in the product.
- CyberArk Secrets Hub and Conjur rotation mechanics (the docs URLs returned 404).
- HCP Vault Secrets end-of-life status.
- Natoma, Token and Clutch rotation execution details.
- Akeyless funding.
- Whether a Stakater Reloader enterprise edition exists.
- Cloudflare's primary postmortem.
- The date of the GitGuardian credential-layer blog post.

Local repo for context: /Users/miguel.santos/Documents/Projects/rotaseer/repo