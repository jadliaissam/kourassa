package roster

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
)

// Roster matching (M1-T09): a class member whose Apogee/CNE ID or verified
// institutional email (M1-T07a) equals an unclaimed roster entry's is a
// suggested match; the professor confirms it, which claims the entry, gives
// the member the entry's groups and confirms the student's ID. The class's
// professor also reviews its students' requests to change a confirmed ID.
// Spec: docs/specs/roster.md.

func (s *Service) matchRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/matches", authz.Professor, s.run(authz.Read, s.matches))
	reg.Handle("POST /app/classes/{id}/matches/confirm", authz.Professor, s.run(authz.Update, s.confirm))
	reg.Handle("GET /app/classes/{id}/identity-reviews", authz.Professor, s.run(authz.Read, s.reviews))
	reg.Handle("POST /app/classes/{id}/identity-reviews/{reviewId}/approve", authz.Professor, s.run(authz.Update, s.decideReview("approved")))
	reg.Handle("POST /app/classes/{id}/identity-reviews/{reviewId}/reject", authz.Professor, s.run(authz.Update, s.decideReview("rejected")))
}

// maxMatchRows bounds a matches read (members and their suggestions).
const maxMatchRows = 1000

// MatchMember is a class member as matching sees it.
type MatchMember struct {
	ID                 uuid.UUID `json:"id"`
	AccountID          uuid.UUID `json:"account_id"`
	DisplayName        string    `json:"display_name"`
	AltName            *string   `json:"alt_name"`
	Email              string    `json:"email"`
	InstitutionalID    *string   `json:"institutional_id"`
	InstitutionalEmail *string   `json:"institutional_email"`
}

// MatchEntry is the roster entry of a suggestion.
type MatchEntry struct {
	ID              uuid.UUID             `json:"id"`
	Name            string                `json:"name"`     // the version shown in the request's language
	AltName         *string               `json:"alt_name"` // the other one, or null (N-T05s)
	InstitutionalID *string               `json:"institutional_id"`
	Email           *string               `json:"email"`
	Groups          []classes.MemberGroup `json:"groups"`
}

// Match is one suggestion: By is "id" or "email".
type Match struct {
	Member MatchMember `json:"member"`
	Entry  MatchEntry  `json:"entry"`
	By     string      `json:"by"`
}

// normID is a roster or profile ID reduced to letters and digits, upper case.
func normID(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '0' && r <= '9', r >= 'A' && r <= 'Z':
			return r
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		}
		return -1
	}, s)
}

// matches answers GET /app/classes/{id}/matches: {matches, unmatched}; the
// active members without a claimed entry, with their suggestions (a member
// may have two: one by ID, one by email) or listed as unmatched.
func (s *Service) matches(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	c, err := classes.Owned(ctx, q, a, id)
	if err != nil {
		return err
	}
	rows, err := q.RosterMatches(ctx, dbq.RosterMatchesParams{OrgID: c.OrgID, ClassID: c.ID, Lim: maxMatchRows + 1})
	if err != nil {
		return err
	}
	out := struct {
		Matches   []Match       `json:"matches"`
		Unmatched []MatchMember `json:"unmatched"`
		// Truncated: more rows than maxMatchRows; the rest come once these
		// are confirmed.
		Truncated bool `json:"truncated"`
		// UnclaimedEntries: the list's active entries no member claims (a
		// prepared account can be made for each); Prepared: the members whose
		// account is a prepared one nobody claimed yet (PA-T01s).
		UnclaimedEntries []UnclaimedEntry `json:"unclaimed_entries"`
		Prepared         []PreparedMember `json:"prepared"`
	}{Matches: []Match{}, Unmatched: []MatchMember{}}
	if out.UnclaimedEntries, out.Prepared, err = unclaimed(ctx, q, c); err != nil {
		return err
	}
	if len(rows) > maxMatchRows {
		out.Truncated = true
		// Never cut a member in half: drop the last member's rows entirely.
		last := rows[maxMatchRows-1].MemberID
		rows = rows[:maxMatchRows]
		for len(rows) > 0 && rows[len(rows)-1].MemberID == last && len(rows) > 1 {
			rows = rows[:len(rows)-1]
		}
	}
	for _, x := range rows {
		m := MatchMember{ID: x.MemberID, AccountID: x.AccountID, DisplayName: x.DisplayName, AltName: names.Alt(x.AltName), Email: x.Email, InstitutionalID: x.ProfileID}
		if x.ProfileEmail != "" {
			m.InstitutionalEmail = &x.ProfileEmail
		}
		if x.EntryID == nil {
			out.Unmatched = append(out.Unmatched, m)
			continue
		}
		groups := []classes.MemberGroup{}
		if err := json.Unmarshal(x.EntryGroups, &groups); err != nil {
			return err
		}
		by := "email"
		if x.ByID {
			by = "id"
		}
		out.Matches = append(out.Matches, Match{Member: m, By: by,
			Entry: MatchEntry{ID: *x.EntryID, Name: x.EntryName, AltName: names.Alt(x.EntryAltName), InstitutionalID: x.EntryInstitutionalID, Email: x.EntryEmail, Groups: groups}})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// confirm answers POST /app/classes/{id}/matches/confirm {member_id,
// entry_id}: under the class lock, the match must still hold (409 no_match),
// the entry be unclaimed (409 entry_claimed) and the member claim no other
// (409 member_claimed). The entry is claimed, its groups become the member's
// (one per kind) and, when it has an ID, that ID becomes the student's
// confirmed one. 200 {matched: {member_id, entry_id}}.
func (s *Service) confirm(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		MemberID uuid.UUID `json:"member_id"`
		EntryID  uuid.UUID `json:"entry_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	m, err := q.GetMatchMember(ctx, dbq.GetMatchMemberParams{ID: in.MemberID, OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return notFound(err)
	}
	// The profile locked: the student cannot change what is compared meanwhile.
	if err := q.EnsureStudentProfile(ctx, dbq.EnsureStudentProfileParams{AccountID: m.AccountID, OrgID: c.OrgID}); err != nil {
		return err
	}
	p, err := q.LockStudentProfile(ctx, dbq.LockStudentProfileParams{AccountID: m.AccountID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	profileEmail := ""
	if p.InstitutionalEmail != nil && p.InstitutionalEmailVerifiedAt != nil {
		profileEmail = *p.InstitutionalEmail
	}
	e, err := q.GetRosterEntryForUpdate(ctx, dbq.GetRosterEntryForUpdateParams{ID: in.EntryID, OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return notFound(err)
	}
	switch {
	case e.ClaimedBy != nil:
		return httpx.Conflict("entry_claimed", "another student already claimed this roster entry")
	case m.Claimed:
		return httpx.Conflict("member_claimed", "this student already matches another roster entry")
	}
	byID := p.InstitutionalID != nil && e.InstitutionalID != nil && normID(*e.InstitutionalID) == *p.InstitutionalID
	byEmail := profileEmail != "" && e.Email != nil && strings.EqualFold(*e.Email, profileEmail)
	if !byID && !byEmail {
		return httpx.Conflict("no_match", "the student's ID or institutional email no longer matches this entry")
	}
	if err := q.ClaimRosterEntry(ctx, dbq.ClaimRosterEntryParams{MemberID: &m.ID, ID: e.ID, OrgID: c.OrgID, ClassID: c.ID}); err != nil {
		return err
	}
	if len(e.GroupIds) > 0 {
		if err := q.ApplyEntryGroups(ctx, dbq.ApplyEntryGroupsParams{MemberID: m.ID, OrgID: c.OrgID, ClassID: c.ID, GroupIds: e.GroupIds}); err != nil {
			return err
		}
	}
	// The roster's ID becomes the student's confirmed one, unless another
	// roster already confirmed a different ID: that one stays (a change of a
	// confirmed ID goes through a review).
	idKept := false
	if e.InstitutionalID != nil {
		if rid := normID(*e.InstitutionalID); rid != "" {
			if p.InstitutionalIDConfirmedAt != nil && p.InstitutionalID != nil && *p.InstitutionalID != rid {
				idKept = true
			} else if err := q.ConfirmInstitutionalID(ctx, dbq.ConfirmInstitutionalIDParams{InstitutionalID: &rid, AccountID: m.AccountID, OrgID: c.OrgID}); err != nil {
				return err
			}
		}
	}
	by := "email"
	if byID {
		by = "id"
	}
	loginEmail, err := attachEntryEmail(ctx, tx, q, a, c, m.AccountID, e.Email)
	if err != nil {
		return err
	}
	meta := map[string]any{"member": m.ID, "entry": e.ID, "account": m.AccountID, "by": by, "groups": len(e.GroupIds), "confirmed_id_kept": idKept}
	if loginEmail != nil {
		meta["login_email"] = *loginEmail
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "class.roster_matched", "class", c.ID, meta); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"matched": map[string]any{"member_id": m.ID, "entry_id": e.ID, "confirmed_id_kept": idKept, "login_email": loginEmail}})
}

// attachEntryEmail makes the confirmed entry's email a login email of the
// student's account (auth.AttachLoginEmail): the official list is the
// institution's, so its address lets the student sign in too, with its own
// password: no email is sent (owner, 2026-12-16), the student sets it with
// "forgot password". An address the account already
// has, or that another account or an open invitation holds, is left alone:
// the match stands either way. nil when the entry has no email; else the
// outcome (auth.LoginEmail*).
func attachEntryEmail(ctx context.Context, tx pgx.Tx, q *dbq.Queries, a auth.Actor, c dbq.Class, account uuid.UUID, email *string) (*string, error) {
	if email == nil || strings.TrimSpace(*email) == "" {
		return nil, nil
	}
	acct, err := q.GetAccount(ctx, account)
	if err != nil {
		return nil, err
	}
	outcome, added, err := auth.AttachLoginEmail(ctx, tx, acct, *email, a.AccountID, time.Now())
	if err != nil {
		return nil, err
	}
	if added != nil {
		if err := audit.Org(ctx, q, a, c.OrgID, "account.login_email_added", "account", acct.ID,
			map[string]any{"login_email": added.ID, "from": "roster", "class": c.ID}); err != nil {
			return nil, err
		}
	}
	return &outcome, nil
}

// Review is a student's pending request to change a confirmed ID.
type Review struct {
	ID                 uuid.UUID `json:"id"`
	MemberID           uuid.UUID `json:"member_id"`
	AccountID          uuid.UUID `json:"account_id"`
	DisplayName        string    `json:"display_name"`
	AltName            *string   `json:"alt_name"`
	Email              string    `json:"email"`
	OldInstitutionalID string    `json:"old_institutional_id"`
	NewInstitutionalID *string   `json:"new_institutional_id"`
	CreatedAt          time.Time `json:"created_at"`
}

// reviews answers GET /app/classes/{id}/identity-reviews: {reviews}, the
// pending requests of the class's active students, oldest first (200 at most).
func (s *Service) reviews(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	c, err := classes.Owned(ctx, q, a, id)
	if err != nil {
		return err
	}
	rows, err := q.ClassIdentityReviews(ctx, dbq.ClassIdentityReviewsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	out := make([]Review, 0, len(rows))
	for _, x := range rows {
		out = append(out, Review{ID: x.ID, MemberID: x.MemberID, AccountID: x.AccountID, DisplayName: x.DisplayName, AltName: names.Alt(x.AltName), Email: x.Email,
			OldInstitutionalID: x.OldInstitutionalID, NewInstitutionalID: x.NewInstitutionalID, CreatedAt: x.CreatedAt})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Review{"reviews": out})
}

// decideReview answers POST …/identity-reviews/{reviewId}/approve|reject
// {created_at}: a pending request of an active student of the class whose
// roster entry the student claimed (404 otherwise; a decided one is gone),
// as the professor saw it (its created_at; 409 review_changed when the
// student asked again since). Approved, the new ID (or none) becomes the
// student's confirmed ID. 204.
func (s *Service) decideReview(status string) handler {
	return func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
		ctx := r.Context()
		q := dbq.New(tx)
		id, err := pathID(r, "id")
		if err != nil {
			return err
		}
		reviewID, err := pathID(r, "reviewId")
		if err != nil {
			return err
		}
		// The request as the professor saw it: the student may have changed
		// its value since (409 review_changed).
		var in struct {
			CreatedAt time.Time `json:"created_at"`
		}
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			return err
		}
		c, err := classes.Locked(ctx, q, a, id)
		if err != nil {
			return err
		}
		rv, err := q.GetClassIdentityReviewForUpdate(ctx, dbq.GetClassIdentityReviewForUpdateParams{ID: reviewID, OrgID: c.OrgID, ClassID: c.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		if !rv.CreatedAt.Equal(in.CreatedAt) {
			return httpx.Conflict("review_changed", "the student changed this request: reload it")
		}
		if status == "approved" {
			if err := q.EnsureStudentProfile(ctx, dbq.EnsureStudentProfileParams{AccountID: rv.AccountID, OrgID: c.OrgID}); err != nil {
				return err
			}
			if err := q.ConfirmInstitutionalID(ctx, dbq.ConfirmInstitutionalIDParams{InstitutionalID: rv.NewInstitutionalID, AccountID: rv.AccountID, OrgID: c.OrgID}); err != nil {
				return err
			}
		}
		if err := q.DecideIdentityReview(ctx, dbq.DecideIdentityReviewParams{Status: status, DecidedBy: &a.AccountID, ID: rv.ID, OrgID: c.OrgID}); err != nil {
			return err
		}
		action := "class.identity_review_approved"
		if status == "rejected" {
			action = "class.identity_review_rejected"
		}
		if err := audit.Org(ctx, q, a, c.OrgID, action, "class", c.ID, map[string]any{"review": rv.ID, "account": rv.AccountID}); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}
