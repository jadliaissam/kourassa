# Calendar (M7-T05a)

Plan: `docs/plans/M7.md` (decision 7; task M7-T05, T05a). Code: `backend/internal/calendar` (`calendar.go`: the reads and `Student` / `Professor`, the builders the iCal feed of M7-T05b reuses), queries `internal/db/queries/calendar.sql`; web `web/src/app/calendar-api.ts` (the reads, the month arithmetic in a zone), `web/src/pages/CalendarPage.tsx` (both pages). No migration.

T05a is the read and the view; T05b (below) the iCal feed (`GET /cal/{token}.ics`), which calls `calendar.Student` or `calendar.Professor` for its account and its own window (past 14 + next 90 days, so in several ≤ 62-day reads, or one call to the builder, which has no bound of its own).

## Decided (M7-T05a, by the implementer; the controller may overturn)
- **Paths follow the repo's convention:** the student's reads live under `/app/me/…`, so the student's calendar is `GET /app/me/calendar` (the plan said `/app/student/calendar`); the professor's is `GET /app/calendar`.
- **Active classes:** a class not archived, in an org not archived. A student: the classes of the active org they are an **active** member of (a pending, rejected or removed member gets nothing of that class). A professor: the classes they own in the active org (a colleague's, another org's: never).
- **Published only, and what a student would see on the class page:** a quiz out of draft; an assignment `open` **once its opening (`opens_at`, "Visible à partir du") has passed**; a normal lab out of draft once its opening has passed. Before their opening, assignments and labs are hidden from students (the class page does not show them either), so the calendar does not show them early. The professor sees every one out of draft, the future ones too. Deleted rows are gone (quizzes, labs, assignments and planned sessions are deleted outright); closed sessions are not listed (planned and open only).
- **A lab's close** (review): its due date while open; once closed, its close (`closed_at`) or its due date if earlier (the gradebook's `labDue`: a lab closed early by hand keeps `closes_at`), so an early-closed lab ends when it closed, and one with no due date ends at its close. The overlap filter uses the same close.
- **Extensions:** a student's quiz ends at `closes_at + their own extension_s`; an assignment's due date is the later of the due date and their own `assignment_extensions.until` (an earlier one changes nothing); a lab ends at their own `lab_extensions.until` when it is later than the lab's close above (an earlier reopen changes nothing; also once past, since the calendar shows history). Each such item has `extended: true`. Another student's extension never moves anything: every extension is joined on the reader's own membership. The professor sees the plain windows (`extended` always false).
- **Live labs** have no dates of their own: they are not listed (their session is). A normal lab with an opening and a due date is a window; with only one of the two, a point at it; with neither, nothing.
- **Sessions:** planned (`planned_for` → `ends_at`) or open (`opened_at` → `ends_at`), with their group. A student sees the whole class's and their own groups'; the professor all of their classes'.
- **Overlap:** a window item `[start, end)` is listed when `start < to` and `end > from`; a point when `from ≤ start < to`.
- **One query per kind** (four per read), over all the person's classes; each bounded at 1,000 rows (a 62-day window over ~10 classes is far below).
- **The zone:** every item carries `timezone`, its class's org's (rule 13). A student's read is scoped to the active org (one account per org), so in practice it equals the account's zone; the view still reads each student item in its own `timezone`, and the professor's in the active org's (`useTimeZone()`).
- **Link target:** the web builds it from `kind`, `id` and `class_id` (no URL in the answer; the feed builds its own).

## API
`Cache-Control: no-store`. A read transaction in the active org's scope (RLS).

| Route | Access | |
|---|---|---|
| `GET /app/me/calendar?from=&to=` | `authz.Student` | the student's items |
| `GET /app/calendar?from=&to=` | `authz.Professor` (an impersonation reads) | the items of the classes they own in the active org |

- `from`, `to`: RFC 3339 instants, `[from, to)`. Missing, malformed, or `to` not after `from`: `400 invalid_window`. Longer than 62 days: `400 window_too_long`.
- Answer: `{from, to, items: [{kind, id, class_id, class_title, title, start, end, group, status, extended, timezone}]}` by `start`, then kind and id.
  - `kind`: `quiz`, `assignment`, `lab`, `session`, `office_hour` (UX12-T02s, below: `class_id` null, `class_title` and `title` `""`, plus `office_hour`). `title`: the item's (`""` for a session; the view says "Séance").
  - `start`, `end`: instants; `end` `null` for a point (an assignment's due date, a lab with one date).
  - `group`: a session's `{id, kind, name}`, `null` for the whole class and the other kinds. `status`: a session's `planned` or `open`, else `""`.
- The admin and the other role: `403`; signed out `401`.

## Screens
- **Nav:** "Calendrier" (ar "التقويم", the calendar icon) after Grades in the student's tabs (`/home/calendar`) and after Classes in the professor's rail (`/workspace/$orgId/calendar`).
- **Month:** `?month=YYYY-MM` (none: this month in the org's zone). The toolbar: previous, next, "Aujourd'hui" (back to this month, disabled on it), the month's name. The read's window is the grid's days (whole weeks from Monday, 28 to 42 days), from midnight in the org's zone. Drawn once the zone is known (`WithTimeZone`, `calendar-zone-loading` / `-zone-failed`).
- **Laptops (`lg`):** a 7-column month grid; the neighbouring months' days dimmed, today marked (`aria-current="date"`). **Phones:** an agenda of the month's days that have something, or "Rien de prévu ce mois-ci".
- **Entries:** an item shows on its start's day and its end's day (once when the same, and a point once): "19:00–21:00", "Début 08:00", "Fin 08:00", "À rendre 23:59"; an item running across all the days shows once on the first, "En cours". Each with its kind (badge), title ("Séance · TD G1" for a session), class, and "Prolongé pour vous" when the student's extension moved it. Times in the item's zone (above).
- **Links:** a student: a lab to its page, the rest to the class page; a professor: the quiz, assignment or lab editor, a session to the class's attendance tab.
- **Live:** the page imports the modules holding the handlers (`attendance/session-event`, `auth/student-classes-api`, `auth/student-assignments-api`), so they are registered even when the calendar is opened directly. **Student** (key under `['me','classes']`): refetched by `membership.changed`, `quiz.opened` / `quiz.closed`, `lab.opened` / `lab.closed` (their handlers invalidate that prefix), `attendance.session`, `lab.extension` and `assignment.extension`. **Professor** (key under `['classes']`): refetched live only by `attendance.session` (a session planned, moved, opened, closed or deleted) and by an org switch (which drops `classes`); every other change (a quiz's, an assignment's or a lab's dates, publishing, deleting) shows when the page is mounted again (it reads on mount). Read only (nothing to write), so it works the same under impersonation.
- Test ids: `calendar-prev`, `-next`, `-today`, `-month`, `-grid`, `calendar-day-{date}`, `calendar-grid-{kind}-{id}-{part}` (`part`: `single`, `start`, `end`, `ongoing`), `calendar-agenda`, `calendar-agenda-{date}`, `calendar-agenda-{kind}-{id}-{part}`, `calendar-empty`, `calendar-loading`, `calendar-error`; each entry's `-link`, `-link-when`, `-link-title`, `-link-class`, `-link-extended`.

## Tests
- `internal/calendar/calendar_test.go`: `TestCalendar` (each student sees their own quiz, assignment and lab extension, never the other's; drafts, a deleted lab, an archived class, a closed session, an assignment before its opening never appear for a student; pending, removed and outside students see nothing; the whole class's and their group's sessions, not another group's; the professor's plain windows, the future assignment included; an impersonation reads; a colleague and another org's professor never see the class; overlap at the edges, an extension extending past a window's start), `TestCalendarAccess` (62 days ok, more `window_too_long`, every malformed window `invalid_window`, the roles, `no-store`). The org is in `Pacific/Honolulu`.
- `TestCalendarLabs` (review): an early-closed lab ends at `closed_at` (and leaves a window starting after it), a closed lab with no due date ends at its close, a reopen later than the close extends it (that student only), an earlier one does not; a lab with only its opening is open-ended, one with only its due date a point. `TestCalendarMore` (review): an assignment extension earlier than the due date changes nothing; an archived org shows nothing to the student or the professor.
- `internal/server/server_test.go`: the routes' access classes.
- `web/src/pages/Calendar.test.tsx`: the professor's grid and agenda in `Pacific/Honolulu` (an instant at 05:00 UTC on Dec 2 is on Dec 1, 19:00), the read's window from Honolulu midnight, links, prev / next / today, the nav entry, every element's test id; a failed read, refetched by `attendance.session`; the student's agenda, extension mark, links and tab; Arabic (copy, month, RTL); the empty month; the month arithmetic; opened directly, `assignment.extension` refetches it; a student item in `Africa/Casablanca` with the account in Honolulu reads in its own zone (Dec 2, 05:00). `StudentAppPages.test.tsx`: the four tabs.

## Open
- **No per-student view for the professor** (who has an extension until when): the class's pages say it.
- **T06's timetable** creates ordinary planned sessions: they appear with no change here.
- **Today** is computed at the page's mount; a page left open across midnight keeps the old day marked until it is opened again.
- **Live:** a professor's own edits (a quiz's dates) refetch the calendar when the page is opened again (it reads on mount), not while it is open in another tab.
- **Stale planned sessions:** a session never opened stays `planned` (nothing closes it), so a past month still shows it as planned, at its planned time; there is no "missed" state.
- **The 1,000-row cap per kind is silent:** past it, the later items of that kind are dropped with no sign in the answer (far above a 62-day window over a professor's classes; a `truncated` flag if ever needed).

# The iCal feed (M7-T05b)

Plan: `docs/plans/M7.md` (decisions 8 and 11; task M7-T05, T05b). Code: `backend/internal/calendar/feed.go` (routes, the feed), `ics.go` (the RFC 5545 writer), queries `internal/db/queries/calendar_feeds.sql`, migration `00088_calendar_feeds.sql`; web `web/src/app/CalendarFeed.tsx` (the card), `web/src/app/calendar-api.ts` (the calls); proxy `/cal/` in `web/vite.config.ts` and `web/nginx/default.conf.template`.

## Decided (M7-T05b)
- **One feed per account, none until asked for.** `calendar_feeds(account_id PK → accounts ON DELETE CASCADE, token_hash bytea UNIQUE (32 bytes), created_at)`. RLS: an account reads and writes its own row (`calendar_feeds_own`). The token is 32 random bytes (`crypto/rand`) in unpadded URL-safe base64 (43 characters); only its SHA-256 is stored.
- **The URL is shown once** (controller): the answer to create/regenerate carries it; afterwards the status says only whether a feed exists and since when, like an API key. A lost URL is regenerated.
- **Regenerate replaces the row** (the old URL `404`s at once); **turn off deletes it**.
- **The public lookup** has no session: `app_calendar_feed_account(hash)` (SECURITY DEFINER, like `app_invite_by_token`) returns the **active** account's id, kind, org and language only. A disabled account, or a student frozen for deletion, gets the same `404` as an unknown token.
- **What a feed holds** (controller): a student's = `calendar.Student` over their org (their own extensions, their groups' sessions, assignments and labs once open, no drafts); a professor's = `calendar.Professor` in **every org they are an active member of** (not archived), each read in that org's scope (`app.org_id` set per org), merged and deduplicated by UID. An account is either a student or a professor (`accounts.kind`), so "both" does not occur; the dedup covers it anyway. The builders have no window bound (the `62`-day check stays on the HTTP reads); the feed calls them once with its own window.
- **Window:** `now − 14 days` to `now + 90 days`, the T05a overlap rules.
- **Rate limits** (both in-process `auth.Limiter`s, like every limit in the API):
  - **per client IP first** (review): `CALENDAR_FEED_IP_RATE_PER_HOUR` (default 300) reads of `/cal/` per client IP (`X-Real-IP` behind the web nginx, `TRUST_PROXY_HEADERS`; an IPv6 `/64`), checked **before** the token is even parsed, so a flood of guessed tokens from one client stops before the database. Generous on purpose: a real calendar client (or a school's NAT full of them) never reaches it.
  - **per token:** `CALENDAR_FEED_RATE_PER_HOUR` (default 60), keyed by the token's hash, checked **after** the lookup, so only real feeds take a key (an unknown token takes no memory) and an unknown token is never `429` from this one.
- **Audit:** `calendar.feed_created` `{replaced}` (create and regenerate) and `calendar.feed_revoked` (only when there was a feed), target the account. A student's in their org; a professor's with no org (`audit.Platform`: the feed spans their orgs).
- **Access:** `authz.Academic` (students and professors; the platform admin `403`). Under impersonation the status reads and every write is `403 read_only_impersonation` (registry guard).
- **Labels in the account's language** (`accounts.locale`, fr or ar): calendar name `Kourassa · Calendrier` / `Kourassa · التقويم`; kind prefixes as the web's (`Quiz`, `Devoir`, `TP`, `Séance`).
- **Logs:** nginx logs nothing for `/cal/` (`access_log off`); the API logs the route pattern, never the path, so the token is in no log line.

## API
| Route | Access | |
|---|---|---|
| `GET /app/me/calendar/feed` | `authz.Academic` | `{feed: null \| {created_at}}`, `no-store`; never the URL |
| `POST /app/me/calendar/feed` | `authz.Academic` (refused under impersonation) | create or regenerate: `200 {feed: {created_at}, url, replaced}`; the only answer with the URL |
| `DELETE /app/me/calendar/feed` | `authz.Academic` (refused under impersonation) | turn off: `200 {feed: null}` (also when there was none) |
| `GET /cal/{token}.ics` | public, no cookie | the feed |

- `GET /cal/{token}.ics`: past the per-IP limit, `429 rate_limited` with `Retry-After` before anything else. The mux matches `/cal/{file}` and the handler requires the `.ics` suffix and a well-formed token (43 characters decoding to 32 bytes). Malformed, unknown, or the account not active (disabled, or a student `pending_deletion`): the same `404 {"error":{"code":"not_found"}}`, `Cache-Control: no-store`. Past the per-token limit: `429 rate_limited` with `Retry-After`. Otherwise `200`, `Content-Type: text/calendar; charset=utf-8`, `Cache-Control: private, max-age=900`, `X-Robots-Tag: noindex`.
- **Output (RFC 5545):** CRLF line ends; content lines folded at 75 octets, never inside a UTF-8 character; TEXT escaped (`\\`, `\;`, `\,`, `\n`; other control characters dropped). `VCALENDAR` with `VERSION:2.0`, `PRODID:-//Kourassa//Calendar//FR`, `CALSCALE:GREGORIAN`, `METHOD:PUBLISH`, `X-WR-CALNAME`, `REFRESH-INTERVAL;VALUE=DURATION:PT1H`, `X-PUBLISHED-TTL:PT1H`. One `VEVENT` per item: `UID:{kind}-{id}@kourassa` (stable), `DTSTAMP` (now), `DTSTART`/`DTEND` in UTC (`Z`); a point (a due date, a lab with one date) has **no `DTEND`** (review: RFC 5545 3.8.2.2 wants `DTEND` after `DTSTART`; a DATE-TIME `DTSTART` alone is an event at that instant); `SUMMARY` `"{Kind} · {title} — {class}"` (a session: its group's name as the title, else none); `DESCRIPTION` the class title, plus "Prolongé pour vous" when the student's extension moved it; `URL` back to the web page (`PUBLIC_BASE_URL` + the T05a link targets: a student's lab page or class page; a professor's quiz, assignment or lab editor, a session's class attendance tab, under `/workspace/{org}`); `TRANSP:OPAQUE` for sessions, `TRANSPARENT` for the rest (a quiz open a week does not fill the week).
- **Never in it:** grades, scores, other people's names (not even the professor's), Markdown bodies. An `Item` holds none of them.

## Data rights
- The export's `account` gains `calendar_feed` (bool) and `calendar_feed_created_at` (also in `account.csv`; the README says so); never the token or its hash.
- A student's deletion removes the row: `app_purge_student` deletes the account and `ON DELETE CASCADE` takes the feed. Between the request and the purge the account is `pending_deletion`, so the feed already `404`s.

## Screens
- **Account page** (`/account`, students' "Moi" and the professor's account screen, below the email preferences): card "Calendrier (abonnement iCal)" (`id="calendar-feed"`). Off: badge "Désactivé", "Créer le lien d'abonnement". On: badge "Activé", "Lien créé le {date}" (in the org's zone), "Régénérer le lien" and "Désactiver", each confirmed in a `ConfirmModal` saying the old link stops at once. After create or regenerate: the URL in a read-only field (`dir="ltr"`) with "Copier", "Copiez-le maintenant : il ne sera plus affiché", and how to subscribe in Google Agenda and Apple Calendrier. Otherwise a note that the link is shown only once. Under impersonation: "Lecture seule", every button disabled. The platform admin has no card. fr and ar.
- **Calendar page:** "S'abonner (iCal)" in the header links to `/account#calendar-feed`.
- Test ids: `account-calendar-feed`, `-heading`, `-title`, `-state`, `-hint`, `-loading`, `-error`, `-body`, `-since`, `-url-box`, `-url-row`, `-url-wrap`, `-url` (with `-field`, `-label`), `-copy`, `-once`, `-howto`, `-hidden`, `-actions`, `-create`, `-regenerate`, `-turn-off`, `account-calendar-feed-confirm` (`-message`, `-cancel`, `-submit`); `calendar-subscribe`.

## Tests
- `internal/calendar/ics_test.go`: TEXT escaping, folding (ASCII, accents, Arabic, emoji: at most 75 octets, no character split, CRLF, unfolds back), the full writer (header lines, UTC times, a point without `DTEND`, a stable UID, Arabic labels, a session's group), token well-formedness; `TestICSStructure` (review) checks the output as a whole: CRLF only, every physical line ≤ 75 octets, BEGIN/END balanced and nested, one VCALENDAR, every VEVENT with a `DTSTART` and any `DTEND` after it (an end before the start is written as a point).
- `internal/calendar/feed_test.go`: `TestFeed` (no feed until asked; create returns the URL once, the status never; the feed without a cookie, its headers; the student's own quiz extension and never another student's; a draft, a quiz past −14 days and one beyond +90 days absent; no professor or student name; regenerate `replaced`, the old URL `404`, the new one `200`; every malformed token the same `404`; another student's session neither sees nor deletes it; a disabled account `404`; turned off `404`, the row gone; audit entries), `TestFeedProfessor` (two orgs, each item's link in its own org, a colleague's class absent, a disabled membership's org leaves; impersonation reads, writes refused; the admin `403`; signed out `401`), `TestFeedRateLimit` (60 then `429` with `Retry-After`; another feed unaffected), `TestFeedIPLimit` (review: past the per-IP limit every `/cal/` read is `429` with the service's pool closed, so before any lookup; another IP unaffected), `TestFeedPendingDeletion` (review: a student frozen for deletion gets the unknown token's `404`).
- `internal/attendance/export_data_test.go` (the export says the feed exists, never its hash), `deletion_test.go` (the purge removes it), `internal/server/server_test.go` (the four routes' access classes).
- `web/src/app/CalendarFeed.test.tsx`: off then created with the URL once and copy; an existing feed shows since when and no URL; regenerate and turn off confirm (cancel sends nothing); impersonation disabled and sends nothing; a failed read; Arabic; the admin has no card. `web/src/pages/Calendar.test.tsx`: the subscribe link.
- `e2e/tests/calendar-feed.spec.ts`: a professor creates the link, a cookie-less client reads the `.ics`, the link is hidden on reload, regenerating `404`s the old link, turning off `404`s the new one.
- The output was also parsed with Python's `icalendar` (Arabic, escapes, folded lines round-trip). Opening it in Google Calendar and Apple Calendar needs a public HTTPS URL, so that check happens once deployed.

## Accepted (T05b review)
- **Where the card lives:** `/account` is both the students' "Moi" settings and the page the professors' account menu opens (where the email preferences of M7-T01d2 are), so the one card covers both; the calendar page links to it ("S'abonner (iCal)", `/account#calendar-feed`).
- **Cost of a valid read:** one lookup, then one read per org (a student: one; a professor: one per active org, a transaction each, four queries). Accepted: bounded by 60/h per token, and the answer is `Cache-Control: private, max-age=900` on purpose (a per-person secret: no shared cache may keep it).
- **The limiters are in-process** (per IP and per token, as every limit in the API): a restart resets them; several API instances would each allow their full budget.
- **Logs:** nginx does not log `/cal/` and the API logs route patterns only. Any proxy or CDN later put in front of nginx (CapRover's front nginx included, if its logging is ever turned on) must not log the `/cal/` path either: the path is the credential.

## Open (T05b)
- **Apple/Google refresh on their own schedule** (Google often every 12–24 h); `REFRESH-INTERVAL` is a hint.
- **The feed is a bearer link:** anyone who has it sees the dates and titles until it is regenerated or turned off; the card says so.

# Office hours (UX12-T02s)

Plan: `docs/plans/UX.md` decision 12. Code: `backend/internal/calendar/office_hours.go` (routes, checks, the expansion), queries `internal/db/queries/office_hours.sql` and the two office hour reads of `calendar.sql`, migration `00164_office_hours.sql`; web types `OfficeHour`, `OfficeHourItem` in `web/src/app/calendar-api.ts` (no screen yet: the calendar's read drops `office_hour` items until the screens take them).

## Decided
- **What it is:** a professor's "Permanence de bureau" in one org: a room (1 to 120 characters, one line), a day, a start and an end (`HH:MM`, same day, end after start), one-off or **weekly**, and the classes it is shown to (none: the professor's calendar only).
- **Weekly:** repeats every 7 days on the weekday of its first day (`date`), from that day, until `until` (included) or with no end. `until` only for a weekly series, not before `date`.
- **Time zone:** times are wall-clock in the **org's** zone (rule 13), so a weekly 10:00 stays 10:00 across a DST change (Paris: 09:00 UTC in winter, 08:00 UTC in summer; Casablanca's Ramadan change likewise). A time skipped by a spring-forward gap is where Go's `time.Date` puts it (02:30 in Paris on the change day becomes 03:30; such an occurrence can shrink to nothing; an end that would fall before the start is set to the start). If the org's zone is changed, the series follows the new zone.
- **Expansion:** stored once; each read (the 62-day reads, the feed's 104 days) expands the series over its window (a day's margin each side in SQL, then the `[start, end)` overlap rule in Go). One item per occurrence, all with the office hour's `id`: an occurrence is told by its `start`. At most 1,000 occurrences per series per read.
- **Who sees it:** the professor (their own, in the active org, with every chosen class not archived); a student who is an **active** member of a chosen class (not archived, org not archived, the class still the office hour's owner's), with their own classes among the chosen ones only. A pending or removed member, a student of another class, a colleague, another org: nothing.
- **Classes:** each `class_ids` entry must be the professor's own class in the active org, not archived, else `400 unknown_class` and nothing is written. An archived class drops out of the list, the calendars and the next replace.
- **Bounds:** 100 office hours per professor per org (`409 too_many_office_hours`, counted under a per-professor advisory lock); 100 classes per office hour.
- **RLS:** `office_hours` org RLS, restrictive insert/update/delete for the owner as a professor; `office_hour_classes` org RLS, restrictive insert (the office hour and the class both the actor's) and delete (the office hour the actor's), never updated. Any member of the org may read the rows at the database level; the queries filter them (a student's to their classes).
- **Data rights:** the rows are a professor's (`owner_id` cascades with the account, listed `notStudent` in the purge and merge coverage tests); nothing in a student's export. A class's deletion takes its links (cascade).
- **Audit:** `office_hour.created`, `.updated` (`{class_ids}`), `.deleted`, target the office hour, in the org. Never the room.

## API
`Cache-Control: no-store`. Every route `authz.Professor` in the active org; under impersonation the reads answer and the writes are `403 read_only_impersonation`; a student or the admin `403`; signed out `401`.

| Route | |
|---|---|
| `GET /app/office-hours` | `{office_hours: [OfficeHour]}` by date, start |
| `POST /app/office-hours` | create: `201 {office_hour}` |
| `PUT /app/office-hours/{id}` | replace every field (classes too): `200 {office_hour}` |
| `DELETE /app/office-hours/{id}` | `204` |

- Body: `{room, date: "YYYY-MM-DD", start_time: "HH:MM", end_time: "HH:MM", weekly, until: "YYYY-MM-DD" | null, class_ids: [uuid]}` (unknown fields `400`). A bad field: `400 invalid_office_hour`. Another professor's, another org's or an unknown id: `404 not_found`.
- `OfficeHour`: the body's fields (room trimmed, classes deduplicated and not archived) plus `id`, `created_at`, `updated_at`.
- **Calendar item** (`GET /app/calendar`, `GET /app/me/calendar`): `{kind: "office_hour", id, class_id: null, class_title: "", title: "", start, end, group: null, status: "", extended: false, timezone, office_hour: {room, weekly, classes: [{id, title}]}}`. Other kinds have no `office_hour` key.
- **Feed:** one `VEVENT` per occurrence: `UID:office_hour-{id}-{start UTC}@kourassa`, `SUMMARY:Permanence · {room}` (ar `ساعات المكتب`), `LOCATION:{room}`, `DESCRIPTION` the classes' titles, `URL` the calendar page (`/workspace/{org}/calendar`, `/home/calendar`), `TRANSP:OPAQUE` in the professor's feed and `TRANSPARENT` in a student's.

## Tests
- `internal/calendar/series_test.go` `TestOccurrences`: Paris spring and autumn changes, `until`, nothing before the first day, a series begun in 2000, window edges, a skipped wall time, Casablanca, 9 Thursdays in 62 days.
- `internal/calendar/office_hours_test.go`: `TestOfficeHours` (every bad input, classes not the professor's with nothing written, create, list, replace, refused replace, archived class, colleague and org B `404`, student and admin `403`, signed out, impersonation, audit with ids only, delete), `TestOfficeHoursLimit`, `TestOfficeHoursInCalendar` (Honolulu, the professor's and each student's classes, other class, pending, colleague, org B, a narrow window, archive, owner change), `TestOfficeHoursFeed` (UIDs, `LOCATION`, `TRANSP`, links), `TestOfficeHoursRLS` (as the application role: colleague, student, org B).
- `internal/db/rls_test.go` `TestCrossTenant` (`office_hours`); `internal/server/server_test.go` (the four routes); the purge and merge coverage lists.
- Plans (as the application role, 3,010 office hours, 6,010 links, 48,000 members): the student's read uses `class_members_account_idx`, `office_hours_owner_idx`, `office_hour_classes_pkey` (~1 ms); the professor's read, the list and the count `office_hours_owner_idx` (< 1 ms).

## Open
- **No screen yet:** Planifier → Permanence and the drawing of `office_hour` items come with the calendar screens; until then the web drops them from the read.
- **No exceptions:** a single week of a series cannot be cancelled or moved (edit the series, or end it and create another).
- **No live refresh:** a change shows when a calendar is read again (no socket event).
