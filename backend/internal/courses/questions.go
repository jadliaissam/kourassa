package courses

import (
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

// Bounds of a course's question bank (M3-T01).
const (
	MaxQuestions   = 2000 // questions per course
	QuestionsPage  = 50
	questionsLimit = 256 << 10 // body bytes: a 20,000-character Arabic prompt and ten choices
)

// questionRoutes registers the question bank's routes (M3-T01). The bank is
// the professor's alone: no student route reads it.
func (s *Service) questionRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/courses/{id}/questions", authz.Professor, s.run(authz.Read, s.listQuestions))
	reg.Handle("POST /app/courses/{id}/questions", authz.Professor, s.run(authz.Create, s.createQuestion))
	reg.Handle("GET /app/courses/{id}/questions/{qid}", authz.Professor, s.run(authz.Read, s.getQuestion))
	reg.Handle("PUT /app/courses/{id}/questions/{qid}", authz.Professor, s.run(authz.Update, s.updateQuestion))
	reg.Handle("DELETE /app/courses/{id}/questions/{qid}", authz.Professor, s.run(authz.Delete, s.deleteQuestion))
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
	// Distractors: word_bag (its right words are in PromptMD, as [[word]]).
	Distractors []string  `json:"distractors"`
	Points      float64   `json:"points"`
	Tags        []string  `json:"tags"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// QuestionRow is a question in the bank's list: the start of its prompt, no
// choices.
type QuestionRow struct {
	ID        uuid.UUID `json:"id"`
	Kind      string    `json:"kind"`
	Excerpt   string    `json:"excerpt"`
	Points    float64   `json:"points"`
	Tags      []string  `json:"tags"`
	UpdatedAt time.Time `json:"updated_at"`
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
		Value: k.Value, Number: k.Number, Tolerance: k.Tolerance, Accepted: tagsOf(k.Accepted), Points: pointsOf(x.DefaultPoints), Tags: tagsOf(x.Tags), CreatedAt: x.CreatedAt, UpdatedAt: x.UpdatedAt}
	for _, c := range d.Choices {
		v.Choices = append(v.Choices, QuestionChoice{ID: c.ID, Text: c.Text, Correct: slices.Contains(k.Correct, c.ID)})
	}
	v.Distractors = []string{}
	if x.Kind == questions.WordBag {
		// The professor reads the prompt as written: each blank with its word.
		v.PromptMD, v.Distractors = questions.Authored(x.PromptMd, d, k)
	}
	return v, nil
}

// questionInput is the body of a create or an update: kind on create only.
type questionInput struct {
	Kind     string `json:"kind"`
	PromptMD string `json:"prompt_md"`
	questions.Input
	Points *float64 `json:"points"`
	Tags   []string `json:"tags"`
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
	newID := func() string { return db.NewID().String() }
	var d questions.Data
	var k questions.Key
	if kind == questions.WordBag {
		// The blanks are in the prompt: it is stored with numbered markers.
		// The bag's IDs are random (not UUIDv7): a student sees them, and
		// their order must not tell which words came first, the right ones.
		b.prompt, d, k, err = questions.BuildWordBag(b.prompt, in.Distractors, prev, func() string { return uuid.NewString() })
	} else {
		d, k, err = questions.Build(kind, in.Input, prev, newID)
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

// listQuestions answers GET /app/courses/{id}/questions?tag=&kind=&cursor=&limit=:
// {questions, tags, next}, newest first, QuestionsPage at most per page;
// tags are the whole bank's, for the filter.
func (s *Service) listQuestions(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := courseID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.GetCourse(ctx, dbq.GetCourseParams{ID: id, OwnerID: a.AccountID}); err != nil {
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
	p := dbq.ListQuestionsParams{CourseID: id, OwnerID: a.AccountID, Lim: int32(lim + 1)}
	if t := qs.Get("tag"); t != "" {
		// Checked as a stored tag is: anything else matches nothing anyway.
		tags, err := questions.Tags([]string{t})
		if err != nil || len(tags) != 1 {
			return httpx.BadRequest("invalid_tags", "tag is one tag of 1 to 40 characters")
		}
		p.Tag = &tags[0]
	}
	if k := qs.Get("kind"); k != "" {
		if !slices.Contains(questions.Kinds, k) {
			return httpx.BadRequest("invalid_kind", "kind is single, multiple, true_false, numeric, short_text or word_bag")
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
	tags, err := q.QuestionTags(ctx, dbq.QuestionTagsParams{CourseID: id, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	out := struct {
		Questions []QuestionRow `json:"questions"`
		Tags      []string      `json:"tags"`
		Next      string        `json:"next,omitempty"`
	}{Questions: make([]QuestionRow, 0, len(rows)), Tags: tagsOf(tags)}
	for i, x := range rows {
		if i == lim {
			out.Next = rows[i-1].ID.String()
			break
		}
		out.Questions = append(out.Questions, QuestionRow{ID: x.ID, Kind: x.Kind, Excerpt: x.Excerpt, Points: pointsOf(x.DefaultPoints), Tags: tagsOf(x.Tags), UpdatedAt: x.UpdatedAt})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// createQuestion answers POST /app/courses/{id}/questions {kind, prompt_md,
// choices?, partial_credit?, value?, points?, tags?}: 201 {question}. 409
// too_many past MaxQuestions.
func (s *Service) createQuestion(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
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
	c, err := lockedCourse(r, a, q)
	if err != nil {
		return err
	}
	n, err := q.CountQuestions(ctx, dbq.CountQuestionsParams{CourseID: c.ID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	if int(n) >= MaxQuestions {
		return httpx.Conflict("too_many", "this course has too many questions")
	}
	x, err := q.CreateQuestion(ctx, dbq.CreateQuestionParams{ID: db.NewID(), CourseID: c.ID, OwnerID: a.AccountID, Kind: in.Kind,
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
func (s *Service) getQuestion(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := courseID(r)
	if err != nil {
		return err
	}
	qid, err := pathUUID(r, "qid")
	if err != nil {
		return err
	}
	x, err := q.GetQuestion(r.Context(), dbq.GetQuestionParams{ID: qid, CourseID: id, OwnerID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	v, err := questionView(x)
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
func (s *Service) updateQuestion(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	qid, err := pathUUID(r, "qid")
	if err != nil {
		return err
	}
	var in questionInput
	if err := httpx.DecodeJSONLimit(w, r, &in, questionsLimit); err != nil {
		return err
	}
	ctx := r.Context()
	c, err := lockedCourse(r, a, q)
	if err != nil {
		return err
	}
	x, err := q.GetQuestionForUpdate(ctx, dbq.GetQuestionForUpdateParams{ID: qid, CourseID: c.ID, OwnerID: a.AccountID})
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
	if x, err = q.UpdateQuestion(ctx, dbq.UpdateQuestionParams{ID: qid, CourseID: c.ID, OwnerID: a.AccountID,
		PromptMd: b.prompt, Data: b.data, AnswerKey: b.key, DefaultPoints: numeric(b.points), Tags: b.tags}); err != nil {
		return err
	}
	// Images taken out of the saved prompt.
	if err := releaseCourseFiles(ctx, q, a, c.ID, removedFrom(before, x.PromptMd)); err != nil {
		return err
	}
	if err := audit.Platform(ctx, q, a, "course.question_updated", "course", c.ID, map[string]any{"question": qid}); err != nil {
		return err
	}
	v, err := questionView(x)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Question{"question": v})
}

// deleteQuestion answers DELETE /app/courses/{id}/questions/{qid}: 204.
func (s *Service) deleteQuestion(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	qid, err := pathUUID(r, "qid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := lockedCourse(r, a, q)
	if err != nil {
		return err
	}
	x, err := q.GetQuestionForUpdate(ctx, dbq.GetQuestionForUpdateParams{ID: qid, CourseID: c.ID, OwnerID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if n, err := q.DeleteQuestion(ctx, dbq.DeleteQuestionParams{ID: qid, CourseID: c.ID, OwnerID: a.AccountID}); err != nil {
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
	if err := releaseCourseFiles(ctx, q, a, c.ID, fileIDsIn(x.PromptMd)); err != nil {
		return err
	}
	if err := audit.Platform(ctx, q, a, "course.question_deleted", "course", c.ID, map[string]any{"question": qid}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
