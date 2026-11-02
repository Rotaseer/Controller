GO ?= go
NPM ?= npm
HELM ?= helm
CHART := deploy/helm/credential-rotation-readiness

.PHONY: test backend frontend chart image integration

test: backend frontend chart

backend:
	$(GO) test ./...
	$(GO) vet ./...

frontend:
	cd frontend && $(NPM) ci --no-audit --no-fund
	cd frontend && $(NPM) test
	cd frontend && $(NPM) run build

chart:
	$(HELM) lint $(CHART)
	$(HELM) template crr $(CHART) --namespace crr-system

image:
	docker build --tag rotaseer:0.1.0 .

integration:
	bash scripts/kind-integration.sh
