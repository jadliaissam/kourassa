package labs

// Quick feedback (M4-T05): the class's owner marks a student's answer "ok"
// or "redo" ("à refaire") with an optional short comment. A mark is given on
// one revision of the answer: a newer revision clears it (cleared: true),
// both marks alike (an "ok" says nothing of a version the professor has not
// read). The student is told by one stored event on their user: topic
// (lab.feedback, ids and the status only; the comment is read over REST),
// the owner's grid by an ephemeral lab.feedback_set on lab:{id}. The same
// mark again writes, audits and sends nothing. Spec: docs/specs/labs.md
// (Quick feedback).

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// The marks, and the status of a removed mark in the events.
const (
	FeedbackOK   = "ok"
	FeedbackRedo = "redo"
	FeedbackNone = "none"
	// MaxFeedbackComment is a comment's length in characters.
	MaxFeedbackComment = 500
)

// The feedback's events: to the student (stored, user:{id}) and to the
// owner's grid (ephemeral, lab:{id}).
const (
	FeedbackEvent = "lab.feedback"
	FeedbackSet   = "lab.feedback_set"
)

// Feedback is the mark on an answer, as the student and the professor read
// it. Cleared: the answer has a newer revision than the one marked.
type Feedback struct {
	Status    string    `json:"status"`
	Comment   string    `json:"comment"`
	Rev       int32     `json:"rev"`
	Cleared   bool      `json:"cleared"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Mark is the feedback in a grid cell: its status and the revision it was
// given on (the client compares it with the cell's revision).
type Mark struct {
	Status string `json:"status"`
	Rev    int32  `json:"rev"`
}

// FeedbackNotice is the payload of lab.feedback (to the student).
type FeedbackNotice struct {
	ClassID      uuid.UUID `json:"class_id"`
	LabID        uuid.UUID `json:"lab_id"`
	ExerciseID   uuid.UUID `json:"exercise_id"`
	SubmissionID uuid.UUID `json:"submission_id"`
	Status       string    `json:"status"`
}

// FeedbackPush is the payload of lab.feedback_set (to the owner's grid).
type FeedbackPush struct {
	LabID        uuid.UUID `json:"lab_id"`
	ExerciseID   uuid.UUID `json:"exercise_id"`
	MemberID     uuid.UUID `json:"member_id"`
	SubmissionID uuid.UUID `json:"submission_id"`
	Status       string    `json:"status"`
	Rev          int32     `json:"rev"`
}

// feedbackView builds the feedback from a row's nullable columns (nil: none).
func feedbackView(status, comment *string, rev *int32, at *time.Time, current int32) *Feedback {
	if status == nil || rev == nil {
		return nil
	}
	f := &Feedback{Status: *status, Rev: *rev, Cleared: current > *rev}
	if comment != nil {
		f.Comment = *comment
	}
	if at != nil {
		f.UpdatedAt = *at
	}
	return f
}

func markView(status *string, rev *int32) *Mark {
	if status == nil || rev == nil {
		return nil
	}
	return &Mark{Status: *status, Rev: *rev}
}

// FeedbackRoutes registers the feedback routes (the class's owner).
func (s *Service) FeedbackRoutes(reg *authz.Registry) {
	path := "/app/classes/{id}/labs/{lid}/submissions/{sid}/feedback"
	reg.Handle("PUT "+path, authz.Professor, s.run(authz.Update, s.setFeedback))
	reg.Handle("DELETE "+path, authz.Professor, s.run(authz.Update, s.setFeedback))
}

// feedbackComment trims a comment and makes its line ends \n; tabs and
// line ends are kept, any other control character is refused
// (invalid_comment_chars), as is a comment over MaxFeedbackComment
// characters (invalid_comment).
func feedbackComment(c string) (string, error) {
	if !utf8.ValidString(c) {
		return "", httpx.BadRequest("invalid_comment_chars", "the comment holds invalid characters")
	}
	c = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(c, "\r\n", "\n"), "\r", "\n"))
	if strings.ContainsFunc(c, func(r rune) bool { return r != '\n' && r != '\t' && unicode.IsControl(r) }) {
		return "", httpx.BadRequest("invalid_comment_chars", "the comment holds control characters")
	}
	if utf8.RuneCountInString(c) > MaxFeedbackComment {
		return "", httpx.BadRequest("invalid_comment", "a comment is at most 500 characters")
	}
	return c, nil
}

// setFeedback answers PUT …/labs/{lid}/submissions/{sid}/feedback {status,
// comment, rev} ({feedback}) and DELETE … ({feedback: null}). rev is the
// revision the professor read: another one is 409 submission_changed (the
// student saved meanwhile). Any lab state (feedback after the close is
// normal); an archived class 409 class_read_only. The same mark again, or
// removing none, changes nothing.
func (s *Service) setFeedback(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	remove := r.Method == http.MethodDelete
	var in struct {
		Status  string `json:"status"`
		Comment string `json:"comment"`
		Rev     int32  `json:"rev"`
	}
	if !remove {
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			return err
		}
		if in.Status != FeedbackOK && in.Status != FeedbackRedo {
			return httpx.BadRequest("invalid_status", "status is ok or redo")
		}
		c, err := feedbackComment(in.Comment)
		if err != nil {
			return err
		}
		in.Comment = c
	}
	c, err := class(r, a, q, true)
	if err != nil {
		return err
	}
	lid, err := pathID(r, "lid")
	if err != nil {
		return err
	}
	sid, err := pathID(r, "sid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	lab, err := q.GetLab(ctx, dbq.GetLabParams{ID: lid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	sub, err := q.LockLabSubmission(ctx, dbq.LockLabSubmissionParams{ID: sid, LabID: lid, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	cur, err := q.GetLabFeedback(ctx, dbq.GetLabFeedbackParams{SubmissionID: sid, OrgID: c.OrgID})
	exists := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	status, rev := FeedbackNone, sub.Rev
	if remove {
		if !exists {
			return httpx.JSON(w, http.StatusOK, map[string]any{"feedback": nil})
		}
		if _, err := q.DeleteLabFeedback(ctx, dbq.DeleteLabFeedbackParams{SubmissionID: sid, OrgID: c.OrgID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "lab.feedback_removed", "lab", lid, map[string]any{"submission": sid}); err != nil {
			return err
		}
	} else {
		if in.Rev != sub.Rev {
			return httpx.Conflict("submission_changed", "the answer has a newer version: read it first")
		}
		if exists && cur.Status == in.Status && cur.Comment == in.Comment && cur.Rev == in.Rev {
			return s.feedbackAnswer(w, r, q, c.OrgID, lid, sid)
		}
		if err := q.SetLabFeedback(ctx, dbq.SetLabFeedbackParams{SubmissionID: sid, OrgID: c.OrgID, ClassID: c.ID, Status: in.Status, Comment: in.Comment, Rev: in.Rev, GivenBy: a.AccountID}); err != nil {
			return err
		}
		// Ids and the status only: never the comment.
		if err := audit.Org(ctx, q, a, c.OrgID, "lab.feedback", "lab", lid, map[string]any{"submission": sid, "status": in.Status, "rev": in.Rev}); err != nil {
			return err
		}
		status = in.Status
	}
	// The student's bell (M7-T01c): a mark given or changed (a new status, or
	// a mark on a newer answer; a comment-only edit tells nothing), for an
	// active member of an active account who still sees the lab. The lab and
	// the exercise only: never the comment (free text) nor the mark itself
	// (an evaluation, like a grade). A removal notifies nothing.
	var told []uuid.UUID
	if !remove && sub.Bell && (!exists || cur.Status != in.Status || cur.Rev != in.Rev) {
		if told, err = notify.Account(ctx, q, c.OrgID, &c.ID, sub.AccountID, notify.LabFeedback, map[string]any{"class": c.ID, "class_title": c.Title,
			"lab": lid, "lab_title": lab.Title, "exercise": sub.ExerciseID, "exercise_title": sub.ExerciseTitle}, a.AccountID); err != nil {
			return err
		}
	}
	// The student is told once, by a stored event (last: the topic stays
	// locked until the commit); only an active member (a removed or pending
	// one, or a deleted student's "former" member, is not told: the mark is
	// still set).
	if sub.Notify {
		notice := FeedbackNotice{ClassID: c.ID, LabID: lid, ExerciseID: sub.ExerciseID, SubmissionID: sid, Status: status}
		if err := realtime.EmitEach(ctx, q, []string{realtime.UserTopic(sub.AccountID)}, FeedbackEvent, notice); err != nil {
			return err
		}
	}
	// The bell's event after it, on the same one topic.
	if err := notify.Tell(ctx, q, told, notify.LabFeedback); err != nil {
		return err
	}
	push := FeedbackPush{LabID: lid, ExerciseID: sub.ExerciseID, MemberID: sub.MemberID, SubmissionID: sid, Status: status, Rev: rev}
	afterCommit(ctx, func() { s.publish(lid, FeedbackSet, push) })
	if remove {
		return httpx.JSON(w, http.StatusOK, map[string]any{"feedback": nil})
	}
	return s.feedbackAnswer(w, r, q, c.OrgID, lid, sid)
}

// feedbackAnswer answers {feedback} as stored.
func (s *Service) feedbackAnswer(w http.ResponseWriter, r *http.Request, q *dbq.Queries, org, lid, sid uuid.UUID) error {
	x, err := q.GetLabSubmission(r.Context(), dbq.GetLabSubmissionParams{ID: sid, LabID: lid, OrgID: org})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]*Feedback{"feedback": feedbackView(x.FeedbackStatus, x.FeedbackComment, x.FeedbackRev, x.FeedbackAt, x.Rev)})
}
