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
.PHONY: verify-release-tools verify-chart
verify-release: verify-release-tools verify-chart
verify-release-tools: contracts module-conformance
	$(FRAMEWORK_PYTHON) -B scripts/test_verify_release.py
verify-chart:
	bash scripts/test-chart.sh
	helm lint deploy/chart --strict
	helm template cluster-desk deploy/chart --set tls.secretName=web-tls --set allowWrites=true >/dev/null
	helm template cluster-desk deploy/chart --set modulesConfigMap=modules --set moduleTrustConfigMap=trust >/dev/null

.PHONY: test-e2e
test-e2e:
	python3 -B scripts/e2e/rbac.py --kubeconfig "$(E2E_KUBECONFIG)" --app-namespace "$(or $(E2E_NAMESPACE),desk-qualification)"
	python3 -B scripts/e2e/media.py --kubeconfig "$(E2E_KUBECONFIG)" --app-namespace "$(or $(E2E_NAMESPACE),desk-qualification)" $(E2E_ARGS)

# macOS may select an older system Python before a newer Homebrew interpreter.
FRAMEWORK_PYTHON ?= $(shell for py in python3 python3.14 python3.13 python3.12 python3.11; do \
	$$py -c 'import tomllib' >/dev/null 2>&1 && { echo $$py; break; }; done)

.PHONY: framework verify-development install-oasdiff
install-oasdiff:
	bash scripts/development/install-oasdiff.sh

framework:
	@test -n "$(FRAMEWORK_PYTHON)" || { echo "Set FRAMEWORK_PYTHON to Python 3.11 or newer" >&2; exit 1; }
	$(FRAMEWORK_PYTHON) -B -m unittest discover -s scripts/development
	$(FRAMEWORK_PYTHON) -B -m unittest discover -s scripts/performance
	$(FRAMEWORK_PYTHON) -B -m unittest discover -s scripts/quality
	$(FRAMEWORK_PYTHON) -B scripts/development/check.py

# CI runs the same portable targets. The native Docker jobs provide the race
# and UI unit tests in 'test' on both architectures. Keep live tests separate.
.PHONY: verify-vet suite-manifest verify-offline verify-browser verify-updater verify-python
suite-manifest:
	@$(FRAMEWORK_PYTHON) -B scripts/development/suites.py

verify-development: verify-offline verify-chart test verify-browser
	$(MAKE) verify-vet

verify-offline: export PATH := $(CURDIR)/bin/tools:$(PATH)
verify-offline: suite-manifest framework verify-release-tools verify-python verify-updater

verify-python:
	@command -v oasdiff >/dev/null || { echo "Run make install-oasdiff first" >&2; exit 1; }
	$(FRAMEWORK_PYTHON) -B -m unittest discover -s scripts/e2e -p 'test_*.py'
	$(FRAMEWORK_PYTHON) -B -m unittest discover -s integrations/viewer
	$(FRAMEWORK_PYTHON) -B -m unittest discover -s scripts/marketplace
	$(FRAMEWORK_PYTHON) -B -m unittest discover -s scripts/endurance
	$(FRAMEWORK_PYTHON) -B -m unittest discover -s internal/catalog/standalone
	$(FRAMEWORK_PYTHON) -B scripts/test_compatibility.py

verify-updater:
	bash scripts/test-console-updates.sh
	cd integrations/updater && go test ./... && go vet ./...

verify-vet:
	$(MAKE) lint
	cd integrations/mcp && go vet ./...

verify-browser: web
	cd web && node --test tests/fixtures/offline.test.mjs
	cd web && node --test tests/browser.test.mjs
	cd web && node --test tests/certificate-platform.test.mjs
	$(MAKE) developer-check
	cd web && node --test tests/developer.test.mjs

.PHONY: developer-check developer-kit
developer-check:
	python3 -B sdk/typescript/generate.py --check
	web/node_modules/.bin/tsc -p sdk/typescript
	node --experimental-strip-types --test sdk/typescript/viewer.test.mjs
	cd web && npm run build:developer
	go test ./cmd/deskapp ./sdk/viewer

developer-kit: developer-check
	bash scripts/package-developer.sh

.PHONY: performance-local
performance-local:
	GOMAXPROCS=2 go test -p 1 -run '^$$' -bench 'Benchmark(InventoryReaders|ApplicationJournal|NetworkInventory|PKIInventory|ApplicationEvidenceHeavy)$$' -benchtime=30x -count=3 -benchmem ./internal/app
	cd web && npm run build:ui && node --test --test-name-pattern='performance budget' tests/browser.test.mjs

.PHONY: verify-console-updates
verify-console-updates: contracts verify-updater
	go test -race ./cmd/console-feed ./internal/selfupdate ./internal/gitvm
