# The quiz screen with the new kinds and the builder with a draw: Lighthouse (M10-T08b)

Lighthouse 13.6.0 (command line, navigation mode, three runs of each), Chrome for Testing 1248 (Playwright's, `--headless=new`), on the same laptop as `docs/perf/ai.md` (Apple M3), on 2026-11-20 (checkout `8ddd1f1`: all of M10 merged locally; the web code is that of `0034d07`, the commits after it are plans). This task changes no web code. Not production: the local production build of the web (`npm run build`, served by `vite preview`, which proxies `/app` to an API built from the checkout) on a **separate seeded database** (`make seed`'s data in a fresh `kourassa_lh` database, API on port 8096, preview on 4196; the dev server and its database left alone; the database dropped afterwards). Mobile is Lighthouse's default (simulated slow 4G, a mid-range phone); desktop is `--preset=desktop`. Every run is a cold load; the session is the cookie of the signed-in account (`--extra-headers`), as in `docs/perf/quiz.md`.

## What was measured
Through the API on the seeded class "L3 Informatique — Algorithmique" (professor Nadia, student `etudiant26@kourassa.local`):
1. **The quiz screen with each new kind**: `/home/attempts/{id}` of an attempt in progress on a one-question quiz (open now, free navigation): a **matching** question (5 premises, 7 responses, 5 points), an **ordering** question (5 items in Arabic, 5 points) and a **cloze** question (two typed blanks and a list blank, 3 points). Each screenshot was checked: the question is drawn, "Enregistré", the timer, the map.
2. **The builder with a draw**: `/workspace/{org}/classes/{class}/quizzes/{id}` of a draft quiz with two fixed questions and a draw of 3 among 6 ("Tirage de tris"; 5 questions, 5 points an attempt), as the professor.

Scripts stay out of the repo, as before.

## Results

| Run (3 each) | Performance | Accessibility | Best practices | SEO | FCP | LCP | Speed Index | TBT | CLS |
|---|---|---|---|---|---|---|---|---|---|
| Mobile: matching | 85 | 100 | 100 | 63 | 0.9–1.0 s | 4.3–4.4 s | 0.9–1.2 s | 0–37 ms | 0–**0.046** |
| Mobile: ordering | 85 | 100 | 100 | 63 | 0.9 s | 4.3 s | 0.9 s | 0–1 ms | **0.040** |
| Mobile: cloze | 85 | 100 | 100 | 63 | 0.9 s | 4.3–4.4 s | 0.9 s | 0–11 ms | 0 |
| Mobile: builder with a draw | 84 | 100 | 100 | 63 | 0.9 s | 4.5–4.6 s | 0.9 s | 26–69 ms | 0 |
| Desktop: matching | 99 | 100 | 100 | 63 | 0.2 s | 1.0 s | 0.2 s | 0 ms | 0.013–0.017 |
| Desktop: ordering | 99 | 100 | 100 | 63 | 0.2 s | 1.0 s | 0.2 s | 0 ms | 0.016 |
| Desktop: cloze | 99 | 100 | 100 | 63 | 0.2 s | 1.0 s | 0.2–0.3 s | 0 ms | 0.004 |
| Desktop: builder with a draw | 99 | 100 | 100 | 63 | 0.2 s | 0.9–1.0 s | 0.2 s | 0 ms | 0 |

- **Accessibility 100 and best practices 100 on all 24 runs**; nothing to fix in this task. **SEO 63** is expected: the signed-in app is kept out of search engines (as in `docs/perf/quiz.md`).
- **No regression against M3-T21's quiz screen** (mobile performance 81–82, desktop 99, `docs/perf/quiz.md`): the new kinds score 85 on a phone and 99 on a desktop. The data differ (one question, not a ten-question attempt), so this is not a like-for-like comparison.
- **The kinds' answer components load as lazy chunks** (the matching, ordering and cloze renderers, like the word bag's): transferred size about 410 kB per quiz screen under Lighthouse (the main bundle plus the chunk), and 43 kB of the JavaScript is unused on it (45 kB on the builder), in line with the 41 kB of `docs/perf/quiz.md`.
- **One number to watch, not fixed here: layout shift on the matching and ordering screens.** On a phone it is **0.040–0.046** (two of the three matching runs, all three ordering runs; the cloze screen and every builder run are 0), on a desktop 0.013–0.017: all under the 0.1 "good" limit. The element that moves is the navigation row (`attempt-nav`, "Précédente" / "Terminer"): it sits lower once the answer's chunk replaces the space reserved for it while it loads. Reserving the answer's height would remove it; left out because it touches the answer components (a change for a reviewer's eyes, not a measurement fix). The e2e specs `matching-ordering.spec` and `cloze.spec` assert a shift under 0.01 on a 360 px phone while a student answers, and pass; the difference with these cold loads (no cache, simulated slow 4G) was not investigated. Recorded for the owner.
- **LCP** on the simulated phone is 4.3–4.6 s on every screen (the LCP element was not identified in these runs), as for the other app pages under Lighthouse's mobile throttling (`docs/perf/ai.md`: 4.0–4.2 s for the account page).
- **The builder with a draw** has no layout shift and no blocking time worth the name (TBT 26–69 ms on a phone, 0 on a desktop): the draw's block (title, "Tirer [n] parmi [m]", candidates) is part of the page when it first draws.

## What this does not cover
- The real server (2 GB VPS, accepted risk 9), nginx and TLS, a real phone: Lighthouse on production is an owner check (`docs/releases/v1.7.md`).
- The interaction itself (INP while moving an ordering item or choosing a match): not measured here; the e2e specs drive it on a 360 px phone without horizontal scroll.
- Arabic and right-to-left layouts of the new kinds (the ordering items are in Arabic text, but the interface was French): the e2e specs check them on a phone (`dir="rtl"`, no overflow), not Lighthouse.
- A draw with its 6 candidates only; the 200-candidate limit of a draw and a quiz of 100 questions are not measured.
- The attempt screen with several questions: one question per quiz here, so the map and the navigation are those of a one-question attempt.
