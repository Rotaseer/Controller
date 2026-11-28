GO ?= go
UI ?= ../UI
HELM ?= helm
CHART := deploy/helm/rotaseer

.PHONY: test backend chart image integration build fixture

test: backend chart

backend:
	$(GO) test ./...
	$(GO) vet ./...
	@test -z "$$(gofmt -l .)" || { gofmt -l .; echo "Run gofmt -w on the files above."; exit 1; }

build:
	$(GO) build -o bin/rotaseer ./cmd/rotaseer

chart:
	$(HELM) lint $(CHART)
	$(HELM) template rotaseer $(CHART) --namespace rotaseer > /tmp/rotaseer-chart.yaml
	bash scripts/check-chart-rbac.sh /tmp/rotaseer-chart.yaml

image:
	docker build --build-context ui=$(UI) --tag rotaseer:dev .

integration:
	bash scripts/kind-integration.sh

fixture:
	go run ./cmd/demo-fixture -out $(UI)/src/demo/fixture.json
