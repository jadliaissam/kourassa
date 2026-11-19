# AI settings and the speed grader with a suggestion: Lighthouse (M9-T08b)

Lighthouse 13.6.0 (user flows, through its own puppeteer-core), Chrome for Testing (Playwright's, `--headless=new`), on the same laptop as `docs/perf/chat.md` (Apple M3), on 2026-11-19 (branch `feature/m9-t08b-release` on `c66758e`: all of M9 merged locally; this task changes no web code). Not production: the local production build of the web (`npm run build`, served by `vite preview`, which proxies `/app` to an API built from the checkout) on a **separate seeded database** (`make seed`'s data in a fresh `kourassa_lh` database, API on port 8096, the fake AI provider `cmd/aifake` on 8198, the dev server and its database left alone; dropped afterwards). Mobile is Lighthouse's default (simulated slow 4G, a mid-range phone); desktop is its desktop config. Three runs of each; every navigation is a cold load (the session cookie kept: `disableStorageReset`).

## What was measured
Per form factor, one Lighthouse flow as the professor:
1. **navigation** of `/account`, whose "Assistant IA" cards are the AI settings (keys and usage), with two keys saved and requests counted;
2. **snapshot** "account": the accessibility and best-practice audits of that page;
3. **navigation** of the assignment's speed grader (`/workspace/{org}/classes/{class}/assignments/{id}/grade`), the first student's text submission (8 paragraphs) with a settled suggestion shown in the "Assistant IA" panel (2 criteria and a comment);
4. **snapshot** "grader with a suggestion";
5. **timespan** "Appliquer": the click that fills the form from the suggestion (`interaction-to-next-paint`, blocking time, layout shift).

Data (`make seed`, then a script through the API): Nadia (`nadia@kourassa.local`, UH2) with an OpenAI key (on the fake, prices set) and an Anthropic key; in "L3 Informatique — Algorithmique" a rubric ("Rapport LH": two criteria of three levels), an assignment of 20 points with it, a text submission by `etudiant26@kourassa.local` (the first student of the list) and one suggestion made through the API.

## Results

| Run (3 each) | Performance | Accessibility | Best practices | FCP | LCP | Speed Index | TBT | CLS | INP |
|---|---|---|---|---|---|---|---|---|---|
| Mobile: account (AI cards) | 86–87 | 100 | 100 | 0.9–1.0 s | 4.0–4.2 s | 0.9–1.0 s | 10–80 ms | 0 | |
| Mobile: account, snapshot | | 100 | 100 | | | | | | |
| Mobile: speed grader with a suggestion | 95 | 100 | 100 | 0.9 s | 2.9 s | 0.9 s | 0–10 ms | 0 | |
| Mobile: grader, snapshot | | 100 | 100 | | | | | | |
| Mobile: "Appliquer" (timespan) | 100 | | 100 | | | | 0 ms | 0 | 40–70 ms |
| Desktop: account (AI cards) | 99 | 100 | 100 | 0.2–0.4 s | 0.9 s | 0.2–0.4 s | 0 ms | 0–0.007 | |
| Desktop: account, snapshot | | 100 | 100 | | | | | | |
| Desktop: speed grader with a suggestion | 97 | 100 | 100 | 0.2–0.3 s | 0.8 s | 0.2–0.3 s | 0 ms | **0.097** | |
| Desktop: grader, snapshot | | 100 | 100 | | | | | | |
| Desktop: "Appliquer" (timespan) | 100 | | 100 | | | | 0 ms | 0 | 30–50 ms |

- **Accessibility 100 and best practices 100 on every run and snapshot**; nothing to fix in this task. The audits not passed are not scored: `label-content-name-mismatch` on the shell's account button (as in `docs/perf/chat.md`, pre-existing) and, in snapshots, Lighthouse 13's `llms-txt` and `ard-schema` (not a target). SEO is 100 on the account page and 63 on the grader navigation (`is-crawlable`: the signed-in app is kept out of search engines, expected).
- **Applying a suggestion answers at once:** INP 30–70 ms, no blocking time, no layout shift.
- **No regression against M5:** the grader's phone score is 95 (88 in `docs/perf/speed-grader.md`); different data, so not a comparison.
- **One number to watch, not fixed here:** the desktop grader's layout shift is **0.097** on all three runs (mobile 0), just under the 0.1 "good" limit. The shifts (three, 0.04 + 0.034 + 0.023) are the grade panel moving down while the "Assistant IA" panel above it appears, first once the professor's keys are read, then once the suggestions list arrives (`AiSuggestPanel` renders nothing until `keys.isSuccess`). Reserving the panel's height while it loads would remove it; left out because it touches the grader's layout (a change for the reviewer's eyes, not a measurement fix), and the score is inside the limit. Recorded for the owner and for M10.
- **LCP** on the simulated phone is the page's heading or the submission's text; the account page's 4.0–4.2 s is in line with the other app pages under Lighthouse's mobile throttling.
- **How it was signed in:** a login through the preview (`POST /app/auth/login`, then `POST /app/me/active-org`), the session cookie set in a fresh headless Chrome through puppeteer. The scripts stay out of the repo, as before.

## What this does not cover
- The real server (2 GB VPS, accepted risk 9), nginx and TLS, a real phone; Lighthouse on production is an owner check (`docs/releases/v1.6.md`).
- A real provider's answer time (the fake answers at once); the suggestion's drawing is the same either way (it follows `ai.request_done`).
- The question bank's AI panel and the Arabic interface (the same components, not measured here).
