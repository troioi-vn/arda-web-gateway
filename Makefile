SHELL := /bin/bash
.PHONY: help play run-backend test test-backend fmt-backend dev-frontend api-generate docker-up docker-down bootstrap

help:
	@echo "make play          Build and run http://127.0.0.1:8787 (MCP at /mcp)"
	@echo "make test          Go race tests, examples, UI tests and production build"
	@echo "make run-backend   Run the Go service"
	@echo "make dev-frontend  Start Vite with hot reload"
	@echo "make api-generate  Regenerate the browser client"
	@echo "make catalog-check Validate phrases and check generated reference"
	@echo "make catalog-docs  Regenerate docs/phrases.md"

frontend/node_modules/.arda-installed: frontend/package-lock.json frontend/package.json
	cd frontend && npm ci --no-audit --no-fund
	touch $@

bootstrap: frontend/node_modules/.arda-installed
	cd backend && go mod download

play: frontend/node_modules/.arda-installed
	cd frontend && npm run build
	cd backend && APP_STATIC_DIR=../frontend/dist go run ./cmd/gateway

run-backend:
	cd backend && go run ./cmd/gateway

test: frontend/node_modules/.arda-installed test-backend
	python3 -B -m unittest discover -s examples
	cd frontend && npm test && npm run build

test-backend:
	cd backend && go test -race ./...

fmt-backend:
	cd backend && gofmt -w cmd internal

dev-frontend: frontend/node_modules/.arda-installed
	cd frontend && npm run dev

api-generate: frontend/node_modules/.arda-installed
	cd frontend && npm run api:generate

docker-up:
	docker compose up --build

docker-down:
	docker compose down --remove-orphans

.PHONY: catalog-check catalog-docs
catalog-check:
	cd backend && go run ./cmd/gateway catalog check internal/catalog/phrases.txt
	cd backend && go test ./internal/catalog ./internal/state -run Catalog

catalog-docs:
	@set -eu; file=$$(mktemp docs/phrases.md.XXXXXX); trap 'rm -f "$$file"' EXIT; \
	(cd backend && go run ./cmd/gateway catalog docs internal/catalog/phrases.txt) > "$$file"; \
	chmod 644 "$$file"; mv "$$file" docs/phrases.md
