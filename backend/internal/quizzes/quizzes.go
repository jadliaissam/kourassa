// Package quizzes serves a class's quiz builder (M3-T05): quizzes made of
// questions hand-picked from the bank of the class's course, each with its
// points; the quiz's settings (window, time limit, attempts, scoring policy,
// navigation, shuffles, grade category); its states; and per-student
// extensions. Attempts come with M3-T06. Spec: docs/specs/quizzes.md.
package quizzes

import (
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// Bounds of a class's quizzes.
const (
	MaxQuizzes          = 200 // per class
	MaxItems            = 100 // questions per quiz (what an attempt holds: items plus drawn)
	MaxPools            = 20  // draws per quiz (M10-T01a)
	MaxPoolQuestions    = 200 // candidates per draw
	maxPoolTitleLen     = 60
	MaxAttempts         = 10
	MinLimitMinutes     = 1
	MaxLimitMinutes     = 480
	MaxExtensionMinutes = 480
	maxTitleLen         = 200
	localLayout         = "2006-01-02T15:04"
)

// The states of a quiz.
const (
	Draft     = "draft"     // being built: students see nothing
	Scheduled = "scheduled" // published; its window has not opened
	Open      = "open"      // inside its window
	Closed    = "closed"    // past its window, or closed by hand
)

// ScoringPolicies: which attempt counts when a quiz allows several.
var ScoringPolicies = []string{"best", "last", "average"}

// Navigations: free (any question, back and forth) or sequential (one after
// the other, no going back).
var Navigations = []string{"free", "sequential"}

// Effective is the state that counts at now: the stored state says what the
// professor did (draft, published, closed by hand); a published quiz is
// scheduled before its window, open inside it and closed after it, whatever
// the sweeper has written yet.
func Effective(state string, opens, closes *time.Time, now time.Time) string {
	if state == Draft || state == Closed || opens == nil || closes == nil {
		if state == Scheduled || state == Open {
			return Draft // a published quiz always has its window (a CHECK): not reached
		}
		return state
	}
	switch {
	case now.Before(*opens):
		return Scheduled
	case now.Before(*closes):
		return Open
	}
	return Closed
}

// Service serves the quiz builder on the request pool.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
	// pub pushes moved deadlines and extensions to the quizzes' staff
	// channels (M3-T11); nil without a hub.
	pub attempts.Publisher
}

// New returns a Service.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// Routes registers the professor's quiz routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/quizzes", authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST /app/classes/{id}/quizzes", authz.Professor, s.run(authz.Create, s.create))
	reg.Handle("POST /app/classes/{id}/quizzes/import", authz.Professor, s.run(authz.Create, s.importQuizzes))
	reg.Handle("GET /app/classes/{id}/quizzes/{qid}", authz.Professor, s.run(authz.Read, s.get))
	reg.Handle("PUT /app/classes/{id}/quizzes/{qid}", authz.Professor, s.run(authz.Update, s.update))
	reg.Handle("DELETE /app/classes/{id}/quizzes/{qid}", authz.Professor, s.run(authz.Delete, s.delete))
	reg.Handle("PUT /app/classes/{id}/quizzes/{qid}/items", authz.Professor, s.run(authz.Update, s.setItems))
	reg.Handle("DELETE /app/classes/{id}/quizzes/{qid}/items/{questionId}", authz.Professor, s.run(authz.Update, s.removeItem))
	reg.Handle("POST /app/classes/{id}/quizzes/{qid}/publish", authz.Professor, s.run(authz.Update, s.transition("publish")))
	reg.Handle("POST /app/classes/{id}/quizzes/{qid}/unpublish", authz.Professor, s.run(authz.Update, s.transition("unpublish")))
	reg.Handle("POST /app/classes/{id}/quizzes/{qid}/close", authz.Professor, s.run(authz.Update, s.transition("close")))
	reg.Handle("PUT /app/classes/{id}/quizzes/{qid}/extensions/{memberId}", authz.Professor, s.run(authz.Update, s.setExtension))
	// What students see after the publication (M5-T06): any state.
	reg.Handle("PUT /app/classes/{id}/quizzes/{qid}/review", authz.Professor, s.run(authz.Update, s.setReview))
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error

func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = !act.IsWrite()
		var after []func()
		r = r.WithContext(context.WithValue(r.Context(), afterKey{}, &after))
		if err := db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, dbq.New(tx)) }); err != nil {
			return err
		}
		for _, f := range after {
			f()
		}
		return nil
	}
}

// Summary is a quiz in the class's list.
type Summary struct {
	ID          uuid.UUID  `json:"id"`
	Title       string     `json:"title"`
	State       string     `json:"state"`
	CategoryID  *uuid.UUID `json:"category_id"`
	OpensAt     *time.Time `json:"opens_at"`
	ClosesAt    *time.Time `json:"closes_at"`
	TimeLimit   *int32     `json:"time_limit_minutes"`
	MaxAttempts int32      `json:"max_attempts"`
	Questions   int32      `json:"questions"`
	MaxPoints   float64    `json:"max_points"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// Item is one question of a quiz, as the builder shows it: no choices, no
// key.
type Item struct {
	QuestionID uuid.UUID `json:"question_id"`
	Kind       string    `json:"kind"`
	Excerpt    string    `json:"excerpt"`
	Tags       []string  `json:"tags"`
	Points     float64   `json:"points"`
	// Position: the item's place in the layout, in one sequence with the
	// draws' (M10-T01c); unset (0) on a draw's candidates, which come in
	// their order in the draw.
	Position int32 `json:"position"`
	// HasRubric: an essay or code question with a rubric attached (the
	// "Montrer la grille" setting applies to it, M5-T06).
	HasRubric bool `json:"has_rubric"`
}

// Pool is a draw of a quiz ("tirage"): its candidates, how many each attempt
// draws and the points of each drawn question (M10-T01a).
type Pool struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	PickCount int32     `json:"pick_count"`
	Points    float64   `json:"points"`
	Position  int32     `json:"position"`
	Questions []Item    `json:"questions"`
}

// Extension is a student's extra time on a quiz.
type Extension struct {
	MemberID uuid.UUID `json:"member_id"`
	Name     string    `json:"name"`
	Minutes  int32     `json:"minutes"`
}

// Quiz is a quiz with its settings, questions and extensions.
type Quiz struct {
	Summary
	ScoringPolicy    string `json:"scoring_policy"`
	Navigation       string `json:"navigation"`
	ShuffleQuestions bool   `json:"shuffle_questions"`
	ShuffleChoices   bool   `json:"shuffle_choices"`
	// ScoreRounding: how the quiz's score is rounded (grading.Roundings):
	// 0 is two decimals, the default.
	ScoreRounding float64    `json:"score_rounding"`
	PublishedAt   *time.Time `json:"published_at"`
	// ReviewMode is what students see of their attempts once the review is
	// open (M5-T06): score, answers or key; ShowRubric shows the rubric's
	// detail of their essay and code answers (M5-T05's setting).
	ReviewMode string      `json:"review_mode"`
	ShowRubric bool        `json:"show_rubric"`
	Items      []Item      `json:"items"`
	Pools      []Pool      `json:"pools"`
	Extensions []Extension `json:"extensions"`
}

func minutes(s *int32) *int32 {
	if s == nil {
		return nil
	}
	m := *s / 60
	return &m
}

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

func noRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	return err
}

func locked(state string) error {
	return httpx.Conflict("quiz_locked", "the quiz is "+state+": this can no longer change")
}

// list answers GET /app/classes/{id}/quizzes: {quizzes}, newest first.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Owned(ctx, q, a, id)
	if err != nil {
		return err
	}
	rows, err := q.ListQuizzes(ctx, dbq.ListQuizzesParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	now := s.now()
	out := make([]Summary, 0, len(rows))
	for _, x := range rows {
		out = append(out, Summary{ID: x.ID, Title: x.Title, State: Effective(x.State, x.OpensAt, x.ClosesAt, now), CategoryID: x.CategoryID,
			OpensAt: x.OpensAt, ClosesAt: x.ClosesAt, TimeLimit: minutes(x.TimeLimitS), MaxAttempts: x.MaxAttempts, Questions: x.Questions,
			MaxPoints: x.MaxPoints, UpdatedAt: x.UpdatedAt})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Summary{"quizzes": out})
}

// load reads a quiz of the class with its items and extensions.
func (s *Service) load(ctx context.Context, q *dbq.Queries, a auth.Actor, c dbq.Class, id uuid.UUID) (Quiz, dbq.GetQuizRow, error) {
	x, err := q.GetQuiz(ctx, dbq.GetQuizParams{ID: id, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return Quiz{}, x, noRows(err)
	}
	items, err := q.ListQuizItems(ctx, dbq.ListQuizItemsParams{AssessmentID: x.ID, OrgID: c.OrgID, OwnerID: a.AccountID})
	if err != nil {
		return Quiz{}, x, err
	}
	pools, err := q.ListQuizPools(ctx, dbq.ListQuizPoolsParams{AssessmentID: x.ID, OrgID: c.OrgID})
	if err != nil {
		return Quiz{}, x, err
	}
	candidates, err := q.ListQuizPoolQuestions(ctx, dbq.ListQuizPoolQuestionsParams{AssessmentID: x.ID, OrgID: c.OrgID, OwnerID: a.AccountID})
	if err != nil {
		return Quiz{}, x, err
	}
	exts, err := q.ListQuizExtensions(ctx, dbq.ListQuizExtensionsParams{AssessmentID: x.ID, OrgID: c.OrgID})
	if err != nil {
		return Quiz{}, x, err
	}
	// What an attempt holds: the items and what each draw picks.
	perAttempt := len(items)
	for _, p := range pools {
		perAttempt += int(p.PickCount)
	}
	out := Quiz{
		Summary: Summary{ID: x.ID, Title: x.Title, State: Effective(x.State, x.OpensAt, x.ClosesAt, s.now()), CategoryID: x.CategoryID, OpensAt: x.OpensAt,
			ClosesAt: x.ClosesAt, TimeLimit: minutes(x.TimeLimitS), MaxAttempts: x.MaxAttempts, Questions: int32(perAttempt), MaxPoints: x.MaxPoints, UpdatedAt: x.UpdatedAt},
		ScoringPolicy: x.ScoringPolicy, Navigation: x.Navigation, ShuffleQuestions: x.ShuffleQuestions, ShuffleChoices: x.ShuffleChoices, ScoreRounding: x.ScoreRounding, PublishedAt: x.PublishedAt,
		ReviewMode: x.ReviewMode, ShowRubric: x.ShowRubric,
		Items: make([]Item, 0, len(items)), Pools: make([]Pool, 0, len(pools)), Extensions: make([]Extension, 0, len(exts)),
	}
	for _, i := range items {
		tags := i.Tags
		if tags == nil {
			tags = []string{}
		}
		out.Items = append(out.Items, Item{QuestionID: i.QuestionID, Kind: i.Kind, Excerpt: i.Excerpt, Tags: tags, Points: i.Points, Position: i.Position, HasRubric: i.HasRubric})
	}
	byPool := make(map[uuid.UUID]int, len(pools))
	for _, p := range pools {
		byPool[p.ID] = len(out.Pools)
		out.Pools = append(out.Pools, Pool{ID: p.ID, Title: p.Title, PickCount: p.PickCount, Points: p.Points, Position: p.Position, Questions: []Item{}})
	}
	for _, cq := range candidates {
		tags := cq.Tags
		if tags == nil {
			tags = []string{}
		}
		i := byPool[cq.PoolID]
		out.Pools[i].Questions = append(out.Pools[i].Questions, Item{QuestionID: cq.QuestionID, Kind: cq.Kind, Excerpt: cq.Excerpt, Tags: tags, Points: out.Pools[i].Points, HasRubric: cq.HasRubric})
	}
	for _, e := range exts {
		out.Extensions = append(out.Extensions, Extension{MemberID: e.MemberID, Name: e.DisplayName, Minutes: e.ExtensionS / 60})
	}
	return out, x, nil
}

// answer writes {quiz}, read again after a change.
func (s *Service) answer(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, c dbq.Class, id uuid.UUID, status int) error {
	quiz, _, err := s.load(r.Context(), q, a, c, id)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, status, map[string]Quiz{"quiz": quiz})
}

// target reads the route's class (the actor's own; locked for a write, which
// also refuses a read-only class) and quiz id.
func target(r *http.Request, a auth.Actor, q *dbq.Queries, write bool) (dbq.Class, uuid.UUID, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return dbq.Class{}, uuid.Nil, err
	}
	qid, err := pathID(r, "qid")
	if err != nil {
		return dbq.Class{}, uuid.Nil, err
	}
	var c dbq.Class
	if write {
		c, err = classes.Locked(r.Context(), q, a, id)
	} else {
		c, err = classes.Owned(r.Context(), q, a, id)
	}
	return c, qid, err
}

// get answers GET /app/classes/{id}/quizzes/{qid}: {quiz}.
func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, qid, err := target(r, a, q, false)
	if err != nil {
		return err
	}
	return s.answer(w, r, a, q, c, qid, http.StatusOK)
}

func title(t string) (string, error) {
	t = strings.TrimSpace(t)
	if t == "" || utf8.RuneCountInString(t) > maxTitleLen ||
		strings.ContainsFunc(t, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return "", httpx.BadRequest("invalid_title", "a title of 1 to 200 characters is required")
	}
	return t, nil
}

// create answers POST /app/classes/{id}/quizzes {title}: 201 {quiz}, a
// draft with the default settings. 409 too_many past MaxQuizzes.
func (s *Service) create(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Title string `json:"title"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	t, err := title(in.Title)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	n, err := q.CountQuizzes(ctx, dbq.CountQuizzesParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if int(n) >= MaxQuizzes {
		return httpx.Conflict("too_many", "this class has too many quizzes")
	}
	qid := db.NewID()
	if err := q.CreateQuiz(ctx, dbq.CreateQuizParams{ID: qid, OrgID: c.OrgID, ClassID: c.ID, Title: t}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "quiz.created", "assessment", qid, map[string]any{"class": c.ID}); err != nil {
		return err
	}
	return s.answer(w, r, a, q, c, qid, http.StatusCreated)
}

// settings is the body of an update. The window is written in the org's
// time zone (YYYY-MM-DDTHH:MM, as a datetime-local field gives it); "" is
// "not set".
type settings struct {
	Title            string     `json:"title"`
	CategoryID       *uuid.UUID `json:"category_id"`
	OpensAt          string     `json:"opens_at"`
	ClosesAt         string     `json:"closes_at"`
	TimeLimit        *int32     `json:"time_limit_minutes"`
	MaxAttempts      int32      `json:"max_attempts"`
	ScoringPolicy    string     `json:"scoring_policy"`
	Navigation       string     `json:"navigation"`
	ShuffleQuestions bool       `json:"shuffle_questions"`
	ShuffleChoices   bool       `json:"shuffle_choices"`
	// ScoreRounding: 0 (two decimals, also when left out), 0.25, 0.5 or 1.
	ScoreRounding float64 `json:"score_rounding"`
}

func localTime(v string, loc *time.Location) (*time.Time, error) {
	if v == "" {
		return nil, nil
	}
	t, err := time.ParseInLocation(localLayout, v, loc)
	if err != nil {
		return nil, httpx.BadRequest("invalid_window", "opens_at and closes_at are local dates and times, YYYY-MM-DDTHH:MM")
	}
	return &t, nil
}

func sameTime(a, b *time.Time) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && a.Equal(*b))
}

func sameMinute(a, b *time.Time) bool {
	return a != nil && b != nil && a.Truncate(time.Minute).Equal(b.Truncate(time.Minute))
}

func sameID(a, b *uuid.UUID) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// window checks a published quiz's window: both ends, in order, the end in
// the future.
func window(opens, closes *time.Time, now time.Time) error {
	if opens == nil || closes == nil {
		return httpx.BadRequest("invalid_window", "a published quiz has an opening and a closing date")
	}
	if !closes.After(*opens) {
		return httpx.BadRequest("invalid_window", "the quiz closes after it opens")
	}
	if !closes.After(now) {
		return httpx.BadRequest("invalid_window", "the quiz closes in the future")
	}
	return nil
}

// update answers PUT /app/classes/{id}/quizzes/{qid} {settings}: 200 {quiz}.
// A draft or a scheduled quiz takes every setting; an open one only its
// title, category and closing date; a closed one its title and category
// (409 quiz_locked otherwise).
func (s *Service) update(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in settings
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	t, err := title(in.Title)
	if err != nil {
		return err
	}
	switch {
	case in.MaxAttempts < 1 || in.MaxAttempts > MaxAttempts:
		return httpx.BadRequest("invalid_attempts", "a quiz allows 1 to 10 attempts")
	case in.TimeLimit != nil && (*in.TimeLimit < MinLimitMinutes || *in.TimeLimit > MaxLimitMinutes):
		return httpx.BadRequest("invalid_time_limit", "the time limit is 1 to 480 minutes, or none")
	case !slices.Contains(ScoringPolicies, in.ScoringPolicy):
		return httpx.BadRequest("invalid_scoring_policy", "scoring_policy is best, last or average")
	case !slices.Contains(Navigations, in.Navigation):
		return httpx.BadRequest("invalid_navigation", "navigation is free or sequential")
	case !slices.Contains(grading.Roundings, in.ScoreRounding):
		return httpx.BadRequest("invalid_rounding", "score_rounding is 0 (two decimals), 0.25, 0.5 or 1")
	}
	c, qid, err := target(r, a, q, true)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.LockQuiz(ctx, dbq.LockQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return noRows(err)
	}
	x, err := q.GetQuiz(ctx, dbq.GetQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	org, err := q.GetOrg(ctx, c.OrgID)
	if err != nil {
		return err
	}
	loc, err := time.LoadLocation(org.Timezone)
	if err != nil {
		return err
	}
	opens, err := localTime(in.OpensAt, loc)
	if err != nil {
		return err
	}
	closes, err := localTime(in.ClosesAt, loc)
	if err != nil {
		return err
	}
	// The form gives the window to the minute: a date in the stored date's
	// minute is that date (a quiz closed by hand at 10:30:17 comes back as
	// 10:30, and is unchanged).
	if sameMinute(opens, x.OpensAt) {
		opens = x.OpensAt
	}
	if sameMinute(closes, x.ClosesAt) {
		closes = x.ClosesAt
	}
	if opens != nil && closes != nil && !closes.After(*opens) {
		return httpx.BadRequest("invalid_window", "the quiz closes after it opens")
	}
	if in.CategoryID != nil && !sameID(in.CategoryID, x.CategoryID) {
		ok, err := q.GradeCategoryExists(ctx, dbq.GradeCategoryExistsParams{ID: *in.CategoryID, ClassID: c.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		if !ok {
			return httpx.BadRequest("invalid_category", "category_id is not one of the class's categories")
		}
	}
	var limit *int32
	if in.TimeLimit != nil {
		v := *in.TimeLimit * 60
		limit = &v
	}
	now := s.now()
	state := Effective(x.State, x.OpensAt, x.ClosesAt, now)
	// What the students' attempts rest on does not change once they may have started.
	rules := sameTime(opens, x.OpensAt) && ((limit == nil && x.TimeLimitS == nil) || (limit != nil && x.TimeLimitS != nil && *limit == *x.TimeLimitS)) &&
		in.MaxAttempts == x.MaxAttempts && in.ScoringPolicy == x.ScoringPolicy && in.Navigation == x.Navigation &&
		in.ShuffleQuestions == x.ShuffleQuestions && in.ShuffleChoices == x.ShuffleChoices && in.ScoreRounding == x.ScoreRounding
	switch state {
	case Scheduled:
		if err := window(opens, closes, now); err != nil {
			return err
		}
	case Open:
		if !rules {
			return locked(state)
		}
		if !sameTime(closes, x.ClosesAt) {
			if err := window(opens, closes, now); err != nil {
				return err
			}
		}
	case Closed:
		if !rules || !sameTime(closes, x.ClosesAt) {
			return locked(state)
		}
	}
	var changed []string
	add := func(diff bool, name string) {
		if diff {
			changed = append(changed, name)
		}
	}
	add(t != x.Title, "title")
	add(!sameID(in.CategoryID, x.CategoryID), "category")
	add(!sameTime(opens, x.OpensAt) || !sameTime(closes, x.ClosesAt), "window")
	add(!rules, "rules")
	if len(changed) > 0 {
		if err := q.UpdateQuizSettings(ctx, dbq.UpdateQuizSettingsParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID, Title: t, CategoryID: in.CategoryID,
			OpensAt: opens, ClosesAt: closes, TimeLimitS: limit, MaxAttempts: in.MaxAttempts, ScoringPolicy: in.ScoringPolicy, Navigation: in.Navigation,
			ShuffleQuestions: in.ShuffleQuestions, ShuffleChoices: in.ShuffleChoices, ScoreRounding: in.ScoreRounding}); err != nil {
			return err
		}
		meta := map[string]any{"changed": changed}
		// A close moved: the students who already started follow it (M3-T06).
		var moved []dbq.RecomputeAttemptDeadlinesRow
		if !sameTime(closes, x.ClosesAt) {
			moved, err = q.RecomputeAttemptDeadlines(ctx, dbq.RecomputeAttemptDeadlinesParams{AssessmentID: qid, OrgID: c.OrgID})
			if err != nil {
				return err
			}
			if len(moved) > 0 {
				meta["attempts"] = len(moved)
			}
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "quiz.updated", "assessment", qid, meta); err != nil {
			return err
		}
		// Open, its close moved: the badges show the new end (M3-T10).
		if state == Open && !sameTime(closes, x.ClosesAt) {
			if err := reannounce(ctx, q, c.ID, qid); err != nil {
				return err
			}
		}
		if err := tellStudents(ctx, q, moved); err != nil {
			return err
		}
		s.pushMoved(ctx, qid, moved, nil)
	}
	return s.answer(w, r, a, q, c, qid, http.StatusOK)
}

// setItems answers PUT /app/classes/{id}/quizzes/{qid}/items {items:
// [{question_id, points} | {pool: {title, pick_count, points,
// question_ids}}]}: the quiz's layout, in that order: 200 {quiz}. A body of
// questions only works as it always did. Each question is of the class's
// course and stands once in the whole quiz (in the items or in one draw).
// A draw has 1 to 200 candidates and draws 1 to as many (400 invalid_pool);
// at most 20 draws, and the questions an attempt holds (items plus drawn)
// at most 100 (400 too_many_items). Only while the quiz is a draft or
// scheduled (409 quiz_locked); a scheduled quiz keeps at least one entry.
func (s *Service) setItems(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Items []struct {
			QuestionID uuid.UUID `json:"question_id"`
			Points     float64   `json:"points"`
			Pool       *struct {
				Title       string      `json:"title"`
				PickCount   int         `json:"pick_count"`
				Points      float64     `json:"points"`
				QuestionIDs []uuid.UUID `json:"question_ids"`
			} `json:"pool"`
		} `json:"items"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if len(in.Items) > MaxItems+MaxPools {
		return httpx.BadRequest("too_many_items", "a quiz has at most 100 questions")
	}
	points := func(v float64) (float64, error) {
		c := math.Round(v * 100)
		if math.Abs(v*100-c) > 1e-6 || c < 1 || c > 100*100 {
			return 0, httpx.BadRequest("invalid_points", "points are more than 0 and at most 100, with two decimals at most")
		}
		return c / 100, nil
	}
	var ids []uuid.UUID
	var itemPoints []float64
	var itemPositions []int32
	var (
		poolIDs, poolOf, candidates []uuid.UUID
		poolTitles                  []string
		poolPicks, poolPositions    []int32
		poolPoints                  []float64
		candidatePositions          []int32
	)
	seen := map[uuid.UUID]bool{}
	taken := func(id uuid.UUID) error {
		if seen[id] {
			return httpx.BadRequest("invalid_items", "a question is in a quiz once")
		}
		seen[id] = true
		return nil
	}
	drawn := 0
	for pos, it := range in.Items {
		if it.Pool != nil && it.QuestionID != uuid.Nil {
			return httpx.BadRequest("invalid_items", "an entry is a question or a draw, not both")
		}
		if p := it.Pool; p != nil {
			title := strings.TrimSpace(p.Title)
			if utf8.RuneCountInString(title) > maxPoolTitleLen || strings.ContainsFunc(title, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
				return httpx.BadRequest("invalid_pool", "a draw's title is one line of at most 60 characters")
			}
			if len(poolIDs) >= MaxPools {
				return httpx.BadRequest("too_many_items", "a quiz has at most 20 draws")
			}
			if n := len(p.QuestionIDs); n < 1 || n > MaxPoolQuestions || p.PickCount < 1 || p.PickCount > n {
				return httpx.BadRequest("invalid_pool", "a draw has 1 to 200 candidates and draws at least 1 and at most as many")
			}
			pts, err := points(p.Points)
			if err != nil {
				return err
			}
			id := db.NewID()
			poolIDs, poolTitles, poolPicks, poolPoints, poolPositions = append(poolIDs, id), append(poolTitles, title), append(poolPicks, int32(p.PickCount)),
				append(poolPoints, pts), append(poolPositions, int32(pos))
			for k, qid := range p.QuestionIDs {
				if err := taken(qid); err != nil {
					return err
				}
				poolOf, candidates, candidatePositions = append(poolOf, id), append(candidates, qid), append(candidatePositions, int32(k))
			}
			drawn += p.PickCount
			continue
		}
		pts, err := points(it.Points)
		if err != nil {
			return err
		}
		if err := taken(it.QuestionID); err != nil {
			return err
		}
		ids, itemPoints, itemPositions = append(ids, it.QuestionID), append(itemPoints, pts), append(itemPositions, int32(pos))
		drawn++
	}
	if drawn > MaxItems {
		return httpx.BadRequest("too_many_items", "a quiz has at most 100 questions")
	}
	c, qid, err := target(r, a, q, true)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.LockQuiz(ctx, dbq.LockQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return noRows(err)
	}
	x, err := q.GetQuiz(ctx, dbq.GetQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	switch state := Effective(x.State, x.OpensAt, x.ClosesAt, s.now()); {
	case state == Open || state == Closed:
		return locked(state)
	case state == Scheduled && len(in.Items) == 0:
		return httpx.Conflict("no_questions", "a published quiz keeps at least one question")
	}
	// A retired question stays in a quiz that has it, and joins no other.
	kept, err := q.QuizItemIDs(ctx, dbq.QuizItemIDsParams{AssessmentID: qid, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if err := q.DeleteQuizPools(ctx, dbq.DeleteQuizPoolsParams{AssessmentID: qid, OrgID: c.OrgID}); err != nil {
		return err
	}
	if err := q.DeleteQuizItems(ctx, dbq.DeleteQuizItemsParams{AssessmentID: qid, OrgID: c.OrgID}); err != nil {
		return err
	}
	if len(ids) > 0 {
		n, err := q.InsertQuizItems(ctx, dbq.InsertQuizItemsParams{AssessmentID: qid, OrgID: c.OrgID, ClassID: c.ID, QuestionIds: ids, Points: itemPoints,
			Positions: itemPositions, CourseID: c.CourseID, OwnerID: a.AccountID, KeptIds: kept})
		if err != nil {
			return err
		}
		if int(n) != len(ids) {
			return httpx.BadRequest("invalid_items", "every question is one of the bank of the class's course")
		}
	}
	if len(poolIDs) > 0 {
		if err := q.InsertQuizPools(ctx, dbq.InsertQuizPoolsParams{AssessmentID: qid, OrgID: c.OrgID, ClassID: c.ID, Ids: poolIDs, Titles: poolTitles,
			PickCounts: poolPicks, Points: poolPoints, Positions: poolPositions}); err != nil {
			return err
		}
		n, err := q.InsertQuizPoolQuestions(ctx, dbq.InsertQuizPoolQuestionsParams{OrgID: c.OrgID, PoolIds: poolOf, QuestionIds: candidates, Positions: candidatePositions,
			CourseID: c.CourseID, OwnerID: a.AccountID, KeptIds: kept})
		if err != nil {
			return err
		}
		if int(n) != len(candidates) {
			return httpx.BadRequest("invalid_items", "every question is one of the bank of the class's course")
		}
	}
	if err := q.SetQuizMaxPoints(ctx, dbq.SetQuizMaxPointsParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "quiz.items_set", "assessment", qid, map[string]any{"count": len(ids), "pools": len(poolIDs), "drawn": drawn - len(ids)}); err != nil {
		return err
	}
	return s.answer(w, r, a, q, c, qid, http.StatusOK)
}

// removeItem answers DELETE .../items/{questionId}: 200 {quiz}, the question
// out of a quiz that has not opened (409 quiz_locked otherwise), the ones
// after it moved up. A scheduled quiz keeps at least one (409 no_questions).
// A question that is a candidate of a draw comes out of the draw, unless the
// draw would hold fewer than it picks (409 pool_too_small).
func (s *Service) removeItem(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	question, err := pathID(r, "questionId")
	if err != nil {
		return err
	}
	c, qid, err := target(r, a, q, true)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.LockQuiz(ctx, dbq.LockQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return noRows(err)
	}
	x, err := q.GetQuiz(ctx, dbq.GetQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	state := Effective(x.State, x.OpensAt, x.ClosesAt, s.now())
	if state == Open || state == Closed {
		return locked(state)
	}
	// A candidate of a draw comes out of it (M10-T01b), never below what the
	// draw picks; the layout does not change, so the totals stay.
	if d, err := q.QuizCandidateDraw(ctx, dbq.QuizCandidateDrawParams{AssessmentID: qid, OrgID: c.OrgID, QuestionID: question}); err == nil {
		if d.Candidates <= d.PickCount {
			return httpx.Conflict("pool_too_small", "a draw keeps at least as many questions as it draws: edit the draw instead")
		}
		if _, err := q.RemoveQuizCandidate(ctx, dbq.RemoveQuizCandidateParams{PoolID: d.ID, OrgID: c.OrgID, QuestionID: question}); err != nil {
			return err
		}
		// The quiz changed: its updated_at moves (the totals are the same).
		if err := q.SetQuizMaxPoints(ctx, dbq.SetQuizMaxPointsParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "quiz.item_removed", "assessment", qid, map[string]any{"question": question, "pool": d.ID}); err != nil {
			return err
		}
		return s.answer(w, r, a, q, c, qid, http.StatusOK)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	n, err := q.CountQuizSlots(ctx, dbq.CountQuizSlotsParams{AssessmentID: qid, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if state == Scheduled && n <= 1 {
		return httpx.Conflict("no_questions", "a published quiz keeps at least one question")
	}
	pos, err := q.RemoveQuizItem(ctx, dbq.RemoveQuizItemParams{AssessmentID: qid, OrgID: c.OrgID, QuestionID: question})
	if err != nil {
		return noRows(err)
	}
	if err := q.CloseQuizItemGap(ctx, dbq.CloseQuizItemGapParams{AssessmentID: qid, OrgID: c.OrgID, Position: pos}); err != nil {
		return err
	}
	if err := q.CloseQuizPoolGap(ctx, dbq.CloseQuizPoolGapParams{AssessmentID: qid, OrgID: c.OrgID, Position: pos}); err != nil {
		return err
	}
	if err := q.SetQuizMaxPoints(ctx, dbq.SetQuizMaxPointsParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "quiz.item_removed", "assessment", qid, map[string]any{"question": question}); err != nil {
		return err
	}
	return s.answer(w, r, a, q, c, qid, http.StatusOK)
}

// transition answers POST …/publish, …/unpublish and …/close: 200 {quiz}.
//   - publish: a draft with at least one question (409 no_questions) and a
//     window ending in the future (400 invalid_window) becomes scheduled, or
//     open at once when its window has begun.
//   - unpublish: a scheduled quiz goes back to draft.
//   - close: an open quiz closes now.
func (s *Service) transition(action string) handler {
	return func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
		c, qid, err := target(r, a, q, true)
		if err != nil {
			return err
		}
		ctx := r.Context()
		if _, err := q.LockQuiz(ctx, dbq.LockQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
			return noRows(err)
		}
		x, err := q.GetQuiz(ctx, dbq.GetQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID})
		if err != nil {
			return noRows(err)
		}
		now := s.now()
		state := Effective(x.State, x.OpensAt, x.ClosesAt, now)
		p := dbq.SetQuizStateParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID, PublishedAt: x.PublishedAt}
		switch action {
		case "publish":
			if state != Draft {
				return httpx.Conflict("already_published", "the quiz is already published")
			}
			n, err := q.CountQuizSlots(ctx, dbq.CountQuizSlotsParams{AssessmentID: qid, OrgID: c.OrgID})
			if err != nil {
				return err
			}
			if n == 0 {
				return httpx.Conflict("no_questions", "a quiz needs at least one question to be published")
			}
			// A draw cannot draw more than it has (M10-T01a; the save checks
			// it too, the candidates can only shrink by a removal, M10-T01b).
			if short, err := q.CountShortQuizPools(ctx, dbq.CountShortQuizPoolsParams{AssessmentID: qid, OrgID: c.OrgID}); err != nil {
				return err
			} else if short > 0 {
				return httpx.Conflict("pool_too_small", "a draw has fewer questions than it draws")
			}
			if err := window(x.OpensAt, x.ClosesAt, now); err != nil {
				return err
			}
			p.State, p.PublishedAt = Scheduled, &now
		case "unpublish":
			if state != Scheduled {
				return locked(state)
			}
			p.State, p.PublishedAt = Draft, nil
		case "close":
			if state != Open {
				return httpx.Conflict("not_open", "only an open quiz can be closed")
			}
		}
		var moved []dbq.RecomputeAttemptDeadlinesRow
		if action == "close" {
			if moved, err = closeNow(ctx, q, x, now); err != nil {
				return err
			}
		} else if err := q.SetQuizState(ctx, p); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "quiz."+action, "assessment", qid, nil); err != nil {
			return err
		}
		// The badges (M3-T10), last: published already open, closed by hand,
		// back to draft. An opening notifies the students (M7-T01c); it
		// comes only with a publish, which moves no attempt (moved is
		// empty), so tellStudents after it takes no user: topic out of order.
		news := ""
		switch {
		case action == "publish" && x.OpensAt != nil && !now.Before(*x.OpensAt):
			news = "opened"
		case action == "close":
			news = "closed"
		case action == "unpublish":
			news = "none"
		}
		if news != "" {
			if err := announce(ctx, q, c.OrgID, c.ID, qid, news, now, a.AccountID); err != nil {
				return err
			}
		}
		if err := tellStudents(ctx, q, moved); err != nil {
			return err
		}
		s.pushMoved(ctx, qid, moved, nil)
		return s.answer(w, r, a, q, c, qid, http.StatusOK)
	}
}

// closeNow closes an open quiz now (never at its opening instant: the
// window keeps closes > opens); its attempts in progress end now, or after
// their extension. It returns the attempts it moved. The caller holds the
// quiz's lock, audits and announces.
func closeNow(ctx context.Context, q *dbq.Queries, x dbq.GetQuizRow, now time.Time) ([]dbq.RecomputeAttemptDeadlinesRow, error) {
	at := now
	if x.OpensAt != nil && !at.After(*x.OpensAt) {
		at = x.OpensAt.Add(time.Second)
	}
	if err := q.SetQuizState(ctx, dbq.SetQuizStateParams{ID: x.ID, ClassID: x.ClassID, OrgID: x.OrgID, State: Closed, PublishedAt: x.PublishedAt, ClosesAt: &at}); err != nil {
		return nil, err
	}
	return q.RecomputeAttemptDeadlines(ctx, dbq.RecomputeAttemptDeadlinesParams{AssessmentID: x.ID, OrgID: x.OrgID})
}

// delete answers DELETE /app/classes/{id}/quizzes/{qid}: 204, a draft or a
// scheduled quiz only (409 quiz_locked): once open, students may have
// answered.
func (s *Service) delete(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, qid, err := target(r, a, q, true)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.LockQuiz(ctx, dbq.LockQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return noRows(err)
	}
	x, err := q.GetQuiz(ctx, dbq.GetQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	if state := Effective(x.State, x.OpensAt, x.ClosesAt, s.now()); state == Open || state == Closed {
		return locked(state)
	}
	if n, err := q.DeleteQuiz(ctx, dbq.DeleteQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return err
	} else if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "quiz.deleted", "assessment", qid, map[string]any{"class": c.ID}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// setExtension answers PUT …/extensions/{memberId} {minutes}: 200 {quiz}.
// minutes of extra time for one active student of the class, 1 to 480; 0
// takes the extension away. Until the quiz is closed (409 quiz_locked),
// then only a longer one for a student whose attempt still runs (M3-T11).
func (s *Service) setExtension(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Minutes int32 `json:"minutes"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Minutes < 0 || in.Minutes > MaxExtensionMinutes {
		return httpx.BadRequest("invalid_extension", "an extension is 1 to 480 minutes (0 removes it)")
	}
	mid, err := pathID(r, "memberId")
	if err != nil {
		return err
	}
	c, qid, err := target(r, a, q, true)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.LockQuiz(ctx, dbq.LockQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return noRows(err)
	}
	x, err := q.GetQuiz(ctx, dbq.GetQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	// Closed: only a student whose attempt still runs (on an extension) gets
	// more time, on the spot (M3-T11); never less (it would cut them off).
	if state := Effective(x.State, x.OpensAt, x.ClosesAt, s.now()); state == Closed {
		cur, err := q.RunningAttemptExtension(ctx, dbq.RunningAttemptExtensionParams{AssessmentID: qid, OrgID: c.OrgID, MemberID: mid, Now: s.now()})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && in.Minutes*60 <= cur) {
			return locked(state)
		} else if err != nil {
			return err
		}
	}
	// The length before this change: only a new one notifies (M7-T01c).
	prev, err := q.QuizExtensionOf(ctx, dbq.QuizExtensionOfParams{AssessmentID: qid, MemberID: mid, OrgID: c.OrgID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if in.Minutes == 0 {
		if n, err := q.DeleteQuizExtension(ctx, dbq.DeleteQuizExtensionParams{AssessmentID: qid, OrgID: c.OrgID, MemberID: mid}); err != nil {
			return err
		} else if n == 0 {
			return s.answer(w, r, a, q, c, qid, http.StatusOK)
		}
	} else {
		ok, err := q.ActiveClassMember(ctx, dbq.ActiveClassMemberParams{ID: mid, ClassID: c.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("not_found")
		}
		if err := q.UpsertQuizExtension(ctx, dbq.UpsertQuizExtensionParams{AssessmentID: qid, OrgID: c.OrgID, ClassID: c.ID, MemberID: mid,
			ExtensionS: in.Minutes * 60, UpdatedBy: a.AccountID}); err != nil {
			return err
		}
	}
	// The student's attempt in progress gets it at once.
	if err := q.SetAttemptExtension(ctx, dbq.SetAttemptExtensionParams{AssessmentID: qid, OrgID: c.OrgID, MemberID: mid, ExtensionS: in.Minutes * 60}); err != nil {
		return err
	}
	moved, err := q.RecomputeAttemptDeadlines(ctx, dbq.RecomputeAttemptDeadlinesParams{AssessmentID: qid, OrgID: c.OrgID, MemberID: &mid})
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "quiz.extension_set", "assessment", qid, map[string]any{"member": mid, "minutes": in.Minutes}); err != nil {
		return err
	}
	// The student's bell (M7-T01c): an extension granted or changed on a
	// quiz they see (published), when they are an active student of an
	// active account. A removal notifies nothing.
	var told []uuid.UUID
	if in.Minutes > 0 && in.Minutes*60 != prev && x.State != Draft {
		acc, err := q.QuizExtensionAccount(ctx, dbq.QuizExtensionAccountParams{MemberID: mid, ClassID: c.ID, OrgID: c.OrgID})
		if err == nil {
			if told, err = notify.Account(ctx, q, c.OrgID, &c.ID, acc, notify.QuizExtension,
				map[string]any{"class": c.ID, "class_title": c.Title, "quiz": qid, "quiz_title": x.Title, "minutes": in.Minutes}, a.AccountID); err != nil {
				return err
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	// Last: attempt.updated, then the bell, both on this one student's
	// user: topic (a single topic: no order to keep).
	if err := tellStudents(ctx, q, moved); err != nil {
		return err
	}
	if err := notify.Tell(ctx, q, told, notify.QuizExtension); err != nil {
		return err
	}
	minutes := in.Minutes
	s.pushMoved(ctx, qid, moved, &memberExtension{member: mid, minutes: minutes})
	return s.answer(w, r, a, q, c, qid, http.StatusOK)
}
