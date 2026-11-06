# pilot-v0.3 — Courses and materials (M2)

- **Tag:** `pilot-v0.3`. **Not set yet.** It waits for the deploy (the owner's "deploy", ROADMAP 2.9 rule 11) and the owner's checks below. It will point to the `main` commit that carries M2-T10 once it is pushed; the deployed image tag is that commit's sha.
- **Live:** M2-T01 to M2-T07 and the owner's Round 102 fixes are deployed (PR #98, #99, #100; the last on 2026-11-06) at https://kourassa-web.captain-3.duckdns.org. M2-T08, M2-T09, M2-T10 and M2-T10a are done locally and go up with the next deploy.
- **Tasks:** M2-T01 to M2-T10, and M2-T10a (course edits pushed live, the class page's layout shift). Nothing of M2 is left out.

## What changed for users
- **Professors write a course once:**
  - **M2-T01 Syllabus and Markdown:** a course has a "Programme du cours", written in Markdown with a small toolbar and a live preview. Code is highlighted, tables work, and French and Arabic paragraphs each get their own direction. Raw HTML is shown as text, never run.
  - **M2-T02 Sections and chapters:** sections, and chapters inside them (one level). Rename in place, move up and down (keyboard too), delete with a confirmation.
  - **M2-T03 Pages and links:** a section or chapter holds pages (Markdown, edited on their own screen) and links (they open in a new tab).
  - **M2-T04 Files and images:** a file item (PDF, Office, archives…, 25 MB by default) and an image button in the editor. Files belong to the professor and count in their storage on the admin home.
  - **M2-T05 Videos:** paste a YouTube, Vimeo or Google Drive address; the video plays inside the page, also on a phone. YouTube goes through its no-cookie player. Other sites are refused.
  - **M2-T09 Copy between courses:** "Copier depuis un autre cours" copies chosen sections and chapters, with their content, from another of the professor's courses. The copy is independent; files are shared, not duplicated.
  - **Round 102 (owner):** deleting a file item, or taking an image out of a saved page, deletes the file from storage once no course uses it. Images uploaded into a draft that is never saved are cleaned up after a day.
- **Each class decides what its students see:**
  - **M2-T06 Release settings:** the class's "Supports" tab lists the course's sections and chapters. Each is hidden (the default), visible now, or opens on a date and time (the institution's time zone). A chapter stays hidden while its section is. Two classes of the same course have their own settings.
  - Deleting a section that a class released warns and names those classes.
- **Students read on their phones:**
  - **M2-T07 Reader:** the class page shows the syllabus, then the released sections as a folding list. Pages open in a clean reader, videos play inline, files open in the phone's viewer, links in a new tab. Each item has "Marquer comme terminé". A release appears without reloading the page.
  - **M2-T10a:** an edit of the course (a section, chapter or item created, renamed, moved, changed or deleted, the syllabus, the course title) reaches the students' open pages in every class of the course without a reload. The syllabus is folded by default on the class page, so the materials list sits near the top and the page no longer jumps as it loads.
- **Professors see progress:**
  - **M2-T08:** on the Supports tab, each item shows how many students finished it. A student's page has a "Supports" section: how many released items they finished, and which, with the date.

## M2 exit checklist (ROADMAP M2)
"Auto" items run in `make e2e-local ARGS="tests/materials.spec.ts tests/courses.spec.ts"` (both passed on 2026-11-06; the M2 journey also passed 4 times in parallel) or in the backend and web tests. These journeys need the mail catcher, so they run locally only, not after a deploy. "Owner" items wait for the owner on production after the deploy.

- [ ] **A course with a syllabus, 3 sections, 2 chapters, a Markdown page with code and a table, a PDF, a YouTube video and a link.**
  - [x] Auto: `materials.spec` builds exactly that through the API (the PDF uploaded to MinIO), and the student reads each piece. `courses.spec` creates a course, a section and a chapter through the screens; `SectionItems.test.tsx` and `CourseOutline.test.tsx` cover the editor screens.
  - [ ] Owner: build one through the screens on production. Upload a real PDF (it goes to the CapRover MinIO) and paste a YouTube address.
- [ ] **Two classes on the course; chapter 2 opens on different dates in each. Hidden by default; a chapter is hidden while its section is.**
  - [x] Auto: in `materials.spec`, chapter 2 opens at a past date in class A (released at once) and next year in class B ("Ouvre le…"). Nothing shows before a release, and a section never released stays out. In class B, a released chapter under a hidden section shows "Masqué (section masquée)" and the student does not see it; the scheduled chapter's file answers 404. `TestRelease` covers the sweeper, the time zone and the 2026 Casablanca time change.
  - [ ] Owner: on production, schedule a chapter a few minutes ahead and watch it appear on a student's phone without a reload (the sweeper runs every 30 s).
- [ ] **A student reads on a phone, opens the PDF, plays the video inline and marks items done. The professor sees progress.**
  - [x] Auto: `materials.spec` uses a phone viewport (390 × 844, touch). The section appears live; the page shows its code and table without sideways scrolling; the PDF is served as a PDF; the video frame is the YouTube no-cookie player, 16:9 inside the screen width. Items are marked done from the reader and from the list, and the professor sees "1 / 1 terminé" per item and "3 / 4 contenus publiés terminés" on the student's page.
  - [ ] Owner: on a real phone (Android and iPhone if possible): the PDF opens in the phone's viewer, the video plays inside the page, done marks stick. The video depends on the production CSP; `make stack-smoke` checks its `frame-src` on the built images.
- [ ] **Editing the course updates both classes live. Deleting a released section warns and lists the affected classes.**
  - [x] Auto: the delete warning names both classes (`materials.spec`). M2-T10a: every course edit emits `content.updated` on each class of the course, in the edit's transaction (`TestContentUpdated`: one event per class for each kind of edit, none for a save that changes nothing or another course's classes, an empty payload). In `materials.spec` the professor changes the page's text while the student reads it on the phone, and the new text appears without a reload.
  - [ ] Owner: on production, edit a released page while a student has it open in each of the two classes.
- [x] **A section is copied from one course to another.** Auto: `courses.spec` (through the screens) and `TestCopySections` (independent copies, files shared, the caps).

## Owner checks before the tag
- [ ] The deploy: M2-T08, M2-T09 and M2-T10 go up, CI and the post-deploy e2e are green.
- [ ] The production checks marked "Owner" above.
- [ ] The Arabic copy of M2's screens (`web/src/i18n/ar.json`: course, outline, items, materials, reader, copy).
- [ ] Lighthouse on the reader and the class page again on production (`docs/perf/reader.md`).

## Known limits
- **Storage is MinIO on CapRover** until Cloudflare R2 (gates G5/G6). Moving to R2 needs the storage tests to pass against it first (`docs/specs/files.md`, the hard gate).
- **Copying** (`docs/specs/courses.md`): at most 100 sections and chapters, 1,000 items and 5 MB of page text per copy, and the target course keeps its 100-section limit. A chapter copied without its section becomes a section. Release settings and students' progress are not copied: a copied section starts hidden in every class.
- **Course size:** 100 sections per course, 50 chapters per section, 200 items per section or chapter; a page up to 100,000 characters, the syllabus up to 50,000.
- **Files:** 25 MB and the usual document types by default (env `UPLOAD_MAX_BYTES`, `UPLOAD_TYPES`); images in pages up to 10 MB (PNG, JPEG, WebP). No video upload: videos are YouTube, Vimeo or Google Drive links.
- **Items stay in their section:** they move up and down, not to another section.
- **The syllabus** is always visible to the class's students: it has no release setting. It is folded by default on the class page.
- **Scheduled releases** reach students up to 30 s after their time (the sweeper's period). Dates are in the institution's time zone; an hour skipped at a time change is resolved, not refused.
- **Progress** counts the class's active students only. Progress on an item that is hidden again is kept but not counted.
- **Lighthouse (local build, `docs/perf/reader.md`):** the reader scores 82 (mobile) and 99 (desktop). The class page went from 56 to 86 on mobile (CLS 1.095 to 0 in all 5 runs, LCP 4.1 s to 3.3–3.4 s) and scores 99 on desktop. Production numbers are an owner check.
- **Deleting a class or an org** does not delete their files yet: the class purge comes with M3-T19.

## Operator notes
- **Migrations:** 00034 to 00043 run on start, all additive: 00034 syllabus, 00035 sections, 00036 items, 00037 course files, 00038 videos, 00039 file deletion, 00040 release settings, 00041 student progress, 00042 orphan course files, 00043 the classes of a course (M2-T10a's live edits). M2-T08 and M2-T09 add none.
- **New environment variables** (optional):
  - API `VIDEO_PROVIDERS` (`youtube,vimeo,drive` by default, or `none`; `backend/.env.example`);
  - web `VIDEO_FRAME_SRC` (the CSP `frame-src`; defaults to the three players in `web/Dockerfile`). It must list the players of the providers that are on.
- **Storage:** the files settings of M0-T21 apply (`S3_*` on the API, `FILES_ORIGIN` on the web, MinIO's CORS). CapRover's nginx in front of MinIO needs `client_max_body_size` of at least `UPLOAD_MAX_BYTES` (25 MB), or uploads fail with 413.
- **Background work:** the sweeper's `materials.release_due` (every 30 s, scheduled releases) and `courses.clean_orphan_files` (hourly, 24 h grace); the job `files.delete_object` removes objects from the bucket and retries.
- **E2E:** `materials.spec` now walks the M2 exit checklist (two classes, one item of each kind, a phone viewport). `ensureSemester` in `e2e/tests/helpers.ts` now accepts a parallel worker creating the year first (seen on a fresh database with 4 workers).
