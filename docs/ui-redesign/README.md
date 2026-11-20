# UI redesign: comparing the mockups with the app

Dev-only tooling (UX0-T02). Nothing here is part of the web bundle.

## Setup (once per session)
1. `npm ci` in `e2e/` (Playwright and its Chromium; the harness reuses it).
2. `make db-up`, `make seed-ux`, then `make dev` (app on :5173). `make seed-ux-reset` empties the local database first.
   The harness signs in as the seeded professor `nadia@kourassa.local` / `kourassa-local`.

## Render an artboard alone
`node docs/ui-redesign/render.mjs Main --out /tmp/main.png`

Drops the canvas runtime (`support.js` and the `text/x-dc` script), substitutes `{{accent}}`
(`--accent '#0F766E'`), fixes the viewport to the artboard's `$preview` (override with `--width`,
`--height`), `--rtl` flips `dir`, `--full` captures the full page. It warns if Inter did not load and
prints console errors. Fonts come from the artboards' Google Fonts link, so it needs network.

## Compare with the app
`make ux-compare SCREEN=Main ROUTE='/workspace/{org}/classes/{class}' [VARIANT=rtl|dark]`

`ROUTE` is an app path; `{org}` and `{class}` stand for the professor's first organization and first
class (ids are random per seed). Output, under `docs/ui-redesign/shots/<SCREEN>/`:
`<SCREEN>[-variant]-1440.png` and `-390.png` (mockup left, app right), plus `.mockup.png` and
`.app.png` halves. Env: `UX_BASE_URL`, `UX_EMAIL`, `UX_PASSWORD`. `scripts/ux-compare.sh` calls
`compare.mjs` (`--sizes 1440x900,390x844` to change the widths).

Variants: `rtl` sets the Arabic locale in the app and `dir=rtl` on the artboard; `dark` sets the app's
dark theme (the mockups are light only, so the artboard stays light: compare against the light one).

## Limits
- The mockups are fixed: desktop artboards are drawn at 1440 and mobile ones at 390. Comparing a desktop
  artboard at 390 (or the reverse) only shows how the page reflows.
- Data: run `make seed-ux` (below). The artboard's QR code is a canvas-internal blob and shows as a
  broken image.
- The app screenshot is the viewport (1440x900, 390x844), not the full page; the mobile mockup is full height.
- Console errors of the app are printed, not fatal (the pre-login 401 is expected).
- `shots/` is git-ignored; a task that wants its pairs in the repo uses `git add -f`.

## The demo seed (`make seed-ux`, UX0-T03)
Dev only: same localhost-only guard as `make seed`, same owner connection, idempotent (a second run
changes nothing; `make seed-ux-reset` starts over). It adds the base pilot if absent, then the org
**"Université Hassan II — FS"** (slug `uh2-fs`, sorted first for Nadia, so `{org}` resolves to it) with
the professor `nadia@kourassa.local` / `kourassa-local` (N. B.). Students: `ux.etudiant1…48@kourassa.local`
(L3), `ux.gi2.1…38@kourassa.local` (GI2), password `etudiant-local`. The base accounts and the e2e seed are untouched.
Class ids are random: use `ROUTE='/workspace/{org}/classes/<id>'` (the `{class}` placeholder picks the first
class, which is GI2). Dates of GI2 are the artboards' absolute dates (Oct-Nov 2026); L3's sessions are relative to the run date.

**Reproduced (checked by SQL and by `make ux-compare SCREEN=Main`):**
- L3 Informatique — Algorithmique: 48 active students (names and Apogée numbers of the Students artboard, Douae Idrissi without one,
  Amina Benali muted), 3 pending requests, code `MPE8NWM6`, groups Amphi/TD1/TD2/TP1/TP2.
- Main: 8 past sessions with attendance 92 88 90 85 79 89 84 and an eighth that makes the mean 87 % (89 % is not reachable with 48
  students: 90 % shown), 5 late on the last one, 2 students under 70 % (Achraf Naciri, Ayoub Alaoui), the next session planned
  at 08:30 (20 Nov, else the next Thursday), Devoir 3 36/48 handed in and 12 to grade, Quiz 4 41/48 with mean 13,4, the Discussion tab badge 7.
- Participation points of the Students artboard (+5 +2 +1 -1 +3 +4). Course "Algorithmique et structures de données": 4 sections,
  9 chapters, "Principe du tri fusion" text, 24 questions in the bank, release (first section visible, second scheduled 24 Nov).
- Discussion (L3): class channel messages, a deleted message, 1 report, 5 DMs (Salma Bennani, Hamza Mouline, Yasmine Alaoui,
  Omar Berrada, Imane Kettani) with the unread state.
- GI2 (38 active, 3 pending, code `SCAYEUWC`): Devoir 1 (28/38 handed in, 17 graded, mean 14,6, 3 late, 11 to grade, 10 missing,
  1 expired extension) and Devoir 2 (11/38, none graded); quizzes (Examen blanc draft 11 q/18,5 pts; CC2 36 rendus 11,4 not published;
  chapitre 35 rendus 13,2; entraînement 31 rendus 9,6 with 6 to correct; CC1 37 rendus 12,8); labs TP1 (closed, 33/38 done, graded draft,
  mean 12,02), TP2 (live, planned Mon 24 Nov 14:00), TP3 (open, 9 done, 14 in progress), TP de synthèse (draft); categories CC 30 / TP 20 / Examen 50,
  manual columns DS1 (mean 11,72), its rattrapage (10,78), Examen final (empty); last session 31 present.

**Not reproduced:**
- Artboards disagree with each other: Students says 36 enrolled (48 here, as Main), Presence says 40 students and a live session,
  Gradebook says 32 students and other column means (quiz columns follow the Quizzes artboard), Classes and Calendar show other
  classes (GI1-A 35, GI1-B 36, an archived class, a second org name) and Calendar's quizzes/TP titles of other classes. Only L3 and GI2 exist.
- Features not built yet: per-student attendance %, provisional average and status in the roster, unmatched-roster counts ("Non rapprochés"), "Devoirs 12" tab count
  (L3 has 3 assignments), overview KPIs/"À traiter"/join-code uses ("utilisé 51 fois", creation date), supports count, room "Amphi B"
  (no room on sessions), timetable slots and auto-open, pinned/answered messages, reactions, typing and online presence,
  shared files, report reasons, course visibility per class and "utilisé par 2 classes", rubrics, files (PDF submissions, course files: no uploads are seeded),
  hours relative to "now" ("dans 3 h").
