# Landing page — Lighthouse (M1-T25)

Lighthouse 12.8.2, headless Chromium (Playwright's), from a laptop in Morocco, against the production page at the CapRover URL (`https://kourassa-web.captain-3.duckdns.org/`), on 2026-11-05 at 18:19 UTC (revision `fe6a770`).

| Run | Performance | Accessibility | Best practices | SEO | FCP | LCP | Speed Index | TBT | CLS |
|---|---|---|---|---|---|---|---|---|---|
| Mobile (default throttling) | 90 | 100 | 96 | 100 | 2.3 s | 2.4 s | 5.8 s | 10 ms | 0.012 |
| Desktop (`--preset=desktop`) | 95 | 100 | 96 | 100 | 1.0 s | 1.0 s | 1.6 s | 0 ms | 0.027 |

- **Best practices** keeps one finding: the `401` of `GET /app/me` logged in the console. A visitor has no session, and the page asks it to send a signed-in account home. This is expected.
- **SEO** was 82 before PR #95. That PR added a meta description and a real `robots.txt` (until then the SPA fallback answered `/robots.txt` with the app's HTML).
- **To redo** at the domain (G4), from the server's region, and after the font loading is looked at. The mobile Speed Index (5.8 s) is the weakest number: the fonts and the main bundle (90 kB gzip) arrive before the hero paints.
