# Quiz attempts (M3-T06)

Code: `backend/internal/attempts`, migration `00050_attempts.sql`, queries `internal/db/queries/attempts.sql`. Students answer (M3-T08), are scored (M3-T09) and see it all (M3-T07) in the next tasks.

## Data (org RLS, the class's org)
- `attempts(id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, extension_s, state, submitted_at, score, device_log, created_at)`: `state` is `in_progress`, `submitted` or `scored`; `submitted_at` is set exactly when it is not in progress. One attempt in progress per student and quiz (a partial unique index); `attempt_no` is 1 to 10 and unique per student and quiz.
- `attempt_questions(attempt_id, org_id, position, question_id, points, snapshot)`: the attempt's own copy of each question, in the attempt's order. `snapshot` holds the kind, the prompt, the data with the choices or the words in this attempt's order, and the key. Written once, at the start: editing the bank, or the quiz, never changes a started attempt (M3-T05's acceptance, guaranteed here).
- `app_attempt_questions(quiz, org, account)`: a definer that reads the quiz's questions (professor-owned, owner RLS) for an active member of the quiz's class, a published quiz, and the transaction's own account only.

## Rules
- **Deadline** (`attempts.Deadline`): `deadline_at = min(started_at + time limit, closes_at) + extension`. No time limit: `closes_at + extension`. The extension may pass the close (Round 58).
- **Start** (`POST /app/me/classes/{id}/quizzes/{qid}/attempts`, an active member of the class):
  - An attempt in progress before its deadline is **resumed**: the same attempt, the same order (`200`).
  - One in progress past its deadline is submitted as it stood (`submitted_at = deadline_at`; M3-T09 scores it), then a new one may start.
  - A new attempt (`201`) needs: the quiz published and its window open (`409 quiz_not_open` before `opens_at`); the start before `closes_at + extension` (`409 quiz_closed`, ROADMAP issue 9); attempts left (`409 no_attempts_left`); a class that is not read-only (`409 class_read_only`).
  - A draft, another class, a pending or removed member: `404`.
  - The questions are shuffled when the quiz says so (default), and so are the choices of single and multiple questions and the word bag's words, with the process's concurrency-safe generator.
  - Each attempt gives its choices and words **fresh random IDs**, and its copy of the key the same ones: an ID sent to a student says nothing of the order the professor wrote the choices in (bank IDs were time-ordered before M3-T06; new ones are random) and is not shared with the other students. Grading reads the snapshot only.
  - The start takes the quiz's row in share mode (a professor's change to it waits for the start) and a lock per student and quiz (a double tap starts one attempt).
- **Read** (`GET /app/attempts/{id}`, its student only, `404` otherwise): `{attempt: {id, quiz_id, class_id, title, attempt_no, max_attempts, state, navigation, started_at, deadline_at, submitted_at, server_time, questions: [{question_id, position, kind, prompt_md, points, choices?, blanks?, words?}]}}`. Never a key or the partial-credit flag. `server_time` lets the timer follow the server's clock.
- **Device log:** each read (and the start) adds the device to `device_log` when it is not the last one there: a hash of the user agent and the client's own device id (`X-Kourassa-Device`), with the time; the last 50. No IP and no user agent are kept.
- **The deadline follows the quiz:** when an open quiz's close moves (later or earlier), when it is closed by hand, and when a student's extension is given, changed or taken away during it, the deadline of the attempts in progress is computed again with the same formula from the quiz as it is then (`RecomputeAttemptDeadlines`). Pushing the close back after a network problem reaches the students who already started; a hand close ends their attempts now, plus their extension. Never at or before the attempt's start.
- **Impersonation** reads an attempt and never starts one (`403 read_only_impersonation`) nor writes the device log.

## Data rights
The device log is a hash, but it identifies a device: M3-T19 clears it (and the attempts' other personal data) when a student's account is deleted.

## Tests
`internal/attempts/attempts_test.go`: the deadline formula (late start, extension past the close, no limit: the acceptance check), start and resume in the same order (the acceptance check), no key in the answer, a bank edit not reaching an attempt, the expired attempt submitted and a second one started, no third, the window and an extension past the close, the refusals (another class, a professor, a pending member, a read-only class, a draft, an impersonation; the definer for another account), the device log, and a double tap starting one attempt; other students (a classmate, a student of the org outside the class, a student of another org) neither read nor start someone's attempt; the snapshot's own IDs and key.
