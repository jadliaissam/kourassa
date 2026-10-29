# Releases

One file per release tag (`pilot-v0.0`, `pilot-v0.1`, ...), named after the
tag, e.g. `pilot-v0.1.md`. Each note lists:

- the tag and the commit sha it points to (the deployed image tag),
- the date it went live,
- what changed for users (by milestone task id),
- operator notes: new environment variables, migrations, manual steps.

Every merge to `main` is deployed automatically; a release tag marks a
milestone, not a deploy. To roll back, see `docs/ops/rollback.md`.
