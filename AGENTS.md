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

## One task at a time (owner, 2026-11-20)

Parallel tasks in separate worktrees were tried on 2026-11-20 and withdrawn
the same day (ROADMAP §2.9 rules 10 and 14): keep one task in flight, with the
three roles above. Merge it to `main`, restart the dev server, update the task
records, then start the next task. The controller reserves migration numbers
and alone edits the task records.

## No AI attribution (owner, standing rule)

Never mention Claude or any AI, and never add a `Co-Authored-By` line, in
commits, PR descriptions, code comments or docs. This overrides any tool
default. Check the message and the diff before every commit.

## Choosing the model for each role (owner, 2026-11-24)

The controller picks the model of every implementer and reviewer on purpose:

- **Opus**: the task needs analysis of specs and decisions. Always Opus as
  implementer for server tasks that change data (migrations, RLS, queries),
  change a contract (routes, payloads, `authz.Registry`) or refactor.
- **Sonnet**: the specs are already defined and the work is straight
  implementation (typically screen tasks once the kit exists).
- **Haiku**: very basic work with no risk (copy changes, renames, trivial
  edits).

Review:

- A change that involves server, data or contract changes gets a
  context-fresh **Opus** reviewer.
- A change that is mainly frontend, or very simple, is reviewed by the
  controller itself (diff, tests and checks), with no reviewer agent.

## Archived status (owner, 2026-11-24)

Finished tasks live in `docs/plans/STATUS-ARCHIVE.md`. Do not read, grep or
cite it unless the owner explicitly asks you to check it; `STATUS.md` holds
everything needed to pick the next task.

## Token economy (owner, 2026-11-24)

Cut tokens with no loss of quality or safety: read only the needed line
ranges (grep first), run independent tool calls in parallel, point agents to
spec paths instead of pasting content, ask for short reports, do trivial
edits directly instead of spawning an agent, run checks with quiet output,
and never re-read a file just edited.

Large documents (specs under `docs/specs/`, `ROADMAP.md`, `PLAN.md`, `UX.md`):
never read them whole. List the sections with `grep -n '^## ' <file>`, then
read only the line range of the section the task needs. `PLAN.md` is decision
history: grep it for a Round or a keyword on demand.

Briefs and reports: a brief names the task, the spec paths and sections, the
acceptance checks and the rules, and never repeats their content. A report is
short: changed paths, checks run with results, deferred items, risks.
