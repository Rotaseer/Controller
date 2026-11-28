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
	$(HELM) template rotaseer $(CHART) --namespace rotaseer --set server.actions.enabled=true --set server.actions.oidc.issuer=https://dex.example.com --set server.actions.oidc.clientID=rotaseer --set server.actions.oidc.redirectURL=https://rotaseer.example.com/auth/callback --set server.actions.existingSecret=rotaseer-dashboard --set 'server.actions.impersonate.groups={platform}' --set 'server.actions.impersonate.users={ana@example.com}' > /tmp/rotaseer-chart-actions.yaml
	bash scripts/check-chart-rbac.sh /tmp/rotaseer-chart-actions.yaml

image:
	docker build --build-context ui=$(UI) --tag rotaseer:dev .

integration:
	bash scripts/kind-integration.sh

fixture:
	go run ./cmd/demo-fixture -out $(UI)/src/demo/fixture.json
