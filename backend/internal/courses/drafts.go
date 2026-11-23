package courses

// The AI question drafts of a course's bank (M9-T04a, M9 decision 7; spec
// docs/specs/ai.md "Question generation"). A generation (internal/ai) keeps
// its checked questions as drafts for 7 days; the professor accepts one (a
// normal question is created, tagged "IA") or discards it. Nothing enters
// the bank without an accept. Owner RLS on the drafts; another professor's
// draft is 404.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

// AITag is the tag every accepted draft carries.
const AITag = "IA"

func (s *Service) draftRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/courses/{id}/ai/drafts", authz.Professor, s.course(needOwner, authz.Read, s.listDrafts))
	reg.Handle("POST /app/courses/{id}/ai/drafts/accept-ready", authz.Professor, s.acceptReady)
	reg.Handle("DELETE /app/courses/{id}/ai/drafts", authz.Professor, s.course(needOwner, authz.Delete, s.discardAll))
	reg.Handle("POST /app/courses/{id}/ai/drafts/{did}/accept", authz.Professor, s.course(needOwner, authz.Create, s.acceptDraft))
	reg.Handle("DELETE /app/courses/{id}/ai/drafts/{did}", authz.Professor, s.course(needOwner, authz.Delete, s.discardDraft))
}

// Draft is a generated question waiting for the professor: the bank's
// question shape (key included), without an id in the bank yet.
type Draft struct {
	ID        uuid.UUID        `json:"id"`
	RequestID *uuid.UUID       `json:"request_id"`
	Kind      string           `json:"kind"`
	PromptMD  string           `json:"prompt_md"`
	Choices   []QuestionChoice `json:"choices"`
	Value     *bool            `json:"value"`
	Number    *float64         `json:"number"`
	Tolerance float64          `json:"tolerance"`
	Accepted  []string         `json:"accepted"`
	// Blanks (cloze; the prompt is then given as written, as the bank's
	// question is), MaxWords (essay), Language (code), Guidance (both):
	// UX7-T06s, the bank's own fields.
	Blanks []questions.AuthoredBlank `json:"blanks"`
	// PartialCredit: the draft's, to pre-fill the review (a generated cloze has it on).
	PartialCredit bool    `json:"partial_credit"`
	MaxWords      int     `json:"max_words"`
	Language      string  `json:"language"`
	Guidance      string  `json:"guidance"`
	Points        float64 `json:"points"`
	// Tags are the extra tags chosen for the generation (the accept adds IA
	// first); SourceQuote the passage cited when it was asked for.
	Tags        []string  `json:"tags"`
	SourceQuote *string   `json:"source_quote"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	// Status and Checks are the automatic review (UX7-T05s): ready, review,
	// duplicate or off_source, and the checks behind it.
	Status string       `json:"status"`
	Checks []DraftCheck `json:"checks"`
	// SourceItemID is the course page whose Markdown held the quote, with its
	// title, its section's and that section's chapter (the parent) (nil when the quote came
	// from pasted text, the page is gone, or nothing was cited).
	SourceItemID       *uuid.UUID `json:"source_item_id"`
	SourceItemTitle    *string    `json:"source_item_title"`
	SourceSectionTitle *string    `json:"source_section_title"`
	SourceChapterTitle *string    `json:"source_chapter_title"`
	// Regenerating: a regeneration of this draft is queued or running.
	Regenerating bool `json:"regenerating"`
}

// DraftCheck is one automatic check of a draft (internal/ai draftcheck.go).
type DraftCheck struct {
	Code   string `json:"code"`
	Level  string `json:"level"`
	Detail string `json:"detail,omitempty"`
}

// draftStatuses are the statuses a list may be filtered by.
var draftStatuses = []string{"ready", "review", "duplicate", "off_source"}

func draftView(x dbq.AiQuestionDraft) (Draft, error) {
	var d questions.Data
	var k questions.Key
	if err := json.Unmarshal(x.Data, &d); err != nil {
		return Draft{}, err
	}
	if err := json.Unmarshal(x.AnswerKey, &k); err != nil {
		return Draft{}, err
	}
	v := Draft{ID: x.ID, RequestID: x.RequestID, Kind: x.Kind, PromptMD: x.PromptMd, Choices: []QuestionChoice{},
		Value: k.Value, Number: k.Number, Tolerance: k.Tolerance, Accepted: k.Accepted, Blanks: []questions.AuthoredBlank{}, PartialCredit: d.PartialCredit, MaxWords: d.MaxWords, Language: d.Language, Guidance: k.Guidance,
		Points: pointsOf(x.DefaultPoints),
		Tags:   tagsOf(x.Tags), SourceQuote: x.SourceQuote, CreatedAt: x.CreatedAt, ExpiresAt: x.ExpiresAt,
		Status: x.Status, Checks: []DraftCheck{}, SourceItemID: x.SourceItemID}
	if err := json.Unmarshal(x.Checks, &v.Checks); err != nil {
		return Draft{}, err
	}
	if v.Accepted == nil {
		v.Accepted = []string{}
	}
	for _, c := range d.Choices {
		v.Choices = append(v.Choices, QuestionChoice{ID: c.ID, Text: c.Text, Correct: slices.Contains(k.Correct, c.ID)})
	}
	if x.Kind == questions.Cloze {
		v.PromptMD, v.Blanks = questions.AuthoredCloze(x.PromptMd, d, k)
	}
	return v, nil
}

// listDrafts answers GET /app/courses/{id}/ai/drafts[?status=]: {drafts,
// counts}, the course's live drafts (of one status with the filter: ready,
// review, duplicate or off_source, else 400 invalid_status), newest
// generation first (200 at most), and the live drafts' count per status
// whatever the filter.
func (s *Service) listDrafts(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	id, err := courseID(r)
	if err != nil {
		return err
	}
	var status *string
	if v := r.URL.Query().Get("status"); v != "" {
		if !slices.Contains(draftStatuses, v) {
			return httpx.BadRequest("invalid_status", "status is ready, review, duplicate or off_source")
		}
		status = &v
	}
	ctx := r.Context()
	if _, err := q.GetCourse(ctx, dbq.GetCourseParams{ID: id, OwnerID: ca.Owner}); err != nil {
		return notFoundIfNoRows(err)
	}
	rows, err := q.ListAIQuestionDrafts(ctx, dbq.ListAIQuestionDraftsParams{CourseID: id, OwnerID: ca.Owner, Status: status})
	if err != nil {
		return err
	}
	out := make([]Draft, 0, len(rows))
	for _, x := range rows {
		v, err := draftView(x.AiQuestionDraft)
		if err != nil {
			return err
		}
		v.SourceItemTitle, v.SourceSectionTitle, v.SourceChapterTitle, v.Regenerating = x.ItemTitle, x.SectionTitle, x.ParentTitle, x.Regenerating
		out = append(out, v)
	}
	cs, err := q.CountAIQuestionDraftsByStatus(ctx, dbq.CountAIQuestionDraftsByStatusParams{CourseID: id, OwnerID: ca.Owner})
	if err != nil {
		return err
	}
	counts := map[string]int{}
	for _, st := range draftStatuses {
		counts[st] = 0
	}
	for _, c := range cs {
		counts[c.Status] = int(c.N)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"drafts": out, "counts": counts})
}

// acceptDraft answers POST /app/courses/{id}/ai/drafts/{did}/accept: the
// draft becomes a question of the bank (201 {question}) and is gone. The
// body is optional: the professor's edited question (the bank's create body
// without kind: the draft's kind stays), checked as a create; empty, the
// draft as generated. The tag "IA" is added. Taking the draft deletes it in
// the same transaction, so two accepts create one question (the second 404).
// Audited course.question_created {question, kind, ai: true}.
func (s *Service) acceptDraft(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	did, err := pathUUID(r, "did")
	if err != nil {
		return err
	}
	var in *questionInput
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, questionsLimit))
	if err != nil {
		return httpx.BadRequest("bad_request", "the body is too large")
	}
	if strings.TrimSpace(string(body)) != "" {
		var x questionInput
		dec := json.NewDecoder(strings.NewReader(string(body)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&x); err != nil || dec.More() {
			return httpx.BadRequest("bad_request", "the body is not a question")
		}
		// An edit that leaves partial_credit out keeps the draft's value.
		var keys map[string]json.RawMessage
		_ = json.Unmarshal(body, &keys)
		_, x.partialSet = keys["partial_credit"]
		in = &x
	}
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	d, err := q.TakeAIQuestionDraft(r.Context(), dbq.TakeAIQuestionDraftParams{ID: did, CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	v, err := acceptTaken(r.Context(), q, a, c.ID, ca.Owner, d, in)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Question{"question": v})
}

// acceptTaken makes a taken draft a question of the bank (the edited body in,
// or the draft as generated), tagged IA, audited ai: true. The caller holds
// the course locked and the draft taken in its transaction.
func acceptTaken(ctx context.Context, q *dbq.Queries, a auth.Actor, course, owner uuid.UUID, d dbq.AiQuestionDraft, in *questionInput) (Question, error) {
	var b built
	var err error
	if in != nil {
		if in.Kind != "" && in.Kind != d.Kind {
			return Question{}, httpx.BadRequest("invalid_kind", "a draft keeps its kind")
		}
		in.Tags = append([]string{AITag}, in.Tags...)
		// The draft's choices keep their ids (an id it does not hold is refused).
		var prev questions.Data
		if err := json.Unmarshal(d.Data, &prev); err != nil {
			return Question{}, err
		}
		if !in.partialSet {
			in.PartialCredit = prev.PartialCredit
		}
		if b, err = in.build(d.Kind, &prev); err != nil {
			return Question{}, err
		}
	} else {
		b = built{prompt: d.PromptMd, data: d.Data, key: d.AnswerKey, points: hundredths(d.DefaultPoints), tags: append([]string{AITag}, d.Tags...)}
	}
	n, err := q.CountQuestions(ctx, dbq.CountQuestionsParams{CourseID: course, OwnerID: owner})
	if err != nil {
		return Question{}, err
	}
	if int(n.Active) >= MaxQuestions || int(n.Total) >= MaxAllQuestions {
		return Question{}, httpx.Conflict("too_many", "this course has too many questions")
	}
	x, err := q.CreateQuestion(ctx, dbq.CreateQuestionParams{ID: db.NewID(), CourseID: course, OwnerID: owner, Kind: d.Kind,
		PromptMd: b.prompt, Data: b.data, AnswerKey: b.key, DefaultPoints: numeric(b.points), Tags: b.tags})
	if err != nil {
		return Question{}, err
	}
	if err := audit.Platform(ctx, q, a, "course.question_created", "course", course, map[string]any{"question": x.ID, "kind": x.Kind, "ai": true}); err != nil {
		return Question{}, err
	}
	return questionView(x)
}

// maxAcceptReady bounds one bulk accept.
const maxAcceptReady = 50

// acceptReady answers POST /app/courses/{id}/ai/drafts/accept-ready: every
// live draft of status ready (50 at most, in the list's order) is accepted as
// generated, as the single accept does it (same path: the course locked, the
// draft taken, tagged IA, audited ai: true), each in its own transaction, so
// one that fails (the bank is full) leaves the others. 200 {accepted, failed}
// (failed: the ids that could not be). A draft another call took meanwhile
// is neither: parallel calls make one question per draft. Owner only.
func (s *Service) acceptReady(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OwnedData, OwnerID: a.AccountID}, authz.Create); err != nil {
		return err
	}
	ctx := r.Context()
	var ca Access
	var ids []uuid.UUID
	if err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		var err error
		if ca, err = courseAccess(r, a, q, needOwner); err != nil {
			return err
		}
		ids, err = q.ReadyAIQuestionDraftIDs(ctx, dbq.ReadyAIQuestionDraftIDsParams{CourseID: ca.CourseID, OwnerID: ca.Owner, Lim: maxAcceptReady})
		return err
	}); err != nil {
		return err
	}
	accepted, failed := 0, []uuid.UUID{}
	for _, id := range ids {
		taken, gone := false, false
		err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
			q := dbq.New(tx)
			c, err := q.GetCourseForUpdate(ctx, dbq.GetCourseForUpdateParams{ID: ca.CourseID, OwnerID: ca.Owner})
			if errors.Is(err, pgx.ErrNoRows) {
				gone = true
				return err
			}
			if err != nil {
				return err
			}
			d, err := q.TakeReadyAIQuestionDraft(ctx, dbq.TakeReadyAIQuestionDraftParams{ID: id, CourseID: c.ID, OwnerID: ca.Owner})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			taken = true
			_, err = acceptTaken(ctx, q, a, c.ID, ca.Owner, d, nil)
			return err
		})
		var he *httpx.Error
		switch {
		case gone:
			// The course was deleted meanwhile: stop.
			return httpx.NotFound("not_found")
		case errors.As(err, &he) && he.Status < http.StatusInternalServerError:
			// A business refusal (the bank is full): this draft stays, the rest go on.
			failed = append(failed, id)
		case err != nil:
			// Not the professor's doing: logged without the draft's content.
			slog.ErrorContext(ctx, "courses: accept-ready", "draft", id, "err", err)
			return err
		case taken:
			accepted++
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"accepted": accepted, "failed": failed})
}

// discardAll answers DELETE /app/courses/{id}/ai/drafts[?generation=<id>]:
// 200 {discarded}, every live draft of the course (of that generation with
// the filter; a malformed id 400 invalid_generation). One statement, so
// parallel calls discard each draft once. Audited
// course.ai_drafts_discarded {count, ai: true}, when any was.
func (s *Service) discardAll(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	var gen *uuid.UUID
	if v := r.URL.Query().Get("generation"); v != "" {
		g, err := uuid.Parse(v)
		if err != nil {
			return httpx.BadRequest("invalid_generation", "generation is a generation id")
		}
		gen = &g
	}
	ctx := r.Context()
	if _, err := q.GetCourse(ctx, dbq.GetCourseParams{ID: ca.CourseID, OwnerID: ca.Owner}); err != nil {
		return notFoundIfNoRows(err)
	}
	n, err := q.DiscardAIQuestionDrafts(ctx, dbq.DiscardAIQuestionDraftsParams{CourseID: ca.CourseID, OwnerID: ca.Owner, RequestID: gen})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Platform(ctx, q, a, "course.ai_drafts_discarded", "course", ca.CourseID, map[string]any{"count": n, "ai": true}); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]int64{"discarded": n})
}

// discardDraft answers DELETE /app/courses/{id}/ai/drafts/{did}: 204; an
// unknown, expired or another professor's draft 404.
func (s *Service) discardDraft(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	id, err := courseID(r)
	if err != nil {
		return err
	}
	did, err := pathUUID(r, "did")
	if err != nil {
		return err
	}
	if _, err := q.TakeAIQuestionDraft(r.Context(), dbq.TakeAIQuestionDraftParams{ID: did, CourseID: id, OwnerID: ca.Owner}); err != nil {
		return notFoundIfNoRows(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// hundredths is a stored points value in hundredths.
func hundredths(n pgtype.Numeric) int64 { return int64(math.Round(pointsOf(n) * 100)) }
