# The student's points card and the Students tab with flags: Lighthouse (M11-T04b)

Lighthouse 13.6.0 (command line, navigation mode, three runs of each), Chrome for Testing 1248 (Playwright's, `--headless=new`), on the same laptop as `docs/perf/quiz-m10.md` (Apple M3), on 2026-11-20 (checkout `2466b04`: all of M11 merged locally; T04b adds docs and tests only, no web code). Not production: the local production build of the web (`npm run build`, served by `vite preview`, which proxies `/app` to an API built from the checkout) on a **separate seeded database** (`make seed`'s data in a fresh `kourassa_lh` database, API on port 8096, preview on 4196; the dev server and its database left alone; the database dropped afterwards). Mobile is Lighthouse's default (simulated slow 4G, a mid-range phone); desktop is `--preset=desktop`. Every run is a cold load; the session is the cookie of the signed-in account (`--extra-headers`), as in `docs/perf/quiz-m10.md`.

## What was measured
Through the API on the seeded class "L3 Informatique — Algorithmique" (144 members, past sessions with mixed attendance, professor Nadia, student `etudiant26@kourassa.local`). Setup, through the API as the owner and the students: points on with the preset and the leaderboard on; the student and 14 others opted in to the leaderboard (so the board has a top 10 and the student at rank 5 among 15); the default flag rules, which flag **30 members** (mostly "absences", two or more unexcused).
1. **The student's class page** `/home/classes/{id}`: the "Mes points" strip (19 points, lines per kind), the badges shelf (0 / 6) and the leaderboard card below them. Screenshot checked: points and badges drawn.
2. **The Students tab with flags** `/workspace/{org}/classes/{id}?tab=students`, as the professor: the Points column and a flag chip (rule, reason, the records in a details element) on 30 of the 144 rows. Screenshot checked: the rows show their chips.

Scripts stay out of the repo, as before. A bundle-size delta against `v1.7` was not recorded: Lighthouse ran, so the totals below are the measure.

## Results

| Run (3 each) | Performance | Accessibility | Best practices | SEO | FCP | LCP | Speed Index | TBT | CLS | Transferred |
|---|---|---|---|---|---|---|---|---|---|---|
| Mobile: student's points and leaderboard | 82–83 | **96** | 100 | 63 | 0.9 s | 4.8–4.9 s | 0.9 s | 21–74 ms | 0 | 465 kB |
| Desktop: student's points and leaderboard | 98 | **96** | 100 | 63 | 0.2 s | 1.1 s | 0.2 s | 0 ms | 0–0.034 | 465 kB |
| Mobile: Students tab with flags | 81 | **97** | 100 | 63 | 0.9 s | 5.2–5.3 s | 0.9 s | 28–34 ms | 0–0.013 | 499–500 kB |
| Desktop: Students tab with flags | 83–85 | **97** | 100 | 63 | 0.2 s | 1.1–1.2 s | 0.2 s | 0 ms | **0.262–0.285** | 499 kB |

- **Best practices 100 on all 12 runs.** **SEO 63** is expected (the signed-in app is kept out of search engines, as in `docs/perf/quiz.md`).
- **Two findings to look at, not fixed here** (this task changes no web code):
  - **Accessibility 96 on the student's page: colour contrast of the badges shelf.** The `p.text-xs` description under each badge ("Être présent à une première séance.") is `#797e88` on `#f5f6f9`: contrast 3.77, the minimum is 4.5. M11-T02b's shelf (`ul.grid > li`); fixing it is a text colour token. The other failing audit on both pages is `label-content-name-mismatch` on the topbar's bell button (not M11).
  - **Accessibility 97 and a layout shift of 0.26–0.29 on the Students tab, on a desktop** (0 to 0.013 on a phone). The shifted element is the table body's rows (`table.w-full > tbody > tr`); the likely cause (not verified) is that the flag chips and the Points values arrive after the list's first draw and the rows grow (a chip makes a row taller), pushing the rest down. Over the 0.1 "good" limit; it costs the desktop performance score (83–85 against 98 for the other desktop page). Reserving the row height or loading the flags with the list would remove it. The other audits failing on the tab are the colour contrast of the "Importer une liste" button (4.4, `#5b56ed` on `#e9eafa`) and `td-has-header` on the table (some non-empty cells have no header; which cells was not investigated, and the page before M11 was not measured here).
- **Weight:** the class page costs 465 kB and the Students tab 499 kB transferred under Lighthouse (the main bundle and its lazy chunks), with 69 and 84 kB of unused JavaScript. `docs/perf/quiz-m10.md` measured about 410 kB for a quiz screen; the M11 cards add no chunk of their own that was singled out.
- **LCP** on the simulated phone is 4.8–5.3 s (the LCP element was not identified), a little above the 4.3–4.6 s of `docs/perf/quiz-m10.md` for the same throttling; the class page and the Students tab are heavier pages than one quiz question. The performance score is 81–83 on a phone, in line with the 84–85 of the quiz screens and the 81–82 of `docs/perf/quiz.md`.
- **The points and flags reads are not what costs here**: the API answers `GET /risk` on 300 members in a median 63 ms and the 300-member points read in 30–50 ms (`docs/plans/STATUS.md`, M11-T01a and T03a); this class has 144.

## What this does not cover
- The real server (2 GB VPS, accepted risk 9), nginx and TLS, a real phone: Lighthouse on production is an owner check (`docs/releases/v1.8.md`).
- The student's page **in Arabic** and right-to-left (the interface was French): the e2e specs check phone widths, not Lighthouse.
- A class of 300 members with flags on a hundred rows (the filter "À suivre" pages through the whole list), the professor's student page, and the settings cards (engagement, risk) on the Overview.
- The interaction itself (INP when opting in, snoozing).
- The live updates (points after a session closes, a badge arriving): the e2e `m11.spec` drives them.
