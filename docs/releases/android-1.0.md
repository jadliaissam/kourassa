# Android 1.0 (candidate: app 0.20.0)

- **Tag:** `android-v1.0.0` once the items under "Before 1.0.0" are done; until then each merged version gets `android-v<version>` with `kourassa.apk`.
- **Server:** v2.27.0 (native Google sign-in, Android settings, app-installed flag, push device) is needed first.
- **Spec:** `docs/specs/mobile.md`. Code: `android/`.

## What the app does

- **Everyone.** Sign-in with email and password or Google, invite and join links, email verification, Arabic and French, light and dark themes, colours from Firebase Remote Config, the server address from Remote Config, a discreet version corner, offline reading of the last data, real time over the web socket with resume, push notifications (FCM) and the bell.
- **Students.** Today and classes, the class page (materials, attendance with QR check-in, assignments, quizzes with saved answers, polls, justifications, points and badges, labs, presentations, grades), the calendar, projects and PhD records, the chat (class channel, private messages, project discussion, replies, reactions, pins, files, unread counts, reports).
- **Professors.** Home and classes, new class, attendance (sessions, live roster, projector QR, corrections), students and groups, announcements, discussion, risk, settings; assignments with the rubric grader, quizzes and their review queue, labs with the live grid and feedback, written exams with photographed copies, presentations, the gradebook (columns, students, grid, export, publish, finalize); courses (outline, items, files, Markdown syllabus, question bank with AI generation, sharing), per-class materials, polls and public surveys (builder, settings, public link with QR, results, export), the calendar, search, projects (milestones, meetings, report feedback, discussion), PhD records (stages, report review, publications, comments, co-supervisors), feedback to the team and the AI connector's assistants.
- **Platform admin.** Home, institutions (settings, public surveys, invites, years and semesters, students' sign-in addresses, student merge, AI usage and budget), professors, read-only view, audit, AI connector console and feedback inbox.

## Before 1.0.0

These need the owner:

- The release keystore and the secrets `ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`, then `ANDROID_CERT_SHA256` on the server.
- Firebase: `GOOGLE_SERVICES_JSON_BASE64` (push, Remote Config) and `FCM_CREDENTIALS_JSON` on the server.
- Google sign-in: the Android OAuth client, `GOOGLE_ANDROID_CLIENT_IDS` on the server and the repository variable `GOOGLE_SERVER_CLIENT_ID`.
- A pass on real phones (small phone, mid-range, tablet, Samsung, Xiaomi) with TalkBack and in Arabic, and the start-up and scrolling times measured on them.

## Known limits

- Rubrics are edited on the web (the app opens the page); rubric grading works in the app.
- A class's roster import, printable sign-in sheet, timetable and engagement settings open the web page (the class's More tab).
- The survey export uses the server's default columns; recipes and cleaning steps are made on the web.
- Logic rules of a survey are kept but edited on the web.
- The screens were checked by unit tests and the CI build, not yet by a person on a phone.
