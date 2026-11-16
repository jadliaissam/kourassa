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
| `/home` | `student` | the student's Classes tab (M1-T06); professors have `/workspace` |
| `/home/grades`, `/home/classes/$classId` | `student` | the Grades tab and the student's class page (M1-T06) |
| anything else | anyone | not-found page |

- Guards run in `beforeLoad` (`requireAccount(kinds)`): no session → `/login?returnTo=<href>`; wrong role → that role's own home (`homePath`), never a 403 page.
- `returnTo` must be a same-origin path: it starts with `/`, is not `//…` or `/\…`, has no control characters and is not `/login`. Checked in `validateSearch`, again in the login guard and on the page before navigating. `validateSearch` returns every key (even `undefined`) because TanStack Router merges its result over the raw query.
- If `/app/me` itself fails (API down), the route error page offers a retry (`router.invalidate()`).
- SPA paths must not start with `/app` (proxied to the API).

## Screens
- Login (`AuthLayout`): email + password, inline error (`login-error`), Google button disabled until M0-T15, language/theme switches (`login-prefs-*`) and the web/API revisions (`login-revision-web|api`, used by the deploy e2e check).
- Signed-in pages use `app/SignedInShell` (AppShell sidebar variant). The sidebar footer (account email, logout, switches) is rendered in both the sidebar and the phone drawer, so its ids carry the place: `admin-shell-sidebar-logout`, `admin-shell-drawer-logout`.

## Student app shell (M1-T06)
- `app/StudentShell`: `SignedInShell` with `phoneTabbar`. On phones a bottom tab bar Classes · Grades · Calendrier (M7-T05a) · Me replaces the menu button and the drawer (AppShell `-tabbar`, `-tabbar-item-<id>`); on laptops (`lg`) the same items are in the sidebar. The bar is a flow-column grid, so RTL mirrors it. `--bottom-bar-height` (toasts) is set only while the bar shows (`matchMedia`). The header keeps the language, theme and account menu.
- Tabs: Classes `/home`, Grades `/home/grades`, Me `/account` (the account page renders the student shell for students until M1-T07 adds the profile there).
- Classes (`pages/HomePage.tsx`, eager): class cards (title, status, professor, the student's group chips with the kind as title) that open the class page; "+ Rejoindre une classe" in the header, or the empty state's action.
- Class page (`pages/StudentAppPages.tsx`, lazy, with Grades): back link, header (title, professor, status), groups, then the sections Présence, Supports and Notes (M1-T13, M2; the grades since M3-T17). A pending request shows only the header and a note. Not theirs (`404`): "Classe introuvable"; a removal while on the page turns it into that live (`membership.changed` refetches the `['me', 'classes']` prefix).
- Grades: the published grades of each enrolled class (M3-T17, `docs/specs/gradebook.md`, Student grades); an empty state without a class.
- Data: `GET /app/me/classes` and `GET /app/me/classes/{id}` (`docs/specs/class-members.md`).
- **Language and theme follow the account (M1-T07b):** `PreferencesSync` (in the root layout; it reads the account from the cache only, so a public page asks nothing). When an account signs in to the page: its saved values apply, or, if it never saved any (`prefs_saved` false: every account before M1-T07b, a new one), this device's are saved. Afterwards a change on this device saves the changed field only, and a newer value from the server (another device or tab, on a refetch of the account) applies here instead of being overwritten. It compares with the values last in sync, so StrictMode's double effect saves nothing stale. Signed out, the cookie and `localStorage` stay the source; an impersonation neither applies nor saves.
- **Password change (M1-T07b)** on `/account` for every account (hidden during an impersonation): current, new (10+), confirm, and a hidden username field for password managers; a success says how many other devices were signed out (or just "changed") and refreshes the devices list; an error clears on the next edit.
- The class page's Présence section is the student's check-in (M1-T13, `docs/specs/attendance.md`); the QR deep link `/c/<session>#t=` is a public page.
- Tests: `layouts.test.tsx` (phone tab bar), `StudentAppPages.test.tsx`; e2e `students.spec.ts` walks the class page, Grades and Me, and with `E2E_SHOTS=<dir>` saves phone and laptop screenshots in fr and ar.

## Not done yet
- A student's class card and page do not update live when the professor moves them to another group (no event on moves); they refresh on the next load.

## E2E
Locally, `make e2e-local` (`scripts/e2e-local.sh`; `ARGS="tests/students.spec.ts"` for one file) runs the whole suite, mail-catcher journeys included, against a fresh `kourassa_e2e` database, the API with `MAILER=dir` on port 8090 and the production web build on 4190, leaving any running dev server alone. `e2e/tests/login.spec.ts` needs `E2E_ADMIN_EMAIL` and `E2E_ADMIN_PASSWORD` (the seeded admin; Actions secrets in CI). By hand, against a production build:
```
make db-up
SEED_ADMIN_EMAIL=e2e-admin@example.com SEED_ADMIN_PASSWORD=e2e-admin-password COOKIE_SECURE=false make backend-dev
cd web && VITE_REVISION=$(git rev-parse --short HEAD) npm run build && npx vite preview --port 4173
cd e2e && PUBLIC_BASE_URL=http://localhost:4173 E2E_ADMIN_EMAIL=e2e-admin@example.com E2E_ADMIN_PASSWORD=e2e-admin-password npx playwright test
```
