# Email

How the app sends mail and how to set up and check delivery. The design is in
[`../specs/jobs.md`](../specs/jobs.md). Gates: G4 (domain and DNS) and G7 (SMTP)
in `docs/plans/ROADMAP.md`; until both are done the app runs with
`MAILER=log`, which sends nothing.

## Environment variables

Names only; set values in the CapRover `kourassa-api` app config, never in the
repo. Documented with defaults in `backend/.env.example`.

| Variable | Default | |
|---|---|---|
| `MAILER` | `log` | `log` or `smtp`. `log` logs the recipient's domain, template and locale, and sends nothing. |
| `SMTP_HOST` | | required with `MAILER=smtp` |
| `SMTP_PORT` | `587` | `465`: implicit TLS. Any other port: STARTTLS is required (a non-loopback server that does not offer it is refused). |
| `PUBLIC_BASE_URL` | `http://localhost:5173` | The site's address for links in emails (invites). Must be the public `https://` origin when `MAILER=smtp`, or the API refuses to start. |
| `SMTP_USERNAME`, `SMTP_PASSWORD` | | optional login (AUTH PLAIN, sent only over TLS); both or neither |
| `SMTP_FROM` | | required with `MAILER=smtp`: `no-reply@example.test` or `Kourassa <no-reply@example.test>`; the domain is the sender domain below |

The API refuses to start when these are inconsistent (the error names the
variable, never the password). Certificates are verified: a self-signed SMTP
certificate fails. Use a real certificate (Let's Encrypt) on the mail host.

## Sender domain setup (gate G4, then G7)

Do this on the domain used in `SMTP_FROM`, before the first real invite:

1. **Domain and DNS (G4)** are live, so there is a zone to add records to.
2. **MX / host.** The SMTP host has an A record, and its reverse DNS (PTR)
   matches that name. Many university servers reject mail from an IP with no
   or a mismatched PTR. Check the IP is not on a blocklist (for example via
   `mxtoolbox.com/blacklists`).
3. **SPF** (TXT on the sender domain), listing the sending IP or host:
   `v=spf1 ip4:<server-ip> -all`. If a provider sends for you, use its
   `include:` instead. One SPF record per domain.
4. **DKIM.** Generate a key pair on the mail server (OpenDKIM, or the mail
   software's own tool), publish the public key as a TXT record at
   `<selector>._domainkey.<domain>`, and sign outgoing mail with the private
   key. The app does not sign; the SMTP server does.
5. **DMARC** (TXT at `_dmarc.<domain>`): start monitoring,
   `v=DMARC1; p=none; rua=mailto:<owner mailbox>`; move to `p=quarantine` once
   reports show SPF and DKIM passing and aligned with the `From` domain.
6. **TLS** on the SMTP port with a valid certificate for the SMTP host name.
7. **`From` and `Reply-To`.** `SMTP_FROM` must be on the domain that passes
   SPF and DKIM (alignment). Use a real, monitored address if recipients may
   reply.
8. Set the CapRover env (`MAILER=smtp`, `SMTP_*`) and redeploy or restart the
   API.

Acceptance of M0-T09 is a test email that reaches the owner's mailbox and a
university inbox (check spam folders and the message's "show original" for
`spf=pass dkim=pass dmarc=pass`).

## Testing delivery

The binary has a command for it. It sends the `test` template, in French or
Arabic, to an address you own. **Never point it at production recipients you do
not own**, and run it on the deployed app only when you mean to.

```sh
# On the CapRover server. The image is distroless (no shell), so exec the binary directly:
C=$(docker ps -q -f name=srv-captain--kourassa-api | head -n1)
docker exec "$C" /kourassa send-test-email --to you@example.test              # French, sent right now
docker exec "$C" /kourassa send-test-email --to you@example.test --locale ar  # Arabic, right-to-left
docker exec "$C" /kourassa send-test-email --to you@example.test --queue      # through the jobs queue instead
```

- Without `--queue` it sends immediately with the container's own `MAILER` /
  `SMTP_*` settings and prints the SMTP error if there is one. This isolates
  configuration problems (DNS, TLS, login).
- With `--queue` it enqueues a `send_email` job and the running server's worker
  delivers it within seconds. This tests the queue and the worker too. Failures
  are retried (about 40 to 60 minutes in total); see dead jobs below.
- With `MAILER=log` it says nothing is delivered. The application log then has
  a line `email not sent (MAILER=log)` with `to_domain`, `template` and
  `locale`; the address and body are deliberately never logged.

## Deploys and shutdown

On SIGTERM the API stops accepting work, lets running jobs finish for up to
8 s, then cancels them (a job cancelled mid-send is released with its attempt
given back and sent again by the next instance), and exits about 9 s after the
signal at the latest. This assumes the stop timeout of the container is the
Docker default of **10 s** (check the service's stop grace period if it was changed); with a shorter one a job may be
killed mid-flight, which is safe: its lease (5 minutes) expires and another
worker takes it over, at the price of a possible duplicate email. The HTTP
drain still allows up to 15 s for slow requests, so the effective limit on a
slow deploy is the container's stop timeout.

`DB_MAX_CONNS` must be at least 7 (the API refuses lower values; 6 before M3-T09); the worker
and the sweeper share that pool with requests.

## Watching the queue

All queries are for `psql` as the database owner on `kourassa-db` (payloads may
contain addresses and links: do not paste them anywhere).

```sql
-- what is waiting, running or dead
SELECT state, kind, count(*), min(run_at) FROM jobs GROUP BY 1, 2 ORDER BY 1, 2;

-- dead jobs (out of attempts or rejected for good), newest first
SELECT id, kind, attempts, max_attempts, last_error, updated_at
FROM jobs WHERE state = 'dead' ORDER BY updated_at DESC LIMIT 50;

-- jobs that are failing but still retrying
SELECT id, kind, attempts, last_error, run_at FROM jobs
WHERE state = 'queued' AND attempts > 0 ORDER BY run_at;
```

`last_error` holds the first 500 bytes of the last error (for SMTP, the server's
reply, for example `550 5.1.1 <redacted>@example.test: Recipient address
rejected`). The recipient's address is redacted from SMTP errors before they are
stored or logged; the recipient is still in the job's `payload` until the job is
deleted. Dead jobs are deleted after
30 days. To retry a dead job once the cause is fixed:

```sql
UPDATE jobs SET state = 'queued', attempts = 0, run_at = now(), last_error = NULL
WHERE id = '<job id>' AND state = 'dead';
```

The worker and the sweeper log failures as JSON on stderr (`jobs: attempt
failed, will retry`, `jobs: job is dead`, `sweeper: task failed`), visible in
the CapRover app logs.

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| API exits at startup naming `SMTP_HOST` / `SMTP_FROM` / `MAILER` | `MAILER=smtp` without the settings, or a typo in `MAILER` |
| `smtp starttls: x509: ...` | the SMTP certificate is not valid for `SMTP_HOST` (name mismatch, self-signed, expired) |
| `the server does not offer STARTTLS; refusing to send unencrypted` | wrong port, or the server has TLS disabled; use 587 with STARTTLS or 465 |
| `smtp auth: 535 ...` | wrong `SMTP_USERNAME` / `SMTP_PASSWORD` |
| `smtp rcpt to: 550 ...` | the server rejects the recipient (job goes dead at once) or relaying is denied for the sender |
| sent but lands in spam or is rejected by a university | SPF, DKIM or DMARC missing or misaligned, PTR mismatch, or a blocklisted IP; read the headers of the received message |
| queued jobs never run | the worker only runs inside the API process; check the API is up and its log; a binary only claims kinds it has handlers for |
