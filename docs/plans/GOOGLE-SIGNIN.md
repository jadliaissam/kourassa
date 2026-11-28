# Google sign-in for professors and students (owner, 2026-11-26)

Delivers `M0-T15` and `M1-T04b` (ROADMAP). Not started. Ships in the second
release, after the one-account-per-email tasks (`ACCOUNTS.md`). Client
created by the owner (Google project `kourassa`) with the callbacks
`https://kourassa-web.captain-3.duckdns.org/app/auth/google/callback` and
`http://localhost:5173/app/auth/google/callback`.

## Rules (ROADMAP and Rounds, restated)
- **Password and Google live side by side** (owner, 2026-11-26), for professors
  and students alike: an account can start with either, add the other later
  (set a password on a Google account, link Google to a password account), and
  then sign in with whichever it likes. Google can be unlinked only while a
  password exists, so an account always keeps one way in.
- Authorization-code flow on the server with state, nonce and PKCE; the ID
  token is verified (issuer, audience, expiry, signature). Scopes `openid`,
  `email`, `profile`. No Google token is stored.
- An account is linked only on a **verified** email match, then recognised by
  `google_sub`. An unverified email is never linked.
- **Professors:** global accounts, created only by invitation. They sign in
  with Google, and may accept an invitation with Google when the Google email
  equals the invited one. Google never creates a professor.
- **Students:** one account, in one institution. A Google sign-in with a known
  email signs into that account, whatever its type. With an unknown email it
  is a new student (owner, 2026-11-27), created from a class join link or code,
  which fixes the institution; without one, the page asks for the class link.
  An email with an open professor invitation is sent to the invitation
  instead. A Google-created account may add a password later; a password
  account may link Google. No account picker: one email, one account.
- The platform admin keeps password sign-in only.
- The sign-in rules that already apply to passwords apply here too: disabled
  accounts, pending deletion (a student's own is cancelled by signing in; a
  staff deletion is not), session lifetime, rate limits, audit.
- Re-authentication for sensitive actions accepts Google for an account with
  no password.
- With `GOOGLE_CLIENT_ID` or `GOOGLE_CLIENT_SECRET` unset, the buttons and
  routes are off.

(Delegated, 2026-11-28, after security review; the owner may overturn.) An
existing account is linked automatically only when Google is authoritative for
the address (gmail.com, or a Workspace `hd` equal to the domain). Otherwise it
is linked from a signed-in session (G-T02s) or by accepting an invitation.

## Tasks
- **G-T01s** (server): start and callback, token verification against a fake
  provider in tests, professor sign-in and invite acceptance, account resolver,
  audit, rate limits, config (`.env.example`).
- **G-T02s** (server): student sign-up from a join link, sign-in; linking,
  unlinking and adding a password for professors and students;
  re-authentication,
  data export / merge / purge of the link.
- **G-T03** (screens): buttons on sign-in, sign-up and invitation;
  account page; `fr`/`ar`, errors.
- **G-T04**: end-to-end journey against the fake provider, release note.

## Before it works in production
- Done 2026-11-26: `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` set on the API
  app in CapRover; local copies in the owner's `.config` folder.
- Owner: publish the consent screen (not "Testing") with a privacy policy page;
  replace the client secret later (the current one was pasted in chat; kept for
  now, owner 2026-11-26).
