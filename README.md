# Rotaseer — Credential Rotation Readiness POC

A read-only proof of concept for discovering External Secrets Operator (ESO) resources, finding Kubernetes workloads that reference their target Secrets, and showing evidence and uncertainty around credential refresh readiness.

## Status

Stages 2 and 3 are implemented: scoped Kubernetes discovery, an in-memory dependency graph, rules-based findings, a read-only REST API, and a React dashboard. The Helm chart, multi-stage container build, pinned Kind/ESO demo configuration, CI workflow, and GitHub Pages showcase are included. The live Kind + ESO demo still needs to be run in an environment with Docker.

This project does not read Kubernetes `Secret` objects or values, modify resources, restart workloads, rotate or revoke credentials, or verify application authentication. A healthy ESO condition is evidence of ESO reconciliation only.

## Public demo

Live at https://riseagain-digital.github.io/rotaseer-demo/

The demo is a static build of the dashboard backed only by fictional sample records. It makes no API requests and does not connect to a Kubernetes cluster.

This repository is private and the organization is on GitHub Free, which does not allow Pages on private repositories. The Pages workflow therefore tests and builds the frontend with `VITE_DEMO_MODE=true` and pushes only the built files to the public [rotaseer-demo](https://github.com/RiseAgain-Digital/rotaseer-demo) repository, which serves them from its `main` branch. It runs on every push to `main` that touches `frontend/`, or by hand from the Actions tab. Authentication uses the `DEMO_DEPLOY_KEY` secret, the private half of a write deploy key on `rotaseer-demo`.

To inspect real cluster data, run the backend and dashboard locally or deploy them inside a trusted network as described below.

## Requirements

- Go 1.26 or newer.
- Node.js 24 LTS and npm, for the frontend.
- A Kubernetes context with permission to list the configured resources.
- ESO v2.14.0 exposing `external-secrets.io/v1` for ESO discovery.
- Docker, Kind, kubectl, and Helm, for the complete local demo.

The Kubernetes client libraries are pinned to v0.37.1, which corresponds to Kubernetes 1.37. The API uses the cluster's discovered ESO resources and reports when the expected API is missing or only partially available.

## Run the backend

From the repository root:

```powershell
go test ./...
go run ./cmd/credential-rotation-readiness --kubeconfig "$HOME/.kube/config" --namespaces default,payments
```

On Windows PowerShell, `$HOME` is the current user's profile directory. Omit `--kubeconfig` to use in-cluster credentials or the default kubeconfig loading rules. The default namespace scope is `default`; set `--namespaces` explicitly for every namespace to inspect. The collector does not automatically expand to all namespaces.

To run the Vite development server while the backend is running, open a second terminal:

```powershell
cd frontend
npm ci
npm run dev
```

Open the local URL printed by Vite. The frontend proxies `/api` to the backend at `127.0.0.1:8080`.

## Local Kind demo

On Windows with Docker Desktop running, this command creates the pinned Kind cluster, installs ESO v2.14.0 and its CRDs, applies the sample fake SecretStore/ExternalSecret/workload, builds and deploys the app, then starts a port-forward:

```powershell
./scripts/demo.ps1
```

Open `http://127.0.0.1:8080`. The demo provider uses only a synthetic local value. Stop port-forwarding with Ctrl+C. To remove the demo releases and namespaces, run `./scripts/demo.ps1 stop`; add `-DeleteCluster` to remove the entire Kind cluster. On Linux or CI, `bash scripts/kind-integration.sh` runs an end-to-end smoke test and deletes its temporary cluster.

Build the container manually with `docker build -t rotaseer:0.1.0 .`. Install the Helm chart with:

```sh
helm upgrade --install crr deploy/helm/credential-rotation-readiness \
  --namespace crr-system --create-namespace \
  --set image.repository=rotaseer \
  --set image.tag=0.1.0 \
  --set namespaces[0]=demo
```

The API binds to `127.0.0.1:8080` by default. Use `--listen=:8080` only inside a Kubernetes deployment with a ClusterIP Service and a trusted network path. The service has no authentication.

## API

All endpoints are GET-only and return normalized DTOs. List endpoints accept bounded `search`, `namespace`, `limit` (1–200), and `offset` filters; findings also accept `severity`.

| Endpoint | Returns |
| --- | --- |
| `/api/v1/health` | Collection state, last attempt/success times, and ESO API capability. |
| `/api/v1/overview` | Discovery counts, sync states, risk counts, severity totals, and recent changes. |
| `/api/v1/externalsecrets` | ExternalSecret inventory and synchronization evidence. |
| `/api/v1/externalsecrets/{namespace}/{name}` | One ExternalSecret, its dependencies, and its findings. |
| `/api/v1/workloads` | Supported workload types and normalized Secret references. |
| `/api/v1/findings` | Evidence, severity, confidence, and recommended actions. |
| `/api/v1/dependencies/{namespace}/{externalsecret}` | Workloads mapped to an ExternalSecret target Secret. |
| `/api/v1/settings` | Namespace scope, ESO capability, supported resource types, and read-only posture. |

The API reports five stages separately in its evidence and wording: ESO synchronization, inferred Kubernetes propagation, observed Pod start time, application reload, and authentication. The last two remain unverified without an application-specific test integration.

## Security boundary

The service lists ExternalSecrets, stores, supported workloads, ReplicaSets, Jobs, CronJobs, and Pods. It never calls the core Kubernetes Secret API. It projects an allowlist of fields into internal DTOs and does not cache raw objects, provider configuration, or condition messages.

Kubernetes returns complete authorized workload and ESO objects. Therefore, a workload with a credential embedded in a plain environment literal or an ESO template could send those bytes through the Kubernetes client even though the collector ignores those fields. The POC assumes configured namespaces use Secret references rather than inline credentials. See [SECURITY.md](SECURITY.md) and [the threat model](threat-model.md).

## Project layout

```text
cmd/credential-rotation-readiness/  API process
internal/config/                    validated process configuration
internal/discovery/                 Kubernetes and ESO collection
internal/workloads/                 Secret-reference extraction
internal/dependency/                namespace-qualified graph
internal/analyzer/                  risk rules and evidence
internal/model/                     normalized API DTOs
internal/state/                     in-memory snapshots and change history
internal/api/                       read-only REST handlers
frontend/                           React + TypeScript dashboard
deploy/helm/                        scoped RBAC, Deployment, and ClusterIP Service
deploy/demo/                        pinned Kind config and fake-provider sample
scripts/                            Windows demo and Kind/ESO smoke test
architecture.md                     architecture and security boundary
threat-model.md                     threat model
implementation-plan.md              staged delivery plan
```

## Design references

- [Architecture](architecture.md)
- [Threat model](threat-model.md)
- [Implementation plan](implementation-plan.md)

The product is branded **Rotaseer**. The repository slug and technical component names remain descriptive identifiers.

Original proposal PDFs and visual references are preserved under [docs/reference](docs/reference/README.md). They are historical design inputs; the current POC scope is documented above and in the architecture and threat model.
