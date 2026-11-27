# Student data export and deletion by staff (owner, 2026-11-26)

Students no longer see "download my data" or "delete my data" (`UI-T03`; the
features stay). Staff get the actions instead.

## Withdrawn from the current release (owner, 2026-11-27)

Data download and account deletion requests are removed completely from this
release, for students and for staff; they are planned again once the product
is stable. This replaces the decisions below for now.

- **DR-T03s** (after `MD-T04`, before `H-T05`): remove the student routes
  (`/app/me/export`, `/app/me/deletion`), the staff request and admin action
  routes and their screens, and the copy that offers them. Schema stays
  (migration `00152`, unused). A deletion already pending keeps its present
  rules (cancellable, and carried out on its date). Class member removal and
  account merge are not part of this.

## Owner decisions
1. A professor **cannot download**: they send a request that the admin carries
   out.
2. A professor **cannot delete**: they send a deletion request with a reason;
   nothing happens until the admin approves.
3. Deletion started by staff works like the student's own: **7 days, can be
   cancelled**.

## Rules derived (controller; the owner may overturn)
- Admin means the platform admin. The admin can also download or schedule a
  deletion directly, without a request.
- Admin download and deletion ask for the password again (the existing
  re-authentication) and are audited.
- The export is the same file the student's own export produces.
- A professor can ask only for a student of their own: a member of their class,
  linked to their project, or on their PhD record. One open request per student
  and kind; the professor may withdraw it while open.
- The professor sees the state of their requests, never the file.
- The student is emailed when a deletion is scheduled or cancelled.
- **A staff deletion stays scheduled** (owner, 2026-11-26): the student cannot
  sign in during the 7 days, and neither signing in nor a password reset
  cancels it; the email says to contact the institution; only the admin
  cancels. A student's own pending deletion keeps today's rule (signing in
  cancels it).
- A reason is required (1 to 500 characters), seen by the admin, not by the
  student.
- Impersonation can do none of this.
- (delegated decision, 2026-11-26) A staff deletion that takes over the
  student's own pending one keeps her date; if the admin then cancels, her own
  deletion is pending again on that date, cancellable by her as before. Staff
  never undo her request.

## Tasks
- **DR-T01s** (server): requests table (migration), professor and admin routes,
  admin export and deletion on the existing export and deletion code,
  re-authentication, audit, notifications, data rights of the requests
  themselves.
- **DR-T02** (screens): professor "request data export / deletion" on the
  student's profile; admin request list and student actions.
