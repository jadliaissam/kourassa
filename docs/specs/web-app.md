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

## Dialogs, focus and form errors (M8-T07)
- **Skip link:** every AppShell (so `SignedInShell` and `StudentShell`) starts with "Aller au contenu" / "الانتقال إلى المحتوى" (`nav.skip`, `<shell>-skip`), its first focusable element, hidden until focused; it focuses `<main>` (`tabIndex -1`) by script, so the router never sees a hash.
- **Modal / Drawer:** `dialog:modal` and `dialog::backdrop` contain overscroll (the page behind does not scroll). A busy `Modal` that the browser closes anyway (a second Esc in Chrome without user activation ignores the prevented `cancel`) reopens at once; once idle, a close is reported to the parent; a close arriving after the parent set `open` false is neither reopened nor reported. A backdrop click while busy does nothing. `ConfirmModal` focuses Cancel on open.
- **Field errors** (`Input`, `Textarea`, `Select`) are not live regions: an error is read when its field gets the focus (`aria-invalid` + `aria-describedby`). Client-checked forms (`ui/useFieldErrors`: the password change, the check-in code, the join code, the justification, the attendance correction) show a field's error when it is left edited or on submit, never on each keystroke, clear it as soon as an edit fixes it, keep the submit button enabled (disabled only while sending; the form is `noValidate`, so a native `required` never blocks the app's check), and after a failed submit focus the first invalid field.
- **Menus:** opened from the keyboard (Enter, Space, ArrowDown), the first item takes the focus; with a pointer the focus stays on the button and ArrowDown/ArrowUp enter the list. Menu and notification items show keyboard focus with a 2px `--ring` outline inside the item (≥ 3:1 on the surfaces, `tokens.test.ts`).
- **Toasts:** the viewport is a `region` named "Messages de l’application" / "رسائل التطبيق" (`toast.region`) and the one polite live region; a toast has no role of its own (`data-kind` says info, success or error). Dismissing the toast that holds the focus moves it to the next toast (else the previous), or back to where it was before entering the toasts; a focused toast pushed out by a fourth one hands the focus on the same way.
- **Tabs:** `activation="manual"` (the arrows move the focus, Enter or Space selects) for tabs whose change navigates: the class and course pages. A tab has `aria-controls` only while its panel is mounted.
- **Chat:** Enter does not send while an IME composes (`isComposing`, or `keyCode 229` for Safari's order).

## Control sizing, fonts and images (M8-T08)
- **Sizes grow with text:** text controls take minimum heights (`min-h-*`), never fixed ones: `Button` (`sm` 32px, `md` 40px, `icon` 40px), `Input`, `Select`, `Tabs` and the app's own number fields (quiz points, question choices, grader points, gradebook and lab grade cells). Font sizes are in rem (the small button is `0.8125rem`). `index.html` opts into the OS text size (`<meta name="text-scale" content="scale">`); the root font size is never set.
- **Phones (below the `sm` breakpoint, 40rem):** text fields and selects are 16px (`max-sm:text-base`, so iOS does not zoom on focus) and 48px tall; `md` buttons and tabs are 48px tall. On a touch screen (`pointer: coarse`) every kit button also catches taps within a centered 48 × 48 px box (a `::before`), whatever its drawn size. A later sibling's box would cover an earlier button's edge, so neighbours narrower than 48px keep drawn width + gap ≥ 48px on coarse pointers: the tight icon and small-button groups (reorder/remove rows, outline and grade actions, the editor toolbar, chat actions) take `pointer-coarse:gap-3`, and the theme switch's segments grow to 48px.
- **Fonts:** each web font is followed in `--font-sans` by a metric-matched fallback: "Poppins Fallback" and "Kourassa Arabic Fallback", local Arial (regular and bold) with `size-adjust` and ascent/descent/line-gap overrides measured on the subset files, limited to their family's `unicode-range`. Where Arial is missing the faces are skipped. No `font-size-adjust`: it scales every font of an element to the first one's x-height, so it cancels the Arabic fallback's `size-adjust` (Arabic names in the French UI were drawn 12% smaller than Cairo) and enlarges Cairo by 8% once registered; the overrides alone keep text in place (a blocked-font login lays out to the pixel as with the web fonts).
- **Motion:** no global reduced-motion reset; each animation and transition carries its own `motion-reduce:` pair (`motion.test.ts`), so a reduced-motion user sees the final state at once. The landing page's scroll to the contact form jumps instead of gliding under reduced motion.
- **Text wrap:** rendered Markdown (`PROSE`) uses `text-wrap: pretty`; `PageHeader` and `AuthLayout` titles `text-wrap: balance`. Prose has no maximum width (page layout rule, Round 81).
- **Images:** Markdown images load lazily and decode async; an image keeps its `width`/`height` when the source gives both (`![alt](/app/files/{id}){width=800 height=600}`, the form the editor inserts after an upload when the browser can read the size; whole numbers 1–10000, else neither is kept; read by one look at the text right after each image, so linear in the source; other tags never keep a size), and `h-auto` keeps its ratio when narrower. Question excerpts drop the size with the image. The assignment grader's image preview sits in a reserved 3:2 box (30rem × 20rem at most), contained, not cropped.
- **Passwords (sign-up forms):** the invite acceptance, the password reset, the password change and the student sign-up have one new-password field with a show/hide button (`ui/PasswordInput`, `<id>-toggle`, "Afficher le mot de passe" / "Masquer le mot de passe", `password.show` / `password.hide`; the label says what a press does, so no `aria-pressed`) and no confirmation field. The password is hidden again on submit, so the browser still offers to save it. A field with a `dir` of its own (passwords are `dir="ltr"`) gives it to the wrapper too, so the toggle and the text's end padding sit on the same side in Arabic. The invite page carries a hidden `autocomplete="username"` input with the invited address (`invite-username`), as the password change already did; the student sign-up email is `autocomplete="username"`. The reset page has no username input: the reset link carries only the token, so the page does not know the address.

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
