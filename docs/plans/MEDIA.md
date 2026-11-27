# Logos and banners for orgs, courses and classes (owner, 2026-11-27)

Owner request: "add possibility to attach logos/banners to organizations,
courses, classes and use these medias whenever it's possible when the user
uploaded them".

The owner left the design to the controller. Every decision below is
**delegated** (controller, 2026-11-27); the owner may overturn any of them.
Start after `AI-T01s` is merged: it edits `join.sql` and `classes.sql`, which
`MD-T01s` changes too.

## Today
- Orgs have a logo only (`orgs.logo_file_id`, purpose `org_logo`, platform
  admin, png/jpg/jpeg/webp up to 2 MiB, no processing, `docs/specs/files.md`).
  It is shown **only** on the admin org page (`OrgPage.tsx`), through
  `GET /app/files/{id}` (session, per-file check, 302 to a 5-minute presigned
  GET, so a new download every minute).
- Profile photos are resized in the browser (`web/src/api/resize-image.ts`:
  WebP, JPEG on white, metadata dropped).
- Courses are professor-owned, used by classes in several orgs, shared with
  named professors; students read course data only through definers
  (`app_class_syllabus`). The public join page knows the class through
  `app_class_by_join_code` (`POST /public/classes/lookup`).

## Decisions (delegated)
1. **Slots.** Each org, course and class may have a **logo** (square
   identity mark) and a **banner** (wide header image). Six slots, one
   mechanism. Both are optional.
2. **Who changes them.** Org: the platform admin (there is no org-admin role).
   Course: its owner only; collaborators of any role see them, cannot change
   them (like the title). Class: its owner. Read-only impersonation reads,
   writes `403 read_only_impersonation`. Students never upload.
3. **Formats.** Accepted files: png, jpg, jpeg, webp. **No SVG** (script), **no
   GIF** (animation, size). Fixed whatever the org's `upload_types`.
4. **Processing in the browser** (extends `resize-image.ts`): the picker takes
   any image the browser decodes, refuses a source over 20 MB before decoding.
   - Logo: fitted inside 512 × 512, not cropped; WebP, else **PNG** (keeps
     transparency; no JPEG on white for logos). Source under 64 px on its
     shorter side refused (`media_too_small`).
   - Banner: **centre-cropped to 3:1**, 1500 × 500 (or the source size, at
     least 900 × 300; smaller refused); WebP, else JPEG. No manual cropper in
     this plan (the preview shows the crop; a position control is a follow-up).
   - Re-encoding drops camera metadata.
5. **Checks on the server** at set: the object is in the bucket with the signed
   size and type (`CheckUploaded`), then it is read (≤ 1 MiB) and decoded:
   format equal to its extension's type, dimensions read from the header first
   and refused before a full decode when out of bounds (no decompression bomb).
   Logo: each side 32–512 px, at most 512 KiB. Banner: width 900–1500, ratio
   3:1 within 1 %, at most 1 MiB. Errors `400 invalid_image`,
   `400 image_dimensions`. WebP decoding takes `golang.org/x/image/webp` (new
   dependency, Go team). No server re-encoding (no WebP encoder in Go): an
   upload that bypasses the browser keeps its metadata (staff's own, accepted).
   Existing org logos stay as they are (no backfill); new ones follow these
   rules (the old 2 MiB cap goes to 512 KiB).
6. **Fallback.** Inside the app a class shows **class → course → nothing**,
   per slot (a course banner set once covers every class of the course, in
   every org). A class never falls back to the org's media (every class would
   look the same). Public entry pages (join, signup) show the org's logo and
   **class → course → org** banner, since the org is the context there.
7. **Access: presigned URLs in the entity's answer.** A read that may return
   the entity also returns `logo_url` / `banner_url`; whoever may read the
   entity may see its images, nobody else. No per-image route call, so a list
   of 50 cards costs no extra transactions, and the public join page needs no
   public file route. URLs are signed with the time **rounded down to the
   hour**, valid 2 h, with `response-cache-control=private, max-age=3600`: the
   same URL for an hour, so the browser caches the image. Media files never
   change (a replacement is a new file), so caching is safe. A removed image
   stays reachable for up to 2 h by someone who already holds its URL
   (accepted: decorative content). Storage not configured: URLs `null`,
   uploads `503 files_not_configured`.
8. **Where they show** (decision on every surface):
   | Surface | Media |
   |---|---|
   | Professor header org button and switcher | org logo (20 px) instead of the building icon |
   | Student header | org logo (32 px tile) and org name after the Kourassa brand (name hidden on phones) |
   | Student home | org banner at the top; each class card: banner strip (class → course, 4:1 crop) and logo beside the title |
   | Student class page | logo beside the title on every tab; banner on the home tab |
   | Professor classes list, class page | logo in the name cell and beside the title; banner on Aperçu only |
   | Courses list (mine and shared), course page | logo in the title cell and beside the title; banner on the first tab |
   | Admin orgs list, org page | logo in the name cell; logo and banner cards |
   | Join and signup (public) | org logo and name, banner (decision 6) |
   | Invite acceptance (public) | org logo and banner |
   | Projector | org logo at the start, class logo beside the class title; no banner |
   | Sign-in sheet (print) | org logo above the class name |
   Deliberately **not**: login and its org picker (no org yet), landing page,
   student check-in (speed, the load-test gate), live lab projection, ⌘K
   search (cost and shell size), calendar, chat, emails (expiring URLs,
   blocked remote images, tracking), iCal feeds, CSV/XLSX and PDF exports, the
   student data export (not the student's data). Chat and search are follow-up
   candidates.
9. **Display rules.**
   - Empty state: no placeholder image; the layout is today's (initial tiles
     where they exist). Settings cards show a dashed box, "Aucun logo" /
     "Aucune bannière" and Choisir.
   - Accessibility: every displayed logo and banner is **decorative**
     (`alt=""`): the name is always written next to it, and no text is ever
     drawn on a banner. No alt-text field. The settings preview has
     `alt="Logo de {name}"` / `"Bannière de {name}"`.
   - Dark mode: logos sit on a fixed white tile with a 1 px border in both
     themes (a dark logo would vanish), like the QR code; banners as is.
   - No layout shift: the box has its ratio before the image loads
     (`aspect-ratio`, `width`/`height`); lists use `loading="lazy"`,
     `decoding="async"`. On an error the image hides, its query is refetched
     once (fresh URL), then the empty state.
   - Phone: banners full width inside the 16 px gutter, 3:1 at most 160 px
     high (cards 4:1, `object-cover`); no sideways scroll at 360 px. Banners
     are never mirrored in RTL.
10. **Copy and duplicate.** Media are never copied: section copies, copies
    from a shared course and new classes do not take them (a new class
    inherits the course's by decision 6). A later "duplicate course" would
    share the object the M10-T04b way.
11. **Archive and read-only.** Setting media on a read-only class
    (`409 class_read_only`) or an archived org (`409 org_archived`) is
    refused; **removing is allowed** (to take an unsuitable image down), as for
    the org logo today.
12. **Cleanup.** Replacing or removing releases the reference. Org and class
    media are org files: the hourly `files.clean_unreferenced` removes them
    after 24 h (its two functions learn the three new columns). Course media
    are professor files: a release that leaves no reference deletes the row
    and queues `files.delete_object` in the same transaction (Round 102:
    deleting deletes the real file); an upload signed and never set is
    removed by `courses.clean_orphan_files` (today `course_file` only). A class
    purge deletes the class row, so its media become unreferenced and the sweep
    takes them. Org and class media count in the org's usage, course media in
    the professor's.
13. **Data rights and audit.** Media are institutional content, not a
    student's data: not in the export, untouched by deletion and merge. Audit
    ids only: `org.banner_set` / `org.banner_removed`,
    `course.media_set` / `course.media_removed`,
    `class.media_set` / `class.media_removed` (meta `{slot, file_id}`).
    No realtime event: others see a change on their next read.

## Rules
- ROADMAP §2.9: one concern per task, additive migration, every route in
  `authz.Registry`, RLS plus ownership checks, `data-testid` on every new
  element, fr and ar copy for every code, no push or deploy without the owner.
- Shell budget (≈5 KB left of 350 KB): only the display component
  (`ui/MediaImage`, target < 1 KB gzip) enters the shell. Pickers, processing
  and settings cards live in lazy chunks; `npm run budget` green.
- Every media column is set only to an uploaded file of the right purpose and
  owner, checked again under the entity's row lock.
- Specs updated in each task: `files.md`, `orgs.md`, `classes.md`,
  `courses.md`, `class-members.md` (lookup), `invites.md`, `app-header.md`.

## Tasks (one at a time)
- **MD-T01s** (server, migration `00153`; implementer and reviewer Opus):
  - Columns `orgs.banner_file_id`, `courses.logo_file_id`,
    `courses.banner_file_id`, `classes.logo_file_id`, `classes.banner_file_id`
    (nullable, FK to `files` added `NOT VALID` then validated, partial indexes),
    column grants. Purposes `org_banner`, `course_logo`, `course_banner`,
    `class_logo`, `class_banner`.
  - Routes: `POST /app/files` purpose `org_banner` and
    `PUT|DELETE /app/admin/orgs/{id}/banner` (the logo's rules);
    `POST /app/courses/{id}/media/{slot}/upload`,
    `PUT|DELETE /app/courses/{id}/media/{slot}` and the same under
    `/app/classes/{id}` (`slot` `logo` or `banner`; sign `201 {file, upload}`,
    set `{file_id}` → `200 {course|class}`, delete idempotent). The decode check
    (decision 5) on every set, the org logo included.
  - Reads: `logo_url`, `banner_url` (own) on org, course and class answers;
    class answers add `media {logo_url, logo_from, banner_url, banner_from}`
    after fallback; `GET /app/me` adds `active_org_logo_url`;
    `GET /app/me/orgs` each org's `logo_url`; `GET /app/me/classes[/{id}]`
    `media` through a new definer `app_member_class_media(org, account)`
    (course media of the account's pending or active classes only); public
    lookups: `app_class_by_join_code` and `app_invite_by_token` redefined to add
    the media ids. One URL helper (`files.MediaURL`, hour-bucketed).
  - Cleanup and purge per decision 12; audit per decision 13.
- **MD-T02** (screens: settings; Sonnet, controller review):
  `ui/MediaCard` in a lazy chunk (preview, Choisir/Remplacer/Retirer, hint,
  inherited note "Bannière du cours" with a link for the class owner, errors),
  processing per decision 4 with the browser checks, on the admin org page
  (replaces the logo card, adds the banner), the course page (owner only;
  read-only preview for collaborators) and the class Aperçu settings.
- **MD-T03** (screens: display; Sonnet, controller review): `ui/MediaImage`
  and every surface of decision 8 with the rules of decision 9; fr and ar
  copy; `e2e/tests/media.spec.ts` (upload a class banner and a course logo,
  see them on the student home and the join page, remove), run in CI only.
- **MD-T04**: release note and the owner's checks (R2 gate below).

## Tests
- Go (`files`, `courses`, `classes`, `orgs`, `auth`, `invites`; 0 skips with
  `DATABASE_URL` and MinIO): sign, set, replace, remove per entity and slot;
  who may (owner, other professor `404`, collaborator `403`, student `403`,
  admin only for orgs, impersonation reads only); refusals (svg, gif, too
  large, HTML bytes named `.png`, a 20000 × 20000 header refused before
  decode, wrong banner ratio, missing or mismatched upload, read-only class,
  archived org, removal allowed on both); fallback (own, course, none) in the
  professor and student reads; a pending student sees media, a removed or
  rejected one, another org's student and an outsider get nothing; the join
  lookup only while joining is open; URL identical within the hour, new
  after, carries `response-cache-control`; cleanup (replaced class banner swept
  after 24 h, replaced course logo deleted with its object at once, abandoned
  course-media upload removed, purged class's media swept); the
  foreign-keys-to-`files` test updated; RLS and column grants; the definer
  gives nothing outside the account's memberships; `EXPLAIN` of `MyClasses`
  and the class list with media (generic plans); audit meta ids only;
  registry test.
- Web: `MediaImage` (decorative alt, reserved box, error → one refetch →
  empty), `MediaCard` (type, size and dimension checks, output size and
  ratio, PNG fallback keeps alpha, upload flow, remove, inherited note,
  read-only), each surface with and without media, phone 360 px, RTL, dark
  tile; `npm run budget`.

## Risks
- **Bearer URLs** (decision 7): anyone holding a URL sees the image for up
  to 2 h, and the join page shows class media to anyone with the code (the
  title and professor name already are). Fine for decorative images; never use
  these slots for anything private.
- **R2**: `response-cache-control` and the hour-bucketed signature must be
  added to the R2 hard gate test (`files.md`); MinIO is checked in CI.
- Moderation: a professor's class or course banner reaches students without
  review (as course content does today); the admin sees it only by
  impersonating.
- Shell budget: header and student home are in the shell; if the budget is
  exceeded, the student-home cards move to the lazy page first.
- One course in several orgs shows the same media in all of them (intended).
- New Go dependency `golang.org/x/image`.
