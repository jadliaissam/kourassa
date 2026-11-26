# Class overview read (UX2-T01s)

Code: `backend/internal/overview` (`overview.go`, `overview_test.go`), queries `backend/internal/db/queries/overview.sql`, migration `00121_class_overview.sql`; the join counter is in `backend/internal/classes/join.go` (`BumpJoinCodeUses`) and `SetClassJoinCode`. The screens are UX2-T02 (header and tab counts), T03 (the dashboard) and T04 (phone). Artboards: `docs/ui-redesign/mockups/Main.dc.html` (Aperçu) and `Mobile.dc.html`; `docs/ui-redesign/screen-map.md`. Plan: `docs/plans/UX.md` (decisions 1, 6, 7).

## What it is
One read for the class's owner that gathers everything the class home draws besides its settings: the tab counts, the next session, three figures (the enrolled card reads the counts), the attendance of the last sessions, the things to deal with, and the join card's state. It adds no new access and no new rule: every figure follows the definition of the screen it summarises, so the numbers agree (decisions below). The artboards' sample data is never shipped; only the shapes.

## Route
`GET /app/classes/{id}/overview` (registered in `authz.Registry` as `authz.Professor`; read, no body, `Cache-Control: no-store`).

- **Who:** the class's **owner** in the active org. Another professor of the org, a professor of another org, a course collaborator (M10-T04 shares courses, never classes), an unknown or malformed id: `404 not_found`. The platform admin and students: `403`. Anonymous: `401`. A read under impersonation of the owner answers as for the owner (the transaction is `READ ONLY`).
- **Archived or read-only class:** read normally; `read_only` says why (`class_archived`, `org_archived` or `""`; `classes.ReadOnlyReason` is called with the owner as active, since the caller is the owner, so `owner_inactive` cannot occur here). Nothing is written, audited or emitted; the web refetches on the events it already has (`join.requested`, chat counts, a session's open or close).
- **Time:** every instant is sent as an RFC 3339 UTC instant and never formatted (ROADMAP 2.9.13): the web formats in the class's org zone. `server_time` is the server's clock for "dans 3 h". The only zone work on the server is "today" in the org's zone, to choose which timetable slots are current for `room`.

## Response
One JSON object. Absent data is `null` or `[]`, never a missing key (except an item's type-specific fields, below).

```
{ server_time, read_only, room,
  counts:       { unread, students, pending_requests, to_grade, materials, quizzes, assignments, labs, drafts },
  next_session: null | { id, status, number, starts_at, ends_at, minutes, room, group, qr_step_seconds, materials },
  kpis:         { attendance: {rate, sessions}, to_grade: {count, assessment}, last_quiz },
  attendance:   { sessions: [{id, number, at, rate, present, late, absent, excused}], late_last, under_rate, threshold },
  todo:         [ item ],
  join:         { code, enabled, auto_approve, created_at, uses },
  hours:        [ { type, allocated_minutes, done_minutes, remaining_minutes, over_minutes,
                    sessions, to_verify, to_verify_minutes, cancelled } ] }
```

### `counts` (tab badges and the enrolled card)
| Field | Definition |
|---|---|
| `students` | Members whose status is `active` (the Étudiants tab, the gradebook's students). |
| `pending_requests` | Members whose status is `pending` ("3 demandes en attente"). |
| `unread` | Others' live chat messages above the owner's read mark, in the class channel (on or off) and the DMs of active members whose account is not disabled, **each channel counted up to 100** by the chat's rule (`ChatUnreadByClass` for one class; `chat.md` "Unread"), the sum capped at 100 (the web shows 99+). Counted on an archived class too (its own chat list does). The Discussion tab's badge. |
| `to_grade` | Copies waiting for a grade: the sum of the gradebook's `to_grade` over its columns (`grading.LoadBook`): a submitted assignment cell with no grade and no override, and a quiz cell whose student has an attempt waiting for the professor's grade of an essay or code answer and no scored attempt. The same number as the gradebook's publish warning. Lab submissions are not in the gradebook's definition and are not counted. The Devoirs tab's orange pill. |
| `materials` | Items of the class's course (all kinds). |
| `quizzes`, `assignments`, `labs` | Everything the class has, in any state. |
| `drafts` | Quizzes, assignments and labs not published yet (`state = draft`). |

### `next_session`
`null` without one. The **open** session if there is one, else the **earliest planned** session that has not ended (a cancelled session is never next, H-T01s) (`ends_at` after `server_time`: a planned session in progress by the clock is still next, and still "Lancer l'appel"; a never-opened planned session in the past is not).
- `id`, `status` (`open` or `planned`), `starts_at` (the opening instant for an open session, the planned instant otherwise), `ends_at`, `minutes` (the length, rounded).
- `number`: its place among the class's **held** sessions (open or closed, by opening order; a cancelled session, even one cancelled while open, is not held: H-T01s): S1, S2, …; a planned session is numbered after all of them. The same numbering as the attendance part. There is no session title in the data (the artboard's "Séance 9 — Arbres binaires de recherche" has none): the web writes "Séance {number}".
- `room`: the room of the timetable slot the session was generated from (`attendance_sessions.slot_id`, `timetable_slots.room`, M7-T06); `null` for a session planned by hand or a slot without a room. **No migration for the room: a source exists**; T02 must add an edit path only if a hand-planned session or the class itself needs a room (see "Known limits").
- `group`: `{id, name, kind}` for a group's session, else `null`.
- `qr_step_seconds`: the class's code rotation ("appel par QR toutes les 20 s").
- `materials`: the materials linked to the session ("Supports (3)"). **No session-to-material link exists**, so this is always `0` until UX6's "avec la séance" release provides one; the web hides the button at `0`.

### Top-level `room`
The class's usual room for the header's meta line ("Amphi B"): the room most of its **current** timetable slots carry (`active_to` empty or today or later in the org's zone; ties alphabetical); `null` without a named slot.

### `kpis`
The enrolled card is `counts.students` with `counts.pending_requests`.
- `attendance`: `{rate, sessions}`: the **pooled present rate over the last 8 closed sessions** (the sum of present and late over the sum of present, late and absent of their records; excused out), in % to one decimal, `null` without a counted record; `sessions` is how many sessions it covers (0 to 8). It is the sparkline's and the chart's data in `attendance.sessions`. Pooled, not the mean of the rates, as the attendance statistics' class rate.
- `to_grade`: `{count, assessment}`: `count` = `counts.to_grade`; `assessment` = the column with the **most** copies to grade `{id, title, kind: "assignment"|"quiz", count}` (ties: the earlier column in the gradebook's order), `null` at 0 ("Devoir 3 · Tri par tas").
- `last_quiz`: `null` without a closed quiz; else the **latest closed quiz** (closed by hand or by its window; by `closes_at`, ties the later in the book) `{id, title, mean, submitted, enrolled, closes_at}`: `mean` is the gradebook column's mean on 20 over the students graded (`grading` `Mean`: each student counts under the quiz's scoring policy and rounding), `null` while none is graded; `submitted` the active students with an attempt handed in (submitted or scored; one in progress is not); `enrolled` = `counts.students` ("41 / 48 rendus").

### `attendance`
- `sessions`: the **last 8 closed** sessions of the class (open, planned and cancelled ones are not in it; by opening time then id), **oldest first** (S1..S8 left to right in the chart). Each: `number` (its held-session number, so the label is "S{number}" and a class with 20 sessions shows S13..S20), `at` (its opening instant), the **active** members' record counts `present`, `late`, `absent`, `excused`, and `rate` = (present + late) / (present + late + absent) in % to one decimal, `null` when nothing counts (a session of an empty class, or only excused). A group's session counts the records it has (the group's members), as the attendance screens. The counts cover **active members only**, so a bar can differ from the attendance statistics' trend, which counts every record including a removed member's.
- `late_last`: `late` of the latest session of `sessions` (0 without one): "5 retards à la dernière séance".
- `under_rate` and `threshold` (70): active members of active accounts whose present rate over **all** the class's closed sessions is under 70 %, with at least **4 counted sessions** (`risk.MinRateSessions`). The rate and its minimum are the at-risk absences rule's (`early-warning.md`), over the whole class period so it agrees with the students' list; the 70 is fixed by the artboard, not the class's risk setting (default 60), and the figure needs neither the risk feature on nor a flag. "2 étudiants sous 70 %". Only a count: no student is named.

### `todo`
At most 6 items (1 + 2 + 1 + 2), in this **fixed order** (the artboard's; urgency within a type: soonest deadline, latest touched), `[]` when nothing is pending. Each has `type`; the other fields exist only for its type:
| `type` | Present when | Fields |
|---|---|---|
| `join_requests` | `counts.pending_requests` > 0 | `count`; `requesters`: the **3 oldest** pending requests `{member_id, name}` (names only, for the avatars' initials: the professor reads them in the pending list); `code`: the join code ("via le code …"). Link: the pending requests (Étudiants tab). |
| `assignment_closing` | an **open** assignment (opened: `opens_at` empty or past) closes within **7 days** after `server_time` | `id` (the assessment), `title`, `closes_at`, `submitted` (active members with a submission), `enrolled` (`counts.students`). The **2 soonest**. Link: the assignment. |
| `discussion` | `counts.unread` > 0 | `count` (= `counts.unread`). `title` is **absent**: chat has no threads yet; UX3 adds the thread title here. Link: the class chat. |
| `draft_lab` | a lab in `draft` | `id`, `title`, `updated_at`. The **2 latest touched**. Link: the lab (Publier). |

### `join`
`{code, enabled, auto_approve, created_at, uses}`: the code (the owner already reads it in the class), the two switches ("Ouvert · avec validation"), `created_at` when the current code was made (the class's creation or the last regeneration: "Code créé le 2 sept."), `uses` how many joins it brought ("utilisé 51 fois").

### `hours` (H-T02s)
Teaching time done against the class's allocation, per activity type. Plan: `docs/plans/HOURS.md` (owner decisions 1, 2, 5, 6 and the derived rules); the allocations are the class's (`classes.md`, migration `00151_class_hours.sql`); query `OverviewHours`.
- **Which types:** in the fixed order `cours`, `td`, `tp`. `cours` is always listed (any class can hold a whole-class session). `td` and `tp` are listed when the type has an allocation, or the class has a group of that kind, or a closed or cancelled session of that kind; otherwise the type is **omitted** (a class without TP groups shows no TP line). `[]` never occurs.
- **A session's type:** its group's kind; a whole-class session (no group) is `cours`. A group with sessions cannot be deleted (`409 group_has_sessions`), so the type is stable.
- **What counts (`sessions`, `done_minutes`):** `closed` sessions only (planned, open and cancelled ones are not done), except those **to verify and not confirmed** (`to_verify_at` set, `verified_at` empty: the sweeper closed them with nobody checked in). A confirmed one counts. A session counts its actual time capped at its planned length: `least(closed_at, ends_at) - opened_at`, never negative. A live lab is part of its session and adds nothing; offline (normal) labs and assignments never count.
- **`to_verify`, `to_verify_minutes`:** the closed sessions to verify and not confirmed, and their time by the same rule; **not** in `done_minutes`. Shown apart so the professor confirms them (they then count).
- **`cancelled`:** the cancelled sessions of the type (H-T01s), a count only; they count nowhere.
- **Rounding:** each figure sums the sessions' exact durations in seconds, then rounds to the nearest whole minute (halves up): `done_minutes` and `to_verify_minutes`. The remaining and over figures come from the rounded `done_minutes`.
- **`allocated_minutes`:** the class's allocation for the type, `null` without one. With one: `remaining_minutes` = max(0, allocated − done) and `over_minutes` = max(0, done − allocated) (one of them is 0); without one both are `null` (owner decision 5: time done only).
- **Archived or read-only class:** read as any other part. A change of the allocation is a class settings save (`PUT /app/classes/{id}`); the web refetches the overview after it (H-T04).
- **Realtime:** no new event. Every open, close (by hand or by the sweeper), cancel, and confirmation of a session to verify emits `attendance.session` on `class:{id}` (`attendance.md` "Realtime"); the web reads the overview again on it, also when only the overview was opened (`attendance/session-event.ts`, H-T02s), **once for a burst**: the event and the class's other invalidations share one 300 ms wait (`workspace/overview-refresh.ts`, H-T04).
- **Screen (H-T04):** the card "Heures d'enseignement" at the end of the professor's dashboard (`pages/ClassHoursPanel.tsx`; test ids `overview-hours`, `overview-hours-{type}-…`), one entry per listed type. Durations are written in hours and minutes (`formatHours`, on `formatDuration`). When **no** type has an allocation: the type and its time done, and, when above 0, the sessions awaiting confirmation with their time and the same link (otherwise a low figure has no explanation); nothing else. Otherwise, per type: allocated, done, then remaining, or "Dépassement" with a badge (icon and words, not the colour alone) and a danger bar; a progress bar when the type is allocated; the sessions counted; those awaiting confirmation with their time, a link to the Présence tab (past sessions, "À vérifier"), plain text when the class is read-only; the cancelled ones (both shown only when not 0). A type without an allocation says "Aucune heure prévue". One column of entries, so the phone and Arabic layouts need nothing of their own.

## The join counter (migration `00121_class_overview.sql`)
`classes.join_code_created_at timestamptz NOT NULL DEFAULT now()` and `classes.join_code_uses integer NOT NULL DEFAULT 0` (CHECK ≥ 0); `UPDATE` granted to `kourassa_app` on the two columns (the classes table's convention: column grants, org RLS; ownership is the `owner_id` filter of the queries). The join runs in the student's scope, so the grant covers the increment; the class row is already locked by `LockJoinClass`, so concurrent joins add up.
- **What is a use:** a join that **creates a pending or active membership**: a new member, or a rejected student asking again. Not a use: a second tap by an active or pending member (the join answers the membership unchanged), a pending request approved by the professor later, a pending student let in because auto-approval was switched on since (each was counted once), a removed member refused, an invalid code. One increment in the join's transaction, so a failed join counts nothing.
- **Regeneration** (`POST /app/classes/{id}/join-code`, `SetClassJoinCode`) sets `join_code_created_at = now()` and `join_code_uses = 0`: the count belongs to the code, as "utilisé N fois" on the card.
- **Backfill:** `join_code_created_at` = the class's latest `class.join_code_regenerated` audit entry, else its `created_at`; `join_code_uses` = its memberships (any status) whose `joined_at` is not before then (every membership comes from a join), each backfill one grouped pass. An approximation for the classes that exist: a rejected student asking again reset `joined_at` (`RequestAgain`) and counted once, and members hard-deleted since (member delete, student deletion) are not counted; exact from then on. Down drops both columns.
- Not changed: `classes.View` (the settings answer) does not carry the two fields; the web refetches the overview after "Nouveau code".

## Privacy
No grade of any student, no per-student figure, no chat body, no student email. The only names are the (at most 3) pending requesters' display names, which the professor already reads in the pending list, and nothing identifies a student under 70 %. The chat part is a count; the hours part holds session counts and minutes per type, nothing about a student. A field allow-list test (`TestOverviewPrivacy`) keeps it that way.

## Cost
One read-only transaction; a **fixed number of statements** (the class, its org, 11 overview queries and the gradebook's 9 for the grading figures: 22, 25 on the wire (H-T02s added `OverviewHours`) with the transaction's own statements), independent of the data: counts are scalar subqueries, the lists have `LIMIT`s (3, 2, 2, 8 sessions, 1 session), and the optional last-quiz query runs always (with no quiz it counts none). Index paths (checked with `EXPLAIN` on the dev database with sequential scans disabled, and on a 200 000-row copy of `class_members` for the member counts; no `Seq Scan` remains on a platform-sized table): the class's own keys, never a table-wide scan: `class_members`' `(class_id, account_id)` key and its pending index `(class_id, joined_at)`, `assessments_class_idx`, `labs_class_idx`, `attendance_sessions_class_idx` and `attendance_sessions_history_idx`, `attendance_records`' primary key `(session_id, member_id)`, `chat_channels_class_idx`, `chat_messages_channel_idx (channel_id, id)` (each channel's unread is a bounded 100-row probe; one per DM channel, at most one per member), `course_items_course_idx`, `timetable_slots_class_idx`, `attempts`' `(assessment_id, member_id, attempt_no)` key, and `assignment_submissions`' `(assessment_id, member_id)` key. `assignments` has only its primary key (no class column index), so every assignment count goes **through `assessments`** (`assessments_class_idx`, then `assignments_pkey`), never `FROM assignments WHERE class_id`. On the tiny dev tables the planner prefers a partial index (`class_members_account_idx`) for the member counts; on a large table it takes the class key, as the 200 000-row check shows. The hours query (H-T02s) reads the class's closed and cancelled sessions (`attendance_sessions_history_idx` or `attendance_sessions_class_idx`) and its groups by `class_groups (class_id, kind, name)`, every join naming the class (`TestOverviewHoursPlan`: no node reads another class's rows, custom and generic plans); its cost grows with the class's own sessions only (a few hundred a year). No new index. The grading figures reuse the gradebook (`grading.LoadBook`) so they agree with it by construction; the attendance, under-rate and quiz-hand-in figures are dedicated aggregates over the class's rows. **Measured** (`TestOverviewLargeClass`, local dev Postgres, 2026-11-21): 301 members, 33 closed sessions (9900 records), 13 assignments (3600 submissions), a 300-message class channel: 24 statements (the same as on a class with a handful of rows), **median 18 ms** (min 16, max 20 over 7 runs, HTTP handler included); the test fails over 1 s or when the count differs.

## Decisions (delegated; the controller may overturn)
1. **Grading figures come from the gradebook** (`LoadBook`), not a second definition: copies to grade, the quiz's mean and the column choice cannot drift from the grid. Cost: the gradebook's 9 statements per overview read; measured under 20 ms at 300 members here (the risk read, which also loads facts, measured 63 ms); acceptable on a screen opened once.
2. **"To grade" includes quizzes waiting for essay or code grading**, as the gradebook; the artboard's "copies" are then assignments plus those.
3. **Attendance counts active members' records only**, and the 70 % line uses the at-risk rule's rate and 4-session minimum over all closed sessions, so the students' list (UX4) and this card agree.
4. **A use of the join code** is a membership created (new or re-asked after a rejection); backfill approximated from memberships since the code's date.
5. **Room**: read from the timetable (the generated session's slot, and the class's most-used current slot); no schema change.
6. **`materials` is 0 until UX6**; **the discussion item has no thread title until UX3**; **no session title** exists.
7. **Todo order** is the artboard's (requests, closing assignments, discussion, draft labs), not a computed urgency across types.

## Tests
`internal/overview/overview_test.go` (database): see the list in the test file's header comments; summary: every part's figures against hand-computed fixtures (empty class, counts, unread against the chat's own totals, next session and room, the 8-session window and its order, late and under-70 counts against `risk.Absences`, to-grade against `grading.LoadBook`, last quiz, todo order and caps, the hours per type: `TestOverviewHours`), the hours query's plan (`TestOverviewHoursPlan`, as the application role, custom and generic plans, sequential scans discouraged), the authz matrix, an archived class, the privacy allow-list, the large-class statement count and timing. `internal/classes/join_test.go`: the counter (once per join, repeated taps, re-ask, approval, auto-approval upgrade, reset on a new code). `internal/server/server_test.go`: the route's access class.

## Known limits
- No session title, no session-to-material link and no thread title yet (see decisions 6): the web draws "Séance {number}", hides "Supports" at 0 and omits the thread line until their tasks.
- A hand-planned session has no room; the class has no room column. If the owner wants a class-level or session-level room that is not the timetable's, UX2-T02 (header) or UX5 must add a nullable `room` (the smallest place: `classes.default_room`) and an edit path; nothing here blocks it.
- `unread` counts the owner's chat only; an archived class is counted (the navigation total leaves archived classes out).
- A class over 2000 active members is read by the gradebook up to 2000 students (its own limit); the counts here are exact.
- The use counter of classes that existed before the migration is an approximation (see backfill).

## Phone class home and pinned sections (UX2-T04)
Web: `web/src/pages/ClassSectionNav.tsx`, `ClassOverview.tsx` (one column on a phone, `useIsPhone`: hero, join card, KPIs, "À traiter", chart), `ClassJoinCard.tsx` (Partager through the Web Share API, only on a phone whose browser has `navigator.share`; "Plein écran" is the phone's label of "Projeter"), `web/src/workspace/class-sections.ts`. Artboards `Mobile` and `MobileSections`.
- **Section nav:** on a phone the class page's tab row gives way to the kit's section bar: the four pinned sections and "Plus" (current when the section on show is not pinned). "Plus" opens the "Sections de la classe" bottom sheet: the ten sections as tiles, each with a one-line summary taken from the overview's `counts` (students "48 inscrits", discussion "4 nouvelles", Devoirs "12 à corriger" else "N devoirs", materials "N éléments", quizzes, TP), the badges of the tab row, the class settings row, and "Choisir les 4 sections épinglées". **No new query.** A section with no figure in the read (Annonces, Présence, Notes: the artboard's "2 publiées", "8 séances", "Non publiées") shows no summary line rather than an invented one; the artboard's "1 brouillon" for TP is `counts.labs` ("1 TP") since `counts.drafts` mixes quizzes, assignments and labs.
- **Pinned sections** are a per-account preference: `accounts.pinned_class_sections text[]` (migration `00122`; NULL = the default four: Aperçu, Étudiants, Devoirs, Discussion; CHECK of four), written by `PUT /app/me/pinned-sections {sections: [4 ids]}` (`authz.Professor`; exactly four distinct ids among the class tabs but `settings`, else `400 invalid_sections`; an impersonation is refused read-only), read back as `pinned_sections` on `/app/me`. The existing `PUT /app/me/preferences` only carries the language and theme (and sets `prefs_saved_at`), so it was not stretched; choosing sections does not touch `prefs_saved_at`. The web falls back to the default for an unknown or malformed saved value. Account RLS (`account_update`) is the ownership check.
