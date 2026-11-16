# The bell and the calendar: Lighthouse (M7-T08b)

Lighthouse 13.6.0 (user flows, through its own puppeteer-core 25.16), Chrome for Testing 156 (Playwright's, `--headless=new`), on the same laptop as `docs/perf/speed-grader.md` (Apple M3), on 2026-11-16 (branch `m7-t08b-release` at `46a180e`: all of M7 merged locally; this task changes no web code). Not production: the local production build of the web (`npm run build`, served by `vite preview`, which proxies `/app` to the dev API) on the dev database. Mobile is Lighthouse's default (simulated slow 4G, a mid-range phone); desktop is its desktop config. Three runs of each; every navigation is a cold load (the browser cache cleared before it, the session cookie kept: `disableStorageReset`).

## What was measured
The bell is not a page: it sits in the header of every page. Each run is one Lighthouse flow per person and form factor:
1. **navigation** of the page that holds the bell (the student's "Mes classes" `/home`; the professor's classes `/workspace/{org}`), with the unread count loaded;
2. **timespan** "open the bell": the click, the panel's first page read and drawn (`interaction-to-next-paint`, blocking time, layout shift);
3. **snapshot** "bell open": the accessibility and best-practice audits of the page with the panel open (a snapshot has no performance score: Lighthouse shows audits passed over applicable);
4. **navigation** of the calendar (`/home/calendar`, `/workspace/{org}/calendar`, this month).

People and data:
- **Student** `etudiant1@kourassa.local` (French), 2 classes: 5 notifications (1 unread). Calendar: this month's quizzes, a lab and an assignment of "L3 Informatique — Algorithmique", and its planned sessions.
- **Professor** Nadia (`nadia@kourassa.local`), in the org "UH2 — FS Ben M'Sik": 40 unread notifications (the panel shows 20 and "Voir plus"). Calendar: 6 quizzes, a lab, an assignment and 3 planned sessions this month.
- To have planned sessions, two weekly slots (Monday 08:30 room B12, Wednesday 14:00 Amphi A, the whole class, from 2026-11-16) were added to "L3 Informatique — Algorithmique" in the dev database through the timetable route; they stay.

## Results

| Run (3 each) | Performance | Accessibility | Best practices | SEO | FCP | LCP | Speed Index | TBT | CLS | INP |
|---|---|---|---|---|---|---|---|---|---|---|
| Student, mobile: home (the bell) | 92 | 100 | 100 | 63 | 0.9 s | 3.4 s | 0.9 s | 0 ms | 0 | |
| Student, mobile: open the bell (timespan) | 100 | | 100 | | | | | 0 ms | 0 | 32–36 ms |
| Student, mobile: bell open (snapshot) | 1/1 | 100 (25/26) | 4/4 | 5/5 | | | | | | |
| Student, mobile: calendar | 90–91 | 100 | 100 | 63 | 0.9–1.5 s | 3.5 s | 0.9–1.5 s | 0 ms | 0 | |
| Student, desktop: home (the bell) | 100 | 100 | 100 | 63 | 0.2 s | 0.8 s | 0.2 s | 0 ms | 0 | |
| Student, desktop: open the bell (timespan) | 100 | | 100 | | | | | 0 ms | 0 | 27–44 ms |
| Student, desktop: bell open (snapshot) | 1/1 | 100 (25/26) | 4/4 | 5/5 | | | | | | |
| Student, desktop: calendar | 99–100 | 100 | 100 | 63 | 0.2 s | 0.8 s | 0.2 s | 0 ms | 0 | |
| Professor, mobile: classes (the bell) | 84 | 100 | 100 | 63 | 0.9 s | 4.5 s | 0.9 s | 11–14 ms | 0 | |
| Professor, mobile: open the bell (timespan) | 99 | | 100 | | | | | 105–106 ms | 0 | 35–37 ms |
| Professor, mobile: bell open (snapshot) | 1/1 | 100 (28/29) | 4/4 | 5/5 | | | | | | |
| Professor, mobile: calendar | 90 | 100 | 100 | 63 | 1.5 s | 3.5 s | 1.5 s | 0 ms | 0 | |
| Professor, desktop: classes (the bell) | 98–99 | 100 | 100 | 63 | 0.2 s | 1.0 s | 0.2 s | 0 ms | 0 | |
| Professor, desktop: open the bell (timespan) | 100 | | 100 | | | | | 0 ms | 0 | 29–32 ms |
| Professor, desktop: bell open (snapshot) | 1/1 | 100 (28/29) | 4/4 | 5/5 | | | | | | |
| Professor, desktop: calendar | 99 | 100 | 100 | 63 | 0.2 s | 0.8 s | 0.2 s | 0 ms | 0 | |

- **No fix needed in this task:** accessibility 100 on every navigation and snapshot (the panel open included: its dialog, list, items and "Tout marquer comme lu" pass the labels, names, contrast and ARIA audits); no layout shift on any load, nor when the panel opens; opening the bell answers in 27–44 ms (INP), well under the 200 ms "good" bound.
- **The one accessibility audit not passed** (not scored, so the category stays 100) is `label-content-name-mismatch` on the shell's account button (the initials "NB" shown, the label "Compte de Nadia Benali"), in every page's top bar. Pre-existing and not M7's (already noted in `docs/perf/speed-grader.md`); not changed here.
- **The professor's 105 ms of blocking time** on a simulated phone while opening the bell: drawing the first 20 of 40 items (each sentence built from its kind in the selected language, its date formatted in the org's zone) under Lighthouse's 4× CPU slowdown. INP stays 35–37 ms; on desktop it is 0 ms. Not worth a change.
- **LCP** on the simulated phone is a text drawn once the page's code has arrived: the calendar's header description ("Vos quiz, devoirs, TP et séances…"), the student's first class title, the professor's org line on the classes page (4.5 s, the classes page, not M7's). About 3.5 s for the calendar, as on the reader, the quiz and the speed grader (`docs/perf/reader.md`, `quiz.md`, `speed-grader.md`). Desktop: 0.8 s.
- **Best practices 100** on every run (the favicon added in PR #108 removed the console `404` of earlier reports). **SEO 63** is expected on navigations: the signed-in app is kept out of search engines (`is-crawlable`). Lighthouse 13's new "agentic browsing" category (`llms-txt`, `ard-schema`) is not a target and is left aside.
- **How it was signed in:** a login through the preview (`POST /app/auth/login`, then `POST /app/me/active-org` for the professor), the session cookie set in a fresh headless Chrome through puppeteer, the flow run with `disableStorageReset`. The script stays out of the repo, as before.

## What this does not cover
- The real server (2 GB VPS, accepted risk 9), nginx and TLS, a real phone; Lighthouse on production is an owner check (`docs/releases/v1.4.md`).
- A month crowded with items (the calendar draws at most 1,000 per kind; this month had about a dozen), and the bell's "Voir plus" pages after the first.
- The Arabic interface (the same components, not measured here).
