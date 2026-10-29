.PHONY: dev backend-dev web-dev test backend-test web-test lint backend-lint web-lint build backend-build web-build docker-build stack-smoke sqlc db-up db-down

# Local dev database (docker-compose.dev.yml; dev-only credentials).
DEV_DB := postgres://kourassa:kourassa@localhost:5432/kourassa?sslmode=disable
REVISION ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/jadliaissam/kourassa/backend/internal/config.BuildRevision=$(REVISION)

web/node_modules: web/package.json web/package-lock.json
	cd web && npm ci
	@touch $@

# API on :8080 (needs `make db-up`) and Vite on :5173 (proxies /app, /healthz, /revision.txt to the
# API). Ctrl-C stops both.
dev: web/node_modules
	@trap 'kill 0' INT TERM; \
	(cd backend && REVISION=$(REVISION) COOKIE_SECURE=false DATABASE_URL='$(DEV_DB)' go run ./cmd/kourassa) & \
	(cd web && npm run dev) & \
	wait

backend-dev:
	cd backend && REVISION=$(REVISION) COOKIE_SECURE=false DATABASE_URL='$(DEV_DB)' go run ./cmd/kourassa

web-dev: web/node_modules
	cd web && npm run dev

test: backend-test web-test

backend-test:
	cd backend && DATABASE_URL='$(DEV_DB)' go test -race ./...

web-test: web/node_modules
	cd web && npm test

lint: backend-lint web-lint

backend-lint:
	cd backend && test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	cd backend && go vet ./...

web-lint: web/node_modules
	cd web && npm run lint && npm run typecheck

build: backend-build web-build

backend-build:
	cd backend && CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/kourassa ./cmd/kourassa

web-build: web/node_modules
	cd web && npm run build && npm run budget

# Production images, tagged kourassa-{api,web}:$(REVISION) (the deploy job
# builds the same Dockerfiles with the full sha).
docker-build:
	docker build --build-arg REVISION=$(REVISION) -t kourassa-api:$(REVISION) backend
	docker build --build-arg REVISION=$(REVISION) -t kourassa-web:$(REVISION) web

# Both images + Postgres 17 on a private network, then scripts/smoke.sh (what
# the ops job in ci.yml runs on every PR). Uses host port 8088.
stack-smoke: docker-build
	scripts/stack-smoke.sh kourassa-api:$(REVISION) kourassa-web:$(REVISION) $(REVISION)

sqlc:
	cd backend && docker run --rm -v "$$PWD:/src" -w /src sqlc/sqlc:1.29.0 generate

db-up:
	docker compose -f docker-compose.dev.yml up -d --wait

db-down:
	docker compose -f docker-compose.dev.yml down
