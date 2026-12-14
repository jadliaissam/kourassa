.PHONY: seed-ux seed-ux-reset ux-compare e2e-local loadtest-checkin loadtest-quiz loadtest-lab loadtest-chat seed seed-reset dev backend-dev web-dev test backend-test web-test lint backend-lint web-lint build backend-build web-build docker-build stack-smoke nginx-check sqlc db-up db-down

# Local dev database (docker-compose.dev.yml; dev-only credentials).
DEV_DB := postgres://kourassa:kourassa@localhost:5432/kourassa?sslmode=disable
# Local MinIO (docker-compose.dev.yml; dev-only credentials) as the files bucket.
DEV_S3 := S3_ENDPOINT=http://localhost:9000 S3_BUCKET=kourassa-files S3_ACCESS_KEY_ID=kourassa-dev S3_SECRET_ACCESS_KEY=kourassa-dev-secret
# A dev-only AI keyring (M9: seals AI keys saved locally); never a real one. The fake AI provider
# (cmd/aifake, started by `make dev` on :8099) is reached over plain http on loopback: an OpenAI key
# with base URL http://127.0.0.1:8099/v1 ("reject" in the key: refused). Anthropic and Gemini keys
# always reach the fake locally (AI_ANTHROPIC_BASE_URL, AI_GEMINI_BASE_URL), never the real APIs.
DEV_AI := AI_KEYRING=1:a291cmFzc2EtZGV2LWFpLWtleXJpbmctMzJieXRlcyE= AI_ALLOW_INSECURE_LOCAL=true \
	AI_ANTHROPIC_BASE_URL=http://127.0.0.1:8099 AI_GEMINI_BASE_URL=http://127.0.0.1:8099
# The fake Google provider (cmd/fakegoogle, started by `make dev` on :8098): Google sign-in
# locally, never the real Google.
DEV_GOOGLE := GOOGLE_CLIENT_ID=dev-google GOOGLE_CLIENT_SECRET=dev-google GOOGLE_ISSUER_URL=http://127.0.0.1:8098
REVISION ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/jadliaissam/kourassa/backend/internal/config.BuildRevision=$(REVISION)

web/node_modules: web/package.json web/package-lock.json
	cd web && npm ci
	@touch $@

# API on :8080 (needs `make db-up`) and Vite on :5173 (proxies /app, /healthz, /revision.txt to the
# API). Ctrl-C stops both.
dev: web/node_modules
	@trap 'kill 0' INT TERM; \
	(cd backend && REVISION=$(REVISION) LISTEN_HOST=127.0.0.1 COOKIE_SECURE=false DATABASE_URL='$(DEV_DB)' $(DEV_S3) $(DEV_AI) $(DEV_GOOGLE) go run ./cmd/kourassa) & \
	(cd backend && go run ./cmd/aifake) & \
	(cd backend && go run ./cmd/fakegoogle) & \
	(cd web && npm run dev) & \
	wait

# Local data (needs `make db-up`): a realistic pilot to work against; the
# logins are printed. seed-reset empties the local database first.
seed:
	cd backend && go run ./cmd/seed -db '$(DEV_DB)'

seed-reset:
	cd backend && go run ./cmd/seed -db '$(DEV_DB)' -reset

# The base pilot plus the demo organisation drawn in the UX mockups (UX0-T03;
# docs/ui-redesign/README.md). Same local-only guard as seed; idempotent.
seed-ux:
	cd backend && go run ./cmd/seed -db '$(DEV_DB)' -ux

seed-ux-reset:
	cd backend && go run ./cmd/seed -db '$(DEV_DB)' -ux -reset

# Mockup beside the running dev app (UX0-T02; see docs/ui-redesign/README.md):
# make ux-compare SCREEN=Main ROUTE=/classes/<id> [VARIANT=rtl|dark]
ux-compare:
	@test -n '$(SCREEN)' -a -n '$(ROUTE)' || { echo 'usage: make ux-compare SCREEN=<Artboard> ROUTE=<path> [VARIANT=rtl|dark]'; exit 2; }
	scripts/ux-compare.sh '$(SCREEN)' '$(ROUTE)' $(VARIANT)

backend-dev:
	cd backend && REVISION=$(REVISION) LISTEN_HOST=127.0.0.1 COOKIE_SECURE=false DATABASE_URL='$(DEV_DB)' $(DEV_S3) $(DEV_AI) $(DEV_GOOGLE) go run ./cmd/kourassa

web-dev: web/node_modules
	cd web && npm run dev

test: backend-test web-test

backend-test:
	cd backend && DATABASE_URL='$(DEV_DB)' S3_TEST_ENDPOINT=http://localhost:9000 go test -race ./...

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
	docker build --build-arg REVISION=$(REVISION) --build-arg VERSION=$(shell sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' web/package.json | head -1) -t kourassa-api:$(REVISION) backend
	docker build --build-arg REVISION=$(REVISION) -t kourassa-web:$(REVISION) web

# Both images + Postgres 17 on a private network, then scripts/smoke.sh (what
# the ops job in ci.yml runs on every PR). Uses host port 8088.
stack-smoke: docker-build
	scripts/stack-smoke.sh kourassa-api:$(REVISION) kourassa-web:$(REVISION) $(REVISION)

# nginx -t on the rendered template plus a burst check of the edge limits.
nginx-check:
	scripts/nginx-check.sh

# The whole Playwright suite against an isolated local stack (ROADMAP 2.9).
e2e-local:
	ARGS='$(ARGS)' scripts/e2e-local.sh

# The check-in load test (M1-T15) on a staging-sized local stack.
loadtest-checkin:
	ARGS='$(ARGS)' OUT='$(OUT)' scripts/loadtest/checkin.sh

# The quiz load test (M3-T20): 300 students autosave for 20 min to a shared deadline.
loadtest-quiz:
	ARGS='$(ARGS)' OUT='$(OUT)' scripts/loadtest/quiz.sh

# The lab load test (M4-T09c): docs/perf/lab.md.
loadtest-lab:
	ARGS='$(ARGS)' OUT='$(OUT)' scripts/loadtest/lab.sh

# The chat fan-out load test (M8-T06b): docs/perf/chat-fanout.md.
loadtest-chat:
	ARGS='$(ARGS)' OUT='$(OUT)' scripts/loadtest/chat.sh

sqlc:
	cd backend && docker run --rm -v "$$PWD:/src" -w /src sqlc/sqlc:1.29.0 generate

# Postgres and MinIO, plus the dev files bucket.
db-up:
	docker compose -f docker-compose.dev.yml up -d --wait
	docker compose -f docker-compose.dev.yml exec -T minio sh -c \
	  'mc alias set local http://localhost:9000 kourassa-dev kourassa-dev-secret >/dev/null && mc mb --ignore-existing local/kourassa-files'

db-down:
	docker compose -f docker-compose.dev.yml down
