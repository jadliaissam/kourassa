# Kourassa

Multi-tenant academic platform: organizations, classes, QR attendance, course
materials, quizzes and a gradebook, in French and Arabic.

## Layout

| Path | What |
|---|---|
| `backend/` | Go API (`cmd/kourassa`, one package per domain under `internal/`). Config is env only; every variable is in `backend/.env.example`. |
| `web/` | React 19 SPA (Vite, TypeScript strict, TanStack Router + Query, Tailwind v4). Custom lint rules live in `web/eslint-rules/`. |
| `docs/plans/` | Roadmap and task plans (`docs/plans/ROADMAP.md`). |
| `docker-compose.dev.yml` | Local Postgres 17 and MinIO (S3 stand-in). Dev-only credentials. |
| `.github/workflows/` | CI: `ci.yml` runs `backend.yml` / `web.yml` for changed paths; `ci-ok` is the required check. |

## Develop

Needs Go (version in `backend/go.mod`), Node 22+ (`.nvmrc`) and Docker.

```sh
make db-up   # Postgres + MinIO (not needed by the app yet)
make dev     # API on :8080, web on http://localhost:5173 (proxies /app, /healthz, /revision.txt)
make lint test build
make db-down
```

Every rendered element needs a kebab-case `data-testid`; `npm run lint` in
`web/` enforces it.
