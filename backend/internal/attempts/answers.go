package attempts

// Saving answers and submitting (M3-T08). A student's answers are saved
// one question at a time over the socket (AnswerSaveMessage), each with the
// client's revision of it: a save applies only when its rev is above the
// stored one, so a stale, duplicate or out-of-order save changes nothing
// and is acked with the stored rev. No save is taken once the attempt is
// submitted or past its deadline. The submit is REST, with the client's
// rev map: a rev above the stored one means an answer not saved yet, and
// the submit waits for it (409 unsaved_answers). Spec: docs/specs/attempts.md.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/questions"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// AnswerSaveMessage is the client message that saves one answer.
const AnswerSaveMessage = "attempt.answer_save"

// maxAnswerText is the longest numeric or short-text answer kept.
const maxAnswerText = 200

// MaxLongAnswer is the longest essay or code answer kept (M5-T01b), in
// characters: room for 1,500 words (questions.MaxWords), and at 6 bytes each
// (a control character escaped by JSON) under the socket's 128 KiB message,
// so a save never closes the connection.
const MaxLongAnswer = 15000

// Socket registers the answer save on the hub. The save is idempotent on
// (attempt, question, rev), so it needs no dedupe: a resend after a
// reconnect is acked with the stored rev.
func (s *Service) Socket(h *realtime.Hub) {
	s.pub = h
	h.Register(AnswerSaveMessage, realtime.Handler{Access: authz.Student, Write: true, Run: s.socketSave})
	// The professor's live progress (M3-T11).
	h.Register(ProgressWatch, realtime.Handler{Access: authz.Professor, Run: s.watch})
	h.Register(ProgressLeave, realtime.Handler{Access: authz.Professor, Run: func(ctx context.Context, _ auth.Actor, _ json.RawMessage) (any, error) {
		return nil, realtime.Detach(ctx, progressSlot)
	}})
}

type saveBody struct {
	AttemptID  uuid.UUID       `json:"attempt_id"`
	QuestionID uuid.UUID       `json:"question_id"`
	Rev        int64           `json:"rev"`
	Answer     json.RawMessage `json:"answer"`
}

// Saved is a save's ack: the stored rev of the answer (the one sent, or a
// later one when the save was stale).
type Saved struct {
	QuestionID uuid.UUID `json:"question_id"`
	Rev        int64     `json:"rev"`
}

func (s *Service) socketSave(ctx context.Context, a auth.Actor, data json.RawMessage) (any, error) {
	var in saveBody
	if err := json.Unmarshal(data, &in); err != nil || in.AttemptID == uuid.Nil || in.QuestionID == uuid.Nil || in.Rev < 1 {
		return nil, httpx.BadRequest("invalid_answer", "attempt_id, question_id, a rev of 1 or more and an answer are required")
	}
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return nil, err
	}
	var (
		out  Saved
		quiz uuid.UUID
		row  Progress
	)
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		var err error
		if out, err = s.save(ctx, q, a, in); err != nil || s.pub == nil {
			return err
		}
		quiz, row, err = rowOf(ctx, q, a.ActiveOrgID, in.AttemptID)
		return err
	})
	if err == nil && s.pub != nil {
		s.push(quiz, row)
	}
	return out, err
}

func (s *Service) save(ctx context.Context, q *dbq.Queries, a auth.Actor, in saveBody) (Saved, error) {
	org := a.ActiveOrgID
	t, err := q.LockMyAttempt(ctx, dbq.LockMyAttemptParams{ID: in.AttemptID, OrgID: org, AccountID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Saved{}, httpx.NotFound("not_found")
	} else if err != nil {
		return Saved{}, err
	}
	now := s.now()
	if t.State != InProgress || !now.Before(t.DeadlineAt) {
		return Saved{}, httpx.Conflict("attempt_closed", "the attempt is submitted or past its deadline")
	}
	row, err := q.AttemptQuestion(ctx, dbq.AttemptQuestionParams{AttemptID: t.ID, OrgID: org, QuestionID: in.QuestionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Saved{}, httpx.BadRequest("invalid_answer", "the question is not in this attempt")
	} else if err != nil {
		return Saved{}, err
	}
	var sn snapshot
	if err := json.Unmarshal(row.Snapshot, &sn); err != nil {
		return Saved{}, err
	}
	answer, err := checkAnswer(sn, in.Answer)
	if err != nil {
		return Saved{}, err
	}
	// Sequential: once a later question has an answer, an earlier one is behind the student.
	if t.Navigation == "sequential" {
		last, err := q.LastAnsweredPosition(ctx, dbq.LastAnsweredPositionParams{AttemptID: t.ID, OrgID: org})
		if err != nil {
			return Saved{}, err
		}
		if last > row.Position {
			return Saved{}, httpx.Conflict("sequential_locked", "a later question is answered: this one can no longer change")
		}
	}
	rev, err := q.SaveAnswer(ctx, dbq.SaveAnswerParams{AttemptID: t.ID, OrgID: org, QuestionID: in.QuestionID, Rev: in.Rev, Answer: answer, Now: now})
	if err != nil {
		return Saved{}, err
	}
	return Saved{QuestionID: in.QuestionID, Rev: rev}, nil
}

// checkAnswer reads an answer for the question's kind and returns it as
// stored; null (or nothing) clears it.
func checkAnswer(sn snapshot, raw json.RawMessage) ([]byte, error) {
	bad := httpx.BadRequest("invalid_answer", "the answer does not fit the question")
	if len(raw) == 0 || string(raw) == "null" {
		return []byte("null"), nil
	}
	ids := func(list []questions.Choice) []string {
		out := make([]string, 0, len(list))
		for _, c := range list {
			out = append(out, c.ID)
		}
		return out
	}
	switch sn.Kind {
	case questions.Single, questions.TrueFalse:
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, bad
		}
		allowed := []string{"true", "false"}
		if sn.Kind == questions.Single {
			allowed = ids(sn.Data.Choices)
		}
		if !slices.Contains(allowed, v) {
			return nil, bad
		}
		return json.Marshal(v)
	case questions.Multiple:
		var v []string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, bad
		}
		allowed := ids(sn.Data.Choices)
		seen := map[string]bool{}
		for _, id := range v {
			if !slices.Contains(allowed, id) || seen[id] {
				return nil, bad
			}
			seen[id] = true
		}
		if v == nil {
			v = []string{}
		}
		return json.Marshal(v)
	case questions.Numeric, questions.ShortText:
		var v string
		if err := json.Unmarshal(raw, &v); err != nil || utf8.RuneCountInString(v) > maxAnswerText {
			return nil, bad
		}
		return json.Marshal(v)
	case questions.Essay, questions.Code:
		var v string
		if err := json.Unmarshal(raw, &v); err != nil || utf8.RuneCountInString(v) > MaxLongAnswer || strings.ContainsRune(v, 0) {
			return nil, bad
		}
		// An essay's word limit (1,500 when the question sets none), counted
		// as the screen counts it (runs of non-space characters).
		limit := sn.Data.MaxWords
		if limit == 0 {
			limit = questions.MaxWords
		}
		if sn.Kind == questions.Essay && len(strings.Fields(v)) > limit {
			return nil, httpx.BadRequest("too_many_words", "the answer is over the question's word limit")
		}
		return json.Marshal(v)
	case questions.WordBag:
		var v []string
		if err := json.Unmarshal(raw, &v); err != nil || len(v) != sn.Data.Blanks {
			return nil, bad
		}
		allowed := ids(sn.Data.Words)
		seen := map[string]bool{}
		for _, id := range v {
			if id == "" {
				continue
			}
			if !slices.Contains(allowed, id) || seen[id] {
				return nil, bad
			}
			seen[id] = true
		}
		return json.Marshal(v)
	case questions.Matching:
		// {premise id: response id}: known ids only; a premise left out is
		// unanswered; a response may be given to two premises.
		var v map[string]string
		if err := json.Unmarshal(raw, &v); err != nil || v == nil {
			return nil, bad
		}
		premises, responses := ids(sn.Data.Premises), ids(sn.Data.Responses)
		for p, r := range v {
			if !slices.Contains(premises, p) || !slices.Contains(responses, r) {
				return nil, bad
			}
		}
		if len(v) == 0 {
			// Nothing matched: unanswered, as a cleared answer (not counted
			// by the live progress nor the sequential lock).
			return []byte("null"), nil
		}
		return json.Marshal(v)
	case questions.Cloze:
		// One string per blank: a typed blank's text (at most 200 characters),
		// a list blank's "" or one of its own option ids.
		var v []string
		if err := json.Unmarshal(raw, &v); err != nil || len(v) != len(sn.Data.Cloze) {
			return nil, bad
		}
		for i, s := range v {
			if utf8.RuneCountInString(s) > maxAnswerText || strings.ContainsRune(s, 0) {
				return nil, bad
			}
			if sn.Data.Cloze[i].Kind == questions.ClozeList && s != "" && !slices.Contains(ids(sn.Data.Cloze[i].Options), s) {
				return nil, bad
			}
		}
		// Every blank empty (or only spaces) is unanswered, like a clear.
		if !slices.ContainsFunc(v, func(s string) bool { return strings.TrimSpace(s) != "" }) {
			return []byte("null"), nil
		}
		return json.Marshal(v)
	case questions.Ordering:
		// A permutation: every item once.
		var v []string
		if err := json.Unmarshal(raw, &v); err != nil || len(v) != len(sn.Data.Items) {
			return nil, bad
		}
		allowed := ids(sn.Data.Items)
		seen := map[string]bool{}
		for _, id := range v {
			if !slices.Contains(allowed, id) || seen[id] {
				return nil, bad
			}
			seen[id] = true
		}
		return json.Marshal(v)
	}
	return nil, bad
}

// SavedAnswer is an answer as stored, for a resume on any device.
type SavedAnswer struct {
	QuestionID uuid.UUID       `json:"question_id"`
	Rev        int64           `json:"rev"`
	Answer     json.RawMessage `json:"answer"`
}

type submitBody struct {
	// Revs is the client's last rev of each answer it changed.
	Revs map[uuid.UUID]int64 `json:"revs"`
}

// submit answers POST /app/attempts/{id}/submit {revs}: 200 {attempt}. The
// student's own attempt only (404). A rev above the stored one is an answer
// not saved yet: 409 unsaved_answers (the client saves it, then submits
// again). Past the deadline it is submitted as at the deadline; a submitted
// attempt answers as it is.
func (s *Service) submit(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in submitBody
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	org := a.ActiveOrgID
	t, err := q.LockMyAttempt(ctx, dbq.LockMyAttemptParams{ID: id, OrgID: org, AccountID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	now := s.now()
	if t.State == InProgress {
		// Past the deadline no save is taken: what is stored is what counts.
		if now.Before(t.DeadlineAt) {
			if err := allSaved(ctx, q, t.ID, org, in.Revs); err != nil {
				return err
			}
		}
		if err := q.SubmitAttempt(ctx, dbq.SubmitAttemptParams{ID: t.ID, OrgID: org, Now: now}); err != nil {
			return err
		}
		// Scored at once (M3-T09); the row is this transaction's already.
		if _, err := scoreAttempts(ctx, q, org, []uuid.UUID{t.ID}, now); err != nil {
			return err
		}
		if err := s.pushAfter(ctx, q, org, t.ID); err != nil {
			return err
		}
	}
	return s.answer(w, r, a, q, t.ID, http.StatusOK)
}

// allSaved checks the client's revs against the stored ones.
func allSaved(ctx context.Context, q *dbq.Queries, attempt, org uuid.UUID, revs map[uuid.UUID]int64) error {
	stored, err := q.AttemptAnswers(ctx, dbq.AttemptAnswersParams{AttemptID: attempt, OrgID: org})
	if err != nil {
		return err
	}
	have := make(map[uuid.UUID]int64, len(stored))
	for _, x := range stored {
		have[x.QuestionID] = x.Rev
	}
	for qid, rev := range revs {
		if rev > have[qid] {
			return httpx.Conflict("unsaved_answers", "an answer is not saved yet")
		}
	}
	return nil
}
