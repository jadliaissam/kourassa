package courses

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/questions"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

// Bounds of a course's question bank (M3-T01).
const (
	MaxQuestions    = 2000  // active questions per course
	MaxAllQuestions = 10000 // retired ones included: the table stays bounded
	QuestionsPage   = 50
	questionsLimit  = 256 << 10 // body bytes: a 20,000-character Arabic prompt and ten choices
)

// questionRoutes registers the question bank's routes (M3-T01). The bank is
// the professor's alone: no student route reads it.
func (s *Service) questionRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/courses/{id}/questions", authz.Professor, s.course(needRead, authz.Read, s.listQuestions))
	reg.Handle("POST /app/courses/{id}/questions", authz.Professor, s.course(needEdit, authz.Create, s.createQuestion))
	// Copies from another course's bank into this one, the owner's (M10-T04b).
	reg.Handle("POST /app/courses/{id}/questions/copy", authz.Professor, s.course(needOwner, authz.Create, s.copyQuestions))
	reg.Handle("GET /app/courses/{id}/questions/{qid}", authz.Professor, s.course(needRead, authz.Read, s.getQuestion))
	reg.Handle("PUT /app/courses/{id}/questions/{qid}", authz.Professor, s.course(needEdit, authz.Update, s.updateQuestion))
	reg.Handle("DELETE /app/courses/{id}/questions/{qid}", authz.Professor, s.course(needEdit, authz.Delete, s.deleteQuestion))
	reg.Handle("GET /app/courses/{id}/questions/{qid}/uses", authz.Professor, s.course(needOwner, authz.Read, s.questionUses))
	reg.Handle("POST /app/courses/{id}/questions/{qid}/retire", authz.Professor, s.course(needEdit, authz.Update, s.setRetired(true)))
	reg.Handle("POST /app/courses/{id}/questions/{qid}/restore", authz.Professor, s.course(needEdit, authz.Update, s.setRetired(false)))
	reg.Handle("PUT /app/courses/{id}/questions/{qid}/rubric", authz.Professor, s.course(needOwner, authz.Update, s.setQuestionRubric))
	reg.Handle("DELETE /app/courses/{id}/questions/{qid}/rubric", authz.Professor, s.course(needOwner, authz.Update, s.setQuestionRubric))
}

// QuestionChoice is a choice as the professor's form reads it, with the key.
type QuestionChoice struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Correct bool   `json:"correct"`
}

// Question is a question as the professor's API returns it, key included.
type Question struct {
	ID       uuid.UUID `json:"id"`
	Kind     string    `json:"kind"`
	PromptMD string    `json:"prompt_md"`
	// Choices and PartialCredit: single and multiple. Value: true_false.
	Choices       []QuestionChoice `json:"choices"`
	PartialCredit bool             `json:"partial_credit"`
	Value         *bool            `json:"value"`
	// Number and Tolerance: numeric. Accepted: short_text.
	Number    *float64 `json:"number"`
	Tolerance float64  `json:"tolerance"`
	Accepted  []string `json:"accepted"`
	// Distractors: word_bag (its right words are in PromptMD, as [[word]]);
	// matching: the extra responses.
	Distractors []string `json:"distractors"`
	// Pairs: matching (premise, its response; the premise's id is stable).
	// Items: ordering, in the right order (M10-T02a). PartialCredit above
	// serves multiple, matching and ordering.
	Pairs []questions.AuthoredPair `json:"pairs"`
	Items []questions.Choice       `json:"items"`
	// Blanks: cloze, a summary for the form (kind, accepted answers or
	// options); its prompt is given as written (M10-T03a).
	Blanks []questions.AuthoredBlank `json:"blanks"`
	// MaxWords (essay), Language (code), Guidance (both; M5-T01a).
	MaxWords  int        `json:"max_words"`
	Language  string     `json:"language"`
	Guidance  string     `json:"guidance"`
	Points    float64    `json:"points"`
	Tags      []string   `json:"tags"`
	RetiredAt *time.Time `json:"retired_at"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	// CopiedFrom: the course a copy came from (M3-T12), while its source
	// question is still there; null otherwise.
	CopiedFrom *CopySource `json:"copied_from"`
	// Rubric: an essay or code question's rubric snapshot (M5-T03b; null:
	// none). Graded: an answer to it has a grade, in any class (its rubric
	// is then kept). Never in a student's payload: attempts copy the
	// question without it.
	Rubric *rubrics.Attached `json:"rubric"`
	Graded bool              `json:"graded"`
}

// CopySource is the course a question was copied from (a quiz import).
type CopySource struct {
	CourseID    uuid.UUID `json:"course_id"`
	CourseTitle string    `json:"course_title"`
}

// QuestionRow is a question in the bank's list: the start of its prompt, no
// choices.
type QuestionRow struct {
	ID        uuid.UUID  `json:"id"`
	Kind      string     `json:"kind"`
	Excerpt   string     `json:"excerpt"`
	Points    float64    `json:"points"`
	Tags      []string   `json:"tags"`
	RetiredAt *time.Time `json:"retired_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	// CopiedFrom: as in Question (one join in the list's query).
	CopiedFrom *CopySource `json:"copied_from"`
	// Uses: the quizzes (items or draw candidates) holding the question
	// (UX7-T01s); zero and a null last_used_at when none does.
	Uses QuestionUses `json:"uses"`
}

// QuestionUses is a question's use in quizzes, as the bank's list shows it.
type QuestionUses struct {
	Quizzes    int        `json:"quizzes"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

// TagCount is a bank tag with the questions that carry it.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// BankCounts are the sidebar's counts (UX7-T01s), of the questions of the
// list's status (active, or retired with retired=1), whatever its other
// filters. Total is the sum of Kinds; Active and Retired are the two statuses.
type BankCounts struct {
	Total     int            `json:"total"`
	Active    int            `json:"active"`
	Retired   int            `json:"retired"`
	Kinds     map[string]int `json:"kinds"`
	Untagged  int            `json:"untagged"`
	NeverUsed int            `json:"never_used"`
	Tags      []TagCount     `json:"tags"`
}

// QuestionUse is a quiz that uses a question.
type QuestionUse struct {
	QuizID     uuid.UUID `json:"quiz_id"`
	ClassID    uuid.UUID `json:"class_id"`
	OrgID      uuid.UUID `json:"org_id"`
	Title      string    `json:"title"`
	ClassTitle string    `json:"class_title"`
	// Opened: the quiz has opened (or closed), so it keeps the question.
	Opened bool `json:"opened"`
}

func pointsOf(n pgtype.Numeric) float64 {
	f, err := n.Float64Value()
	if err != nil {
		return 0
	}
	return f.Float64
}

func numeric(hundredths int64) pgtype.Numeric {
	return pgtype.Numeric{Int: big.NewInt(hundredths), Exp: -2, Valid: true}
}

func tagsOf(t []string) []string {
	if t == nil {
		return []string{}
	}
	return t
}

// stored reads a row's data and key.
func stored(x dbq.Question) (questions.Data, questions.Key, error) {
	var d questions.Data
	var k questions.Key
	if err := json.Unmarshal(x.Data, &d); err != nil {
		return d, k, err
	}
	err := json.Unmarshal(x.AnswerKey, &k)
	return d, k, err
}

func questionView(x dbq.Question) (Question, error) {
	d, k, err := stored(x)
	if err != nil {
		return Question{}, err
	}
	v := Question{ID: x.ID, Kind: x.Kind, PromptMD: x.PromptMd, Choices: make([]QuestionChoice, 0, len(d.Choices)), PartialCredit: d.PartialCredit,
		Value: k.Value, Number: k.Number, Tolerance: k.Tolerance, Accepted: tagsOf(k.Accepted), MaxWords: d.MaxWords, Language: d.Language, Guidance: k.Guidance, Points: pointsOf(x.DefaultPoints), Tags: tagsOf(x.Tags), RetiredAt: x.RetiredAt, CreatedAt: x.CreatedAt, UpdatedAt: x.UpdatedAt}
	for _, c := range d.Choices {
		v.Choices = append(v.Choices, QuestionChoice{ID: c.ID, Text: c.Text, Correct: slices.Contains(k.Correct, c.ID)})
	}
	v.Distractors = []string{}
	v.Pairs = []questions.AuthoredPair{}
	v.Items = []questions.Choice{}
	v.Blanks = []questions.AuthoredBlank{}
	switch x.Kind {
	case questions.WordBag:
		// The professor reads the prompt as written: each blank with its word.
		v.PromptMD, v.Distractors = questions.Authored(x.PromptMd, d, k)
	case questions.Matching:
		v.Pairs, v.Distractors = questions.AuthoredPairs(d, k)
	case questions.Ordering:
		v.Items = questions.AuthoredItems(d, k)
	case questions.Cloze:
		v.PromptMD, v.Blanks = questions.AuthoredCloze(x.PromptMd, d, k)
	}
	return v, nil
}

// sourcedView is questionView with the course a copy came from (M3-T12)
// and, for an essay or a code question, its rubric and whether it is graded
// (M5-T03b). A collaborator of a shared course (M10-T04a) gets neither: a
// share never reaches the owner's rubrics (rubric stays null, graded false).
func sourcedView(ctx context.Context, q *dbq.Queries, ca Access, x dbq.Question) (Question, error) {
	owner := ca.Owner
	v, err := questionView(x)
	if err != nil {
		return v, err
	}
	if questions.Manual(x.Kind) && ca.IsOwner() {
		if v.Rubric, err = rubrics.Describe(ctx, q, owner, x.Rubric); err != nil {
			return v, err
		}
		if v.Graded, err = q.QuestionGraded(ctx, dbq.QuestionGradedParams{QuestionID: x.ID, OwnerID: owner}); err != nil {
			return v, err
		}
	}
	if x.CopiedFrom == nil {
		return v, nil
	}
	c, err := q.QuestionSourceCourse(ctx, dbq.QuestionSourceCourseParams{ID: *x.CopiedFrom, OwnerID: owner})
	if errors.Is(err, pgx.ErrNoRows) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	v.CopiedFrom = &CopySource{CourseID: c.ID, CourseTitle: c.Title}
	return v, nil
}

// questionInput is the body of a create or an update: kind on create only.
type questionInput struct {
	Kind     string `json:"kind"`
	PromptMD string `json:"prompt_md"`
	questions.Input
	Points *float64 `json:"points"`
	Tags   []string `json:"tags"`
	// partialSet: partial_credit was in the body (set by the draft accept,
	// which keeps the draft's value when it was not).
	partialSet bool
}

// built is a checked input, ready to store.
type built struct {
	prompt    string
	data, key []byte
	points    int64
	tags      []string
}

func (in questionInput) build(kind string, prev *questions.Data) (built, error) {
	var b built
	var err error
	if b.prompt, err = questions.Prompt(in.PromptMD); err != nil {
		return b, err
	}
	if b.points, err = questions.Points(in.Points); err != nil {
		return b, err
	}
	if b.tags, err = questions.Tags(in.Tags); err != nil {
		return b, err
	}
	var d questions.Data
	var k questions.Key
	if kind == questions.WordBag {
		// The blanks are in the prompt: it is stored with numbered markers.
		// The bag's IDs are random (not UUIDv7): a student sees them, and
		// their order must not tell which words came first, the right ones.
		b.prompt, d, k, err = questions.BuildWordBag(b.prompt, in.Distractors, prev, func() string { return uuid.NewString() })
	} else if kind == questions.Cloze {
		// The blanks are in the prompt too: stored with numbered markers.
		b.prompt, d, k, err = questions.BuildCloze(b.prompt, in.PartialCredit, prev, func() string { return uuid.NewString() })
	} else {
		// Choice IDs are random: an ID's rank must not tell the order the choices were written in.
		d, k, err = questions.Build(kind, in.Input, prev, func() string { return uuid.NewString() })
	}
	if err != nil {
		return b, err
	}
	if b.data, err = json.Marshal(d); err != nil {
		return b, err
	}
	b.key, err = json.Marshal(k)
	return b, err
}

// listQuestions answers GET /app/courses/{id}/questions?tag=&kind=&untagged=&unused=&retired=&cursor=&limit=:
// {questions, tags, counts, next}, newest first, QuestionsPage at most per page;
// tags and counts are the whole bank's status's, for the filter (first page only).
func (s *Service) listQuestions(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	id, err := courseID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.GetCourse(ctx, dbq.GetCourseParams{ID: id, OwnerID: ca.Owner}); err != nil {
		return notFoundIfNoRows(err)
	}
	qs := r.URL.Query()
	lim := QuestionsPage
	if l := qs.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > QuestionsPage {
			return httpx.BadRequest("bad_limit", "limit must be between 1 and 50")
		}
		lim = n
	}
	// retired=1: the retired questions, instead of the active ones (M3-T05a).
	retired := qs.Get("retired") == "1"
	p := dbq.ListQuestionsParams{CourseID: id, OwnerID: ca.Owner, Lim: int32(lim + 1), Retired: retired}
	if t := qs.Get("tag"); t != "" {
		// Checked as a stored tag is: anything else matches nothing anyway.
		tags, err := questions.Tags([]string{t})
		if err != nil || len(tags) != 1 {
			return httpx.BadRequest("invalid_tags", "tag is one tag of 1 to 40 characters")
		}
		p.Tag = &tags[0]
	}
	// untagged=1 and unused=1 (UX7-T01s): the questions without a tag, those
	// no quiz or draw holds; with a tag they match nothing together.
	p.Untagged = qs.Get("untagged") == "1"
	p.Unused = qs.Get("unused") == "1"
	if k := qs.Get("kind"); k != "" {
		if !slices.Contains(questions.Kinds, k) {
			return httpx.BadRequest("invalid_kind", "kind is single, multiple, true_false, numeric, short_text, word_bag, essay, code, matching, ordering or cloze")
		}
		p.Kind = &k
	}
	if c := qs.Get("cursor"); c != "" {
		before, err := uuid.Parse(c)
		if err != nil {
			return httpx.BadRequest("bad_cursor", "invalid cursor")
		}
		p.BeforeID = &before
	}
	rows, err := q.ListQuestions(ctx, p)
	if err != nil {
		return err
	}
	out := struct {
		Questions []QuestionRow `json:"questions"`
		Tags      []string      `json:"tags"`
		Counts    *BankCounts   `json:"counts,omitempty"`
		Next      string        `json:"next,omitempty"`
	}{Questions: make([]QuestionRow, 0, len(rows)), Tags: []string{}}
	// The first page carries the counts and the tags; a page after a cursor
	// does not (the client has them), so "load more" stays one cheap query.
	if p.BeforeID == nil {
		if out.Counts, err = bankCounts(ctx, q, id, ca.Owner, retired); err != nil {
			return err
		}
		for _, t := range out.Counts.Tags {
			out.Tags = append(out.Tags, t.Tag)
		}
	}
	var uses map[uuid.UUID]dbq.QuestionUseStatsRow
	if len(rows) > 0 {
		stats, err := q.QuestionUseStats(ctx, id)
		if err != nil {
			return err
		}
		uses = make(map[uuid.UUID]dbq.QuestionUseStatsRow, len(stats))
		for _, u := range stats {
			uses[u.QuestionID] = u
		}
	}
	for i, x := range rows {
		if i == lim {
			out.Next = rows[i-1].ID.String()
			break
		}
		row := QuestionRow{ID: x.ID, Kind: x.Kind, Excerpt: x.Excerpt, Points: pointsOf(x.DefaultPoints), Tags: tagsOf(x.Tags), UpdatedAt: x.UpdatedAt, RetiredAt: x.RetiredAt}
		if u, ok := uses[x.ID]; ok {
			last := u.LastUsedAt
			row.Uses = QuestionUses{Quizzes: int(u.Quizzes), LastUsedAt: &last}
		}
		if x.CopiedFromCourseID != nil && x.CopiedFromCourseTitle != nil {
			row.CopiedFrom = &CopySource{CourseID: *x.CopiedFromCourseID, CourseTitle: *x.CopiedFromCourseTitle}
		}
		out.Questions = append(out.Questions, row)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// bankCounts reads the sidebar's counts of one status of the bank.
func bankCounts(ctx context.Context, q *dbq.Queries, course, owner uuid.UUID, retired bool) (*BankCounts, error) {
	n, err := q.CountQuestions(ctx, dbq.CountQuestionsParams{CourseID: course, OwnerID: owner})
	if err != nil {
		return nil, err
	}
	kinds, err := q.QuestionKindCounts(ctx, dbq.QuestionKindCountsParams{CourseID: course, OwnerID: owner, Retired: retired})
	if err != nil {
		return nil, err
	}
	tags, err := q.QuestionTagCounts(ctx, dbq.QuestionTagCountsParams{CourseID: course, OwnerID: owner, Retired: retired})
	if err != nil {
		return nil, err
	}
	c := &BankCounts{Active: int(n.Active), Retired: int(n.Total - n.Active), Kinds: map[string]int{}, Tags: make([]TagCount, 0, len(tags))}
	for _, k := range kinds {
		c.Kinds[k.Kind] = int(k.N)
		c.Total += int(k.N)
		c.Untagged += int(k.Untagged)
		c.NeverUsed += int(k.Unused)
	}
	for _, t := range tags {
		c.Tags = append(c.Tags, TagCount{Tag: t.Tag, Count: int(t.N)})
	}
	return c, nil
}

// createQuestion answers POST /app/courses/{id}/questions {kind, prompt_md,
// choices?, partial_credit?, value?, points?, tags?}: 201 {question}. 409
// too_many past MaxQuestions.
func (s *Service) createQuestion(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	var in questionInput
	if err := httpx.DecodeJSONLimit(w, r, &in, questionsLimit); err != nil {
		return err
	}
	b, err := in.build(in.Kind, nil)
	if err != nil {
		return err
	}
	ctx := r.Context()
	// The course's lock: the count below holds, and the file cleanup (which
	// takes it too) sees this prompt's images as used.
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	n, err := q.CountQuestions(ctx, dbq.CountQuestionsParams{CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return err
	}
	if int(n.Active) >= MaxQuestions || int(n.Total) >= MaxAllQuestions {
		return httpx.Conflict("too_many", "this course has too many questions")
	}
	x, err := q.CreateQuestion(ctx, dbq.CreateQuestionParams{ID: db.NewID(), CourseID: c.ID, OwnerID: ca.Owner, Kind: in.Kind,
		PromptMd: b.prompt, Data: b.data, AnswerKey: b.key, DefaultPoints: numeric(b.points), Tags: b.tags})
	if err != nil {
		return err
	}
	if err := audit.Platform(ctx, q, a, "course.question_created", "course", c.ID, map[string]any{"question": x.ID, "kind": x.Kind}); err != nil {
		return err
	}
	v, err := questionView(x)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Question{"question": v})
}

// getQuestion answers GET /app/courses/{id}/questions/{qid}: {question},
// with its choices and its key.
func (s *Service) getQuestion(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	id, err := courseID(r)
	if err != nil {
		return err
	}
	qid, err := pathUUID(r, "qid")
	if err != nil {
		return err
	}
	x, err := q.GetQuestion(r.Context(), dbq.GetQuestionParams{ID: qid, CourseID: id, OwnerID: ca.Owner})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	v, err := sourcedView(r.Context(), q, ca, x)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]Question{"question": v})
}

// updateQuestion answers PUT /app/courses/{id}/questions/{qid} {prompt_md,
// choices?, …}: the kind stays. A choice sent with its id keeps it (its text
// and its place may change); one sent without an id is new; one left out is
// gone.
func (s *Service) updateQuestion(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	qid, err := pathUUID(r, "qid")
	if err != nil {
		return err
	}
	var in questionInput
	if err := httpx.DecodeJSONLimit(w, r, &in, questionsLimit); err != nil {
		return err
	}
	ctx := r.Context()
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	x, err := q.GetQuestionForUpdate(ctx, dbq.GetQuestionForUpdateParams{ID: qid, CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if in.Kind != "" && in.Kind != x.Kind {
		return httpx.BadRequest("invalid_kind", "a question's kind does not change")
	}
	prev, _, err := stored(x)
	if err != nil {
		return err
	}
	b, err := in.build(x.Kind, &prev)
	if err != nil {
		return err
	}
	before := x.PromptMd
	if x, err = q.UpdateQuestion(ctx, dbq.UpdateQuestionParams{ID: qid, CourseID: c.ID, OwnerID: ca.Owner,
		PromptMd: b.prompt, Data: b.data, AnswerKey: b.key, DefaultPoints: numeric(b.points), Tags: b.tags}); err != nil {
		return err
	}
	// Images taken out of the saved prompt.
	if err := releaseCourseFiles(ctx, q, a, ca, removedFrom(before, x.PromptMd)); err != nil {
		return err
	}
	if err := audit.Platform(ctx, q, a, "course.question_updated", "course", c.ID, map[string]any{"question": qid}); err != nil {
		return err
	}
	v, err := sourcedView(ctx, q, ca, x)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Question{"question": v})
}

// deleteQuestion answers DELETE /app/courses/{id}/questions/{qid}: 204.
func (s *Service) deleteQuestion(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	qid, err := pathUUID(r, "qid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	x, err := q.GetQuestionForUpdate(ctx, dbq.GetQuestionForUpdateParams{ID: qid, CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if n, err := q.DeleteQuestion(ctx, dbq.DeleteQuestionParams{ID: qid, CourseID: c.ID, OwnerID: ca.Owner}); err != nil {
		// A quiz uses it (M3-T05), in any of the professor's classes and
		// orgs: the foreign key refuses, whatever this scope can see.
		if pe := new(pgconn.PgError); errors.As(err, &pe) && pe.Code == "23503" {
			return httpx.Conflict("question_in_use", "a quiz uses this question: take it out of the quiz first")
		}
		return err
	} else if n == 0 {
		return httpx.NotFound("not_found")
	}
	// Its prompt's images may now be unused: delete them.
	if err := releaseCourseFiles(ctx, q, a, ca, fileIDsIn(x.PromptMd)); err != nil {
		return err
	}
	if err := audit.Platform(ctx, q, a, "course.question_deleted", "course", c.ID, map[string]any{"question": qid}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// questionUses answers GET /app/courses/{id}/questions/{qid}/uses: {uses},
// the quizzes using the question, in any of the professor's orgs (50 at
// most), newest first.
func (s *Service) questionUses(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	id, err := courseID(r)
	if err != nil {
		return err
	}
	qid, err := pathUUID(r, "qid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.GetQuestion(ctx, dbq.GetQuestionParams{ID: qid, CourseID: id, OwnerID: ca.Owner}); err != nil {
		return notFoundIfNoRows(err)
	}
	rows, err := q.QuestionUses(ctx, dbq.QuestionUsesParams{QuestionID: qid, OwnerID: ca.Owner, Now: time.Now()})
	if err != nil {
		return err
	}
	out := make([]QuestionUse, 0, len(rows))
	for _, x := range rows {
		out = append(out, QuestionUse{QuizID: x.QuizID, ClassID: x.ClassID, OrgID: x.OrgID, Title: x.Title, ClassTitle: x.ClassTitle, Opened: x.Opened})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]QuestionUse{"uses": out})
}

// setRetired answers POST .../retire and .../restore: 200 {question}. Doing
// it twice changes nothing. Restoring past the bank's cap is 409 too_many.
func (s *Service) setRetired(retire bool) courseHandler {
	return func(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
		qid, err := pathUUID(r, "qid")
		if err != nil {
			return err
		}
		ctx := r.Context()
		c, err := lockedCourse(r, ca, q)
		if err != nil {
			return err
		}
		x, err := q.GetQuestionForUpdate(ctx, dbq.GetQuestionForUpdateParams{ID: qid, CourseID: c.ID, OwnerID: ca.Owner})
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if !retire && x.RetiredAt != nil {
			n, err := q.CountQuestions(ctx, dbq.CountQuestionsParams{CourseID: c.ID, OwnerID: ca.Owner})
			if err != nil {
				return err
			}
			if int(n.Active) >= MaxQuestions {
				return httpx.Conflict("too_many", "this course has too many questions")
			}
		}
		n, err := q.SetQuestionRetired(ctx, dbq.SetQuestionRetiredParams{ID: qid, CourseID: c.ID, OwnerID: ca.Owner, Retire: retire})
		if err != nil {
			return err
		}
		if n > 0 {
			action := "course.question_restored"
			if retire {
				action = "course.question_retired"
			}
			if err := audit.Platform(ctx, q, a, action, "course", c.ID, map[string]any{"question": qid}); err != nil {
				return err
			}
		}
		if x, err = q.GetQuestion(ctx, dbq.GetQuestionParams{ID: qid, CourseID: c.ID, OwnerID: ca.Owner}); err != nil {
			return err
		}
		v, err := sourcedView(ctx, q, ca, x)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]Question{"question": v})
	}
}

// setQuestionRubric answers PUT /app/courses/{id}/questions/{qid}/rubric
// {rubric_id} and DELETE … (no body): {rubric, item_points, graded}
// (M5-T03b). An essay or a code question only (409 rubric_wrong_kind);
// rubric_id is one of the professor's rubrics (404 rubric_not_found).
// Detaching or replacing is refused once an answer to the question is
// graded, in any class (409 rubric_in_use): the question's row is locked for
// update and takes its grade lock exclusive; a grade's write holds that lock
// shared, so the two never cross.
// The same rubric unchanged writes nothing; detaching none writes nothing.
// item_points is the question's default points (a quiz may give it others).
func (s *Service) setQuestionRubric(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	remove := r.Method == http.MethodDelete
	var in rubrics.AttachInput
	if !remove {
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			return err
		}
	}
	qid, err := pathUUID(r, "qid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	x, err := q.GetQuestionForUpdate(ctx, dbq.GetQuestionForUpdateParams{ID: qid, CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if !questions.Manual(x.Kind) {
		return httpx.Conflict("rubric_wrong_kind", "only an essay or a code question takes a rubric")
	}
	// The question's grade lock, exclusive (after the course's and the
	// question's row locks): a grade in flight (attempts, holding it shared)
	// finishes first, and the check below sees it.
	if err := q.LockQuestionGrades(ctx, qid); err != nil {
		return err
	}
	graded := func() (bool, error) {
		return q.QuestionGraded(ctx, dbq.QuestionGradedParams{QuestionID: qid, OwnerID: ca.Owner})
	}
	var ch rubrics.Change
	if remove {
		ch, err = rubrics.Detach(x.Rubric, graded)
	} else {
		ch, err = rubrics.Attach(ctx, q, a.AccountID, in, x.Rubric, s.now(), graded)
	}
	if err != nil {
		return err
	}
	stored := x.Rubric
	if ch.Changed {
		y, err := q.SetQuestionRubric(ctx, dbq.SetQuestionRubricParams{ID: qid, CourseID: c.ID, OwnerID: ca.Owner, Rubric: ch.Stored})
		if err != nil {
			return err
		}
		stored = y.Rubric
		action := "question.rubric_attached"
		if remove {
			action = "question.rubric_detached"
		}
		if err := audit.Platform(ctx, q, a, action, "question", qid, ch.Meta(map[string]any{"course": c.ID})); err != nil {
			return err
		}
	}
	g, err := graded()
	if err != nil {
		return err
	}
	return rubrics.Answer(w, r, q, a.AccountID, stored, pointsOf(x.DefaultPoints), g)
}
