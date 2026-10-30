# Web app wiring (M0-T08)

Code: `web/src/{api,auth,app,pages}`, routes in `web/src/router.tsx`.

## API client (`api/client.ts`)
- `api.get` / `api.post` call same-origin relative URLs with `credentials: 'same-origin'`. A body is sent as JSON with `Content-Type: application/json` (the API rejects anything else); no body, no content type.
- Every failure rejects with `ApiError {status, code, message, retryAfter?}`: `code` is the API's `error.code`, `http_<status>` for a non-JSON answer (proxy error page) and `network` (status 0) when no answer came. An abort is rethrown as is.
- `errorMessageKey(err, byCode)` (`api/messages.ts`) turns an error into a dictionary key: the screen's own codes first (`invalid_credentials` → `login.invalidCredentials`), then `errors.network`, `errors.rateLimited`, `errors.generic`.
- Queries retry twice on network errors and 5xx only; 4xx answers are final.

## Session (`auth/session.ts`)
- `meQuery` (`['me']`, `staleTime: Infinity`) is the single source for the signed-in account; a 401 resolves to `null` (anonymous), other errors throw.
- `login` clears the whole query cache, then seeds `['me']` with the returned account, so nothing cached under another identity survives. `logout` posts `/app/auth/logout` and forgets the session locally even if the request fails.
- A 401 from **any other** query or mutation (QueryCache/MutationCache `onError`, `router.tsx`) means the session ended: the cache is cleared, `['me']` set to `null`, and the visitor sent to `/login?returnTo=<current href>&expired=true`, where a notice explains it.

## Routes and guards
| Path | Who | Behaviour |
|---|---|---|
| `/` | anyone | redirects to the account's home, or `/login` |
| `/login?returnTo=` | anonymous | a signed-in visitor is redirected to `returnTo` or their home |
| `/admin` | `platform_admin` | admin landing (placeholder until M0-T10) |
| `/home` | `professor`, `student` | placeholder until the workspaces (M0-T13, M1) |
| anything else | anyone | not-found page |

- Guards run in `beforeLoad` (`requireAccount(kinds)`): no session → `/login?returnTo=<href>`; wrong role → that role's own home (`homePath`), never a 403 page.
- `returnTo` must be a same-origin path: it starts with `/`, is not `//…` or `/\…`, has no control characters and is not `/login`. Checked in `validateSearch`, again in the login guard and on the page before navigating. `validateSearch` returns every key (even `undefined`) because TanStack Router merges its result over the raw query.
- If `/app/me` itself fails (API down), the route error page offers a retry (`router.invalidate()`).
- SPA paths must not start with `/app` (proxied to the API).

## Screens
- Login (`AuthLayout`): email + password, inline error (`login-error`), Google button disabled until M0-T15, language/theme switches (`login-prefs-*`) and the web/API revisions (`login-revision-web|api`, used by the deploy e2e check).
- Signed-in pages use `app/SignedInShell` (AppShell sidebar variant). The sidebar footer (account email, logout, switches) is rendered in both the sidebar and the phone drawer, so its ids carry the place: `admin-shell-sidebar-logout`, `admin-shell-drawer-logout`.

## Not done yet
- `accounts.locale` and `accounts.theme` are not applied or saved: the cookie and `localStorage` stay the source until account settings get an update endpoint.

## E2E
`e2e/tests/login.spec.ts` needs `E2E_ADMIN_EMAIL` and `E2E_ADMIN_PASSWORD` (the seeded admin; Actions secrets in CI). Locally, against a production build:
```
make db-up
SEED_ADMIN_EMAIL=e2e-admin@example.com SEED_ADMIN_PASSWORD=e2e-admin-password COOKIE_SECURE=false make backend-dev
cd web && VITE_REVISION=$(git rev-parse --short HEAD) npm run build && npx vite preview --port 4173
cd e2e && PUBLIC_BASE_URL=http://localhost:4173 E2E_ADMIN_EMAIL=e2e-admin@example.com E2E_ADMIN_PASSWORD=e2e-admin-password npx playwright test
```
