// Package attempts is the quiz attempt engine (M3-T06): a student starts an
// attempt (or resumes the one in progress) within the quiz's window and
// attempts, with their own copy of the questions in this attempt's order and
// a deadline; reading an attempt gives its state and the server's time,
// never a key. Answers come with M3-T08, scoring with M3-T09. Spec:
// docs/specs/attempts.md.
package attempts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

// The states of an attempt.
const (
	InProgress = "in_progress"
	Submitted  = "submitted"
	Scored     = "scored"
	// Grading: submitted and scored on its auto-graded questions, waiting for
	// the professor to grade its essay and code answers (M5-T01b).
	Grading = "grading"
)

// DeviceHeader is the header a client may send with its own device id (a
// random id kept in its storage); with the user agent, it tells devices
// apart in the attempt's device log.
const DeviceHeader = "X-Kourassa-Device"

const maxDeviceLog = 50

// Deadline is an attempt's deadline (ROADMAP "Formulas"): the time limit
// counts from the start, the window's close caps it, and the student's
// extension comes after both, so it may pass the close. No time limit: the
// close, plus the extension.
func Deadline(start time.Time, limitS *int32, closes time.Time, extensionS int32) time.Time {
	end := closes
	if limitS != nil {
		if byLimit := start.Add(time.Duration(*limitS) * time.Second); byLimit.Before(end) {
			end = byLimit
		}
	}
	return end.Add(time.Duration(extensionS) * time.Second)
}

// LatestStart is the last instant an attempt may start: the close, plus the
// student's extension (ROADMAP issue 9).
func LatestStart(closes time.Time, extensionS int32) time.Time {
	return closes.Add(time.Duration(extensionS) * time.Second)
}

// Service serves the attempt routes on the request pool.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
	// seeded is a repeatable generator (tests); nil: the global one, safe
	// for concurrent use (300 starts at once) and unpredictable.
	seeded *rand.Rand
	mu     sync.Mutex
	// pub pushes the live progress to the staff channels (Socket); nil without a hub.
	pub Publisher
}

// New returns a Service.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, now: time.Now}
}

// shuffle permutes n elements with swap.
func (s *Service) shuffle(n int, swap func(i, j int)) {
	if s.seeded == nil {
		rand.Shuffle(n, swap)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seeded.Shuffle(n, swap)
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// WithSeed makes the shuffles repeatable (tests).
func (s *Service) WithSeed(a, b uint64) *Service {
	s.seeded = rand.New(rand.NewPCG(a, b))
	return s
}

// Routes registers the student's attempt routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("POST /app/me/classes/{id}/quizzes/{qid}/attempts", authz.Student, s.run(authz.Create, s.start))
	reg.Handle("GET /app/attempts/{id}", authz.Student, s.run(authz.Read, s.get))
	reg.Handle("GET /app/me/classes/{id}/quizzes", authz.Student, s.run(authz.Read, s.list))
	reg.Handle("POST /app/attempts/{id}/submit", authz.Student, s.run(authz.Update, s.submit))
	reg.Handle("GET /app/me/classes/{id}/quiz-results", authz.Student, s.run(authz.Read, s.results))
	// The student's review of their attempts, once open (M5-T06).
	reg.Handle("GET /app/me/classes/{id}/quizzes/{qid}/review", authz.Student, s.run(authz.Read, s.myReview))
	reg.Handle("GET /app/classes/{id}/quizzes/{qid}/progress", authz.Professor, s.run(authz.Read, s.progress))
	// Grading essay and code answers (M5-T01c).
	reg.Handle("GET /app/classes/{id}/quizzes/{qid}/attempts/{aid}", authz.Professor, s.run(authz.Read, s.getReview))
	reg.Handle("PUT /app/classes/{id}/quizzes/{qid}/attempts/{aid}/grades/{questionId}", authz.Professor, s.run(authz.Update, s.setGrade))
	// The grading queue of an essay or a code question (M5-T04a).
	reg.Handle("GET /app/classes/{id}/quizzes/{qid}/questions/{questionId}/grading", authz.Professor, s.run(authz.Read, s.questionQueue))
}

type afterKey struct{}

// afterCommit runs f once the request's transaction commits (a push to the
// staff channel must not tell of a change that rolled back).
func afterCommit(ctx context.Context, f func()) {
	if after, ok := ctx.Value(afterKey{}).(*[]func()); ok {
		*after = append(*after, f)
	}
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error

// run checks the actor against the org's data, then runs h in its scope. A
// read still writes the device log, so its transaction is read-only only
// while impersonating (when nothing is written).
func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		var after []func()
		r = r.WithContext(context.WithValue(r.Context(), afterKey{}, &after))
		if err := db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error { return h(w, r, a, dbq.New(tx)) }); err != nil {
			return err
		}
		for _, f := range after {
			f()
		}
		return nil
	}
}

// Question is one question of an attempt as the student reads it: the
// prompt, and the choices or the words in this attempt's order; never the
// key.
type Question struct {
	QuestionID uuid.UUID          `json:"question_id"`
	Position   int32              `json:"position"`
	Kind       string             `json:"kind"`
	PromptMD   string             `json:"prompt_md"`
	Points     float64            `json:"points"`
	Choices    []questions.Choice `json:"choices,omitempty"`
	Blanks     int                `json:"blanks,omitempty"`
	Words      []questions.Choice `json:"words,omitempty"`
	// Premises and Responses (matching), Items (ordering): in this attempt's
	// order and IDs, never the pairs nor the right order (M10-T02a).
	Premises  []questions.Choice `json:"premises,omitempty"`
	Responses []questions.Choice `json:"responses,omitempty"`
	Items     []questions.Choice `json:"items,omitempty"`
	// Cloze (cloze): each blank's kind and, for a list, its options in this
	// attempt's order and IDs; never the accepted answers nor the right one.
	Cloze []questions.ClozeBlank `json:"cloze,omitempty"`
	// MaxWords (essay) and Language (code): M5-T01b.
	MaxWords int    `json:"max_words,omitempty"`
	Language string `json:"language,omitempty"`
}

// Attempt is an attempt as its student reads it. ServerTime lets the timer
// follow the server's clock, not the phone's.
type Attempt struct {
	ID          uuid.UUID  `json:"id"`
	QuizID      uuid.UUID  `json:"quiz_id"`
	ClassID     uuid.UUID  `json:"class_id"`
	Title       string     `json:"title"`
	AttemptNo   int32      `json:"attempt_no"`
	MaxAttempts int32      `json:"max_attempts"`
	State       string     `json:"state"`
	Navigation  string     `json:"navigation"`
	StartedAt   time.Time  `json:"started_at"`
	DeadlineAt  time.Time  `json:"deadline_at"`
	SubmittedAt *time.Time `json:"submitted_at"`
	ServerTime  time.Time  `json:"server_time"`
	Questions   []Question `json:"questions"`
	// Answers are the saved answers (M3-T08), while the attempt is in
	// progress: a resume on any device starts from them.
	Answers []SavedAnswer `json:"answers"`
}

// fresh gives the attempt's choices and words new random IDs, and its copy
// of the key the same ones: an ID sent to a student says nothing of the
// order the professor wrote them in (bank IDs may be time-ordered), nor is
// it shared with the other students. Grading reads the snapshot only.
func fresh(sn *snapshot) {
	ids := map[string]string{}
	renew := func(list []questions.Choice) {
		for i := range list {
			id := uuid.NewString()
			ids[list[i].ID] = id
			list[i].ID = id
		}
	}
	renew(sn.Data.Choices)
	renew(sn.Data.Words)
	renew(sn.Data.Premises)
	renew(sn.Data.Responses)
	renew(sn.Data.Items)
	for _, b := range sn.Data.Cloze {
		renew(b.Options)
	}
	mapped := func(list []string) []string {
		out := make([]string, 0, len(list))
		for _, id := range list {
			out = append(out, ids[id])
		}
		return out
	}
	if sn.Key.Correct != nil {
		sn.Key.Correct = mapped(sn.Key.Correct)
	}
	if sn.Key.Blanks != nil {
		sn.Key.Blanks = mapped(sn.Key.Blanks)
	}
	if sn.Key.Order != nil {
		sn.Key.Order = mapped(sn.Key.Order)
	}
	for i := range sn.Key.Cloze {
		if c := sn.Key.Cloze[i].Correct; c != "" {
			sn.Key.Cloze[i].Correct = ids[c]
		}
	}
	if sn.Key.Pairs != nil {
		pairs := make(map[string]string, len(sn.Key.Pairs))
		for p, r := range sn.Key.Pairs {
			pairs[ids[p]] = ids[r]
		}
		sn.Key.Pairs = pairs
	}
}

// shuffleParts mixes a matching or an ordering question's parts for an
// attempt (before fresh): the responses and the items always (the stored
// order says nothing, but the attempt never relies on it), the premises with
// shuffle_choices. An ordering is never shown in its right order: it is
// shuffled again while equal to it.
func (s *Service) shuffleParts(sn *snapshot, shuffleChoices bool) {
	swap := func(l []questions.Choice) func(i, j int) {
		return func(i, j int) { l[i], l[j] = l[j], l[i] }
	}
	if shuffleChoices {
		s.shuffle(len(sn.Data.Premises), swap(sn.Data.Premises))
		for _, b := range sn.Data.Cloze {
			s.shuffle(len(b.Options), swap(b.Options))
		}
	}
	s.shuffle(len(sn.Data.Responses), swap(sn.Data.Responses))
	items := sn.Data.Items
	if len(items) < 2 {
		return
	}
	inOrder := func() bool {
		if len(items) != len(sn.Key.Order) {
			return false
		}
		for i, it := range items {
			if it.ID != sn.Key.Order[i] {
				return false
			}
		}
		return true
	}
	for range 100 {
		s.shuffle(len(items), swap(items))
		if !inOrder() {
			return
		}
	}
	// Practically unreachable: a rotation is never the identity.
	items[0], items[len(items)-1] = items[len(items)-1], items[0]
	if inOrder() {
		items[0], items[1] = items[1], items[0]
	}
}

// snapshot is what attempt_questions keeps of a question: enough to show
// it and to grade it, whatever happens to the bank afterwards.
type snapshot struct {
	Kind     string         `json:"kind"`
	PromptMD string         `json:"prompt_md"`
	Data     questions.Data `json:"data"`
	Key      questions.Key  `json:"key"`
}

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

// fingerprint tells devices apart: the user agent and the client's own
// device id, hashed (nothing personal is kept).
func fingerprint(r *http.Request) string {
	sum := sha256.Sum256([]byte(r.UserAgent() + "\x00" + r.Header.Get(DeviceHeader)))
	return hex.EncodeToString(sum[:8])
}

type deviceEntry struct {
	At time.Time `json:"at"`
	FP string    `json:"fp"`
}

// logDevice appends this request's device to log when it is not the last
// one there (keeping the last maxDeviceLog), and says whether log changed.
func logDevice(raw []byte, fp string, at time.Time) ([]byte, bool, error) {
	var log []deviceEntry
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &log); err != nil {
			log = nil
		}
	}
	if n := len(log); n > 0 && log[n-1].FP == fp {
		return raw, false, nil
	}
	log = append(log, deviceEntry{At: at, FP: fp})
	if len(log) > maxDeviceLog {
		log = log[len(log)-maxDeviceLog:]
	}
	out, err := json.Marshal(log)
	return out, true, err
}

// start answers POST /app/me/classes/{id}/quizzes/{qid}/attempts: the
// attempt in progress (200), or a new one (201). An active member of the
// class only (404 otherwise, and for a draft); 409 class_read_only,
// quiz_not_open (before the window), quiz_closed (past the close plus the
// student's extension), no_attempts_left.
func (s *Service) start(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	qid, err := pathID(r, "qid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	org := a.ActiveOrgID
	x, err := q.AttemptContext(ctx, dbq.AttemptContextParams{ID: qid, ClassID: cid, OrgID: org, AccountID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	if x.MemberID == nil || x.MemberStatus != "active" || x.State == "draft" || x.OpensAt == nil || x.ClosesAt == nil {
		return httpx.NotFound("not_found")
	}
	if reason := classes.ReadOnlyReason(dbq.Class{ArchivedAt: x.ClassArchivedAt}, dbq.Org{ArchivedAt: x.OrgArchivedAt}, x.OwnerStatus); reason != "" {
		return classes.ErrReadOnly(reason)
	}
	member := *x.MemberID
	if err := q.LockAttemptStart(ctx, qid.String()+member.String()); err != nil {
		return err
	}
	now := s.now()
	past, err := q.MemberAttempts(ctx, dbq.MemberAttemptsParams{AssessmentID: qid, MemberID: member, OrgID: org})
	if err != nil {
		return err
	}
	for _, p := range past {
		if p.State != InProgress {
			continue
		}
		if p.DeadlineAt.After(now) {
			// Resume: the same attempt, in the same order.
			return s.answer(w, r, a, q, p.ID, http.StatusOK)
		}
		if err := q.SubmitExpiredAttempt(ctx, dbq.SubmitExpiredAttemptParams{ID: p.ID, OrgID: org, Now: now}); err != nil {
			return err
		}
	}
	if now.Before(*x.OpensAt) {
		return httpx.Conflict("quiz_not_open", "the quiz has not opened yet")
	}
	if !now.Before(LatestStart(*x.ClosesAt, x.ExtensionS)) {
		return httpx.Conflict("quiz_closed", "the quiz is closed")
	}
	if len(past) >= int(x.MaxAttempts) {
		return httpx.Conflict("no_attempts_left", "every attempt of this quiz has been used")
	}
	items, err := q.SnapshotQuestions(ctx, dbq.SnapshotQuestionsParams{QuizID: qid, OrgID: org, AccountID: a.AccountID})
	if err != nil {
		return err
	}
	// The draws (M10-T01a): each draws its questions on its own, uniformly
	// without replacement; every question drawn is worth the draw's points.
	// A draw sits at its place in the layout, its questions in the order
	// drawn; ShuffleQuestions then shuffles the whole attempt.
	picks, err := q.SnapshotPoolQuestions(ctx, dbq.SnapshotPoolQuestionsParams{QuizID: qid, OrgID: org, AccountID: a.AccountID})
	if err != nil {
		return err
	}
	type slot struct {
		QuestionID uuid.UUID
		PoolID     uuid.UUID // nil for a hand-picked question
		Points     float64
		Kind       string
		PromptMd   string
		Data       []byte
		AnswerKey  []byte
	}
	var slots []slot
	for _, it := range items {
		slots = append(slots, slot{it.QuestionID, uuid.Nil, it.Points, it.Kind, it.PromptMd, it.Data, it.AnswerKey})
	}
	// A draw with no candidate at all has no row in picks: compare with the
	// quiz's list of draws, so it is refused, not skipped (a quiz built before
	// a candidate was taken out cannot reach here, but the database may).
	nPools, err := q.CountQuizPoolsForStart(ctx, dbq.CountQuizPoolsForStartParams{QuizID: qid, OrgID: org})
	if err != nil {
		return err
	}
	seen := 0
	for i := range picks {
		if i == 0 || picks[i].PoolID != picks[i-1].PoolID {
			seen++
		}
	}
	if seen != int(nPools) {
		return httpx.Conflict("pool_too_small", "a draw has fewer questions than it draws")
	}
	if len(picks) > 0 {
		// Layout order: items and draws share their positions. Items come
		// as they are, a draw's questions at its place.
		type at struct {
			pos   int32
			slots []slot
		}
		var layout []at
		for _, it := range items {
			layout = append(layout, at{it.ItemPosition, []slot{{it.QuestionID, uuid.Nil, it.Points, it.Kind, it.PromptMd, it.Data, it.AnswerKey}}})
		}
		for i := 0; i < len(picks); {
			j := i
			for j < len(picks) && picks[j].PoolID == picks[i].PoolID {
				j++
			}
			group := picks[i:j]
			if len(group) < int(group[0].PickCount) {
				return httpx.Conflict("pool_too_small", "a draw has fewer questions than it draws")
			}
			s.shuffle(len(group), func(a, b int) { group[a], group[b] = group[b], group[a] })
			var drawn []slot
			for _, c := range group[:group[0].PickCount] {
				drawn = append(drawn, slot{c.QuestionID, c.PoolID, c.Points, c.Kind, c.PromptMd, c.Data, c.AnswerKey})
			}
			layout = append(layout, at{group[0].PoolPosition, drawn})
			i = j
		}
		slices.SortStableFunc(layout, func(x, y at) int { return int(x.pos) - int(y.pos) })
		slots = slots[:0]
		for _, l := range layout {
			slots = append(slots, l.slots...)
		}
	}
	if len(slots) == 0 {
		return httpx.Conflict("no_questions", "the quiz has no questions")
	}
	order := make([]int, len(slots))
	for i := range order {
		order[i] = i
	}
	if x.ShuffleQuestions {
		s.shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	}
	ids := make([]uuid.UUID, 0, len(slots))
	pools := make([]uuid.UUID, 0, len(slots))
	points := make([]float64, 0, len(slots))
	snaps := make([][]byte, 0, len(slots))
	for _, i := range order {
		it := slots[i]
		var sn snapshot
		sn.Kind, sn.PromptMD = it.Kind, it.PromptMd
		if err := json.Unmarshal(it.Data, &sn.Data); err != nil {
			return err
		}
		if err := json.Unmarshal(it.AnswerKey, &sn.Key); err != nil {
			return err
		}
		if x.ShuffleChoices {
			s.shuffle(len(sn.Data.Choices), func(i, j int) { sn.Data.Choices[i], sn.Data.Choices[j] = sn.Data.Choices[j], sn.Data.Choices[i] })
			s.shuffle(len(sn.Data.Words), func(i, j int) { sn.Data.Words[i], sn.Data.Words[j] = sn.Data.Words[j], sn.Data.Words[i] })
		}
		s.shuffleParts(&sn, x.ShuffleChoices)
		fresh(&sn)
		raw, err := json.Marshal(sn)
		if err != nil {
			return err
		}
		ids = append(ids, it.QuestionID)
		pools = append(pools, it.PoolID)
		points = append(points, it.Points)
		snaps = append(snaps, raw)
	}
	log, _, err := logDevice(nil, fingerprint(r), now)
	if err != nil {
		return err
	}
	id := db.NewID()
	if err := q.CreateAttempt(ctx, dbq.CreateAttemptParams{ID: id, OrgID: org, ClassID: cid, AssessmentID: qid, MemberID: member, AttemptNo: int32(len(past) + 1),
		StartedAt: now, DeadlineAt: Deadline(now, x.TimeLimitS, *x.ClosesAt, x.ExtensionS), ExtensionS: x.ExtensionS, DeviceLog: log}); err != nil {
		return err
	}
	if err := q.InsertAttemptQuestions(ctx, dbq.InsertAttemptQuestionsParams{AttemptID: id, OrgID: org, QuestionIds: ids, Points: points, Snapshots: snaps, PoolIds: pools}); err != nil {
		return err
	}
	if err := s.pushAfter(ctx, q, org, id); err != nil {
		return err
	}
	return s.answer(w, r, a, q, id, http.StatusCreated)
}

// get answers GET /app/attempts/{id}: {attempt}, the student's own (404
// otherwise). The device it is read from joins the attempt's device log
// (not while impersonating: nothing is written then).
func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	return s.answer(w, r, a, q, id, http.StatusOK)
}

// answer writes {attempt}, logging the device first.
func (s *Service) answer(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, id uuid.UUID, status int) error {
	ctx := r.Context()
	t, err := q.GetMyAttempt(ctx, dbq.GetMyAttemptParams{ID: id, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	now := s.now()
	if !a.Impersonating() {
		if log, changed, err := logDevice(t.DeviceLog, fingerprint(r), now); err != nil {
			return err
		} else if changed {
			if err := q.SetAttemptDeviceLog(ctx, dbq.SetAttemptDeviceLogParams{ID: t.ID, OrgID: a.ActiveOrgID, DeviceLog: log}); err != nil {
				return err
			}
		}
	}
	rows, err := q.AttemptQuestions(ctx, dbq.AttemptQuestionsParams{AttemptID: t.ID, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	out := Attempt{ID: t.ID, QuizID: t.AssessmentID, ClassID: t.ClassID, Title: t.Title, AttemptNo: t.AttemptNo, MaxAttempts: t.MaxAttempts, State: t.State,
		Navigation: t.Navigation, StartedAt: t.StartedAt, DeadlineAt: t.DeadlineAt, SubmittedAt: t.SubmittedAt, ServerTime: now, Questions: make([]Question, 0, len(rows))}
	for _, x := range rows {
		var sn snapshot
		if err := json.Unmarshal(x.Snapshot, &sn); err != nil {
			return err
		}
		v := Question{QuestionID: x.QuestionID, Position: x.Position, Kind: sn.Kind, PromptMD: sn.PromptMD, Points: x.Points}
		switch sn.Kind {
		case questions.Single, questions.Multiple:
			v.Choices = sn.Data.Choices
		case questions.WordBag:
			v.Blanks, v.Words = sn.Data.Blanks, sn.Data.Words
		case questions.Matching:
			v.Premises, v.Responses = sn.Data.Premises, sn.Data.Responses
		case questions.Ordering:
			v.Items = sn.Data.Items
		case questions.Cloze:
			v.Cloze = sn.Data.Cloze
		case questions.Essay:
			v.MaxWords = sn.Data.MaxWords
		case questions.Code:
			v.Language = sn.Data.Language
		}
		out.Questions = append(out.Questions, v)
	}
	out.Answers = []SavedAnswer{}
	if t.State == InProgress {
		saved, err := q.AttemptAnswers(ctx, dbq.AttemptAnswersParams{AttemptID: t.ID, OrgID: a.ActiveOrgID})
		if err != nil {
			return err
		}
		for _, x := range saved {
			out.Answers = append(out.Answers, SavedAnswer{QuestionID: x.QuestionID, Rev: x.Rev, Answer: x.Answer})
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, status, map[string]Attempt{"attempt": out})
}

// MyQuiz is a quiz of the class as its student sees it on the class page
// (M3-T07): open, or opening later; never its questions or settings beyond
// what taking it needs.
type MyQuiz struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
	// State is scheduled (opens later) or open.
	State    string    `json:"state"`
	OpensAt  time.Time `json:"opens_at"`
	ClosesAt time.Time `json:"closes_at"`
	// ExtensionMinutes is the student's own extra time (ROADMAP issue 9):
	// the last start is the close plus it.
	ExtensionMinutes int32  `json:"extension_minutes"`
	TimeLimitMinutes *int32 `json:"time_limit_minutes"`
	MaxAttempts      int32  `json:"max_attempts"`
	AttemptsUsed     int32  `json:"attempts_used"`
	Questions        int32  `json:"questions"`
	// AttemptID is the attempt in progress (resume it), with its deadline.
	AttemptID         *uuid.UUID `json:"attempt_id"`
	AttemptDeadlineAt *time.Time `json:"attempt_deadline_at"`
}

// list answers GET /app/me/classes/{id}/quizzes: {quizzes, server_time},
// the class's published quizzes not yet closed for the student, by opening.
// Empty for anyone who is not an active member of the class.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	now := s.now()
	rows, err := q.MyClassQuizzes(r.Context(), dbq.MyClassQuizzesParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID, Now: now})
	if err != nil {
		return err
	}
	out := make([]MyQuiz, 0, len(rows))
	for _, x := range rows {
		state := "open"
		if now.Before(*x.OpensAt) {
			state = "scheduled"
		}
		v := MyQuiz{ID: x.ID, Title: x.Title, State: state, OpensAt: *x.OpensAt, ClosesAt: *x.ClosesAt, ExtensionMinutes: (x.ExtensionS + 59) / 60,
			MaxAttempts: x.MaxAttempts, AttemptsUsed: x.AttemptsUsed, Questions: x.Questions, AttemptID: x.AttemptID, AttemptDeadlineAt: x.AttemptDeadlineAt}
		if x.TimeLimitS != nil {
			m := (*x.TimeLimitS + 59) / 60
			v.TimeLimitMinutes = &m
		}
		out = append(out, v)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"quizzes": out, "server_time": now})
}
