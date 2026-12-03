.PHONY: web build test test-ui lint run
web:
	cd web && npm ci && npm run build
build: web
	go build -trimpath -o bin/clusterdesk ./cmd/clusterdesk
test: web
	go test -race ./...
	cd integrations/mcp && go test -race ./...
	cd web && npm test
test-ui:
	cd web && npm test
lint:
	go vet ./...
run: build
	./bin/clusterdesk -mode=local
