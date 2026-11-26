# Landing page and contact form (M1-T25)

Code: web `web/src/pages/LandingPage.tsx` (route `/`, `router.tsx`); backend `backend/internal/contact`, migration `00032_contact_daily.sql`, mail template `contact` (fr, ar); env `CONTACT_RATE_PER_HOUR` (default 3), `CONTACT_MAX_PER_DAY` (default 100).

## The page
- `/` shows the landing page to a visitor; a signed-in account is sent home (`homePath`), as before.
- French or Arabic (RTL), with the language and theme switches in the header, plus "Se connecter".
- Sections:
  - **Hero:** the wordmark (Kourassa · كراسة), one `h1`, and two calls to action ("Je suis professeur" / "Je suis étudiant") that scroll to their sections.
  - **Professors:** classes and groups, QR attendance, attendance follow-up, and what comes next (materials, quizzes, the gradebook). Calls to action: "Demander un accès" opens the contact form with "Professeur" chosen (professors are invited by the admin, so there is no sign-up), and "Se connecter".
  - **Students:** join with the professor's link, code or QR; check in from the phone; their attendance and justifications. Their data (export, deletion) has a tile only while `STUDENT_DATA_ACTIONS` is on (off since 2026-11-26, see `data-rights.md`). Calls to action: "Rejoindre une classe" (`/join`) and "Se connecter".
  - **Contact:** name, email, "Vous êtes" (professeur, étudiant, autre), message; then a thank-you note in place of the form.
- The page is static: no request but the contact form's, so the first paint does not wait for the API beyond `/app/me`.
- It ships in the main bundle (no lazy chunk); the app shell stays within the bundle budget.

## Contact
- `POST /public/contact {name, email, role, message, website}` (Public): `202` once an email is queued to each active platform admin, in their language. It holds the name, the address (to reply to), the role and the message.
  - Nothing is stored: the email is the record.
  - Errors: `400 invalid_name` (1–200 characters), `invalid_email`, `invalid_role`, `invalid_message` (1–2000; newlines allowed). Control and bidi-format characters are refused. `429` past `CONTACT_RATE_PER_HOUR` per client IP and hour (refused messages count).
- **Daily cap** (owner, Round 102): at most `CONTACT_MAX_PER_DAY` emails a day (one per admin per message; the day is Africa/Casablanca's), all visitors together. The cap is counted in `contact_daily (day, emails)` with one atomic upsert in the message's transaction, so concurrent messages never pass it and a restart does not reset it. Past it: `429 contact_daily_limit`, and the page says to try again tomorrow; a warning is logged. The honeypot and refused messages do not count. `contact_daily` is a platform table (no org, no RLS).
- **Honeypot:** `website` is a field that people never see (visually hidden, `aria-hidden`, out of the tab order). A filled one is a robot: `202` like a real message, nothing sent, logged.
- Tests: `internal/contact/contact_test.go` (`TestContact`: refusals, the email's recipient and content, the honeypot, the rate; `TestContactDailyCap`: the cap across a restart, the honeypot not counted); `internal/server` route registry; `web/src/pages/LandingPage.test.tsx` (the sections and calls to action, a signed-in account goes home, the form with a refusal then the thank-you).

## Open
- "Live at the domain root" waits for the domain (G4); until then the page is the root of the CapRover URL.
- The contact emails go through the current SMTP sender until the domain sender (G7).
