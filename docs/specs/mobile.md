# Mobile app (Android)

The Kourassa Android app: Kotlin and Jetpack Compose on the smsgate app's
stack, the same Go API and the same WebSocket as the web, and every web
feature for students, professors and the platform admin. Product spec and
roadmap (milestones MA0 to MA10, decisions D1 to D15): the owner's validated
document "Spec: Kourassa Android app" (2026-12-21). Code: `android/`.

## Server side (MA0, v2.27.0)

### Native Google sign-in

The web's Google flow is a browser redirect. The app instead gets a Google ID
token from Android's Credential Manager ("Sign in with Google") and posts it.

| Route | Behaviour |
|---|---|
| `GET /public/auth/providers` | Adds `google_native`: true when the routes below are registered. |
| `POST /public/auth/google/nonce` (Public) | `200 {nonce}`: valid 10 minutes, accepted once. Stateless until used: 8 bytes of expiry and 16 random bytes, then an HMAC-SHA-256 keyed from `GOOGLE_CLIENT_SECRET`. Limited by `GOOGLE_START_RATE_PER_MIN` per IP. |
| `POST /app/auth/google/native` (Public) `{id_token, nonce, invite_token?, join_code?, locale?}` | Verifies the token like the callback (signature with Google's keys, issuer, audience = `GOOGLE_CLIENT_ID`, expiry), plus: its `azp` is one of `GOOGLE_ANDROID_CLIENT_IDS`, its `nonce` claim equals `nonce`, and that nonce is a valid unspent one. Then the web callback's rules unchanged (`googleLogin`, or `googleInvite` with an invite token): `200 {account}` and the session cookie; a refusal is `403` with the web's `google_*` code; a bad token or nonce `401 google_failed`. Shares the login's per-IP failure limit. |

Registered only when Google is on and `GOOGLE_ANDROID_CLIENT_IDS` is set. The
Android OAuth client is created in the same Google Cloud project as the web
client (package `online.kourassa.app` and the release key's SHA-1); the app
requests tokens for the web client id (`serverClientId`).

The app keeps the web's session: OkHttp stores the session cookie (encrypted
on the phone), and requests without an `Origin` header pass the API's origin
check, so REST and `/app/ws` work unchanged.

### Push notifications

`push_devices(token PK, account_id → accounts ON DELETE CASCADE, platform,
app_version, locale, created_at, last_seen_at)`, migration `00188`: a platform
table without RLS (like `account_emails`), read and written only through the
account's own routes and the push job. A student purge and a merge drop the
rows with the account.

| Route | Behaviour |
|---|---|
| `PUT /app/me/push-device` (Self) `{token, platform: "android", app_version?, locale?}` | `204`. The token moves to the account that registers it last; an account keeps its 10 newest devices. `400` for an empty, long or non-ASCII token or another platform. Refused under impersonation. |
| `DELETE /app/me/push-device` (Self) `{token}` | `204`; removes the token only if it is this account's. |
| `GET /public/app/android` (Public) | `{min_version, download_url, push, google_native}` (cacheable 5 minutes). |

`notify.Tell` (every producer's last step) queues one `push.notify` job
(query `EnqueuePush`, in the producer's transaction, 3 attempts) for the
recipients that have a device, and nothing otherwise. The job sends one FCM
HTTP v1 data message per device, `{type: "notification", kind}` with high
priority and a day to live: never a name, a grade or a text. The app reads the
bell (`GET /app/notifications`) over HTTPS to show it. A token FCM rejects
(404, `UNREGISTERED`) is deleted; the job retries only when no device could be
reached for another reason.

Settings: `FCM_CREDENTIALS_JSON` or `FCM_CREDENTIALS_FILE` (both empty: no
push; the job then completes without sending), `FCM_ENDPOINT`,
`PUSH_TIMEOUT`, `PUSH_KINDS` (`all`, `none`, or a list of kinds).

### App version

`ANDROID_MIN_VERSION` (default `0.0.0`): an older app asks to update.
`ANDROID_DOWNLOAD_URL` (default
`https://github.com/jadliaissam/kourassa/releases/latest/download/kourassa.apk`):
the APK of the latest GitHub release.

### App Links (v2.28.0)

`GET /.well-known/assetlinks.json` lists the app (`online.kourassa.app`) and
the SHA-256 fingerprints of its signing certificate from
`ANDROID_CERT_SHA256` (comma-separated `AA:BB:…`); 404 when unset. With it,
Android opens these web links in the app: `/join?code=` and `/signup?code=`
(class link and QR code), `/reset#token` and `/verify-email#token` (emails).
Professor invitations (`/invite`) stay on the web.

### Install prompt (v2.28.0)

- The landing page has a card "Kourassa sur Android" with a download button.
- Every signed-in web page ends with a small footer offering the app, with
  "Télécharger l'application" and "Je l'ai déjà". Not shown during an
  impersonation.
- "Je l'ai déjà" calls `PUT /app/me/app-installed {installed: true}`
  (Self; `{installed: false}` clears it). It sets `accounts.app_installed_at`
  (migration `00189_app_installed.sql`, the first date stays) and `/app/me`
  answers `app_installed: true`: the footer is gone on every device. The app
  sends the same call after each sign-in, so its users never see the footer.
- The download address is `ANDROID_DOWNLOAD_URL`
  (`GET /public/app/android`; the web keeps it only when it is `https://`),
  by default `https://github.com/jadliaissam/kourassa/releases/latest/download/kourassa.apk`:
  GitHub serves the APK of the newest release there, so the link never
  changes. Releases are made by CI (`android-release`, tag `android-v<version>`).

### Tests

`internal/auth/google_native_test.go` (sign-in and link, nonce spent once,
nonce mismatch, foreign `azp`, forged and expired nonces, refusals, off
without an Android client), `internal/push/push_test.go` (device routes,
moving and trimming, impersonation, the public settings, `Tell` queues only
for devices and the job drops invalid tokens, `PUSH_KINDS`),
`internal/push/fcm_test.go` (request shape, token errors).

## The app (MA1, MA2)

Code in `android/`; version in `android/version.properties`, shown discreetly
in a corner of the sign-in and account screens.

### Sign-in and spaces (MA2, app 0.2.0)

- Signed out: email and password, Google (Credential Manager, when the
  server and the build have a client id), forgot and reset password, and a
  student's signup from a class code (typed, or from the join link).
- New students confirm their address with the 6-digit code (or the emailed
  link) before anything else.
- Signed in: the session cookie is kept encrypted (Android Keystore) and the
  account cached, so the app opens offline. One shell per space with a
  bottom bar on phones and a rail from 600 dp: students (Today, Classes,
  Calendar, Discussion, Me), professors (Home, Classes, Courses, Calendar,
  More), platform admins (Home, Institutions, Professors, Journal, More).
  Sections not built yet say so and open their web page.
- Account: name, institution switcher, theme, language (also saved to the
  account), colours, sign out.
- When the server's `ANDROID_MIN_VERSION` is above the app's, the app asks
  to update (download link from the server).

### Remote Config (Firebase)

Three parameters, changed in the Firebase console without a release:

| Key | Value | Applies |
| --- | --- | --- |
| `base_url` | `https://host` (no path) | next cold start (the session belongs to one host) |
| `primary_color` | `#RRGGBB` | live |
| `secondary_color` | `#RRGGBB` | live |

The colours make the default theme ("Couleurs de Kourassa" in Settings): each
is turned into a 50–950 scale with the same curve as the built-in presets
(`SeedScale`, same math as `android/scripts/gen-theme.mjs`). A value that is
invalid, too grey, or whose text would not be readable (WCAG AA, light and
dark) is ignored and the built-in value stays. The last good values are kept
on the device. A build without `google-services.json` uses the built-in
values. App Links only cover the build's own host (`kourassa.serverUrl`), so
a new `base_url` on another host opens links in the browser until a new build.

### Real time and push (MA3, app 0.3.0)

- **Socket:** one WebSocket to `/app/ws?v=1` (the web's protocol,
  [realtime.md](realtime.md)) while the app is visible and signed in; closed in
  the background. Reconnects from 1 s to 30 s with jitter; after a drop it
  resumes from the last seq per topic and refetches what a `resync` names;
  4401 signs out. Code: `realtime/Realtime.kt`, rules in `RealtimeState.kt`.
- **Bell:** the top bar of the student and professor spaces shows the
  unread count (`GET /app/notifications/unread-count`, refreshed on
  `notification.created`, `notification.read`, a resync or a reconnect). The
  list (`GET /app/notifications`, 20 a page) uses the web's sentences
  (`notifications/NotificationText.kt` mirrors `notification-kinds.ts`);
  opening an item marks it read; "Tout marquer comme lu". An impersonation
  reads only. The platform admin has no bell.
- **Push:** after each sign-in the phone's FCM token is registered
  (`PUT /app/me/push-device`) and removed before sign-out. A push is a data
  message `{type: "notification", kind}`: in the background the app reads
  the newest unread notification over its session and shows it in the tray
  (channel "Notifications"); tapping it opens the list. The permission is
  asked once on Android 13+. Needs `google-services.json` in the build and
  `FCM_CREDENTIALS_JSON` on the server.

### Student space, part 1 (MA4a, app 0.4.0)

- **Today:** what is open now (quizzes, labs, with their end), the next
  7 days from the calendar, then the classes.
- **Classes:** the list (pending and read-only shown), and the class page:
  announcements (Markdown), materials (sections, chapters, items; a page
  item is read in the app, a link, file or video opens outside; "Marquer
  comme terminé"), grades (final, categories, columns, statuses) and the
  course syllabus. The class's other tabs open on the site until MA4b.
- **Calendar:** four weeks as an agenda, grouped by day in the class's
  zone, with previous and next windows.
- Screens refetch on the socket's events (the web's invalidations) and keep
  the last value on screen while they reload.
- Markdown: CommonMark with GFM tables, strikethrough and task lists, drawn
  natively; raw HTML is dropped; only http(s) and mailto links open.

### Student space, part 2: attendance (MA4b, app 0.5.0)

- The class page's "Présence" tab: the absence count against the class's
  limit, and each open session of the student's groups with their record or
  the check-in.
- Check-in (`POST /app/attendance/check-in`, one credential): scan the
  projector's QR code with Google's code scanner (no camera permission), or
  type the 6-character code. The QR code opened as a link
  (`/c/<session>#t=<token>`, an App Link) checks in at once once signed in.
  A random id per phone goes with it (`device`, the professor's "same
  device" flag). Errors use the web's words; 429 shows the wait.

### Student space, part 3: assignments (MA4c, app 0.6.0)

- The class page's "Devoirs" tab: the assignments with their due date (the
  student's extension when later) and whether they handed in.
- One assignment: the instructions (Markdown), the text (50,000 characters
  at most) and up to 5 files of 10 MB, saved with
  `PUT …/assignments/{id}/submission {rev, text_md, file_ids}`. Files are
  picked with the system picker and uploaded as the web does (signed by
  `POST /app/files`, sent straight to the bucket without cookies). Closed
  after the due date, in a read-only class and during an impersonation.

### Student space, part 4: quizzes (MA4d, app 0.7.0)

- The class page's "Quiz" tab: open and coming quizzes (window, time limit,
  attempts left, the student's extension), Start or Resume, then the results
  (score on 20 once released, the professor's override, excused, waiting for
  grading) and "Revoir mes réponses" when the review is open.
- Taking an attempt (`POST …/quizzes/{qid}/attempts`, `GET /app/attempts/{id}`):
  every question kind (single, multiple, true/false, numeric, short text,
  essay with its word limit, code, word bag, cloze, matching, ordering), a
  question map with free navigation, forward only when sequential, and the
  timer on the server's clock (its `server_time` plus the time passed on the
  phone).
- Answers are saved only over the socket, as the web's `quiz/autosave.ts`:
  `attempt.answer_save {attempt_id, question_id, rev, answer}`, acked with
  the stored rev (`Realtime.request` matches the ack by id). One save per
  question in flight; a higher stored rev sends this phone's answer again
  above it; sequential_locked, invalid_answer and too_many_words put the
  server's answer back; attempt_closed ends it; anything else retries every
  2 s and when the socket comes back. Unsaved answers are kept in the app's
  preferences until the submit, so a restart loses nothing.
- Submit: waits for every save (15 s), then `POST /app/attempts/{id}/submit
  {revs}`, again on 409 unsaved_answers (3 tries). After the deadline the
  answers are frozen and the submit sends no revs.
- Review (`GET …/quizzes/{qid}/review`): per attempt, each answer, the points
  and the professor's comment, and the right answers in "key" mode.

### Student space, part 5: polls (MA4e, app 0.8.0)

- The class page's "Polls" tab (`GET /app/me/classes/{id}/surveys`): the open
  polls with their closing date, answered, draft or to answer, anonymous.
- One poll (`GET …/surveys/{sid}`): a new poll opens on its form; otherwise
  the status, Answer again (or Continue the draft) and the student's sent
  responses, each editable when the poll allows it.
- The form runs page by page as the web's SurveyRunner: the show/hide rules
  of pages and questions (`all`, `any`, equals, in, contains, is_empty,
  gt…, numbers compared as numbers), every question kind (short and long
  text, number, e-mail, URL, phone, date, time and date-time with the system
  pickers, single and multiple choice with "Other" and exclusive options,
  dropdown, yes/no, rating, slider, Likert grid, ranking, statement), the
  defaults, and Next asking for the page's required questions. The body
  holds the shown, non-blank answers, numbers as numbers (`PUT …/draft`,
  `POST …/responses`, `PUT …/responses/{rid}`); the server checks the rest
  and its refusals (`error.fields`, now kept on `ApiResult.HttpError`) show
  under each question, on the first page that has one.

### Student space, part 6: justifications, points, labs (MA4f, app 0.9.0)

- Attendance tab: "Mes absences et retards" (`GET …/justifications`), each
  record's justification state and the professor's note, and Justify (a note
  of 1,000 characters and/or a PDF or picture of 5 MB, purpose
  `justification`; `POST …/justifications {session_id, note, file_id}`).
- Points tab, shown only when the class has points on: the total and its
  lines, the six badges (earned with their date, or to earn with their
  rule), and the leaderboard when the professor turned it on (join or
  leave, rank, points, top 10).
- TP tab: the labs with their due date (the student's reopening), live or
  closed; one lab with its documents, the room message, the "not present"
  notice, each exercise with the professor's quick feedback and the answer
  (text and up to 5 files of 10 MB, `PUT …/exercises/{eid}/submission
  {rev, text_md, file_ids}`; 409 submission_changed reloads the lab and
  keeps the draft), and in a live lab the help request (exercise, a line
  for the professor, withdraw).
- Live refresh also listens to `engagement.*`, `justification.*`,
  `survey.*` and every `attendance.*` event.

### Student space, part 7: presentations, projects, PhD (MA4g, app 0.10.0)

- Exposés tab (`GET …/presentations`): the presentations assigned to the
  student, with the date, room and status. One presentation: the group (the
  student marked), the status and its motif, a status change (motif of
  1 to 500 characters for cancelled and excused; `PUT …/status`), the
  student's own marks once the professor publishes them, and the files
  (open, add with purpose `presentation_resource` while uploads are open,
  remove one's own).
- Files open with the session: `FileOpener` downloads a file through the
  app's own HTTP client (cookie included; a download route redirects to a
  signed URL), keeps it in the cache (`open/`, 50 MB at most) and hands it
  to another app through a FileProvider with a read grant. Material files,
  assignment, lab and presentation files, project and PhD report files.
- Classes tab: after the classes, "Mes projets" and "Mon doctorat" when the
  student has any. A project (`/app/me/projects/{id}`): overview (what is
  due: a revision asked, a first report, late milestones; the milestones'
  progress; the next meeting), plan (milestones with their status, which
  the student may change), meetings (agenda and minutes), reports (versions
  with their files and the supervisor's feedback; a new version: a note and
  1 to 5 files, purpose `project_report`) and details. The project's
  discussion comes with the chat (MA5).
- A PhD record (`/app/me/phd/{id}`): the thesis, its stages, the yearly
  reports (submit, edit until reviewed; PDF or DOCX, purpose `phd_report`),
  publications and conferences (add, edit, delete one's own), comments and
  the history.

### Chat (MA5, app 0.11.0)

- Chat tab (students): each active class with its discussion and the
  private message to the professor (made on first use, `POST …/chat/dms`),
  then the projects' discussions, each with its unread count; the tab's
  badge is `GET /app/chat/unread`'s total, read again on every `chat.*`
  event. The class page has a "Discussion" tab (class channel and private
  message) and a project a "Discussion" tab.
- A conversation (`chat/Conversation.kt`) keeps the log in id order (UUIDv7
  ids sort as strings): the newest page, older pages on scrolling up, the
  catch-up `?after=` on `chat.message`, a reconnect or a resync; the extras'
  events applied in place (`chat.deleted`, `chat.message_reaction`,
  `chat.reaction_mine`, `chat.message_pinned`, `chat.message_answered`);
  `chat.typing` shown 5 s (never one's own), sent at most once per 3 s over
  the socket; the read mark (`PUT …/read`) 1 s after the newest message of
  another is in view, forward only.
- Sending: each message gets a client_id and waits in a queue kept on the
  phone (prefs `chat_queue`) until the server acks it; a network failure, a
  5xx or a rate limit leaves it queued and it goes again on reconnect, in
  order (a resend is safe: the server dedupes on client_id); any other
  refusal marks it "Non envoyé" with Retry and Discard. Replies (quote),
  attachments (purpose `chat_attachment` with the channel), long-press
  actions: react (the class's emoji set), reply, copy, delete one's own,
  report (kind and details, class channel, not one's own). The pinned
  messages show as a banner with their list.

### Professor classes (MA6a, app 0.12.0)

- Home (`GET /app/classes/summary` with the classes for their titles):
  active classes, students, copies to grade, sessions this week; each active
  class as a card with its students, pending requests, copies to grade and
  today's or next session. Classes: every class with the Active, Archived and
  All filter.
- A class (`/app/classes/{id}`) has the tabs Overview, Students, Attendance,
  Announcements, Discussion, Students to follow, Settings and More (the web
  page, for what later milestones bring).
- Overview (`GET …/overview`): the next or live session with "Launch" or
  "Resume" the call, the four numbers, the join code and its state, the
  attendance rate of the last sessions and the teaching hours by type.
- Students: join requests to accept (one or all) or refuse
  (`POST …/members/approve|reject`), then the active students with search,
  group filter, net participation and risk flags; a tap gives +1 / −1
  (`POST …/participation`), a private message (`POST …/chat/dms`) and remove
  (`POST …/members/{id}/remove`, confirmed).
- Attendance: the open and planned sessions with Open, Live, Projector,
  Close (confirmed: absentees are marked absent), Delete and Cancel (reason
  required); "Start now" (group, minutes, late after); the past sessions.
  Live (socket `attendance.roster`, patched by `attendance.roster_update`,
  read again on reconnect): counts, filters, search, "Mark present"
  (`POST …/mark`) and corrections with a reason (`PUT …/records/{member}`).
  Projector (socket `attendance.projector`): the QR of `url` (ZXing, drawn
  on the phone), the code, the seconds to the next code (read again when it
  expires, on server time), counts and the latest arrivals from
  `attendance.checked_in`; the screen stays on. Leaving sends
  `attendance.roster_leave` / `attendance.projector_leave`.
- Announcements: published and scheduled, new (now, or a date and time in
  the institution's time zone sent as `YYYY-MM-DDTHH:MM`), edit, delete.
- Discussion: the class channel and the list of private conversations
  (`GET …/chat/dms`), each opening the conversation.
- Students to follow (`GET …/risk`): each flagged student with the rule and
  the reason filled from its numbers; snoozes are shown.
- Settings: title, join (open, auto-accept), projector names, default
  minutes, late after, QR step (`PUT /app/classes/{id}` with every setting),
  a new join code, archive and unarchive (confirmed).

### Professor assignments and grader (MA7a, app 0.13.0)

- The class page gets an Assignments tab (`GET …/assignments`): state,
  due date, points, copies and copies to grade; "New assignment" (title,
  points, visible from and due dates in the institution's wall clock
  `YYYY-MM-DDTHH:MM`, instructions).
- An assignment: its numbers (handed in, graded, missing, average), open a
  draft, close (confirmed), publish its grades (`POST …/gradebook/publish`,
  the `ungraded_work` refusal asks to confirm), edit, delete a draft, show
  the rubric to students, the instructions, and each student with their
  copy's date, extension and reminder; Remind and Extend (`PUT …/extensions/
  {member}` with a wall-clock date, or remove it).
- The grader (`GET …/grading`, `PUT …/grades/{member}`): one student at a
  time (previous, next, "to grade only"), the copy's text and files (opened
  in the phone's apps), lateness, the rubric's levels with optional points
  and notes or plain points, the total, the comment; Save, and Save and next.
  The rules (`grade/Grader.kt`) are the web's `grader.ts`: decimal comma and
  Arabic digits, two decimals, every criterion scored before a rubric grade
  is sent, the total capped at the assignment's points, nothing sent when
  unchanged. A gradebook override or excuse is shown and blocks grading here.

### Professor quizzes and gradebook (MA7b, app 0.14.0)

- Quizzes tab (`GET …/quizzes`): state, window, questions and points,
  copies handed in, answers to grade, average; "New quiz" (title).
- A quiz: publish a draft, back to draft (scheduled), close now (confirmed),
  publish its grades (as an assignment's), settings (title, window in the
  institution's wall clock, time limit, attempts, kept grade, sequential
  navigation, shuffles; rules locked once open, as the server says), delete a
  draft. Questions: the quiz's items and pools (remove an item from a
  draft); questions are written on the web for now. Results (`GET
  …/results`): handed in, average and median, under 10, published or not,
  success rate by question, each student with grade and state; excuse an
  absent student (a gradebook override with a reason) or take it back.
- A student's attempt (`GET …/attempts/{id}`): every question with the
  answer as text (choices, pairs and orders by their labels) and the points;
  essays and code get hand grading (`PUT …/attempts/{id}/grades/{question}`).
  "Grade the answers" opens one essay or code question's answers one after
  another (`GET …/questions/{id}/grading`), with the rubric when it has one.
- Gradebook tab (`GET …/gradebook`): average, validated, to grade, drafts;
  export to Excel or CSV (downloaded with the session and opened in the
  phone's apps); add a column (title, points). Three views: columns (kind,
  points, mean, to grade, published or draft, counted or provisional;
  publish or withdraw, count or remove from the final), students (final
  grade and validated, search) and a grid that scrolls sideways. A tap on a
  cell types a grade in a manual column (`PUT …/grades/{member}`) or sets an
  override (a value on 20 or an excuse, with a reason) or removes it; the
  answer is merged into the book as on the web.

### Professor labs, written exams and presentations (MA7c, app 0.15.0)

- Labs tab (`GET …/labs`): live or to hand in, state, exercises, progress;
  "New lab" (title, kind; a live lab picks one of the planned or open
  sessions). A lab: open, close (confirmed), release each exercise, help
  requests ("I'm coming", "Done"), a message to the room (live labs), and the
  grid of students × exercises (· nothing, ● handed in, ✓ OK, ↺ redo). The
  screen watches the lab's channel (`lab.grid_watch`, `lab.grid_leave` on
  leaving) and reads again on its pushes. A tap opens the latest revision
  (text, files) and sets OK or redo with a comment on that revision, or
  removes the mark.
- Written exams tab: each exam with date, points, scanned copies and marks
  state; "New exam" (title, points, optional date). An exam lists every
  student with the pages of their copy; "Photo" takes one with the camera
  (shrunk to 2,400 px, JPEG, as the web), "File" picks an image or PDF; both
  upload with purpose `written_exam_copy`. Pages open in the phone's apps and
  can be removed. Marks are typed in the gradebook.
- Presentations tab: each presentation with status, time, room, assignees;
  its status (with a motif for cancelled or excused), and marks by criterion
  for each assignee with the total; save the marks, publish or hide them.

### Professor courses (MA8a, app 0.16.0)

- Courses (`GET /app/courses`, `?shared=1`): mine and shared with me (with
  the owner and the access); "New course" (title, description, teaching
  language). A course has the tabs Content, Syllabus, Question bank and
  (owner) Sharing; the owner edits its information.
- Content: sections and their chapters (add, rename, move up or down,
  delete); a section opens its items: add a page, a link, a video or a file
  (picked on the phone, uploaded as a course file: `POST …/files`, the bytes
  to the bucket, `…/confirm`), move up, delete. A page is written in
  Markdown with Write and Preview; a link or video changes its address; a
  file opens. Read-only for read and copy access.
- Syllabus: the same Markdown editor (`PUT …/syllabus`).
- Question bank: the questions (kind, points, tags); "Generate questions"
  (topic, how many of each kind, level, provider; `POST …/ai/generate`),
  the recent generations (read again every 4 s while one runs) and the
  drafts to add to the bank or discard.
- Sharing: find a colleague by email (`…/collaborators/lookup`), give read,
  copy or edit access, remove an access.
- The class page gets a Materials tab: each section hidden, visible or
  scheduled (a wall-clock date) for this class.
- The professor's calendar uses `GET /app/calendar` with the student
  calendar's screen.
- More holds the professor's tools. Search (`GET /app/orgs/{org}/search`,
  3 to 100 characters, asked 300 ms after typing) groups students, work,
  materials and classes; a hit opens its class, a material its course. The
  other tools open their web page until they are built.

### Professor surveys (MA8b, app 0.17.0)

- A class gets a Polls tab (`/app/classes/{id}/surveys`); More gets Surveys,
  the professor's public research surveys (`/app/global-surveys`). Same
  screens for both; a global survey is always anonymous and public.
- New: title, then blank or a built-in template (`/app/surveys/templates`).
- A survey shows its state with Open (Reopen when closed), Close, Duplicate
  and Delete, and the tabs Form, Settings, Access (when public links are
  allowed or in use) and Results.
- Form: pages (title, text, move, remove) and questions of the 17 types:
  label, help, required, placeholder, student ID, options, grid rows,
  rating scale, number and slider bounds; move, duplicate, remove. Logic
  rules written on the web are kept as they are and marked. A survey with
  responses changes its texts only. Saved as a whole (`PUT …/form`); a
  draft must be saved before it opens.
- Settings: title, description, thanks, opening and closing (org wall
  clock, the system pickers), anonymous, edit after sending, drafts,
  responses per student, reminder, target groups.
- Access: sign-in, public link or both; the link's cap and proof of work;
  the link with its QR code, share, pause and regenerate.
- Results (`…/results`, by source when there is a public link): counts and
  rate, each question's counts, numbers, ranking and latest texts; the
  respondents of a class poll; export as Excel, CSV or JSON with the
  server's default columns (`…/export/preview` then `POST …/export`).

### Professor supervision and account tools (MA8c, app 0.18.0)

- Projects (`/app/projects`): by state (active, completed, archived, all),
  search by title or student; new project (title, kind, description,
  company, external supervisor, dates, up to 6 students found by
  `/app/projects/students`). A project: details with edit, complete,
  archive or reactivate, delete, link and unlink students; Plan
  (milestones with a wall-clock due date, status, edit, delete); Meetings
  (schedule with date, place and agenda; close with minutes; delete);
  Reports (versions, files, feedback: approved, revision or comment).
  Discussion: the project's chat with the supervisor's routes
  (`/app/projects/{id}/chat`).
- PhD (`/app/phd`): new record (student from `/app/phd/students`, title,
  abstract, laboratory, specialty, enrolment year); a record: details with
  edit, defended, suspended or active again, delete, co-supervisors found by
  `/app/phd/professors`; stages (due day, status), annual reports with the
  director's note, publications (add, delete) and comments. A co-supervisor
  reads only.
- Feedback (`POST /app/feedback`): a message with the app version as page
  and revision.
- AI connector: the connector address (the site and `/mcp`) to copy, the
  connected assistants (`/app/mcp/grants`) with their access, and
  disconnect.
- Rubrics open their web page.

### Admin console (MA9, app 0.19.0)

- Home (`/app/admin/home`, refreshed by `admin.*` events): activity
  figures, system health (revision, realtime connections, database, files,
  last backup), pending invites, storage by institution and professor, the
  last audit rows.
- Institutions (`/app/admin/orgs`, by status; new with a slug made from the
  name): settings (name, slug, time zone, language, upload size and types,
  grade e-mails), public surveys on or off, archive and restore; professor
  invites (send, resend, revoke); years and semesters (create, edit,
  delete); students' sign-in addresses (search, change the primary address,
  add or remove an address, send a password link, read-only view); student
  merge (keep and absorb, preview with what moves and the conflicts, then
  the admin's password); AI usage of the month and the institution key's
  monthly budget.
- Professors (`/app/admin/professors`, search and status): profile,
  institutions and pending invites, read-only view, sign-in addresses,
  password link, deactivate or reactivate, connected AI assistants with
  revoke.
- Read-only view: the admin's password (`/app/auth/reauth`, skipped for an
  account without one), the institution and a reason, then
  `/app/admin/impersonations`; the session becomes the viewed account's.
  The banner's "Back to my account" calls `/app/auth/impersonation/stop`
  and reloads the account.
- Audit (`/app/admin/audit`): newest first, by action prefix, a page at a
  time.
- More holds the AI connector console (usage over the last 7 Casablanca
  days, alerts with mark as read, global settings with the confirmation to
  turn it off, providers with their hosts) and the feedback inbox (open or
  all, screenshot, handled or reopen).

### Hardening (MA10, app 0.20.0)

- A professor creates a class in the app: name, one of their courses and a
  semester of the institution (`GET /app/years`); the other settings start
  as the server's defaults and change in the class's Settings tab.
- Right-to-left: the back arrow, the chevron and the send icon mirror in
  Arabic (`autoMirrored`).
- 1.0.0 waits for what only the owner can do: the release keystore and the
  signing secrets, the checks on real phones (small phone, mid-range,
  tablet, Samsung, Xiaomi) with TalkBack, and the measured start-up and
  scrolling targets. Release note: `docs/releases/android-1.0.md`.
- 0.20.1: the Firebase project registers `online.kourassa.app`, so the
  application id stays as it is.
- 0.20.2: the Google web client id is committed in `android/gradle.properties`
  (`kourassa.googleServerClientId`), so Google sign-in does not depend on a
  repository variable.
- 0.20.3: screens keep clear of notches, punch-hole cameras and side
  cutouts in every orientation (safe drawing insets on the sign-in screens,
  the bottom bar and the rail), on top of the status and navigation bars.
- 0.20.4: a crash's report is kept on the phone and shown at the next start
  (copy, share, continue); release builds keep readable names for it
  (`-dontobfuscate`, shrinking stays on).
- 0.20.5: gradient stops share one colour space (`gradientStops`): mixing
  Display P3 tokens with sRGB colours crashed at launch on wide-gamut screens.

### New look (app 0.21.0)

The 2026-12 redesign (Design canvas "Kourassa mobile app — new design", 144
phone artboards for the professor, the student and the platform admin):

- Foundations: canvas `#F6F7FB`, ink `#151A2D`, muted `#566079`, borders
  `#E3E6F0`/`#D3D8E6`, indigo seed 277/0.23; Plus Jakarta Sans ExtraBold for
  titles (screen 18, tab 24, sign-in 28), Inter up to Bold for the rest;
  cards 18 dp with a soft two-layer shadow and no border (border in dark),
  controls 14, hero cards 22, sheets 26; stroke icons.
- Kit: solid primary button, white, tonal and rose (destructive) buttons;
  label-above fields; tinted status pills and icon bubbles without rings;
  round header buttons (`CircleIconButton`, `BackButton`, `ScreenHeader`);
  `SectionHeader`, `FeatureTile`/`ToolGrid`, `KFab`, `FilterPill`,
  `StatTile`, `RowDivider`.
- Shell: tab titles in 24 sp, round search (professor) and bell buttons with
  an unread dot, the institution's pill on the professor's home.
- Class pages: four section tabs and "Plus", which opens a sheet with every
  section as a tile (`SectionTabs`).
- Professor home: greeting, the live or next session on a gradient card,
  four figures, "À traiter" (copies, requests), the classes as tiles;
  Classes: filter pills with counts, initials badges, a floating "Nouvelle
  classe". Student Today: open quizzes and labs on primary cards, the next
  days and the classes in grouped cards; the calendar groups each day in one
  card. More: the tools as tiles. Sign-in: the form on the canvas, Google
  and "Créer un compte" under the sign-in button.
