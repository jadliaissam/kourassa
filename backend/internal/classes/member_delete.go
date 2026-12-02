package classes

// Deleting a student from a class permanently (M10-T07c1). Spec:
// docs/specs/class-members.md, "Deleting a student from a class
// permanently (M10-T07c)". "Retirer" (a status, records kept) stays the
// normal action; this one deletes the membership and every record of it,
// so the admin's merge can run on a duplicate account (student-merge.md
// decision 2) and a mistaken enrolment leaves no trace.
//
// The work is in two SECURITY DEFINER functions (migration 00114):
// app_member_deletion_preview reads, app_delete_class_member deletes under
// the membership's lock and writes the audit row. This file checks the
// class, the confirmation and the re-authentication, then queues the file
// objects' removal and emits membership.changed in the same transaction.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/text/unicode/norm"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	personnames "github.com/jadliaissam/kourassa/backend/internal/names"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// DeletionCounts is what goes with a membership, per kind, with the merge
// preview's names (studentmerge.Counts).
type DeletionCounts struct {
	Attendance     int64 `json:"attendance"`
	Participation  int64 `json:"participation"`
	Justifications int64 `json:"justifications"`
	Attempts       int64 `json:"attempts"`
	// Grades counts the grades and the overrides.
	Grades int64 `json:"grades"`
	// Submissions are assignment submissions.
	Submissions int64 `json:"submissions"`
	// LabAnswers are lab submissions.
	LabAnswers int64 `json:"lab_answers"`
	// ChatMessages: the DM channel's messages plus the student's live
	// messages in the class channel, which become tombstones.
	ChatMessages int64 `json:"chat_messages"`
	// Files are the file rows that go.
	Files int64 `json:"files"`
}

// DeletionMember is the member the preview names (for the confirmation).
type DeletionMember struct {
	ID          uuid.UUID `json:"id"`
	AccountID   uuid.UUID `json:"account_id"`
	DisplayName string    `json:"display_name"`
	// AltName is the version of the name not shown, or null; the
	// confirmation accepts either (docs/plans/NAMES.md decision 9).
	AltName *string `json:"alt_name"`
	Email   string  `json:"email"`
	Status  string  `json:"status"`
}

// DeletionPreview answers GET .../members/{memberId}/deletion-preview.
type DeletionPreview struct {
	Member   DeletionMember `json:"member"`
	Counts   DeletionCounts `json:"counts"`
	ReadOnly bool           `json:"read_only"`
}

// deletion is what the definers return: an error code, or the result.
type deletion struct {
	Error      string         `json:"error"`
	Counts     DeletionCounts `json:"counts"`
	AccountID  uuid.UUID      `json:"account_id"`
	Status     string         `json:"status"`
	ObjectKeys []string       `json:"object_keys"`
}

func decodeDeletion(raw []byte) (deletion, error) {
	var d deletion
	if err := json.Unmarshal(raw, &d); err != nil {
		return d, fmt.Errorf("classes: decode member deletion: %w", err)
	}
	switch d.Error {
	case "":
		return d, nil
	case "not_found":
		return d, httpx.NotFound("not_found")
	}
	return d, fmt.Errorf("classes: unknown member deletion refusal %q", d.Error)
}

// SetClock replaces the clock the re-authentication window is read with
// (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// deletionPreview answers GET /app/classes/{id}/members/{memberId}/
// deletion-preview (a read: an impersonation reads): the member, what
// would go with them, and whether the class is read-only (the screen then
// offers no delete).
func (s *Service) deletionPreview(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	w.Header().Set("Cache-Control", "no-store")
	mid, err := pathID(r, "memberId")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := owned(ctx, q, a, r)
	if err != nil {
		return err
	}
	m, err := q.GetMemberForDeletion(ctx, dbq.GetMemberForDeletionParams{ID: mid, OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	raw, err := q.MemberDeletionPreview(ctx, dbq.MemberDeletionPreviewParams{OrgID: c.OrgID, ClassID: c.ID, MemberID: m.ID, ActorID: a.AccountID})
	if err != nil {
		return err
	}
	d, err := decodeDeletion(raw)
	if err != nil {
		return err
	}
	org, err := q.GetOrg(ctx, c.OrgID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, DeletionPreview{
		Member:   DeletionMember{ID: m.ID, AccountID: m.AccountID, DisplayName: m.DisplayName, AltName: personnames.Alt(m.AltName), Email: m.Email, Status: m.Status},
		Counts:   d.Counts,
		ReadOnly: ReadOnly(c, org, "active"),
	})
}

// confirmKey is a name as the confirmation compares it (decision 6):
// trimmed, Unicode NFC; the comparison then folds case (strings.EqualFold).
func confirmKey(s string) string { return strings.TrimSpace(norm.NFC.String(strings.TrimSpace(s))) }

// confirmMatches reports whether typed confirms the name: the shown version
// or the other one (alt, empty when the account has no Arabic name).
func confirmMatches(typed, displayName, alt string) bool {
	k := confirmKey(typed)
	return strings.EqualFold(k, confirmKey(displayName)) || (alt != "" && strings.EqualFold(k, confirmKey(alt)))
}

// deleteAttempts is the delete's first try and its retries on a deadlock.
const deleteAttempts = 1 + 3

// retryOnDeadlock runs fn, a whole transaction, and runs it again (up to
// deleteAttempts in all, after sleep) when Postgres aborted it as a
// deadlock's victim (SQLSTATE 40P01), as the merge does. The delete locks
// the class, then the membership, then deletes the member's records; a
// student's write taking a record first and then the membership (a key
// share through its foreign key) can deadlock with it. Still deadlocked
// after the last attempt: 409 member_busy.
func retryOnDeadlock(ctx context.Context, sleep func(ctx context.Context, attempt int) error, fn func() error) error {
	for attempt := 1; ; attempt++ {
		err := fn()
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "40P01" {
			return err
		}
		if attempt == deleteAttempts {
			return httpx.Conflict("member_busy", "the student's records are busy, try again")
		}
		if err := sleep(ctx, attempt); err != nil {
			return err
		}
	}
}

// deleteBackoff waits a short, jittered time before the attempt-th retry.
func deleteBackoff(ctx context.Context, attempt int) error {
	t := time.NewTimer(time.Duration(attempt)*50*time.Millisecond + rand.N(50*time.Millisecond))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// deleteMember answers POST /app/classes/{id}/members/{memberId}/delete
// {confirm}: decisions 1-9. Checks in the spec's order: 404 (not the
// actor's class, not its member), 409 class_read_only, 400
// confirm_mismatch, 403 reauth_required. Any refusal rolls the transaction
// back, so the re-authentication is spent only by a delete that happens.
// 200 {counts}: what was actually deleted.
func (s *Service) deleteMember(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	a, _ := auth.ActorFrom(r.Context())
	// authz.Update: an impersonation is refused, as every member write.
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	var in struct {
		Confirm string `json:"confirm"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return httpx.BadRequest("invalid_body", "a JSON body {confirm} is required")
	}
	mid, err := pathID(r, "memberId")
	if err != nil {
		return err
	}
	ctx := r.Context()
	var out DeletionCounts
	err = retryOnDeadlock(ctx, deleteBackoff, func() error {
		return db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
			q := dbq.New(tx)
			// The class, locked until the commit: an archive waits (and a
			// removal or another delete of this class's members queues
			// behind it, in the same order).
			c, err := lockedFrom(ctx, q, a, r)
			if err != nil {
				return err
			}
			m, err := q.GetMemberForDeletion(ctx, dbq.GetMemberForDeletionParams{ID: mid, OrgID: c.OrgID, ClassID: c.ID})
			if err != nil {
				return notFoundIfNoRows(err)
			}
			if !confirmMatches(in.Confirm, m.DisplayName, m.AltName) {
				return httpx.BadRequest("confirm_mismatch", "type the student's name to confirm")
			}
			since := s.clock().Add(-auth.ReauthWindow)
			if _, err := q.SpendSessionReauth(ctx, dbq.SpendSessionReauthParams{ID: a.SessionID, Since: &since}); errors.Is(err, pgx.ErrNoRows) {
				return httpx.Forbidden("reauth_required")
			} else if err != nil {
				return err
			}
			raw, err := q.DeleteClassMember(ctx, dbq.DeleteClassMemberParams{OrgID: c.OrgID, ClassID: c.ID, MemberID: m.ID, ActorID: a.AccountID})
			if err != nil {
				return err
			}
			d, err := decodeDeletion(raw)
			if err != nil {
				return err
			}
			// Decision 3: the objects leave the bucket exactly when the rows
			// commit (the class purge's pattern).
			for _, k := range d.ObjectKeys {
				if _, err := jobs.Enqueue(ctx, tx, files.KindDeleteObject, files.DeleteObjectPayload{Key: k}); err != nil {
					return err
				}
			}
			// Decision 8, last: the topic stays locked until the commit
			// (realtime.Emit). A connected student's socket drops class:{id}.
			if _, err := realtime.Emit(ctx, tx, realtime.UserTopic(d.AccountID), MembershipChanged,
				map[string]any{"class": c.ID, "status": "deleted"}); err != nil {
				return err
			}
			out = d.Counts
			return nil
		})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]DeletionCounts{"counts": out})
}
