# Exam day

What to do when a quiz is an exam: before it, if the server fails during it, and after it. Documented only: the risk of a failure mid-exam is accepted (ROADMAP M3-T20). How the quiz behaves is in `docs/specs/quizzes.md` and `docs/specs/attempts.md`; the load it was tested at is in `docs/perf/quiz.md`.

## What the app does on its own
- Every answer is saved to the server as the student moves on, about every few seconds (an acknowledged save is in the database; the load test lost none of 300 students' saves over 20 minutes).
- A phone that loses the connection keeps typing: the answers wait on the phone ("Hors ligne · gardé sur cet appareil") and are sent when the connection comes back, also after a reload of the page.
- At the quiz's close, every attempt still open is submitted with what the server holds, and scored, within seconds (the load test: 300 attempts in under 5 s). Nobody needs to press "Remettre".
- A student whose phone dies can continue on another device: the attempt resumes there with the saved answers.

## Before the exam (the day before)
1. **Take a database dump by hand.** There are no automated backups yet (M0-T22 is deferred, gate G5). On the server: `docker exec $(docker ps -qf name=srv-captain--kourassa-db) pg_dump -U <user> -Fc <db> > kourassa-$(date +%F).dump`, then copy the file off the server. Without it, a lost database cannot be restored.
2. **Check what is live:** `curl -s https://kourassa-web.captain-3.duckdns.org/revision.txt` is the expected sha and `/healthz` answers `{"db":"up","status":"ok"}`. Do not deploy on exam day, nor the evening before.
3. **The quiz:** published, the window right (the org's time, to the minute), a time limit or none, one attempt, extensions set for the students who have them (`Plus de temps`).
4. **A dry run:** a test student account starts the quiz on a phone over the campus Wi-Fi, saves an answer, reloads, and sees it.
5. **Paper copies** of the questions for the room, enough for everyone, and the student list.

## During the exam
- Keep the quiz's live panel open (the quiz page, "Suivi en direct"): it shows who is answering, who has submitted, and each student's time left.
- **One student's phone fails:** they continue on another device (a classmate's phone after logging out, a laptop); the attempt resumes. If their time is short, give them more on the spot (`Plus de temps` on their row; once the quiz is closed, only for a student whose attempt still runs).
- **Many students offline (Wi-Fi down) but the server up:** they keep answering on their phones; the answers go out when the Wi-Fi returns. **Before the close passes**, move the close later (the quiz's settings: an open quiz's closing date can be moved later, and the attempts follow), so that their answers arrive before it.
- **The server is down** (`/healthz` fails, the page does not load for anyone):
  1. Note the time. If it comes back before the close, nothing is lost: the phones send what they kept. Move the close later by the time lost, as soon as you can reach the page.
  2. If it will not come back in time (more than about 10 minutes, or past the close): switch to **paper**. Hand out the copies; the exam continues on paper for everyone, with the time remaining.
  3. When the server returns after the close, the attempts still open are submitted at the close with what the server held before the failure. Answers typed during the failure and not sent before the close are lost for the app (the quiz is closed and cannot be reopened); the paper copies are then the exam.
- **Restarting the server** (CapRover, `kourassa-api` → Save & Update): about a minute; phones reconnect by themselves and resend. Do not roll back the database during an exam.

## After a failure
- **Grades:** the quiz's results are a draft until published (M3-T16). Compare them with the paper copies of the students affected; set a grade by hand with an override (it keeps the student's own result next to it, and a reason). For the whole class, a manual column in the gradebook can take the paper exam instead of the quiz.
- **A second sitting:** a rattrapage column for the quiz (M3-T15), or a new quiz.
- **Restore** only if the database itself is lost: from the dump taken before the exam (`pg_restore -c` into a stopped app, then start it), which loses everything written since the dump, the exam's attempts included; the paper copies are then the exam. The rollback runbook (`docs/ops/rollback.md`) covers a bad deploy, not data.

## Known limits
- The tests ran on a laptop, not on the 2 GB server, with no network between the students and the server (`docs/perf/quiz.md`). Campus Wi-Fi and the real server are slower.
- A closed quiz cannot be reopened, and its close cannot be moved once passed.
- No uptime alert is set up yet (gate G11): watch the live panel.
