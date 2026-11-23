package courses

// The AI question drafts of a course's bank (M9-T04a, M9 decision 7; spec
// docs/specs/ai.md "Question generation"). A generation (internal/ai) keeps
// its checked questions as drafts for 7 days; the professor accepts one (a
// normal question is created, tagged "IA") or discards it. Nothing enters
// the bank without an accept. Owner RLS on the drafts; another professor's
// draft is 404.

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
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
	Points    float64          `json:"points"`
	// Tags are the extra tags chosen for the generation (the accept adds IA
	// first); SourceQuote the passage cited when it was asked for.
	Tags        []string  `json:"tags"`
	SourceQuote *string   `json:"source_quote"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}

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
		Value: k.Value, Number: k.Number, Tolerance: k.Tolerance, Accepted: k.Accepted, Points: pointsOf(x.DefaultPoints),
		Tags: tagsOf(x.Tags), SourceQuote: x.SourceQuote, CreatedAt: x.CreatedAt, ExpiresAt: x.ExpiresAt}
	if v.Accepted == nil {
		v.Accepted = []string{}
	}
	for _, c := range d.Choices {
		v.Choices = append(v.Choices, QuestionChoice{ID: c.ID, Text: c.Text, Correct: slices.Contains(k.Correct, c.ID)})
	}
	return v, nil
}

// listDrafts answers GET /app/courses/{id}/ai/drafts: {drafts}, the course's
// live drafts, newest generation first (200 at most).
func (s *Service) listDrafts(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	id, err := courseID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.GetCourse(ctx, dbq.GetCourseParams{ID: id, OwnerID: ca.Owner}); err != nil {
		return notFoundIfNoRows(err)
	}
	rows, err := q.ListAIQuestionDrafts(ctx, dbq.ListAIQuestionDraftsParams{CourseID: id, OwnerID: ca.Owner})
	if err != nil {
		return err
	}
	out := make([]Draft, 0, len(rows))
	for _, x := range rows {
		v, err := draftView(x)
		if err != nil {
			return err
		}
		out = append(out, v)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Draft{"drafts": out})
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
		in = &x
	}
	ctx := r.Context()
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	d, err := q.TakeAIQuestionDraft(ctx, dbq.TakeAIQuestionDraftParams{ID: did, CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	var b built
	if in != nil {
		if in.Kind != "" && in.Kind != d.Kind {
			return httpx.BadRequest("invalid_kind", "a draft keeps its kind")
		}
		in.Tags = append([]string{AITag}, in.Tags...)
		// The draft's choices keep their ids (an id it does not hold is refused).
		var prev questions.Data
		if err := json.Unmarshal(d.Data, &prev); err != nil {
			return err
		}
		if b, err = in.build(d.Kind, &prev); err != nil {
			return err
		}
	} else {
		b = built{prompt: d.PromptMd, data: d.Data, key: d.AnswerKey, points: hundredths(d.DefaultPoints), tags: append([]string{AITag}, d.Tags...)}
	}
	n, err := q.CountQuestions(ctx, dbq.CountQuestionsParams{CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return err
	}
	if int(n.Active) >= MaxQuestions || int(n.Total) >= MaxAllQuestions {
		return httpx.Conflict("too_many", "this course has too many questions")
	}
	x, err := q.CreateQuestion(ctx, dbq.CreateQuestionParams{ID: db.NewID(), CourseID: c.ID, OwnerID: ca.Owner, Kind: d.Kind,
		PromptMd: b.prompt, Data: b.data, AnswerKey: b.key, DefaultPoints: numeric(b.points), Tags: b.tags})
	if err != nil {
		return err
	}
	if err := audit.Platform(ctx, q, a, "course.question_created", "course", c.ID, map[string]any{"question": x.ID, "kind": x.Kind, "ai": true}); err != nil {
		return err
	}
	v, err := questionView(x)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Question{"question": v})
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
