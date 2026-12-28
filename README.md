<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/logo-dark.svg">
    <img src="docs/brand/logo.svg" alt="Rotaseer" width="320">
  </picture>
</p>

<p align="center">Rotate Kubernetes secrets and prove every app picked up the new version.</p>

<p align="center">
  <a href="https://github.com/Rotaseer/Controller/actions/workflows/ci.yml"><img src="https://github.com/Rotaseer/Controller/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <img src="https://img.shields.io/badge/go-1.26-17756f" alt="Go 1.26">
  <a href="https://riseagain-digital.github.io/rotaseer-demo/"><img src="https://img.shields.io/badge/demo-try%20it-17756f" alt="Try the demo"></a>
</p>

## What it is

Rotaseer tells you how to rotate each secret in your cluster and then checks that every app picked up the new value. It can run on top of External Secrets Operator (ESO) with no access to Secrets, or replace it and sync secrets from your cloud itself. See [Use with ESO](#use-with-eso).

## Why

When you rotate a secret, you change the value in AWS or Vault and hope the sync ran, the Secret changed and every pod restarted. Nobody can say which apps still hold the old value, so the old one never gets retired safely. Rotaseer answers three questions for each credential:

1. Can I rotate it now, and what blocks me?
2. What are the exact steps, in order?
3. Did every consumer really pick up the new version?

## How it works

```mermaid
flowchart LR
  P[Cloud provider<br>AWS, Azure, Vault, GCP] -->|controller reads values| C[rotaseer controller]
  C -->|writes| S[Kubernetes Secret]
  S --> W[Workloads]
  C -->|restarts, with rollout Auto| W
  V[rotaseer server<br>no Secret access] -->|reads objects, never values| K[(Kubernetes API)]
  V --> D[Dashboard]
  CLI[rotaseer CLI] -->|put, get-versions| P
```

1. You create a **SecretSource** (where to read and how to log in) and a **SyncedSecret** (which keys go into which Kubernetes Secret).
2. The **controller** reads the values, writes the Secret, records the provider version it synced, and with rollout Auto restarts the workloads that read it.
3. The **server** reads only the Kubernetes objects, never Secret values, and builds a rotation plan and a grade A to D per consumer. The **dashboard** shows it.
4. To rotate, you write the new value with the **CLI** (`rotaseer put`), then sync and restart, from the dashboard or with the printed commands. The dashboard shows when every consumer runs the new version, and only then tells you to retire the old one.

It has three parts:

- **A sync controller.** `rotaseer controller` reads secrets from AWS Secrets Manager, Azure Key Vault, HashiCorp Vault KV v2 and Google Secret Manager, and writes them into Kubernetes Secrets. A fake provider exists for demos and tests. It records the exact provider version it synced, and with rollout Auto it restarts the workloads that read the Secret.
- **A dashboard.** `rotaseer server` serves a read-only API and UI. It shows every source, every synced secret and every credential in the listed namespaces in one place, with a rotation plan per credential and a grade per consumer. It never sees secret values. With dashboard actions on, signed in people can also sync, restart, and create or edit SyncedSecrets and SecretSources from it, and run the rotation plan steps, as themselves, with a dry run, a diff and a confirm before each change. Writing new values stays in the CLI. See [docs/threat-model.md](docs/threat-model.md#dashboard-actions).
- **A CLI**, in [Rotaseer/CLI](https://github.com/Rotaseer/CLI). `rotaseer encrypt`, `decrypt` and `edit` encrypt the values of YAML, JSON and dotenv files with age keys, like sops. `rotaseer convert eso` turns ESO manifests into Rotaseer manifests. `rotaseer put` and `get-versions` write and list versions of a remote key.

## Public demo

https://riseagain-digital.github.io/rotaseer-demo/

The demo uses fictional data for a company called Northwind Pay. It rotates `prod/orders-db` in five steps: plan, `rotaseer put`, sync, restart and retire. It also shows the CLI encrypting a file and converting ESO manifests. It makes no API calls and does not connect to a cluster.

## Quick start

Each `v*` tag publishes a multi-arch image (linux/amd64 and linux/arm64) to `ghcr.io/rotaseer/controller` and the chart to `oci://ghcr.io/rotaseer/charts/rotaseer`. The chart uses the image of its own version by default.

Create the namespaces you list first, because the chart adds RBAC in each of them.

```sh
kubectl create namespace checkout
kubectl create namespace payments

helm upgrade --install rotaseer oci://ghcr.io/rotaseer/charts/rotaseer \
  --version 0.3.8 --namespace rotaseer --create-namespace \
  --set 'namespaces={checkout,payments}'
```

To run a local build instead, build the image and point the chart at it:

```sh
docker build -t rotaseer:dev .
helm upgrade --install rotaseer deploy/helm/rotaseer \
  --namespace rotaseer --create-namespace \
  --set image.repository=rotaseer --set image.tag=dev \
  --set 'namespaces={checkout,payments}'
```

The chart installs the `rotaseer.io` CRDs, the controller and the server. There is no mode for all namespaces, so list each one you want Rotaseer to work in. The CLI looks for ClusterSecretSource auth Secrets in the `rotaseer` namespace by default, so that name saves a flag.

Open the dashboard:

```sh
kubectl port-forward --namespace rotaseer svc/rotaseer-server 8080:80
```

### AWS Secrets Manager

A ClusterSecretSource can be used from any listed namespace. With `serviceAccount` auth, the controller asks for a token for that ServiceAccount and exchanges it for the role in its `eks.amazonaws.com/role-arn` annotation. For a ClusterSecretSource the ServiceAccount lives in the controller namespace.

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: rotaseer-aws
  namespace: rotaseer
  annotations:
    eks.amazonaws.com/role-arn: arn:aws:iam::111122223333:role/rotaseer-orders
---
apiVersion: rotaseer.io/v1alpha1
kind: ClusterSecretSource
metadata:
  name: aws-prod
spec:
  provider:
    aws:
      region: eu-west-1
      auth:
        serviceAccount:
          name: rotaseer-aws
---
apiVersion: rotaseer.io/v1alpha1
kind: SyncedSecret
metadata:
  name: orders-db
  namespace: checkout
spec:
  sourceRef:
    kind: ClusterSecretSource
    name: aws-prod
  refreshInterval: 1h
  target:
    name: orders-db
  data:
    - secretKey: password
      remoteRef:
        key: prod/orders-db
        property: password
  rollout:
    strategy: Auto
```

The IAM role needs `secretsmanager:GetSecretValue` on the keys you sync, plus `DescribeSecret` and `ListSecretVersionIds` if you use `rotaseer get-versions`.

### HashiCorp Vault KV v2

A SecretSource is namespaced, and its auth objects live in its own namespace. With `kubernetes` auth, the controller logs in to Vault with a token for the named ServiceAccount.

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: payments-vault
  namespace: payments
---
apiVersion: rotaseer.io/v1alpha1
kind: SecretSource
metadata:
  name: vault-platform
  namespace: payments
spec:
  provider:
    vault:
      server: https://vault.example.internal:8200
      mount: secret
      auth:
        kubernetes:
          role: payments
          mountPath: kubernetes
          serviceAccount: payments-vault
---
apiVersion: rotaseer.io/v1alpha1
kind: SyncedSecret
metadata:
  name: stripe-api
  namespace: payments
spec:
  sourceRef:
    kind: SecretSource
    name: vault-platform
  target:
    name: stripe-api
  dataFrom:
    - key: payments/stripe
```

`dataFrom` reads the whole KV entry and writes one Secret key per field. The Vault role must bind the `payments-vault` ServiceAccount in `payments` and allow `read` on `secret/data/payments/stripe`.

Check the result:

```sh
kubectl get syncedsecret --namespace payments
kubectl get secret stripe-api --namespace payments -o jsonpath='{.metadata.annotations.rotaseer\.io/synced-versions}'
```

To sync now instead of waiting for the refresh interval:

```sh
kubectl annotate syncedsecret stripe-api --namespace payments rotaseer.io/force-sync="$(date +%s)" --overwrite
```

Azure Key Vault, Google Secret Manager and the fake provider are set up the same way. Their fields are in [docs/architecture.md](docs/architecture.md#crds).

### Encrypt a file with the CLI

```sh
recipient=$(rotaseer keygen -o key.txt)
rotaseer encrypt -r "$recipient" --encrypted-regex '^(data|stringData)$' orders.yaml > orders.enc.yaml
rotaseer decrypt -i key.txt orders.enc.yaml
rotaseer edit -i key.txt orders.enc.yaml
```

Keys and structure stay readable, and each value becomes `ENC[AES256_GCM,...]`. `decrypt` prints to stdout only. The CLI lives in [Rotaseer/CLI](https://github.com/Rotaseer/CLI), with the file format and every command in its `docs/cli.md`.

## Use with ESO

Keep ESO for the sync and install only the Rotaseer server. It reads ExternalSecrets, SecretStores and workloads, never Secret values, and has no RBAC on Secrets.

```sh
helm upgrade --install rotaseer oci://ghcr.io/rotaseer/charts/rotaseer \
  --version 0.3.8 --namespace rotaseer --create-namespace \
  --set controller.enabled=false \
  --set 'namespaces={checkout,payments}'
```

You get the inventory, the rotation plan and a grade per consumer for every ExternalSecret, with the same steps: fix version pins, write the new value, force-sync, restart, verify, retire. Tested with ESO 3.0 (`external-secrets.io/v1`).

The proof is weaker than with the Rotaseer controller. ESO does not record which provider version it synced, so Rotaseer uses the ESO update events and `status.refreshTime`. Grades of B are possible; the exact version and old version access need AWS metadata. To get the full proof, move an ExternalSecret to a SyncedSecret, see [Migrate from ESO](#migrate-from-eso).

## Migrate from ESO

`rotaseer convert eso` reads ESO manifests and prints Rotaseer manifests:

- SecretStore becomes SecretSource, and ClusterSecretStore becomes ClusterSecretSource.
- ExternalSecret becomes SyncedSecret.
- ClusterExternalSecret becomes one SyncedSecret per namespace in `spec.namespaces`.

```sh
kubectl get externalsecret orders-db --namespace checkout -o yaml | rotaseer convert eso -
rotaseer convert eso --strict eso-manifests.yaml > rotaseer-manifests.yaml
```

Every field it cannot convert is listed on stderr as `Not converted: <Kind ns/name>: <field>: <reason>`. `--strict` exits with code 1 when there is any. Read that list before you apply the output.

A Secret that ESO created is not taken over. The controller only writes Secrets that carry its `rotaseer.io/managed-by=rotaseer` label and an owner reference to the SyncedSecret, and reports `TargetNotOwned` otherwise. Point the SyncedSecret at a new target name, or delete the ESO Secret once ESO no longer manages it.

While both run, the dashboard shows ESO credentials next to Rotaseer ones, marked with origin `eso`, and their plan says how to convert them.

## Rotation plan and verification

- **Plan.** The verdict is SAFE, NEEDS_STEPS, BLOCKED or UNKNOWN, with ordered commands for a human to run: fix, `rotaseer put`, force sync, restart, wait, verify and retire. Rotaseer prints the commands and never runs them. A Deployment, StatefulSet or DaemonSet whose SyncedSecrets all use rollout Auto gets no restart step, because the controller restarts it.
- **Verification.** Each SyncedSecret reports the provider version it holds in `status.syncedVersions`, so the server knows the exact new and old version of a rotation. A SyncedSecret that still holds the old version shows as "still holds version X, not Y". Each consumer then gets a grade from pod start times and rollout status.

| Grade | Meaning |
|---|---|
| A | Adopted, and the app check in `rotaseer.io/verify` returned 2xx afterwards. The check is not called yet, so live grades stop at B. The demo shows A with a simulated check |
| B | The oldest Ready pod started after the sync and the rollout is complete |
| C | Volume consumer, the propagation window has passed, the app reload is not proven |
| D | Pending sync, pending restart or a failed check |

Retire is recommended only when every consumer is at grade B or better and the soak time, 24h by default, has passed. Rotaseer never deletes a version. Details are in [docs/architecture.md](docs/architecture.md#verification).

## Security model

- **The controller reads values.** It is the only component that calls providers for values and writes Kubernetes Secrets. On Secrets it has `get`, `create`, `update` and `patch` in the listed namespaces, and never `list` or `watch`. It writes only Secrets it owns.
- **The server never sees values.** It runs with its own ServiceAccount and has no RBAC on Secrets. It uses `get`, `list` and `watch` only.
- **No values outside Secrets.** Values and hashes of values never go into status, annotations, events or logs. Change detection compares the new data with the current Secret in memory, and status records provider version ids only, never a value or a hash. Provider errors keep a category and fixed text only.
- **Rollout is optional.** With `controller.rollout.auto=true`, the default, the controller also gets `list` and `patch` on Deployments, StatefulSets and DaemonSets, to set `rotaseer.io/restarted-at`. Set it to `false` to keep the controller away from workloads.
- **The read API has no login.** Anyone who reaches the server can read the metadata it shows. With actions on, sign in protects only the changes. Reach it through `kubectl port-forward` or another private path, and add a NetworkPolicy on a shared cluster.

What each part can reach, including the controller that reads values, is in [docs/threat-model.md](docs/threat-model.md).

## API

The read API is GET only. List endpoints accept `search` (up to 100 characters), `namespace`, `limit` (1 to 200) and `offset`, and return `items`, `count`, `total` and `observedAt`.

| Endpoint | Returns |
| --- | --- |
| `/api/v1/health` | Collection state, last attempt and success, Rotaseer and ESO capability |
| `/api/v1/overview` | Counts, sync states, finding totals, recent changes |
| `/api/v1/sources` | SecretSources and ClusterSecretSources with provider, location, auth method name, readiness and the number of SyncedSecrets that use them. Never auth material |
| `/api/v1/secrets` | SyncedSecrets with source, target, key counts, last sync, synced provider versions, rollout strategy and readiness. Never values |
| `/api/v1/credentials` | Credentials, worst verdict first, with `origin` (`rotaseer` or `eso`) and `rotationState`. Also accepts `verdict` |
| `/api/v1/credentials/details` | Every credential in full, as in `/api/v1/credentials/{id}`, sorted by id, with `limit` and `offset` |
| `/api/v1/credentials/{id}` | One credential with its bindings, consumers, producers and plan |
| `/api/v1/credentials/{id}/plan` | The rotation plan: verdict, reasons, notes, steps, max stale window |
| `/api/v1/credentials/{id}/rotation` | The latest rotation with a proof per consumer, or `null` when none was seen |
| `/api/v1/externalsecrets` | ExternalSecret inventory and sync evidence, the ESO import view |
| `/api/v1/externalsecrets/{namespace}/{name}` | One ExternalSecret, its dependencies and findings |
| `/api/v1/workloads` | Supported workloads and their Secret references |
| `/api/v1/findings` | Findings with evidence and confidence. Also accepts `severity` |
| `/api/v1/dependencies/{namespace}/{externalsecret}` | Workloads mapped to an ExternalSecret target Secret |
| `/api/v1/settings` | Namespace scope, Rotaseer and ESO capability, supported resources, and which features are connected |

With dashboard actions on (`--actions`), the server also has `GET /api/v1/me`, `POST /api/v1/actions`, `GET /api/v1/manifest` and the `/auth/` login routes. Every change runs as the signed in person. See [docs/architecture.md](docs/architecture.md) for the request format.

## Status

Rotaseer is early software. This is what has been tested so far.

| Part | Tested with |
| --- | --- |
| Controller, CRDs and chart RBAC | Unit tests, and a live run on a temporary k3d cluster with the fake provider: first sync, version change, rollout Auto restart, force sync, repair of a deleted Secret, an unmanaged Secret left alone, and `kubectl auth can-i` checks for both ServiceAccounts |
| AWS, Azure, Vault and GCP providers | Fake HTTP servers and fake transports only. None has been run against the real service yet |
| Vault end to end | `scripts/kind-integration.sh`, in CI on kind and by hand on k3d: Vault dev server, Kubernetes auth, sync, rollout, `rotaseer put`, ESO import and convert |
| CLI | Unit tests, and the commands in this README run by hand |
| `rotaseer convert eso` | Golden files for AWS, Vault, GCP, Azure, fake, ClusterExternalSecret and `dataFrom` |
| Server, plan and verifier | Unit tests and the demo fixture |
| Dashboard | Vitest unit tests (79), run with and without `VITE_DEMO_MODE`, and the production build |
| Dashboard actions | Unit tests, and by hand on k3d with Dex as the OIDC issuer: sync, restart, create, edit with diff, conflict and take over, a stale confirm refused, an Argo CD object refused, RBAC refusals, and the rotation plan buttons. ExternalSecret sync has unit tests only |

Known gaps:

- A deleted or edited managed Secret is repaired on the next sync, not at once, because the controller does not watch Secrets.
- Providers are rebuilt on each sync, so AWS STS calls happen every time. Vault logins are reused per source until two thirds of the token lease have passed.
- Vault has no custom CA or Enterprise namespace setting. GCP has no regional endpoints, and no namespaced workload identity.
- The server keeps rotations in memory. A restart clears them.
- The old findings endpoint still reports Secrets managed by Rotaseer as `external-secret-not-discovered`.

## Run locally

You need Go 1.26 and Node.js 24.

```sh
go test ./...
go run ./cmd/rotaseer controller --context my-cluster --namespaces checkout,payments --auth-namespace rotaseer
go run ./cmd/rotaseer server --context my-cluster --namespaces checkout,payments
```

The controller needs the CRDs from `deploy/helm/rotaseer/crds` in the cluster. Always pass `--context`. Without it the current kubeconfig context is used. Every command has `--help`.

The dashboard is in [Rotaseer/UI](https://github.com/Rotaseer/UI). Clone it next to this repo and run `npm ci && npm run dev` there. Vite proxies `/api` to `127.0.0.1:8080`.

To rebuild the demo data after changing the plan rules, the verifier, the CLI or the converter:

```sh
make fixture   # writes ../UI/src/demo/fixture.json
```

To see live dashboard buttons on the local k3d cluster, run `scripts/dev-actions.sh up`. It installs Dex and signs you in as a dev user. See [docs/dev-actions.md](docs/dev-actions.md).

The end to end test in `scripts/kind-integration.sh` runs the controller, the server and the CLI against Vault on a kind cluster. It expects clones of Rotaseer/UI and Rotaseer/CLI next to this repo, or `UI_DIR` and `CLI_DIR`. `make image` builds the image with the UI from `../UI`. `scripts/demo.ps1` for Windows still exercises the ESO import view. See [CONTRIBUTING.md](CONTRIBUTING.md).

## Repos

- [Rotaseer/Controller](https://github.com/Rotaseer/Controller): this repo. The controller, the server, the CRDs, the chart and the shared Go packages in `api/v1alpha1` and `pkg/` (providers, encrypted file format, ESO converter).
- [Rotaseer/UI](https://github.com/Rotaseer/UI): the dashboard and the public demo. The image built here bundles it.
- [Rotaseer/CLI](https://github.com/Rotaseer/CLI): the `rotaseer` CLI. It imports `api/v1alpha1` and `pkg/` from this repo.

All three are public, so CI reads the other two without a token.

## Docs

- [Presentation](https://riseagain-digital.github.io/rotaseer-demo/presentation/): a short slide deck on the problem and the solution. The source is `presentation/index.html` in Rotaseer/UI.
- [docs/architecture.md](docs/architecture.md): components, CRDs, sync, rollout, plan rules, verification and the ESO import view.
- [docs/dev-actions.md](docs/dev-actions.md): turn dashboard actions on in the local k3d cluster, and undo it.
- [docs/threat-model.md](docs/threat-model.md): what the controller, server and CLI can reach, and the risks.
- [docs/decision.md](docs/decision.md): the product decisions, newest first.
- [docs/trial-2026-11-02.md](docs/trial-2026-11-02.md): a trial run against ESO and External Secrets Inc.
- [docs/research](docs/research/README.md): the raw research behind the first decision.
- [docs/reference](docs/reference/README.md): the original proposal, kept for history.
- [docs/brand](docs/brand/README.md): logo files and colors.
- [SECURITY.md](SECURITY.md) and [CONTRIBUTING.md](CONTRIBUTING.md).
