package studentmerge

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The professor's merge of a prepared account (PA-T01s,
// docs/specs/student-merge.md "Prepared accounts"): a student account the
// professor made from the official list, that nobody has claimed (no
// password, no Google identity, an unproven address), is merged into the
// student's own account, a member of the same class: the student signed
// up later with another address, or the list's row was matched to the
// wrong account. The same definer as the admin's merge moves the records;
// the professor needs no re-authentication, since nobody ever used the
// absorbed account and every record in it is the professor's.

// PreparedRoutes registers the professor's route.
func (s *Service) PreparedRoutes(reg *authz.Registry) {
	reg.Handle("POST /app/classes/{id}/prepared-merges", authz.Professor, s.handlePreparedMerge)
}

// handlePreparedMerge answers POST /app/classes/{id}/prepared-merges
// {prepared_member_id, member_id}: both members of the class (404
// otherwise); the first one's account an unclaimed prepared account (409
// not_prepared), the second one's a student's own active account (409
// account_not_active, 400 keep_prepared, 400 same_account). The student's
// membership in this class, active, is made a request first, so the merge
// drops it when it holds no record (the prepared account's membership,
// with the marks, takes its place); one that holds records is a 409
// merge_conflict, as is any other class where both hold memberships.
// Then the admin merge's steps (records, the prepared account deleted, its
// address a proposed login email of the student's account, events). Audit
// student.merged and class.prepared_account_merged. 200 {kept_id, counts,
// login_emails}.
func (s *Service) handlePreparedMerge(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	var in struct {
		PreparedMemberID uuid.UUID `json:"prepared_member_id"`
		MemberID         uuid.UUID `json:"member_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.PreparedMemberID == uuid.Nil || in.MemberID == uuid.Nil {
		return httpx.BadRequest("invalid_ids", "prepared_member_id and member_id must be member ids")
	}
	if in.PreparedMemberID == in.MemberID {
		return refusal("same_account")
	}
	cid, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	var out Result
	err = retryDeadlock(r.Context(), s.backoff, func() error {
		return db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
			ctx := r.Context()
			q := dbq.New(tx)
			c, err := classes.Locked(ctx, q, a, cid)
			if err != nil {
				return err
			}
			pm, err := q.GetMergeMember(ctx, dbq.GetMergeMemberParams{ID: in.PreparedMemberID, OrgID: c.OrgID, ClassID: c.ID})
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("not_found")
			} else if err != nil {
				return err
			}
			km, err := q.GetMergeMember(ctx, dbq.GetMergeMemberParams{ID: in.MemberID, OrgID: c.OrgID, ClassID: c.ID})
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("not_found")
			} else if err != nil {
				return err
			}
			switch {
			case pm.Kind != "student" || km.Kind != "student":
				return httpx.NotFound("not_found")
			case !pm.Prepared || pm.Status != "active" || pm.MemberStatus == "removed":
				return httpx.Conflict("not_prepared", "this account is not a prepared account nobody has claimed")
			case km.Prepared:
				return httpx.BadRequest("keep_prepared", "the student's own account is a prepared account too")
			case km.Status != "active":
				return refusal("account_not_active")
			}
			if _, err := q.SetMemberRejectedForMerge(ctx, dbq.SetMemberRejectedForMergeParams{ID: km.MemberID, OrgID: c.OrgID, ClassID: c.ID}); err != nil {
				return err
			}
			p, carried, err := merge(ctx, tx, q, a, c.OrgID, km.AccountID, pm.AccountID)
			if err != nil {
				return err
			}
			if err := audit.Org(ctx, q, a, c.OrgID, "class.prepared_account_merged", "class", c.ID, map[string]any{
				"kept": km.AccountID, "absorbed": pm.AccountID, "member": pm.MemberID, "dropped_member": km.MemberID,
				"login_emails": len(carried),
			}); err != nil {
				return err
			}
			out = Result{KeptID: km.AccountID, Counts: p.Counts, LoginEmails: carried}
			return nil
		})
	})
	var ce *conflictError
	if errors.As(err, &ce) {
		return httpx.JSON(w, http.StatusConflict, map[string]any{
			"error":     map[string]string{"code": "merge_conflict", "message": "both accounts hold records in the same class"},
			"conflicts": ce.conflicts,
		})
	}
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, out)
}
