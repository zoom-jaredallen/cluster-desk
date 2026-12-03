.PHONY: web build test test-ui lint run
web:
	cd web && npm ci && npm run build
build: web
	go build -trimpath -o bin/clusterdesk ./cmd/clusterdesk
test: web contracts
	go test -race ./...
	cd integrations/mcp && go test -race ./...
	cd web && npm test
test-ui:
	cd web && npm test
lint:
	go vet ./...
run: build
	./bin/clusterdesk -mode=local

.PHONY: contracts module-conformance bench-pi verify-release
contracts:
	python3 api/generate.py --check
module-conformance:
	go test ./internal/modules
	go run ./cmd/modulecheck -dir examples/modules -public-key examples/module-trust/example.pem
bench-pi:
	python3 scripts/bench-pod.py "$(NAMESPACE)" "$(POD)" $(BENCH_ARGS)
verify-release: contracts module-conformance
	python3 -B scripts/test_verify_release.py
	bash scripts/test-chart.sh
	helm lint deploy/chart --strict
	helm template cluster-desk deploy/chart --set modulesConfigMap=modules --set moduleTrustConfigMap=trust >/dev/null

.PHONY: test-e2e
test-e2e:
	python3 -B scripts/e2e/rbac.py --kubeconfig "$(E2E_KUBECONFIG)" --app-namespace "$(or $(E2E_NAMESPACE),desk-qualification)"
	python3 -B scripts/e2e/media.py --kubeconfig "$(E2E_KUBECONFIG)" --app-namespace "$(or $(E2E_NAMESPACE),desk-qualification)" $(E2E_ARGS)
