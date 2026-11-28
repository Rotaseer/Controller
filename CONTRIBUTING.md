# Contributing

Keep changes small and keep the security model in [docs/threat-model.md](docs/threat-model.md). The current product direction is the top update in [docs/decision.md](docs/decision.md). The design is in [docs/architecture.md](docs/architecture.md).

## Layout

- `cmd/rotaseer`: the cluster binary, with the `controller` and `server` commands. The CLI is in [Rotaseer/CLI-v2](https://github.com/Rotaseer/CLI-v2) and the dashboard in [Rotaseer/UI](https://github.com/Rotaseer/UI).
- `api/v1alpha1`: the `rotaseer.io` types, with hand-written deepcopy.
- `internal/controller`: the sync engine.
- `pkg/provider`, `pkg/crypt`, `pkg/convert`: the providers, the encrypted file format and the ESO converter. They are public because the CLI imports them, so a breaking change here needs a matching change in the CLI.
- `internal/discovery`, `internal/analyzer`, `internal/verify`, `internal/api`: the server.
- `deploy/helm/rotaseer`: the chart and the CRDs. 

## Local checks

    go test ./...
    go vet ./...
    gofmt -l .
    helm lint deploy/helm/rotaseer
    helm template rotaseer deploy/helm/rotaseer -n rotaseer > /tmp/rotaseer-chart.yaml
    bash scripts/check-chart-rbac.sh /tmp/rotaseer-chart.yaml

`make test` runs the backend and chart checks. `make image` needs a clone of Rotaseer/UI in `../UI`. `make build` writes `bin/rotaseer`.

If you change the plan rules, the verifier, the encrypted file format or the converter, rebuild the demo data in the UI clone and commit it there:

    make fixture

If you change the converter output on purpose, refresh its golden files:

    go test ./pkg/convert -update

The end to end test builds the image, installs the chart, runs Vault in dev mode and checks sync, rollout, grades, RBAC, `rotaseer put`, the ESO import view and `rotaseer convert`. The manifests are in `deploy/e2e`. It needs Docker, kind v0.33 or newer, kubectl, Helm, Go, curl and jq. It builds the CLI from `../CLI-v2` against this checkout. CI runs it with kind:

    bash scripts/kind-integration.sh

The same steps run on k3d. With little disk in Docker Desktop, raise the eviction limits and, behind a TLS proxy, mount its CA bundle:

    E2E_RUNTIME=k3d E2E_K3D_ARGS="--k3s-arg --kubelet-arg=eviction-hard=imagefs.available<200Mi,nodefs.available<200Mi@all" bash scripts/kind-integration.sh

The script uses its own kubeconfig file, so your current context stays as it is. `E2E_SKIP_BUILD=1` uses an existing `rotaseer:e2e` image, and `E2E_KEEP=1` keeps the cluster after the run.

## CI

`.github/workflows/ci.yml` runs on every push to `main` and every pull request:

- **verify:** `go test`, `go vet`, `gofmt`, `helm lint`, the chart RBAC check with dashboard actions off and on, and a Docker build with the UI bundled.
- **kind-e2e:** `scripts/kind-integration.sh` on a kind cluster, with the UI and the CLI checked out next to this repo.

`.github/workflows/release.yml` runs on a `v*` tag. It publishes the multi-arch image to `ghcr.io/rotaseer/controller` and the chart to `oci://ghcr.io/rotaseer/charts`.

## CI secrets

All three Rotaseer repos are private, so CI needs one secret to read the other two.

| Secret | In repos | What it is |
| --- | --- | --- |
| `ROTASEER_REPOS_TOKEN` | Controller (Actions), CLI-v2 (Actions and Dependabot) | A fine-grained personal access token. Resource owner: Rotaseer. Repositories: Controller, UI and CLI-v2 only. Permission: Contents read only. Nothing else |

Never use a classic token here: it reaches every repo of its owner. Read only deploy keys would be better, but the Rotaseer org has them turned off; an org owner can turn them on in the org settings, under Repository, Deploy keys.

When the token expires, CI fails at the step "Check the repo token". Create a new one and set it again in both repos.

## Local clusters

- Always pass `--context` to Rotaseer and `kubectl`, and `--kube-context` to Helm. Do not rely on the current context.
- Use small images only, such as busybox and the Vault dev server.
- Delete the clusters you create.

## Rules

- Every package has tests.
- Only the controller reads secret values and writes Kubernetes Secrets. The server never gets RBAC on Secrets and uses `get`, `list` and `watch` only.
- The controller gets `get`, `create`, `update` and `patch` on Secrets, in a Role per namespace. Never `list` or `watch`, because RBAC cannot scope them to the managed-by label. `scripts/check-chart-rbac.sh` fails CI on anything outside its allow list. If you add a permission, add it to the check and to the threat model.
- The controller writes only Secrets with the `rotaseer.io/managed-by=rotaseer` label and an owner reference to the SyncedSecret.
- Never put values or hashes of values in status, annotations, events or logs. Change detection uses provider versions, or compares in memory.
- Provider errors go through `provider.Error` and `provider.SafeMessage`. Never print the provider's error text. Add a sentinel test for every new provider.
- Do not log raw API errors, condition messages, provider config, env literals or any field that is not projected.
- Keep every namespace explicit and document any cluster-scoped permission.
- Do not claim a consumer adopted a credential without the evidence for its grade.
- Plans print commands. Only dashboard actions run steps, always as the signed in person, after a dry run and a confirm. Writing values stays in the CLI. Do not add telemetry.
- Do not copy code from ESO or other projects. Write it here, with tests.

## Writing style

Plain English, sentence case, short active sentences. No em dashes, no middle dots, no labels in capitals, no marketing words and no emoji. Code comments stay short and general.
