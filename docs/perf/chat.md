# The chat view: Lighthouse (M8-T06b)

Lighthouse 13.6.0 (user flows, through its own puppeteer-core 25.16), Chrome for Testing 156 (Playwright's, `--headless=new`), on the same laptop as `docs/perf/notifications-calendar.md` (Apple M3), on 2026-11-19 (branch `m8-t06b-release` on `f6c6473`: all of M8 merged locally, plus the one fix below). Not production: the local production build of the web (`npm run build`, served by `vite preview`, which proxies `/app` to an API built from the checkout) on a **separate seeded database** (`make seed`'s data in a fresh `kourassa_lh` database, API on port 8096, the dev server and its database left alone; dropped afterwards). Mobile is Lighthouse's default (simulated slow 4G, a mid-range phone); desktop is its desktop config. Three runs of each; every navigation is a cold load (the browser cache cleared before it, the session cookie kept: `disableStorageReset`).

## What was measured
The chat is not a page of its own: the student's "Discussion" card is on the class page, the professor's is the class's "Discussion" tab. Each run is one Lighthouse flow per person and form factor:
1. **navigation** of the page holding the chat (the student's `/home/classes/{id}`; the professor's `/workspace/{org}/classes/{id}?tab=discussion`), with the channel's latest page of messages drawn;
2. **timespan** "send a message": typing a sentence in the composer (20 ms between keys), Enter, the message drawn in the list (`interaction-to-next-paint`, blocking time, layout shift);
3. **snapshot** "chat open": the accessibility and best-practice audits of the page with the conversation shown (a snapshot has no performance score: Lighthouse shows audits passed over applicable).

People and data (`make seed`, then a script through the API):
- "L3 Informatique — Algorithmique" (UH2, 40 students), both switches on; 42 messages in the class channel from six students and Nadia over the day (40 short sentences, a 640×480 photo, a last answer), so the newest page of 50 is full of real rows with a day separator and an inline image.
- **Student** `etudiant1@kourassa.local`; **professor** Nadia (`nadia@kourassa.local`, the UH2 org active).

## Results

| Run (3 each) | Performance | Accessibility | Best practices | SEO | FCP | LCP | Speed Index | TBT | CLS | INP |
|---|---|---|---|---|---|---|---|---|---|---|
| Student, mobile: class page (chat) | 79–80 | 100 | 100 | 66 | 0.9 s | 4.9–5.3 s | 1.4–1.5 s | 141–158 ms | 0 | |
| Student, mobile: send a message (timespan) | 100 | | 100 | | | | | 0 ms | 0 | 22–34 ms |
| Student, mobile: chat open (snapshot) | 1/1 | 100 (26/27) | 4/4 | 6/6 | | | | | | |
| Student, desktop: class page (chat) | 98 | 100 | 100 | 66 | 0.2–0.3 s | 1.1 s | 0.4 s | 0 ms | 0 | |
| Student, desktop: send a message (timespan) | 100 | | 100 | | | | | 0 ms | 0 | 24–31 ms |
| Student, desktop: chat open (snapshot) | 1/1 | 100 (26/27) | 4/4 | 6/6 | | | | | | |
| Professor, mobile: Discussion tab | 79–82 | 100 | 100 | 66 | 0.9 s | 4.9 s | 1.5–1.7 s | 60–192 ms | 0–0.006 | |
| Professor, mobile: send a message (timespan) | 100 | | 100 | | | | | 0 ms | 0 | 23–32 ms |
| Professor, mobile: chat open (snapshot) | 1/1 | 100 (29/30) | 4/4 | 6/6 | | | | | | |
| Professor, desktop: Discussion tab | 98 | 100 | 100 | 66 | 0.2 s | 1.2 s | 0.4–0.5 s | 0 ms | 0–0.005 | |
| Professor, desktop: send a message (timespan) | 100 | | 100 | | | | | 0 ms | 0 | 21–32 ms |
| Professor, desktop: chat open (snapshot) | 1/1 | 100 (29/30) | 4/4 | 6/6 | | | | | | |

- **Fixed here (cheap and clear):** the first run scored accessibility 96–97: axe's `list` audit failed on the message list, an `<ol>` whose day separators were `<li role="separator">` (a list may hold list items only; "serious", WCAG 1.3.1). The separator is now a plain list item whose text is the date (`web/src/pages/ChatConversation.tsx`); the lines beside it stay `aria-hidden`. Accessibility is then 100 on every navigation and snapshot.
- **Sending answers at once:** INP 21–34 ms on every run, mobile included (4× CPU slowdown), no blocking time and no layout shift while typing and sending (the optimistic row, then the stored one). One run before the fix measured an INP of 931 ms (mobile) and 438 ms (desktop) on the student's composer, all of it "presentation delay"; it did not come back in the three runs above nor in four runs by hand with a 4× CPU slowdown (event timing entries over 40 ms: none on the student page). Recorded, not explained; the owner's Lighthouse check on production (`docs/releases/v1.5.md`) covers it.
- **Layout shift:** none on the student's page; 0.005–0.006 on the professor's Discussion tab (the conversation's box and the tab row, as the chat list arrives), far under 0.1.
- **The one accessibility audit not passed** (not scored, so the category stays 100) is `label-content-name-mismatch` on the shell's account button, as in `docs/perf/notifications-calendar.md`: pre-existing, not M8's.
- **LCP** on the simulated phone is the class's title (`<h1>`), drawn once the page's code has arrived (render delay), not a chat element: 4.9–5.3 s, in line with the other app pages under Lighthouse's mobile throttling (the class page measured 71–72 in M8-T08; this page 79–82). Desktop: 1.1–1.2 s. The blocking time on the phone (60–192 ms) is the app's main bundle starting up, not the chat.
- **Best practices 100** on every run. **SEO 66** is expected on navigations: the signed-in app is kept out of search engines (`is-crawlable`). Lighthouse 13's "agentic browsing" category (`llms-txt`, `ard-schema`) is not a target.
- **How it was signed in:** a login through the preview (`POST /app/auth/login`, then `POST /app/me/active-org` for the professor), the session cookie set in a fresh headless Chrome through puppeteer, the flow run with `disableStorageReset`. The scripts stay out of the repo, as before.

## What this does not cover
- The real server (2 GB VPS, accepted risk 9), nginx and TLS, a real phone; Lighthouse on production is an owner check (`docs/releases/v1.5.md`).
- Scrolling back through older pages ("Messages précédents") and a channel with thousands of messages (no virtualization: bounded pages of 50).
- The Arabic interface (the same components, not measured here).
