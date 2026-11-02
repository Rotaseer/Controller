<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/logo-dark.svg">
    <img src="docs/brand/logo.svg" alt="Rotaseer" width="320">
  </picture>
</p>

<p align="center">Can I rotate this credential now? See every consumer, the steps, and proof each one picked up the new value.</p>

<p align="center">
  <a href="https://github.com/RiseAgain-Digital/Rotaseer/actions/workflows/ci.yml"><img src="https://github.com/RiseAgain-Digital/Rotaseer/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <img src="https://img.shields.io/badge/go-1.26-17756f" alt="Go 1.26">
  <a href="https://riseagain-digital.github.io/rotaseer-demo/"><img src="https://img.shields.io/badge/demo-try%20it-17756f" alt="Try the demo"></a>
</p>

## What it is

Rotaseer is a read-only service for Kubernetes clusters that use External Secrets Operator (ESO) with AWS Secrets Manager. It answers one question for one production credential: can I rotate it now? It finds every ExternalSecret, Secret and workload that reads the credential, and gives a verdict with the exact steps to run. It never reads secret values.

## Public demo

https://riseagain-digital.github.io/rotaseer-demo/

The demo uses fictional data for `prod/orders-db` in five steps: plan, execute, verify, restart, retire. It makes no API calls and does not connect to a cluster.

## Status

Works now:

- Credential inventory grouped across namespaces, from `remoteRef`, `dataFrom`, ClusterExternalSecrets and PushSecrets.
- A rotation plan per credential with a verdict (SAFE, NEEDS_STEPS, BLOCKED, UNKNOWN) and ordered commands for a human to run.
- Live verification. Rotaseer watches ESO `Updated` events, detects a rotation from them, and grades each consumer from pod start times, rollout status and Reloader annotations. Without AWS the provider version is unknown, and app checks are not called, so live grades stop at B. The demo shows the full A to D story.
- The older ExternalSecret, workload, findings and dependency API endpoints. The dashboard no longer shows them.

Comes next: AWS metadata with GetSecretValue denied, persistence, then signed receipts. See [docs/decision.md](docs/decision.md) for why and in what order.

## Run locally

You need Go 1.26, Node.js 24 and a kubeconfig that can list the resources in [docs/threat-model.md](docs/threat-model.md).

```sh
go test ./...
go run ./cmd/credential-rotation-readiness --kubeconfig "$HOME/.kube/config" --context my-cluster --namespaces default,payments
```

`--context` picks a kubeconfig context. Without it the current context is used. Run with `--help` to see every flag.

The default namespace is `default`. Rotaseer never expands to all namespaces, so list every one you want.

In a second terminal, start the dashboard. Vite proxies `/api` to `127.0.0.1:8080`.

```sh
cd frontend
npm ci
npm run dev
```

To run the full Kind + ESO smoke test, you need Docker, kind v0.33 or newer, kubectl, Helm, curl and jq. It creates a temporary cluster, checks the API and deletes the cluster.

```sh
bash scripts/kind-integration.sh
```

To rebuild the demo data after changing the plan rules or the verifier:

```sh
go run ./cmd/demo-fixture -out frontend/src/demo/fixture.json
```

On Windows with Docker Desktop, `./scripts/demo.ps1` creates the Kind cluster, installs ESO and the sample, and starts a port-forward to `http://127.0.0.1:8080`. Run `./scripts/demo.ps1 stop` to clean up, and add `-DeleteCluster` to remove the cluster.

## Helm install

```sh
docker build -t rotaseer:0.1.0 .
helm upgrade --install crr deploy/helm/credential-rotation-readiness \
  --namespace crr-system --create-namespace \
  --set image.repository=rotaseer \
  --set image.tag=0.1.0 \
  --set namespaces[0]=demo
```

The chart creates a Role with `list` in each listed namespace, plus `list` and `watch` on `events`, a ClusterRole for cluster-scoped ESO resources and a ClusterIP Service. The service has no authentication. Reach it with `kubectl port-forward` or another private path.

## API

All endpoints are GET only. List endpoints accept `search` (up to 100 characters), `namespace`, `limit` (1 to 200) and `offset`.

| Endpoint | Returns |
| --- | --- |
| `/api/v1/health` | Collection state, last attempt and success, ESO capability |
| `/api/v1/overview` | Counts, sync states, finding totals, recent changes |
| `/api/v1/credentials` | Credentials, worst verdict first, with `rotationState` (empty when no rotation was seen). Also accepts `verdict` |
| `/api/v1/credentials/{id}` | One credential with its bindings, consumers, producers and plan |
| `/api/v1/credentials/{id}/plan` | The rotation plan: verdict, reasons, notes, steps, max stale window |
| `/api/v1/credentials/{id}/rotation` | The latest live rotation with a proof per consumer, or `null` when none was seen |
| `/api/v1/externalsecrets` | ExternalSecret inventory and sync evidence |
| `/api/v1/externalsecrets/{namespace}/{name}` | One ExternalSecret, its dependencies and findings |
| `/api/v1/workloads` | Supported workloads and their Secret references |
| `/api/v1/findings` | Findings with evidence and confidence. Also accepts `severity` |
| `/api/v1/dependencies/{namespace}/{externalsecret}` | Workloads mapped to an ExternalSecret target Secret |
| `/api/v1/settings` | Namespace scope, ESO capability, supported resources, and which features are connected |

## Security boundary

Rotaseer only uses the `list` verb, plus `watch` on events, and has no access to Kubernetes Secrets. It keeps a small allowlist of fields in memory and drops the raw objects. Kubernetes returns whole objects, so a credential written as a literal in a workload or ESO template still reaches the process, even though it is never kept or returned. When AWS is connected, the IAM policy will have an explicit Deny on GetSecretValue and BatchGetSecretValue. See [SECURITY.md](SECURITY.md) and [docs/threat-model.md](docs/threat-model.md).

## How the demo is published

This repo is private and the org is on GitHub Free, which has no Pages for private repos. The [Pages workflow](.github/workflows/pages.yml) tests and builds the frontend with `VITE_DEMO_MODE=true` and pushes `frontend/dist` to the public [RiseAgain-Digital/rotaseer-demo](https://github.com/RiseAgain-Digital/rotaseer-demo) repo, which serves it from `main`. It runs on pushes to `main` that touch `frontend/`, or by hand. It authenticates with the `DEMO_DEPLOY_KEY` secret, the private half of a write deploy key on `rotaseer-demo`.

## Docs

- [docs/decision.md](docs/decision.md): the product decision and build spec.
- [docs/architecture.md](docs/architecture.md): data model, plan rules, verifier, what is next.
- [docs/threat-model.md](docs/threat-model.md): permissions, threats and the planned IAM policy.
- [docs/research](docs/research/README.md): the raw research behind the decision.
- [docs/reference](docs/reference/README.md): the original proposal, kept for history.
- [SECURITY.md](SECURITY.md) and [CONTRIBUTING.md](CONTRIBUTING.md).
