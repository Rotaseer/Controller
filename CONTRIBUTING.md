# Contributing

Keep changes small and keep the security boundary in [docs/threat-model.md](docs/threat-model.md). Product scope is set by [docs/decision.md](docs/decision.md). Build what its MVP column says, nothing from Later or Never.

## Local checks

    go test ./...
    go vet ./...
    gofmt -l .
    cd frontend && npm ci && npm test && npm run build
    helm lint deploy/helm/credential-rotation-readiness

`make test` runs the backend, frontend and chart checks. If you change the plan rules or the verifier, rebuild the demo data:

    go run ./cmd/demo-fixture -out frontend/src/demo/fixture.json

The Kind + ESO smoke test needs Docker, kind v0.33 or newer, kubectl, Helm, curl and jq:

    bash scripts/kind-integration.sh

## Rules

- Do not read Kubernetes Secrets or ask for RBAC on them.
- Use the `list` verb only. The one exception is `watch` on core `events`. `scripts/check-chart-rbac.sh` fails CI on anything else.
- Do not log raw API errors, condition messages, provider config, env literals or any field that is not projected.
- Keep every namespace explicit and document any cluster-scoped permission.
- Do not claim a consumer adopted a credential without the evidence for its grade.
- Plans print commands. Do not add code that runs them, and do not add telemetry.
