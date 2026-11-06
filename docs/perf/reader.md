# Student reader — Lighthouse (M2-T10, M2-T10a)

Lighthouse 12.8.2, headless Chromium (Playwright's Chrome for Testing), on a laptop (Apple Silicon), on 2026-11-06 at 18:30 UTC (revision `177dbdc`). Not production: the local production build of the web (`npm run build`, served by `vite preview`, gzip on) with the API built from the same revision, on a database filled by `make seed`. The student `etudiant1@kourassa.local` was signed in through the session cookie (`--extra-headers`).

- **Reader:** `/home/classes/{id}/items/{id}`, a page of the seeded *Algorithmique* class with a heading, a Python code block, a 4-column table, a quote and an Arabic line (the M2 exit checklist's page).
- **Class page:** `/home/classes/{id}`, the syllabus and the materials list (2 released sections, 4 items).
- **M2-T10a re-run of the class page:** same setup and tools (Lighthouse 12.8.2, the same Chrome for Testing headless, the same laptop), on 2026-11-06 at 19:40 UTC, on the M2-T10a branch (`eb8944c` plus this change), on a fresh database filled by the seed, signed in as `etudiant1@kourassa.local` the same way.

| Run | Performance | Accessibility | Best practices | SEO | FCP | LCP | Speed Index | TBT | CLS |
|---|---|---|---|---|---|---|---|---|---|
| Reader, mobile (default throttling; 3 runs, all equal but CLS) | 82 | 100 | 96 | 63 | 3.2 s | 3.8–3.9 s | 3.2 s | 10–30 ms | 0–0.048 |
| Reader, desktop (`--preset=desktop`) | 99 | 100 | 96 | 63 | 0.7 s | 0.9 s | 0.7 s | 0 ms | 0.017 |
| Class page, mobile, before M2-T10a (2 runs, equal) | 56 | 100 | 96 | 63 | 3.0 s | 4.1 s | 3.0 s | 10 ms | **1.095** |
| Class page, mobile, M2-T10a (3 runs) | 86 | 100 | 96 | 63 | 3.0 s | 3.3–3.4 s | 3.0 s | 0–10 ms | **0** |
| Class page, desktop, M2-T10a (`--preset=desktop`, 1 run) | 99 | 100 | 96 | 63 | 0.7 s | 0.8 s | 0.7 s | 0 ms | 0 |

## Notable items
- **The class page shifted (CLS 1.095), fixed in M2-T10a (CLS 0, Performance 56 → 86).** The materials card rendered first; then the syllabus above it (rendered by the lazy Markdown chunk) pushed it down twice. Now the page requests the class, the syllabus and the materials at once and draws the syllabus and the materials together, under one skeleton until both answer; the syllabus is folded by default (one summary row), and its Markdown is rendered only when the student opens it, so the Markdown chunk is no longer loaded on the class page. On a phone the materials list sits right under the header. The LCP element is now the class title (3.3–3.4 s, against 4.1 s).
- **The reader's LCP is the code block** (3.8 s on the simulated slow 4G phone, 88 % of it render delay). The page waits for the main bundle (89 kB gzip), a shared library chunk (`Icon-*.js`, 60 kB gzip) and the Markdown renderer (`render-*.js`, 55 kB gzip: marked, DOMPurify and highlight.js) one after the other. Lighthouse counts 41 kB of the main bundle unused on this page. Preloading the renderer on the reader route, or a smaller highlight.js language set, would shorten the chain.
- **Render-blocking:** the CSS (12 kB) and `theme-init.js` (1 kB, which sets the theme before the first paint on purpose).
- **Best practices 96:** the only finding is a `404` for `/favicon.ico` in the console. `vite preview` answers 404; there is no favicon in `web/public`. Check it on production.
- **SEO 63 is expected:** `robots.txt` keeps the signed-in app (`/home`) out of search engines (`is-crawlable`). The landing page is the indexed one (`docs/perf/landing.md`).
- **Accessibility 100.** A hidden (weight 0) audit flags the account button: its visible initials ("AB") are not in its accessible name ("Compte de Amina Benali").
- **To redo on production** after the deploy: same pages, from Morocco, behind the CapRover nginx (its gzip and caching headers differ from `vite preview`), and again at the domain (G4).
