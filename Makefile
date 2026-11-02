GO ?= go
NPM ?= npm
HELM ?= helm
CHART := deploy/helm/rotaseer

.PHONY: test backend frontend chart image integration build

test: backend frontend chart

backend:
	$(GO) test ./...
	$(GO) vet ./...
	@test -z "$$(gofmt -l .)" || { gofmt -l .; echo "Run gofmt -w on the files above."; exit 1; }

build:
	$(GO) build -o bin/rotaseer ./cmd/rotaseer

frontend:
	cd frontend && $(NPM) ci --no-audit --no-fund
	cd frontend && $(NPM) test
	cd frontend && $(NPM) run build

chart:
	$(HELM) lint $(CHART)
	$(HELM) template rotaseer $(CHART) --namespace rotaseer > /tmp/rotaseer-chart.yaml
	bash scripts/check-chart-rbac.sh /tmp/rotaseer-chart.yaml

image:
	docker build --tag rotaseer:0.2.0 .

integration:
	bash scripts/kind-integration.sh
