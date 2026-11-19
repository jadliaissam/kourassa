# AI assist, bring your own key (M9)

Plan and decisions: `docs/plans/M9.md`. Code: `backend/internal/ai` (routes, keys), `backend/internal/ai/keyring` (sealing). Migration `00096_ai_keys.sql`, queries `internal/db/queries/ai.sql`.

## Keys (M9-T01a)

### Decided (M9 decisions 1–3, and in this task)
- **Off unless set up.** `AI_KEYRING` (env, a secret; CHANGE_ME counts as unset) holds the master keys: `"1:<base64 of 32 bytes>,2:<…>"`. The highest version seals, any listed one opens. Unset: every AI route answers `503 ai_unavailable` (checked after authorization, so the access rules still hold). An invalid value stops the server at startup (`AI_KEYRING: entry N: …`; messages never echo a key).
- **Two tables, one per owner kind**, so each keeps the standard policy: `professor_ai_keys` (owner RLS, `owner_id`) and `org_ai_keys` (org RLS, written by the platform admin in the org's scope). One key per owner and provider (`openai`, `anthropic`, `gemini`).
- **Sealing:** AES-256-GCM, a fresh 12-byte nonce per write, `key_version` = the sealing master key, additional data `ai_key|<table>|<row id>|<owner or org id>|<provider>`. A ciphertext copied to another row, owner, org or provider does not open (`TestSwappedCiphertextFails`). Only `last4` is kept in clear. The row id is chosen before sealing and kept on replacement (the upsert only updates the row with that id; a concurrent first save answers `409 conflict`). A save reads the current row `FOR UPDATE`, so a label-only save racing a replacement, deletion or rekey never writes a stale sealed key back (`TestSaveDoesNotResurrectDeletedKey`). `org_ai_keys.created_by` is the admin who first saved it.
- **The key never leaves the server:** not in a response, an error message, an audit row, a log line or (M9-T02) a job payload. Reads show `provider, label, model, base_url, last4, updated_at`.
- **Keeping the stored key:** a `PUT` without `key` changes the label and model only. Changing the base URL needs the key typed again (`400 key_required`), so a stolen session cannot point a stored key at another server.
- **Validation:** key 8–512 printable ASCII characters (trimmed); label ≤ 60 characters on one line (may be empty); model 1–100 characters `[A-Za-z0-9._:/@-]` starting with a letter or digit; `base_url` only for `openai`: `https`, a host, no user info, query or fragment, ≤ 300 characters, trailing `/` dropped, a port 1–65535; the length is checked on the stored (escaped) form. Where it may point is checked at every call (M9-T02, the SSRF guard), not when saved.
- **Impersonation:** an impersonating admin sees no key (`404` on the read) and writes nothing (`403 read_only_impersonation`, authz). Students: `403`.
- **The org key per class:** `classes.ai_org_key_enabled` (default `false`), set only by the platform admin; it lets the org's key serve that class (used from M9-T02). A professor's own key needs no switch.
- **Rotation:** add a version to `AI_KEYRING` (keep the old one), restart, run `kourassa ai-rekey` (owner pool, batches of 100, idempotent, prints only a count), then remove the old version. A row that does not open (a version the keyring lacks, or tampered) stops the command naming the table and row id, row untouched. The command refuses to run unless its database role is a superuser or bypasses RLS (otherwise forced RLS would hide every row and it would report 0).

### API
Professor (their own keys, owner RLS):
- `GET /app/ai/keys` → `{keys: [KeyView]}`
- `PUT /app/ai/keys/{provider}` `{key?, label, model, base_url?}` → `KeyView` (audited `ai.key_set`)
- `DELETE /app/ai/keys/{provider}` → `204` (audited `ai.key_deleted`), `404` when none

Platform admin (one org at a time, org RLS in the org's scope; unknown org `404`):
- `GET /app/admin/orgs/{orgId}/ai/keys`, `PUT …/ai/keys/{provider}`, `DELETE …/ai/keys/{provider}` (same shapes; audited in the org)
- `GET /app/admin/orgs/{orgId}/ai/classes?after_title=&after_id=` → `{classes: [{id, title, owner_name, archived, org_key_enabled}], next: {after_title, after_id} | null}` (by title, 100 a page)
- `PUT /app/admin/orgs/{orgId}/ai/classes/{classId}` `{org_key_enabled}` → `{id, org_key_enabled}` (audited `class.ai_org_key_changed` when it changes; another org's class `404`)

### Tests
`internal/ai/keyring/keyring_test.go` (parse, seal/open, tampering, rotation); `internal/ai/keys_test.go` (503 without a keyring, validation without echoing the key, sealed storage, keep/replace rules, owner isolation in the database and the API, impersonation, the org keys and class switches, audit without key material, rekey, the registry); `internal/db/rls_test.go` (`org_ai_keys` cross-tenant).

## Key screens (M9-T01b)

### Decided
- **Where.** The professor's own keys are a card on `/account` ("Assistant IA : vos clés"), shown only to a professor who is not being impersonated. The org's keys and the per-class switch are two cards at the bottom of the admin's org page (`/admin/orgs/{id}`).
- **AI off on the server** (`503 ai_unavailable`): the professor's card is hidden. The admin sees a note naming `AI_KEYRING` and no class list. A `404` on the read (an impersonating admin) also hides the card.
- **One row per provider** (OpenAI, Anthropic, Gemini): `•••• last4` (left to right in Arabic too), label, model, base URL, last update; "Ajouter une clé", or "Modifier" and "Supprimer" (confirmed).
- **The dialog.** It is mounted only while open, so the typed key is held only in its state and is gone when it closes. Its save mutation has `gcTime: 0`, so the body with the key leaves the mutation cache with it. Fields: the key (a **text** field masked by CSS `-webkit-text-security` with a show button, not `type=password`, so no browser offers to save it as the site's password; `autocomplete=off`, password managers told to ignore it), label, model (starts at a default per provider: `gpt-4.1-mini`, `claude-sonnet-5-5`, `gemini-2.5-flash`; editable, since model names change), base URL (OpenAI only). With a saved key, the key field may stay empty to keep the stored key. A changed base URL with no key typed is refused in the page before anything is sent, matching the server's `key_required`. Server field errors show under their field.
- **The class switch.** A list of the org's classes by title (owner, "Archivée"), with a checkbox "Clé de l'établissement" per class (accessible name with the class title), saved on click with a toast. 100 rows per page, then "Afficher plus".
- The page's "base URL changed" check compares the typed text with the saved one. It can be stricter than the server (`HTTPS://` or a trailing `#` is refused in the page), never looser.
- The cards also show on an archived org, as the server accepts those writes.
- **Local stack.** `make dev` sets a fixed dev-only `AI_KEYRING` (never a real one). `make e2e-local` generates a random keyring each run.

### Tests
`web/src/app/AiKeys.test.tsx` (add, keep on edit, base URL needs the key, server field error, delete, hidden when off/impersonated/student; the admin's org key, class switch, paging, the off note); `e2e/tests/ai-keys.spec.ts` (the key never in the page or the API, the Arabic layout, the org key and one class turned on; skipped without a keyring or a mail catcher).
