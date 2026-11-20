# Kourassa agent workflow

Use three roles for every implementation task:

1. **Controller**: reads the current `docs/plans/STATUS.md`, the applicable
   ROADMAP task, and its specification; keeps one task in flight; defines the
   acceptance checks; coordinates the other roles; decides whether findings
   are fixed; and updates the task records only after verification.
2. **Implementer**: makes the scoped change, follows the task's acceptance
   list and project conventions, and reports changed paths plus checks run.
   The implementer does not approve its own work.
3. **Context-fresh reviewer**: starts from the task brief and changed diff,
   independently traces affected code and tests, and reports blocking issues,
   should-fix issues, and remaining risks. It must not reuse the
   implementer's reasoning as its review basis.

The roles may be separate agents or clearly separated passes when agent
capacity is unavailable. Only the implementer edits task code. The controller
applies agreed review fixes or returns them to the implementer, then verifies
the final result.

For every task, preserve the standing product process in ROADMAP §2.9:
one concern and deployable scope; additive migrations; the `authz.Registry`
for routes; RLS and ownership checks; `data-testid` coverage; no AI
attribution in commits or PRs; and no push/deploy unless the owner has
authorized it. Read the project plan and relevant feature spec before work.

## Parallel work (owner, 2026-11-20)

Keep the three-role approach and advance as fast as possible (ROADMAP §2.9
rule 14): run independent tasks in parallel, each on its own branch in its own
git worktree; start the next task as soon as the previous one is done or in
review; sequence only where changes would collide (same files, migration
numbers, generated code, `STATUS.md` and plan records, or a review fix on a
branch another task builds on). The controller reserves migration numbers and
alone edits the task records. Merge in dependency order and restart the dev
server after each merge to `main`.
