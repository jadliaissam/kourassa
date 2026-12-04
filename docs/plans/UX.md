# UX — The mockup redesign (frontend transformation)

**Status:** plan written 2026-11-20 by the controller, at the owner's request: "the final UI should be identical to the UI in this artifact, same exact fonts, colors, spacing, shapes… features/counters/sections present in the mockups and not implemented must be added with their backend… prepare/refactor any theme/components/utilities before starting on actual screens." Built local-first (rule 11). Every task follows `AGENTS.md` (controller, implementer, context-fresh reviewer) and ROADMAP §2.9. One task in flight at a time (rules 10, 14).

**Goal:** every professor screen matches its artboard on the Design canvas "Kourassa — Accueil de classe" (https://claude.ai/artifact/ACzJ3BvbpJFcnBMkNqzC6U), at 1440 px and 390 px, with real data. Every counter, section and action drawn there works. Screens without an artboard (student, admin, auth) take the same design language.

**Reference files:**
- `docs/ui-redesign/mockups/`: the 70 artboards, snapshot of 2026-11-20 (the canvas may change later: re-snapshot and diff before each milestone).
- `docs/ui-redesign/design-spec.md`: tokens, type, components and measurements, with the full color list in OKLCH.
- `docs/ui-redesign/screen-map.md`: each artboard, its current screen, and its gaps (V restyle, F frontend, B backend, ? to verify).

**Entry:** M10 is finished (T04b–T08, D16) and the dev server restarted.
**Exit:** UX13's checks pass. Every artboard has a screenshot pair (mockup and app) with no visible difference other than data. The e2e suite is green. There is a release note, and a tag once the owner says "deploy".

## Decisions (2026-11-20, delegated "safest rational option"; the owner may overturn any)
1. **The mockups are the visual source of truth**, to the pixel: font, size, weight, color, spacing, radius, border, icon and copy. When two artboards disagree (the canvas was drawn screen by screen), the more complete one wins and the choice is noted in the task's spec. Main's header, rail, search and bell apply to every desktop screen; the other artboards draw a reduced header.
2. **Fonts:** Inter (body), Space Grotesk (titles, figures), JetBrains Mono (codes), all self-hosted woff2 subsets with metric-matched fallbacks. This **supersedes the Poppins rule (Round 87)**. Arabic keeps Cairo (the mockups are French only).
3. **Navigation:** the collapsible sidebar becomes Main's **64 px icon rail**; phones get Mobile's **bottom nav**. The mockup rail has Classes, Calendrier, Statistiques and Carnet de notes. Cours and Grilles (the mockups' Course, Question bank and Rubrics screens) must stay reachable, and Statistiques and the cross-class Carnet de notes have no artboard. **Owner decision (2026-11-20, Q1):** the rail (and the phone bottom nav) holds **Classes, Calendrier, Cours, Grilles**, styled exactly like the mockup. Statistiques and the cross-class Carnet de notes are not built until they have artboards.
4. **Palette and elevation:** the mockups' warm neutrals and indigo accent `#4F46E5`, flat surfaces with borders instead of layered shadows. This **supersedes the smsgate look and palette (§2.7, Round 73)**. Colors stay OKLCH in `index.css` only (`tokens.test.ts`). The dark theme is derived (the mockups are light only; Main has a theme toggle) and checked for contrast.
5. **Sizes and breakpoints:** below 768 px, the phone patterns (bottom nav, app header with back, bottom sheets, sticky action bars, chip rows that scroll). From 768 px up, the desktop patterns (rail, panels), fluid as in the `expand: fill` artboards. Content sits in a `max-width: 1400px` column. This **supersedes Round 81's full-width rule** for professor pages.
6. **Copy:** the French text is the artboard's, verbatim, wherever the feature matches. The Arabic is drafted and reviewed by the owner (§2.7). The artboards' sample data (names, classes, numbers) is never shipped. A dev seed reproduces it for screenshots (UX0-T03).
7. **Features drawn are built** (owner, 2026-11-20), with their server part, inside the standing rules: `authz.Registry`, RLS and ownership, additive migrations, audit for sensitive actions, opt-in notification emails (2.9.12), the org time zone (2.9.13), bounded queries. A feature that would break an earlier owner decision is listed in the task and decided by the controller: the mockup wins unless privacy, grade integrity or a student's data rights are at stake, in which case the owner is asked.
8. **Class settings move** from the Overview into a **"Réglages" tab** (the last tab, pushed to the end as drawn). The Overview becomes the dashboard.
9. **Question kinds:** the editor draws 8 kinds; the app has 11 (plus matching, ordering and word bag). All 11 are kept, in the same card style. No feature is removed.
10. **AI generation** covers the kinds drawn in its steppers (single, multiple, true/false, numeric, short, cloze, essay, code). This **supersedes M10 decision 8** (AI kept to 5 kinds). Matching and ordering stay out of AI.
11. **Annotations on submitted PDFs** ("Votre annotation", Grading): a lazy PDF viewer chunk (outside the shell budget) with page-anchored comments stored per submission version and shown to the student with the feedback. This is the largest single gap. It is its own task (UX9-T04s, T05) and can be deferred by the owner without blocking the rest of the screen (general and per-criterion comments still work).
12. **Calendar "Planifier" and "Permanence de bureau":** Planifier offers "Séance" (existing) and **"Permanence"**, a new professor event (one-off or weekly, a room, optional classes it is shown to). Office hours appear in the professor's calendar, the iCal feed and the chosen classes' student calendars.
13. **Rubrics "Importer" and "à partir d’un modèle":** Importer copies a rubric from a course shared with you (M10-T04) or a CSV (criterion, level, points, description). Templates are three built-in rubrics per language, never stored per user until copied.
14. **The weekly summary email** ("Résumé hebdomadaire") is opt-in (2.9.12): Monday 07:00 org time, with to-grade counts, the week's sessions and deadlines, and no grades in the body.
15. **Discussion additions:** reactions, pins and "marked as answer" are visible to the class. Typing and online presence are ephemeral socket state, never stored. Search returns only what the searcher can already read. Reporters stay anonymous to the class, as today. "Read-only 24 h" is a mute with an end time.
16. **Order with M10 (owner decision, 2026-11-20, Q2): finish all of M10 first** (T04b, T04c, T07, T08 and the `v1.7` release), then UX0 → UX13. Before UX0 starts, re-snapshot the canvas and diff it against `docs/ui-redesign/mockups/`, and add M10-T04c's sharing screens to UX13's restyle list (they have no artboard).
17. **Process economy (Round 95):** a UI-only screen task uses the implementer's checks plus the visual comparison. Every `…s` (server) task gets the context-fresh reviewer (data, authz, migrations). Models (owner, 2026-11-19): Opus for the server tasks and the foundation (UX0-T01, T04, T05), Sonnet for the screen tasks once the kit exists.

## Definition of done
**Every screen task:**
1. **Visual match.** `make ux-compare SCREEN=<Artboard>` (UX0-T02) renders the artboard and the app route at 1440×900 and 390×844, with the seed of UX0-T03. Layout, type, color, spacing, radii and icons match. Only data may differ. The pairs are saved under `docs/ui-redesign/shots/<task>/`, and the controller looks at them before marking the task done.
2. **Completeness.** Every element of the artboard is present and works, or is listed as deferred with the task that brings it. Features of the current screen that the artboard lacks are kept, placed in the artboard's patterns, and listed in the task notes.
3. **States.** Loading skeletons in the final layout; empty, error and read-only (archived class, impersonation) states in the same language.
4. **Languages and themes.** French copy as drawn, Arabic drafted, RTL checked by screenshot, dark theme checked.
5. **Kit only.** No raw colors or new one-off styles in pages. Anything new goes into `web/src/ui/` with a gallery entry (`/dev/kit`).
6. **`data-testid` everywhere** (§2.7). Existing ids are kept when the element survives; otherwise the e2e tests are updated in the same task.
7. **Accessibility.** Names on icon buttons, visible focus, 44 px touch targets on phones, text contrast ≥ 4.5:1 (test), keyboard paths for drag and drop.
8. **Checks.** `npm run lint`, `typecheck`, `test`, `budget`, and `make e2e-local` for the touched journeys.

**Every server task (`…s`):** spec first in `docs/specs/<area>.md`; additive migration (number reserved by the controller; next free is 00122, see STATUS.md); routes in `authz.Registry`; RLS and ownership, with tests from another org and another professor; audit for sensitive actions; bounded, keyset-paginated reads with no N+1; `go test ./...` green; context-fresh reviewer.

## UX0 — Foundation (before any screen)
Each task leaves the app working. After T01, every screen already shows the new colors and fonts.

- **UX0-T01 Tokens and fonts.** `index.css`: the design-spec aliases (light + derived dark: canvas, surface, surface-muted, surface-subtle, border, divider, border-strong, fg, fg-secondary, fg-muted, accent and its family, success/warning/todo/danger families, avatar and category palettes, projection), radii, the type-scale utilities (`text-title-1` …) and the elevation tokens (flat). Fonts: self-hosted Inter (400–700), Space Grotesk (500–700) and JetBrains Mono (500, 700) Latin subsets with metric-matched fallbacks; Poppins removed; Cairo unchanged. Tests: `tokens.test.ts` kept (OKLCH, palette in one file), a new contrast test (text/background pairs in both themes ≥ 4.5:1, 3:1 at 24 px+), font files within budget. ROADMAP §2.7 is amended (decisions 2, 4, 5). Accept: the gallery shows every token in both themes; the app builds and all tests pass (snapshots that assert old classes updated); bundle CSS within budget.
- **UX0-T02 Visual comparison harness.** `docs/ui-redesign/render.mjs` (Playwright, already a dev dependency of `e2e/`): renders an artboard by substituting `{{accent}}`, dropping the canvas runtime and fixing the viewport to its `$preview`. `scripts/ux-compare.sh` + `make ux-compare SCREEN=… ROUTE=…`: logs in as the seeded professor, screenshots the route at 1440 and 390 (and the RTL and dark variants on request), and writes side-by-side PNGs. A `docs/ui-redesign/README.md` explains how. Accept: Main and MAssignment render identically to the canvas (checked by eye once); one command produces a pair.
- **UX0-T03 Demo seed matching the mockups.** `make seed-ux`: the org "Université Hassan II — FS", professor N. B., the classes and courses drawn ("L3 Informatique — Algorithmique" with 48 students and its sessions, materials and quizzes; "Administration et optimisation des bases de données — GI2" with 38 students and its assignments, labs and gradebook), and the drawn names, groups, grades, chats and reports, so the comparisons show the same numbers. Dev only (refused in production, like `make seed`). Accept: the seeded screens show the artboards' figures where the feature exists.
- **UX0-T04 Kit primitives, restyled.** Button (primary, dark, secondary, ghost, danger-text, danger-outline, on-dark; sm 34, md 40, lg 48), IconButton (36, 44), Input and Field (h42, label above, counter), SearchField (filled, bordered, header with `⌘K` Kbd), Textarea (+ Markdown toolbar), Checkbox, Radio, Select, Menu, Badge/StatusPill (the tones of §1.2, dot), Avatar (sizes, tones by stable hash, stack "+8"), Tabs (underline, counts, end tab, horizontal scroll), Card/Panel (r14/16/18, dashed), Kbd, the Icon set (+ the 43 icons the mockups use that the app lacks; sizes 13–22). The existing APIs are kept where possible, so pages restyle without edits. Accept: gallery entries with every variant; component tests; no page broken (lint, tests, e2e smoke).
- **UX0-T05 Kit additions.** Switch, SegmentedControl, FilterChip and ChipRow (scrolling on phones), RadioCard/OptionRow, StatCard and its grid, ProgressBar (+ stacked), ListRow (entity and item variants), SelectionBar, Stepper, InfoBanner, CodeChars, DayBadge, Pagination ("1–10 sur 36", "12 sur 38 · Afficher tout"), EmptyState restyle. Accept: gallery and tests as above.
- **UX0-T06 Overlays, phone patterns and layout.** Dialog (restyled Modal), BottomSheet (grabber, scrim, focus trap, swipe-free close button), MobileAppHeader, StickyActionBar, MobileBottomNav, PageHeader and Breadcrumb restyled, the page container (max-width 1400, paddings), `useIsPhone()` on the 768 px split (D5). Accept: the gallery's demo pages (`/dev/shell`) show a desktop and a phone page built only from these.
- **UX0-T07 Data display.** DataTable restyle (sortable header, selection column, sticky first column, row action menu, footer), hand-rolled charts (BarChart, Histogram, HBarList, RingTimer) in a lazy chunk if over 5 KB, keeping the "no chart library" rule. Accept: gallery; the bundle report shows the chunk.
- **UX0-T08 Formatting utilities.** `formatNumber`, `formatPercent`, `formatGrade`, `formatShortDate`, `formatRelative`, `formatDuration` and `formatBytes` in fr and ar, all in the org time zone; `initials` and `avatarTone`. Reuse or replace the scattered helpers, without changing what existing screens print unless the mockup prints it differently. Accept: unit tests with the mockups' strings ("14,6", "87 %", "jeu. 19 nov.", "il y a 2 h", "dans 1 j 4 h", "1,2 Mo").

## UX1 — Shell
- **UX1-T01 Header, rail and phone navigation.** ProfessorShell on the new AppShell: Main's header (logo tile, org switcher button, a search slot, language as text, theme, bell with dot, avatar menu), the rail (D3), and the bottom nav and app header on phones. Admin and student shells take the same header and their own nav (students keep their tab bar, restyled). Accept: Main's frame matches at 1440 and Mobile's at 390; the sidebar code and its stored state are removed; e2e navigation green.
- **UX1-T02s Global search, server.** `GET /app/orgs/{org}/search?q=` for the professor: students (name, email, Apogée), assignments, quizzes, labs, materials and classes they own; 3+ characters; 5 per kind; ranked prefix-first; trigram index if needed (migration); authz and RLS tests; no cross-org leak.
- **UX1-T02 ⌘K search.** The header field and ⌘K/Ctrl K shortcut, a results popover grouped by kind, keyboard navigation, recent queries (local only). On phones, a search page.

## UX2 — Class home
- **UX2-T01s Class overview read.** `GET …/classes/{id}/overview`: tab counts (unread, students, pending requests, to grade, materials, quizzes, drafts), the next session (+ linked materials count), the KPIs, attendance per session (last 8) and the alerts, the "À traiter" items, and the join code's creation date and use count (migration: `classes.join_code_created_at`, `join_code_uses`, incremented on a join). One query per part, bounded.
- **UX2-T02 Class header, tabs with counts, Réglages tab** (D8). The settings cards are moved unchanged.
- **UX2-T03 Overview dashboard** (Main): hero, KPIs, chart, "À traiter", join card.
- **UX2-T04 Phone class home** (Mobile, MobileSections) + pinned sections (a preference; server part folded in if it is one column).

## UX3 — Discussion
- **UX3-T01s Reactions, replies, pins, accepted answer** (migration, events, data rights: purge with the message).
- **UX3-T02s Typing and presence** (socket events, no storage; the hub's per-channel presence count).
- **UX3-T03s Search, jump to a message, shared files.**
- **UX3-T04s Moderation v2:** reason enum, read-only until, warn by DM, dismiss, author history, semester stats, recent decisions (audited).
- **UX3-T05 Discussion screen** (3 columns, bubbles, composer, reactions, pins, answers, details panel).
- **UX3-T06 Search and reports review screens** (DiscussionSearch, DiscussionReports).
- **UX3-T07 Phone discussion** (MobileDiscussion, MobileChat, MobileSearch, MobileReport, MobileReportReview).

## UX4 — Students
- **UX4-T01s Roster aggregates and bulk actions** (attendance %, provisional average, participation, flags, filter counts; bulk group add, points, mute, remove, message; audited).
- **UX4-T02 Students list** (groups sidebar, filters, table, selection bar, row menu, pagination, drag to a group).
- **UX4-T03s Import v2** (XLSX, groups from a column with creation, invite the new students, remove the students absent from the file; dry-run summary).
- **UX4-T04 Import dialog** (StudentsImport).
- **UX4-T05s Student profile read and reminder** (alert, progress, activity, discussion stats, per-group rates; "Envoyer un rappel", audited).
- **UX4-T06 Student profile** (StudentProfile).
- **UX4-T07 Phone students** (MobileStudents, MobileStudentActions, MobileStudentProfile).
- **UX4-T08 Risk flags as icons** (owner request, 2026-11-21; `web/src/pages/RiskFlags.tsx`). The at-risk list no longer prints each flag's text inline ("Absences non justifiées : 4 (seuil : 2)", "Présence de 53,3 % sur 15 séances (seuil : 60 %)", the "Enregistrements en cause" groups Amphi/TD1/TP1). Each flag kind becomes a meaningful icon (absences, low attendance, and one per other flag kind; severity shown by tone, not by text), and the full sentence moves into a tooltip that also opens on keyboard focus and tap (phone), with an `aria-label` carrying the same text so screen readers and tests still read it. The row keeps the student's name and email, and the groups that cause the flag stay available in the tooltip. Same data, same order, no backend change; fr and ar copy reused; data-testids per icon (`risk-flag-<kind>`); RTL-safe; unit tests for tooltip content and a11y. Standalone web task (kit Tooltip from UX0), can run any time after UX3.

## UX5 — Presence and sessions
- **UX5-T01s Attendance automation** (auto-open and auto-close per class; owner 2026-11-22: org closed days and breaks left out for now; the "to verify" flag, check-in method if not stored, mark the rest absent).
- **UX5-T02 Presence page** (Presence).
- **UX5-T03 Live session and projection** (Session, SessionProjection).
- **UX5-T04 Phone presence, remote and slot sheet** (MobilePresence, MobileSession, MobileSlot).

## UX6 — Course and supports
- **UX6-T01s Supports aggregates and bulk release** (class progress, students who opened nothing, show/hide all, release notification switch, PDF page count and video duration if missing).
- **UX6-T02 Supports** (Supports, MSupports).
- **UX6-T03 Course content editor** (CourseContent: outline, chapter editor, live preview, autosave, add tiles, drag and drop).
- **UX6-T04 Course tabs and linked classes; phone course** (MCourseContent).
- **UX6-T06s Import sections and chapters from pasted text, server** (spec `docs/specs/courses.md` "Import from pasted text"; both levels, preview with `dry_run`, always appended last, no migration; Opus implementer, Opus reviewer).
- **UX6-T07 Import dialog and LLM prompt** (course and section level, preview, the system prompt to copy in fr/ar; Sonnet, after T06s).

## UX7 — Question bank and AI
- **UX7-T01s Bank counts and uses** (by kind and tag, never-used filter, uses in the list).
- **UX7-T02 Question bank** (QuestionBank, MQuestionBank).
- **UX7-T03 Question editor** (QuestionEditor, MQuestionEditor; desktop/phone preview; "Créer et ajouter une autre").
- **UX7-T04s AI generation options** (sources: topic and pasted text; style examples; level; language; tags; explain; cite the source; avoid duplicates; progress and cancel; auto-discard count).
- **UX7-T05s AI drafts quality** (status, automatic checks, cited source, regenerate one).
- **UX7-T06s AI for cloze, essay and code** (D10).
- **UX7-T07 Generate dialog** (QuestionGenerate, MQuestionGenerate).
- **UX7-T08 Drafts review** (QuestionDrafts, MQuestionDrafts).

## UX8 — Quizzes
- **UX8-T01s Quiz stats** (list stats and KPIs; results: median, duration, under 10, histogram bins, success per question; sequential navigation if missing).
- **UX8-T02 Quizzes list** (Quizzes, MQuizzes).
- **UX8-T03 Quiz builder** (QuizDetail, MQuizDetail).
- **UX8-T04 Quiz results** (QuizResults, MQuizResults).

## UX9 — Assignments and grading
- **UX9-T01s Assignment stats, reminders, late penalty** (class rule, applied and shown).
- **UX9-T02 Assignments list with quick create** (Assignments, MAssignments).
- **UX9-T03 Assignment page** (Assignment, MAssignment).
- **UX9-T04s PDF annotations** (D11).
- **UX9-T05 Grading screen** (Grading, MGrading; PDF viewer chunk, annotations, rubric aside, penalty).

## UX10 — Labs
- **UX10-T01s Lab stats** (list, per exercise, median time, drafting state).
- **UX10-T02s Live lab tools** (help requests, inactivity, auto-unlock threshold, message to the room, progress projection).
- **UX10-T03 Labs list and lab page** (Labs, Lab, MLabs, MLab).
- **UX10-T04 Live lab page + the student's help button** (LiveLab, MLiveLab).

## UX11 — Gradebook
- **UX11-T01s Gradebook aggregates and rules** (KPIs, validated, exclude a column from the averages, the "average of both" rattrapage mode, automatic publication, publish readiness).
- **UX11-T02 Gradebook grid** (Gradebook).
- **UX11-T03 Settings, publish and add-column** (GradebookSettings, GradebookPublish, GradebookAddColumn).
- **UX11-T04 Phone gradebook** (MGradebook, MGradebookSettings).

## UX12 — Calendar, classes, rubrics, account
- **UX12-T01 Calendar** (month, week, agenda, filters, grouping, aside; Calendar, CalendarWeek, MobileCalendar).
- **UX12-T02s Office hours** (D12).
- **UX12-T03s Classes summary and class reuse** (aggregates; clone an archived class into a new one).
- **UX12-T04 Classes list** (Classes, MClasses).
- **UX12-T05s Rubric uses, import, templates** (D13).
- **UX12-T06 Rubrics list and editor** (Rubrics, RubricEditor, MRubrics, MRubricEditor).
- **UX12-T07s Weekly summary and display name** (D14).
- **UX12-T08 Account** (Account, MAccount).

## UX13 — Screens without an artboard, and the release
- **UX13-T01 The student app** in the design language (shell, class page, materials, quiz attempt, labs, grades, chat, check-in), with no feature changes.
- **UX13-T02 Admin, auth and public pages** in the design language.
- **UX13-T03 Release:** re-snapshot the canvas and diff it; a full comparison pass over the 70 artboards; `make e2e-local`; a release note with the before/after pairs; tag on deploy.

## Size
UX0: 8 tasks; UX1–UX13: about 65 (25 server). At ≤ 1 day each, one at a time, this is the largest milestone so far. The order above puts each screen's server work right before its screen, so every merge is deployable (rule 2).
