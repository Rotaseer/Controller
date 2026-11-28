# CLAUDE.md

Rotaseer Controller. Module path: `github.com/Rotaseer/Controller`. One binary, `rotaseer`, with two commands that run in the cluster:

- `rotaseer controller` syncs secrets from AWS Secrets Manager, Azure Key Vault, Vault KV v2 and Google Secret Manager into Kubernetes Secrets, and restarts the workloads that read them when rollout is Auto.
- `rotaseer server` serves the API and the dashboard. It reads Kubernetes objects, never Secret values, and builds a rotation plan and a grade A to D per consumer. With `--actions`, signed in people can also change things from the dashboard, as themselves.

The goal: rotate a secret and prove every app picked up the new value, then retire the old one safely. Replaces External Secrets Operator.

Other repos: the dashboard is [Rotaseer/UI](https://github.com/Rotaseer/UI), bundled into the image built here. The CLI is [Rotaseer/CLI-v2](https://github.com/Rotaseer/CLI-v2), which imports `api/v1alpha1` and `pkg/` from this repo. Clone both next to this one.

## Commands

```sh
make test                          # go test, go vet, gofmt, helm lint, chart RBAC check (actions off and on)
make image                         # docker image with the UI from ../UI
make fixture                       # rebuild ../UI/src/demo/fixture.json after plan, verifier, CLI or converter changes
bash scripts/kind-integration.sh   # full end to end on kind; E2E_RUNTIME=k3d for k3d, E2E_KEEP=1 keeps the cluster
go test ./pkg/convert -update      # refresh converter golden files, only on purpose
```

Behind the Zscaler proxy, kind cannot start. Use k3d with the CA bundle:
`E2E_RUNTIME=k3d E2E_K3D_ARGS="--volume $HOME/.cache/homelab/ca-bundle.pem:/etc/ssl/certs/ca-certificates.crt@all" bash scripts/kind-integration.sh`

## Layout

- `cmd/rotaseer`: the binary. `main.go` wires config, clients, the controller, the server and dashboard actions.
- `api/v1alpha1`: the CRD types (`SecretSource`, `ClusterSecretSource`, `SyncedSecret`), with hand-written deepcopy. Public, the CLI uses it.
- `pkg/provider`, `pkg/crypt`, `pkg/convert`: providers, the encrypted file format, the ESO converter. Public, the CLI uses them. A breaking change here needs a release and a bump in CLI-v2.
- `internal/controller`: the sync engine.
- `internal/discovery`, `internal/analyzer`, `internal/verify`, `internal/model`, `internal/api`: the server, the rotation plan rules, the grades and the HTTP API.
- `internal/auth`: OIDC login (PKCE, state, nonce) and the sealed session cookie.
- `internal/actions`: dashboard actions. `actions.go` has sync and restart (merge patches), `apply.go` has create and edit (server-side apply with a diff), `diff.go` the line diff.
- `deploy/helm/rotaseer`: the chart and CRDs. `templates/server-actions-rbac.yaml` is the impersonation RBAC.
- `scripts/check-chart-rbac.sh`: fails on any RBAC rule outside its allow list.
- `docs/`: `architecture.md` (design and API routes), `threat-model.md` (what each part can reach), `decision.md` (product decisions, newest first).

## How dashboard actions work

1. The person signs in with OIDC. The server keeps who they are in an AES-GCM sealed cookie.
2. Every change goes to the Kubernetes API with `Impersonate-User` and `Impersonate-Group` set to that person, so their own RBAC decides. The server ServiceAccount has no write verbs of its own, only impersonation of the users in `server.actions.impersonate.users` (or any user with `anyUser=true`, on purpose) and the groups in `server.actions.impersonate.groups`.
3. The dashboard always sends a dry run first and shows what would change. Apply only happens after Confirm.
4. Edits use server-side apply, never forced unless the person asks to take over fields. The apply carries the resource version seen in the dry run, so a change made in between fails with a conflict. Objects managed by Argo CD, Flux or Helm can be checked but not applied; the server enforces this. New objects use create, so a race is a conflict.
5. Every request writes an audit log line. Every applied change writes an Event on the object with the person's name.

Writing new secret values is never done by the server. It stays in the CLI (`rotaseer put`).

## CI

- `ci.yml` on push to main and pull requests: verify (tests, chart checks, image build) and kind-e2e.
- `release.yml` on a `v*` tag: image to `ghcr.io/rotaseer/controller`, chart to `oci://ghcr.io/rotaseer/charts`.
- The repo checkouts need the `ROTASEER_REPOS_TOKEN` secret, a fine-grained token with Contents read only on Controller, UI and CLI-v2. See CONTRIBUTING.md, CI secrets.

## Rules

- Only the controller reads secret values and writes Secrets. The server never gets RBAC on Secrets.
- Never put values or hashes of values in status, annotations, events, logs or errors.
- Every RBAC change goes into `scripts/check-chart-rbac.sh` and `docs/threat-model.md`.
- Every package has tests. Test a new rule on a bad input too, not only the good one.
- Always pass `--context` to `rotaseer` and `kubectl`, and `--kube-context` to Helm.
- Delete the local clusters you create.
- Commits: plain English messages, no trailers.
- Writing style: plain English, short sentences, no marketing words, no emoji.
