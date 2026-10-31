# pilot-v0.2-rc1 — First real class (QR attendance)

- **Tag:** `pilot-v0.2-rc1` (points to the merge commit of M1-T15; the deployed image tag is that commit's sha)
- **Live:** 2026-11-01 at https://kourassa-web.captain-3.duckdns.org
- **Tasks:** M1-T01 to M1-T15 (M1-T03, T05, T06, T08–T14 and the courses shell, classes, student accounts, profiles, roster import and matching), the feedback form M1-T24. **Not in it:** M1-T04b (Google sign-in; blocked on the domain and the OAuth client, G4/G8) and M1-T07b (password change and saved preferences on the Me tab; todo).

## What changed for users
- Professors: courses and classes with groups, the class join QR and code, the approval queue, roster import (CSV/XLSX) and matching, attendance sessions (start now or plan, auto-close at the end), the projector (rotating QR and code, live count and names), the live roster on the laptop and the phone remote with "Marquer présent" and the close.
- Students: an account with email and password from a class code, joining a class, the student app (Classes, Grades, Me), profile and institutional identity, and check-in by scanning the projector's QR (the phone camera or the in-app scanner) or typing the code, with a full-screen confirmation.

## Operator notes
- Migrations up to 00019 run on start (expand only).
- Check-in load test: `docs/perf/checkin.md` (300 students in 20 s, no errors, p95 18 ms, ~100 MB RSS, on a laptop). The run on the real 2 GB server is still open (accepted risk 9).
- Before the first class: students sign in once beforehand. The login limit is 10 per minute per IP (`LOGIN_RATE_PER_MIN`), and a lecture hall shares one campus IP.

## Demo checklist
- [ ] A professor starts a session and projects it; students check in by QR and by code; the count and names update live.
- [ ] The phone remote (the projector's "Télécommande") shows the same roster, marks a student present and closes the session.
- [ ] After the close, the students who did not check in are absent.
