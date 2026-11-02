# Contributing

This repository is an early read-only proof of concept. Keep changes small enough to review and preserve the documented security boundaries.

## Local checks

    go test ./...
    go vet ./...
    cd frontend && npm ci && npm test && npm run build
    helm lint deploy/helm/credential-rotation-readiness

Run the real Kind + External Secrets Operator smoke test with Docker, Kind, kubectl, Helm, Go, curl, and jq installed:

    bash scripts/kind-integration.sh

On Windows, start the interactive local demo with:

    ./scripts/demo.ps1

## Security and product rules

- Do not read or request RBAC access to Kubernetes Secret objects.
- Do not log raw Kubernetes API errors, condition messages, provider configuration, environment literals, or other unprojected object fields.
- Keep every configured namespace explicit and document any cluster-scoped permission.
- Do not claim application reload or authentication has been verified without a corresponding test integration.
- Do not add outbound telemetry, mutation, rotation, restart, or revocation behavior.
