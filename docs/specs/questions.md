# Question bank (M3-T01 to M3-T03)

Code: `backend/internal/questions` (types, checks, grading: pure), `backend/internal/courses/questions.go` (routes), migration `00044_questions.sql`, queries `internal/db/queries/questions.sql`; web `web/src/workspace/questions-api.ts`, `web/src/pages/QuestionBank.tsx`, `web/src/pages/QuestionPage.tsx`.

## Data
- `questions(id, course_id, owner_id, kind, prompt_md, data, answer_key, default_points, tags, copied_from, created_at, updated_at)`: one bank per course, professor-owned like the course (no `org_id`).
- `kind`: `single`, `multiple`, `true_false` (M3-T01), `numeric`, `short_text` (M3-T02, migration `00045`). `word_bag` (M3-T03, migration `00046`). `essay`, `code` (M5-T01a, migration `00071`: graded by the professor, below). `matching`, `ordering` (M10-T02a, migration `00105`: below). `cloze` (M10-T03a, migration `00106`: below).
- `prompt_md`: Markdown, 1–20,000 characters, rendered in the browser (`docs/specs/markdown.md`). It may show the course's images (`/app/files/{id}`).
- `data` (jsonb) is what a student may see; `answer_key` (jsonb) is what only the professor and the grader see. They are separate columns so that a student read can never select the key by accident.

| Kind | `data` | `answer_key` |
|---|---|---|
| `single` | `{"choices": [{"id", "text"}]}` | `{"correct": [id]}` (exactly one) |
| `multiple` | `{"choices": [...], "partial_credit": bool}` | `{"correct": [id, …]}` (one or more) |
| `true_false` | `{}` | `{"value": bool}` |
| `numeric` | `{}` | `{"number": n, "tolerance": t}` (`t` ≥ 0; left out = 0 = exact) |
| `short_text` | `{}` | `{"accepted": ["…", …]}` (1 to 10) |

| `word_bag` | `{"blanks": n, "words": [{"id", "text"}]}` | `{"blanks": [word id, …]}` |
| `matching` | `{"premises": [{"id", "text"}], "responses": [{"id", "text"}], "partial_credit": bool}` | `{"pairs": {premise id: response id}}` |
| `ordering` | `{"items": [{"id", "text"}], "partial_credit": bool}` | `{"order": [item id, …]}` (the right order) |
| `cloze` | `{"cloze": [{"kind": "text"} \| {"kind": "list", "options": [{"id", "text"}]}], "partial_credit": bool}` | `{"cloze": [{"accepted": ["…"]} \| {"correct": option id}]}` |
| `essay` | `{"max_words": n}` (left out: no limit) | `{"guidance": "…"}` (left out: none) |
| `code` | `{"language": "python"…}` | `{"guidance": "…"}` |

- **Numeric:** the number is at most 1e12 in size with six decimals at most; so is the tolerance, which is 0 or more.
- **Short text:** 1 to 10 accepted answers, each 1–200 characters on one line, stored as typed (spaces trimmed and collapsed). Two that compare equal once normalized are one: the first is kept.

- **Choices:** 2 to 10; text 1–500 characters on one line, plain text (not Markdown), no two alike.
- **Choice IDs are stable.** The server gives each choice an ID (a UUID) when it is first saved. On an update, a choice sent with its ID keeps it whatever its text or place; one sent without an ID is new; one left out is gone, and its ID is never accepted again. A client cannot choose an ID (`400 invalid_choices`). The key and, later, saved answers name choices by ID, so reordering, rewording and shuffling never change what is right.
- `default_points`: more than 0, at most 100, two decimals at most; 1 by default. A quiz may give the question other points (M3-T05).
- `tags`: at most 10, each 1–40 characters, no comma (Latin or Arabic); trimmed, inner spaces collapsed, each once whatever the case. The filter and the bank's tag list ignore the case too. Choices and tags refuse control and format characters (bidi overrides).
- An update replaces the whole question: points left out are 1, tags left out are none.
- At most 2,000 questions per course (`409 too_many`).
- **Owner RLS** (`app_enable_owner_rls`), plus the collaborators of a shared course (M10-T04a): the bank goes with its course, read by every role and written (create, update, retire, restore, delete) by `edit` only; `…/uses` and the rubric routes stay the owner's (`docs/specs/courses.md`, "Sharing with named professors"). An editor's change reaches only attempts started later (the snapshot). `kourassa_app` has `SELECT, INSERT, DELETE` and `UPDATE (prompt_md, data, answer_key, default_points, tags, updated_at)`: no owner, course or kind change.
- `copied_from`: the **origin** of a question copied by a quiz import (M3-T12; no FK, the origin may go): the question it was first copied from, never an intermediate copy. The list and a question's page give `copied_from: {course_id, course_title}`, the origin's course, while the origin is there (else `null`; the list joins it in its one query); the web bank shows "Copiée de « cours »". An import reuses a copy instead of copying again (`docs/specs/quizzes.md`, "Quiz import").
- No student route reads this table. Students will meet questions only through an attempt's snapshot (M3-T06).

## Essay and code (M5-T01a)
- Answered with a text typed in the editor and **graded by the professor**, never by `Grade` (`questions.Manual`; `Grade` gives 0). **Code is never executed**: its `language` only picks the highlighting.
- `max_words` (essay): 0 to 1,500 (owner, 2026-11-13: one limit for the form and the answers; 0 means the highest, 1,500 words); a code question has none (`400 invalid_max_words`). `language` (code): one of `questions.Languages` (python, java, c, cpp, csharp, javascript, typescript, php, sql, bash, go, rust, kotlin, r, matlab, haskell, ocaml, prolog, plaintext; `400 invalid_language`); an essay has none. `guidance`: the professor's grading notes (a model answer, what to look for), multiline, at most 5,000 characters (`400 invalid_guidance`), line ends normalized and trimmed; in the key, so never sent to a student (an attempt's snapshot keeps it with the key).
- The API's question adds `max_words`, `language`, `guidance` (0 and "" for the other kinds); the body takes them.
- **In quizzes** (M5-T01b): they join a quiz like any question (M5-T01a refused them, `409 manual_question`, until their answering came); answering and the pending result: `docs/specs/attempts.md` (Essay and code answers).
- **Web:** the form's "Rédaction" and "Code" types: the word limit (essay) or the language (code), and "Notes de correction" ("visibles par vous seul"). fr and ar.
- Tests: `internal/questions/questions_test.go` (`TestBuildManual`), `internal/courses/courses_test.go` (`TestManualQuestionKinds`), `internal/quizzes/quizzes_test.go` (`TestManualQuestionsJoin`); web `QuestionBank.test.tsx` (essay and code), `QuizBuilder.test.tsx` (an essay in the picker).
- **Rubric** (M5-T03b): an essay or a code question takes one of the professor's rubrics as a snapshot (`questions.rubric`; a CHECK keeps it off the other kinds, `409 rubric_wrong_kind`), replaced or detached until an answer to it is graded in any class (`409 rubric_in_use`): `PUT`/`DELETE /app/courses/{id}/questions/{qid}/rubric`, the "Grille d'évaluation" section of the question's page. The question's `GET`/`PUT` answers carry `rubric` and `graded`; the quiz import's copy keeps the snapshot; an attempt never holds it. Spec: `docs/specs/rubrics.md` (Attaching a rubric).

## Retiring (M3-T05a)
- A question a quiz uses cannot be deleted (`409 question_in_use`): the quiz rests on it. A professor can **retire** it instead (`questions.retired_at`, migration `00049`): it leaves the bank's list and the quiz builder's picker, the quizzes that use it keep it (a retired question stays in a quiz that has it and joins no other), and it can be restored. Retired questions do not count toward the bank's 2,000; the bank holds 10,000 at most in all.
- `GET …/questions/{qid}/uses` lists the quizzes using it, in any of the professor's orgs (`app_question_quizzes`, a definer answering only for the transaction's own account; 50 at most), each with whether it has **opened** (open or closed: it keeps the question).
- A draw's candidate counts as a use (M10-T01b, migration `00104`): the delete is refused the same way (`409 question_in_use`), retiring keeps it in the draw, and `DELETE …/items/{questionId}` takes it out of the draw unless the draw would hold fewer than it picks (`409 pool_too_small`).
- A quiz not yet open gives a question back: `DELETE /app/classes/{id}/quizzes/{qid}/items/{questionId}` (the class's org; a scheduled quiz keeps its last question, `409 no_questions`; an opened one refuses, `409 quiz_locked`). Then the delete goes through.
- `POST …/questions/{qid}/retire`, `…/restore`: `200 {question}` with `retired_at`; twice changes nothing; a restore past the cap is `409 too_many`. Audit: `course.question_retired`, `course.question_restored`, `quiz.item_removed`.
- `GET …/questions?retired=1`: the retired questions (and their tags) instead of the active ones.
- Web: the bank's "Statut" filter (Actives, Retirées; in the address), a retire / restore button per question, and a delete dialog that lists the quizzes using the question: "Retirer de ce quiz" for one not yet open in this institution, "Déjà ouvert : il la garde" or "Autre établissement" otherwise, and "Retirer de la banque".

## Grading (`questions.Grade`)
The share of the question's points an answer earns, from 0 to 1. Choices are compared by ID only.
- `single`: 1 for exactly the right choice (one pick).
- `multiple`, no partial credit: 1 for exactly the right set, else 0.
- `multiple`, partial credit: `(right picks − wrong picks) / right choices`, never under 0. Ticking everything earns nothing unless every choice is right.
- `true_false`: 1 for the right value.
- `numeric`: the student's text is read as a number (`ParseNumber`); 1 when it is within the tolerance of the key's number (the bounds included; the slack covers only float rounding, a few units in the last place, so an exact question stays exact for large numbers). Text that is not a number earns 0.
- `short_text`: 1 when the student's text equals an accepted answer once both are normalized.
- `matching`, `ordering`: below (partial credit per question).
- A pick that is not one of the question's choices counts as a wrong pick; no answer earns 0.

## Word bag (M3-T03)
- The professor writes each blank as its right word between double brackets: `Le tri [[fusion]] est en O(n [[log]] n)`. Up to 20 blanks; a word has 1–60 characters on one line, without brackets. Up to 20 distractors (wrong words), none equal to a right word.
- **Stored:** `prompt_md` holds numbered markers (`[[1]]`, `[[2]]`), so it shows no answer and can go to a student as it is. `data.words` is the bag, right words and distractors together, ordered by text (an order that says nothing; an attempt shuffles it again). Word IDs are random UUIDs given in that order, never time-ordered or in the order of the blanks: sorting the bag by ID tells nothing. `answer_key.blanks` names the right word's ID for each blank. The professor's API gives the prompt back as written (`questions.Authored`) and the distractors.
- **Word IDs are stable** like choice IDs: on an update a word still in the bag keeps its ID (matched by text; one ID per copy when a word fills two blanks).
- **Grading** (`gradeWordBag`): the share of the blanks holding their word, so partial credit is the rule. A blank is right when the word in it reads as its right word: with a word in two blanks, either copy fits either blank. A tile counts once (the first blank naming it); an unknown ID or an empty blank earns nothing.
- **Answering** (`web/src/quiz/WordBagAnswer.tsx`, a lazy chunk; the professor's form shows it as "Aperçu côté étudiant", the quiz screen of M3-T07 will use it): the prompt with a slot per blank and the bag under it. Tap (phone): a word goes into the selected blank, the first empty one by default; a filled blank tapped gives its word back. Drag (mouse): a word onto a blank, from blank to blank, or back to the bag. Slots and tiles are buttons (keyboard: the same as tapping; the focus follows to the next empty blank), at least 44 px high. A blank goes through the Markdown renderer as one private-use character and its slot is then put in text nodes only, by the marker's own number: a marker in a highlighted code block keeps its blank; one in an attribute (an image's alt, a link's title) or inside a link is not a slot. The slots are built after the sanitizer from digits and escaped text only.
- A marker inside a code block is a blank too. Brackets escaped in Markdown (`\[\[x\]\]`) are text, not a blank.

## Matching and ordering (M10-T02a)
Code: `internal/questions/matching.go`, migration `00105_question_kinds_matching_ordering.sql` (additive: widens `questions_kind_check`; its Down deletes the rows of the two kinds, as `00071`'s). Decisions 5 and 6 of `docs/plans/M10.md`.
- **Matching:** 2 to 10 pairs (`pairs: [{id?, premise, response}]`), each premise with exactly one right response (one to one), plus 0 to 5 extra responses (`distractors`, reused). Premises, responses and extras are plain text on one line, 1 to 300 characters (spaces trimmed and collapsed; control and bidi-override characters refused), no two premises alike, no two responses alike (extras included; an extra equal to a right response is `invalid_distractors`, a repeated extra is kept once). Errors: `400 invalid_pairs` (count, bounds, an unknown or repeated premise id), `duplicate_pairs`, `invalid_distractors`.
- **Ordering:** 3 to 10 `items: [{id?, text}]` (at least three: with two the "never shown solved" shuffle would always give the answer away) written in the right order, same text rules, no two alike. Errors: `400 invalid_items` (count, bounds, an unknown or repeated id), `duplicate_items`.
- **Stored:** matching `data.premises` in the author's order, `data.responses` (right and extra ones) ordered by text, `answer_key.pairs` mapping premise id to response id; ordering `data.items` sorted by their random ids (an order that says nothing), `answer_key.order` the item ids in the right order. All ids are random UUIDs (`uuid.NewString`, never time-ordered). `partial_credit` (in `data`) is the per-question switch for both kinds; the API takes `partial_credit` (a bool: absent is `false`; the form's default for a new question is on, T02b).
- **Ids are stable:** a premise or an item sent with its id keeps it (an id the question does not hold is refused, so a client cannot choose ids); a response keeps its id by its text (one id per text, as the word bag's words); anything new gets a new random id. The key follows the ids.
- **API:** no new route. The question gains `pairs: [{id, premise, response}]` (in the premises' order), `items: [{id, text}]` (in the right order), `distractors` (matching's extras) and `partial_credit`; empty arrays for the other kinds. The list gains nothing but the kinds (`kind=matching|ordering` filter). `questions.AuthoredPairs` and `AuthoredItems` give the professor back what was written.
- **Grading** (`gradeMatching`, `gradeOrdering`):
  - matching, partial credit (default of the form): the share of the premises given their right response; a premise left out is unanswered; a response given to two premises can be right for one only. Without: 1 only when every premise is right.
  - ordering, partial credit: the share of the n-1 neighbouring pairs of the right order that stand next to each other, in that order, in the answer (moving the last of five items to the front earns 3/4, the middle one to the end 2/4, two neighbours swapped 1/4, a reversed order 0; a random order earns about 1/n). An answer that is not a permutation of the items earns 0. Without partial credit: 1 only for the exact order. The review marks the same pairs (`attempts.md`, Matching and ordering answers), never positions: an item moved elsewhere breaks at most three pairs, and the marks say so.
- **Answers and attempts:** `docs/specs/attempts.md` (Matching and ordering answers).
- **Import:** a quiz import copies the question as it is (kind, data and key with their ids), like any kind. **AI generation** keeps its five kinds. **Export, deletion, purge:** the saved answer is stored JSON (an object for matching, an array for ordering) in `answers.csv` and `data.json` as for the other kinds; the attempts and answers follow the existing deletion and class purge rules (nothing kind-specific).

## Cloze (M10-T03a)
Code: `internal/questions/cloze.go`, migration `00106_question_kind_cloze.sql` (additive: widens `questions_kind_check` to all eleven kinds; its Down deletes the `cloze` rows and restores the ten-kind list). Decision 7 of `docs/plans/M10.md`.
- **Written** in the prompt between double braces, beside (and apart from) the word bag's `[[…]]`:
  - `{{Rabat}}` or `{{Rabat|الرباط}}`: a **typed** blank; any listed answer is right, compared as a short text (`Normalize`). 1 to 10 answers of 1 to 200 characters on one line; two answers equal once normalized are kept once (the first). A bad answer (too long, nothing left once normalized, more than 10) is `400 invalid_answer`.
  - `{{Rabat|~Fès|~Tanger}}`: a **list** blank (a select): exactly one option without `~` (the right one, anywhere in the list) and 1 to 9 with `~` (wrong ones), 1 to 100 characters each, none equal to another once normalized.
  - 1 to 20 blanks. A blank holds one line and no `{` or `}` (`|` separates, a leading `~` marks a wrong option). An empty blank or part, an unclosed `{{` (no `}}` on its line), a list without exactly one right or without a wrong option, a control or bidi-override character: `400 invalid_blanks`. `\{` escapes: `\{\{x}}` is text (as Markdown reads it), `\\` is a backslash. `[[x]]` stays text in a cloze, `{{x}}` stays text in a word bag.
  - The server reads the raw prompt: a blank in a code block is a blank; it does not look for links or image alts (the web renders a marker there as text, as the word bag's, and the form's summary names the blank so the author sees it: T03b).
- **Stored:** `prompt_md` with numbered markers (`{{1}}` … `{{n}}`, so it can go to a student as it is); `data.cloze` one entry per blank (`{kind: text}` or `{kind: list, options}`, deviating from decision 7's `data.blanks`, which the word bag already uses as a count); `answer_key.cloze` the accepted answers or the right option's id. List options are stored ordered by text with random UUIDs (an order that says nothing); typed answers keep the author's order.
- **Ids are stable:** a list option keeps its id by text across an update (one id per copy, as the word bag's words, whichever blank it is now in); anything new gets a new random id. A blank has no id: the key and the answer follow the blanks' order.
- **API:** no new route. The body takes `prompt_md` with the blanks as written and `partial_credit` (a bool: absent is `false`; the form's default for a new question is on, T03b). The read gives `prompt_md` as written (`questions.AuthoredCloze`: the right option first in a list) and `blanks: [{kind, accepted?}|{kind, options: [{text, correct}]}]` for the form's summary; an empty array for the other kinds. `kind=cloze` filters the bank.
- **Grading** (`gradeCloze`): the share of the blanks right with partial credit, else 1 only when all are. A typed blank is right when `Normalize` of the text equals `Normalize` of an accepted answer (an empty text is wrong); a list blank when the id is the right option of that very blank (an id of another blank, or `""`, is wrong).
- **Web (M10-T03b):** the form's "Texte à trous (saisie ou liste)" (`web/src/pages/ClozeFields.tsx`, `web/src/workspace/cloze.ts`, `web/src/quiz/ClozeAnswer.tsx`; the word bag keeps "Texte à trous"). The prompt is the Markdown editor, with the blanks written as above; under it:
  - a legend (`question-cloze-legend`) of the syntax: `{{Rabat|الرباط}}` typed (`|` separates up to ten accepted answers), `{{Rabat|~Fès|~Tanger}}` a list (the right option without a sign, the wrong ones with `~`), 1 to 20 blanks on one line with no `{` or `}` inside, `\{\{` to write `{{` as text (also inside inline code, where the backslashes then stay visible), and that a typed answer is compared without case, accents or final punctuation;
  - a live summary, one line per blank (`question-cloze-blank-{n}`): "Trou 1 : à saisir — Rabat, الرباط", "Trou 2 : liste — Rabat ✓, Fès, Tanger" (the options as the professor wrote them, the right one first with a check and a hidden word). The form reads the prompt with its own port of the server's parser (`parseCloze`, the same tables as `internal/questions/cloze_test.go`; `normalizeAnswer` ports `Normalize`), so a malformed blank is named at once ("Trou 2 : une liste n’a qu’une seule bonne option…"), an unclosed `{{` is named with the text after it, and saving is refused with the same sentence before any request. The server's `invalid_blanks` and `invalid_answer` have cloze wording (`questions.error.clozeBlanks`, `clozeAnswer`) for what the form could not foresee;
  - "Crédit partiel", **on for a new question** and always sent explicitly (`partial_credit: true|false`: the server reads an absent value as false); on an edit the stored value;
  - "Aperçu côté étudiant": the question as `ClozeAnswer` shows it (the stored prompt with numbered markers, the options ordered by text), scored by the same comparison the review uses ("1 / 4 trous justes"); it waits for the blanks to be fixed when one is malformed.
  An edit reads `prompt_md` as written; the `blanks` of the read are not needed by the form (it reads the prompt). The bank's kind filter and the list's kind label include "Texte à trous (saisie ou liste)"; the list's excerpt shows a marker as an ellipsis.
- **Answers and attempts:** `docs/specs/attempts.md` (Cloze answers). **Import:** copied as it is, like any kind. **AI generation** keeps its five kinds. **Export, deletion, purge:** the saved answer is a JSON array of strings in `answers.csv` and `data.json` (the cell starts with `[`, so never a formula); the attempts and answers follow the existing deletion and class purge rules (nothing kind-specific).

## Normalization (`questions.Normalize`, M3-T02)
Two short answers are the same when they differ only by:
- case and accents (`Épée` = `epee`), ligatures and width forms (NFKD; `cœur` = `coeur`, `æ` = `ae`, `ß` = `ss`);
- Arabic diacritics (tashkeel, dagger alef) and the tatweel;
- Arabic letter variants: the alef forms (أ إ آ ٱ → ا), a hamza on its seat (ؤ → و, ئ → ي), ta marbuta / ha (ة → ه), alef maqsura / ya (ى → ي), the Persian kaf and ya, and presentation forms (`ﻻ` = `لا`);
- the kind of apostrophe or dash, invisible format characters, and any run of spaces;
- punctuation closing the answer (`. ! : ; ،`): a phone adds a full stop after a double space;
- Arabic-Indic digits (compared as Latin digits).

Other punctuation and letters are kept: `a.b` is not `ab`, `سماء` is not `سما`. A mark on a symbol is not an accent: `≠` is not `=`, `∉` is not `∈`.

Known limit: two seats for the same hamza are two spellings (`مسؤول` and `مسئول` differ); the professor lists both.

`ParseNumber` reads a number as typed: a decimal comma or point (Latin, the Arabic comma `،` or the Arabic decimal separator `٫`); Latin or Arabic-Indic digits; a leading sign; spaces or the Arabic thousands separator between thousands. No exponent, no superscript or other digit-like character (`3²` is refused), and `1,234.5` is refused rather than guessed. The professor's number field reads numbers the same way.

## API (Professor)
| Route | Behaviour |
|---|---|
| `GET /app/courses/{id}/questions?tag=&kind=&cursor=&limit=` | `{questions: [{id, kind, excerpt, points, tags, updated_at}], tags, next}`: newest first, 50 per page at most (keyset on `id`, UUIDv7). `excerpt` is the first 300 characters of the prompt; no choices, no key. `tags` are the whole bank's (500 at most). |
| `POST /app/courses/{id}/questions` `{kind, prompt_md, choices?: [{text, correct}], partial_credit?, value?, number?, tolerance?, accepted?, distractors?, pairs?, items?, points?, tags?}` | `201 {question}`. A cloze takes its blanks in `prompt_md`. |
| `GET /app/courses/{id}/questions/{qid}` | `{question}` with `choices: [{id, text, correct}]`, `partial_credit`, `value`, `number`, `tolerance`, `accepted`, `distractors`, `pairs`, `items`, `blanks`. A word bag's `excerpt` in the list shows `[[n]]` markers (the web shows `…`). |
| `PUT /app/courses/{id}/questions/{qid}` (same body, `choices[].id` for kept choices) | `200 {question}`; the kind stays (`400 invalid_kind`). |
| `DELETE /app/courses/{id}/questions/{qid}` | `204`. |
| `POST /app/courses/{id}/questions/copy` `{source_id, question_ids}` | `200 {questions, copied, skipped}`: copies of the picked questions of another of the professor's courses, or of a course shared with them at `copy`/`edit`, into this one (the owner's). Origin by `copied_from`, retired and already-held origins skipped (M10-T04b; `docs/specs/courses.md`, "Copying from a shared course"). |

Errors: `400 invalid_kind`, `invalid_prompt`, `invalid_choices`, `duplicate_choices`, `invalid_answer`, `invalid_tolerance`, `invalid_blanks` (word bag and cloze), `invalid_distractors`, `invalid_pairs`, `duplicate_pairs`, `invalid_items`, `duplicate_items`, `invalid_max_words`, `invalid_language`, `invalid_guidance`, `invalid_points`, `invalid_tags`, `bad_cursor`, `bad_limit`; `409 too_many`; another owner's course or question `404`. The admin and students get `403`; an impersonation reads and is refused writes.

Audit (IDs only, never the text): `course.question_created` (question, kind), `course.question_updated`, `course.question_deleted`.

Every write takes the course's row lock, as the outline's writes do.

## Images
A prompt's images are course files (`docs/specs/files.md`): uploaded through `POST /app/courses/{id}/files`. A question's prompt counts as a use of a file: `UnusedCourseFiles` and `app_orphan_course_files` look at `questions.prompt_md` too. An image taken out of a saved prompt, or a deleted question's images, are released like a page's (the row goes and the bucket object is deleted once no course uses it). A student cannot download an image that only a question uses (`app_course_file_for_student` knows released content only); M3-T07 opens it through an attempt (`docs/specs/attempts.md`, Prompt images).

## Web
- The course page has two tabs: "Contenu" (the course's form, outline and syllabus; kept mounted, so unsaved text survives a look at the bank) and "Banque de questions" (`?tab=questions`, with `tag` and `kind` in the address).
- The bank: tag and type filters, "Nouvelle question", the questions newest first (the start of the prompt as plain text, type, points, tags), delete after a confirmation, "load more".
- `/workspace/$orgId/courses/$courseId/questions/new` and `…/questions/$questionId`: one form. Type (new question only), prompt (the Markdown editor with preview and images), then the type's part: choices with a radio (single) or a checkbox (multiple) for the right ones, add / remove / move up and down, and "Crédit partiel" for multiple; or Vrai / Faux; or the expected number and its tolerance; or the accepted answers, one per row. Points and tags (comma-separated; the Arabic comma works too).
- The form names the first problem once a save was tried, before any request. Owner rules: after a create, the bank without filters; after an edit, the question's page.

## Tests
- `internal/questions/cloze_test.go` (M10-T03a): the parser tables (alternatives, list blanks, escaped braces, markers in code, a link and an image alt, `[[x]]` and `{{x}}` left as text, Arabic with diacritics, bounds and every `invalid_blanks` / `invalid_answer` case), the round trip through `AuthoredCloze`, ids stable across an update, grading (all, some, none, partial off, another blank's option); `internal/courses/cloze_test.go` (the bank's routes, stored shape, access); `internal/quizzes/import_cloze_test.go`; `internal/datarights/cloze_export_test.go`.
- `internal/questions/questions_test.go`: the checks of each kind, choice IDs across an update, grading by ID (stored order, shuffled order and pick order change nothing), prompt, tags and points.
- `internal/questions/normalize_test.go`: the normalization tables in French and in Arabic (what is the same, what stays different), numbers as typed, numeric and short-text checks and grading.
- `internal/questions/wordbag_test.go`: blanks to markers and back, the bag's order, word IDs across an update, the checks, and the grading per blank (twin words, a tile used twice, unknown IDs, a shuffled bag).
- `internal/courses/courses_test.go` `TestQuestions`: create, list (filters, pages, no key), update keeping IDs, the stored key, access (404 for another professor and through another course, 403 student, read-only impersonation), owner RLS on the table (read, insert, update), the kind's grant, audit without content.
- `internal/files/course_files_test.go`: a prompt's image is released when taken out or when the question is deleted, and the orphan cleanup leaves a prompt's image alone.
- `web/src/workspace/cloze.test.ts` (M10-T03b: the same parser tables as the server's, the normalization, the marks), `web/src/quiz/ClozeAnswer.test.tsx`, `QuestionBank.test.tsx` (the cloze form); `e2e/tests/cloze.spec.ts`.
- `web/src/pages/QuestionBank.test.tsx`; `e2e/tests/courses.spec.ts` (create, filter, edit, delete; a word bag written and answered by tapping on a 360 px viewport, without overflow).
