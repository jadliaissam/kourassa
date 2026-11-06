# Student reader — Lighthouse (M2-T10, M2-T10a)

Lighthouse 12.8.2, headless Chromium (Playwright's Chrome for Testing), on a laptop (Apple Silicon), on 2026-11-06 at 18:30 UTC (revision `177dbdc`). Not production: the local production build of the web (`npm run build`, served by `vite preview`, gzip on) with the API built from the same revision, on a database filled by `make seed`. The student `etudiant1@kourassa.local` was signed in through the session cookie (`--extra-headers`).

- **Reader:** `/home/classes/{id}/items/{id}`, a page of the seeded *Algorithmique* class with a heading, a Python code block, a 4-column table, a quote and an Arabic line (the M2 exit checklist's page).
- **Class page:** `/home/classes/{id}`, the syllabus and the materials list (2 released sections, 4 items).
- **M2-T10a re-runs of the class page:** same setup and tools (Lighthouse 12.8.2, the same Chrome for Testing headless, the same laptop), on 2026-11-06, on the M2-T10a branch, each time on a fresh database filled by the seed, signed in as `etudiant1@kourassa.local` the same way. First at 19:40 UTC (the change as first committed); then again after the review fixes (the syllabus and materials requested only once the class says the student is active, attendance and grades mounted at once).

| Run | Performance | Accessibility | Best practices | SEO | FCP | LCP | Speed Index | TBT | CLS |
|---|---|---|---|---|---|---|---|---|---|
| Reader, mobile (default throttling; 3 runs, all equal but CLS) | 82 | 100 | 96 | 63 | 3.2 s | 3.8–3.9 s | 3.2 s | 10–30 ms | 0–0.048 |
| Reader, desktop (`--preset=desktop`) | 99 | 100 | 96 | 63 | 0.7 s | 0.9 s | 0.7 s | 0 ms | 0.017 |
| Class page, mobile, before M2-T10a (2 runs, equal) | 56 | 100 | 96 | 63 | 3.0 s | 4.1 s | 3.0 s | 10 ms | **1.095** |
| Class page, mobile, M2-T10a as first committed (3 runs) | 86 | 100 | 96 | 63 | 3.0 s | 3.3–3.4 s | 3.0 s | 0–10 ms | **0** |
| Class page, desktop, M2-T10a as first committed (`--preset=desktop`, 1 run) | 99 | 100 | 96 | 63 | 0.7 s | 0.8 s | 0.7 s | 0 ms | 0 |
| Class page, mobile, review fixes with attendance drawn at once (3 runs; rejected) | 68 / 86 / 86 | 100 | 96 | 63 | 2.9–3.0 s | 3.3–3.4 s | 2.9–3.0 s | 0–20 ms | **0.391** / 0 / 0 |
| Class page, desktop, same (1 run; rejected) | 96 | 100 | 96 | 63 | 0.7 s | 0.8 s | 0.7 s | 0 ms | 0.107 |
| Class page, mobile, review fixes as committed (5 runs) | 86 | 100 | 96 | 63 | 3.0 s | 3.3–3.4 s | 3.0 s | 0–10 ms | **0** |
| Class page, desktop, review fixes as committed (2 runs, equal) | 99 | 100 | 96 | 63 | 0.7 s | 0.8 s | 0.7 s | 0 ms | 0 |

## Notable items
- **The class page shifted (CLS 1.095), fixed in M2-T10a (CLS 0, Performance 56 → 86).** The materials card rendered first; then the syllabus above it (rendered by the lazy Markdown chunk) pushed it down twice. Now the page draws the syllabus and the materials together, under one skeleton until both answer (they are requested once the class says the student is active: a pending member gets neither); the syllabus is folded by default (one summary row), and its Markdown is rendered only when the student opens it, so the Markdown chunk is no longer loaded on the class page. On a phone the materials list sits right under the header. The LCP element is now the class title (3.3–3.4 s, against 4.1 s).
  - Attendance and grades, below the materials, are mounted at once, so their data loads alongside and never waits for the syllabus or the materials. They stay out of the layout (`hidden`) until those settle. Drawn at once, they jumped down when the skeleton above them was replaced: CLS 0.391 in one of three mobile runs and 0.107 on desktop (the rejected rows above).
- **The reader's LCP is the code block** (3.8 s on the simulated slow 4G phone, 88 % of it render delay). The page waits for the main bundle (89 kB gzip), a shared library chunk (`Icon-*.js`, 60 kB gzip) and the Markdown renderer (`render-*.js`, 55 kB gzip: marked, DOMPurify and highlight.js) one after the other. Lighthouse counts 41 kB of the main bundle unused on this page. Preloading the renderer on the reader route, or a smaller highlight.js language set, would shorten the chain.
- **Render-blocking:** the CSS (12 kB) and `theme-init.js` (1 kB, which sets the theme before the first paint on purpose).
- **Best practices 96:** the only finding is a `404` for `/favicon.ico` in the console. `vite preview` answers 404; there is no favicon in `web/public`. Check it on production.
- **SEO 63 is expected:** `robots.txt` keeps the signed-in app (`/home`) out of search engines (`is-crawlable`). The landing page is the indexed one (`docs/perf/landing.md`).
- **Accessibility 100.** A hidden (weight 0) audit flags the account button: its visible initials ("AB") are not in its accessible name ("Compte de Amina Benali").
- **To redo on production** after the deploy: same pages, from Morocco, behind the CapRover nginx (its gzip and caching headers differ from `vite preview`), and again at the domain (G4).
