package roster

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
)

// Prepared accounts (PA-T01s, docs/specs/roster.md "Accounts for the list's
// remaining students"): for the official list's entries that no student
// claimed, the professor creates the student accounts from the list (name
// and email required, the ID when the entry has one), enrolled in the class
// with the entry claimed, so marks and attendance can be recorded. No email
// is sent and the account has no password: the student claims it with
// "forgot password" on that address (or Google), which proves the address.
// Until then a professor of the class may merge it into the student's own
// account (studentmerge's prepared merge).

const (
	// MaxPrepare caps the entries one call prepares accounts for.
	MaxPrepare = 500
	// maxUnclaimedListed caps the unclaimed entries and the prepared members
	// a matches read lists (a list holds 2 000 rows at most).
	maxUnclaimedListed = 2000
	maxEmailLen        = 254
)

// UnclaimedEntry is an active entry of the list that no member claims.
type UnclaimedEntry struct {
	ID              uuid.UUID             `json:"id"`
	Name            string                `json:"name"`
	AltName         *string               `json:"alt_name"`
	InstitutionalID *string               `json:"institutional_id"`
	Email           *string               `json:"email"`
	Groups          []classes.MemberGroup `json:"groups"`
}

// PreparedMember is a member of the class whose account is a prepared one
// nobody has claimed yet.
type PreparedMember struct {
	ID              uuid.UUID `json:"id"`
	AccountID       uuid.UUID `json:"account_id"`
	DisplayName     string    `json:"display_name"`
	AltName         *string   `json:"alt_name"`
	Email           string    `json:"email"`
	InstitutionalID *string   `json:"institutional_id"`
}

// unclaimed reads the class's unclaimed entries and prepared members for
// the matches view.
func unclaimed(ctx context.Context, q *dbq.Queries, c dbq.Class) ([]UnclaimedEntry, []PreparedMember, error) {
	rows, err := q.ListUnclaimedRosterEntries(ctx, dbq.ListUnclaimedRosterEntriesParams{OrgID: c.OrgID, ClassID: c.ID, Lim: maxUnclaimedListed})
	if err != nil {
		return nil, nil, err
	}
	entries := make([]UnclaimedEntry, 0, len(rows))
	for _, x := range rows {
		groups := []classes.MemberGroup{}
		if err := json.Unmarshal(x.Groups, &groups); err != nil {
			return nil, nil, err
		}
		entries = append(entries, UnclaimedEntry{ID: x.ID, Name: x.Name, AltName: names.Alt(x.AltName), InstitutionalID: x.InstitutionalID, Email: x.Email, Groups: groups})
	}
	mrows, err := q.ListPreparedMembers(ctx, dbq.ListPreparedMembersParams{OrgID: c.OrgID, ClassID: c.ID, Lim: maxUnclaimedListed})
	if err != nil {
		return nil, nil, err
	}
	prepared := make([]PreparedMember, 0, len(mrows))
	for _, x := range mrows {
		prepared = append(prepared, PreparedMember{ID: x.MemberID, AccountID: x.AccountID, DisplayName: x.DisplayName, AltName: names.Alt(x.AltName),
			Email: x.Email, InstitutionalID: x.InstitutionalID})
	}
	return entries, prepared, nil
}

// PrepareSkip is an entry no account was prepared for, with why:
// not_found (not an active entry of the class), claimed (a member claims
// it), no_email, invalid_email, has_account (a student of the institution
// already holds the address or the ID: they join with the class
// code and are matched), email_taken (the address signs in to another
// account, or is an open invitation's).
type PrepareSkip struct {
	EntryID uuid.UUID `json:"entry_id"`
	Reason  string    `json:"reason"`
}

// PrepareResult is what a prepare call did: Created accounts made, Enrolled
// an existing prepared account (made from another class's list) enrolled
// in this class.
type PrepareResult struct {
	Created  int           `json:"created"`
	Enrolled int           `json:"enrolled"`
	Skipped  []PrepareSkip `json:"skipped"`
}

// validEmail is the sign-up's check, plus a dot in the domain.
func validEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && len(s) <= maxEmailLen && strings.Contains(s[strings.LastIndex(s, "@")+1:], ".")
}

// prepare answers POST /app/classes/{id}/roster/accounts {entry_ids}: under
// the class lock, for each entry (1 to MaxPrepare, each once), an active
// student account in the class's institution, with the entry's name (both
// versions) and email, no password and an unproven address, its ID
// confirmed from the entry, enrolled as an active member that claims the
// entry and holds its groups. An unclaimed prepared account that already
// holds the address (another class's list) is enrolled instead. No email is
// sent. The entries that cannot be done are skipped with a reason
// (PrepareSkip), never an error. Audit class.roster_accounts_prepared.
// 200 {result}.
func (s *Service) prepare(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		EntryIDs []uuid.UUID `json:"entry_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if len(in.EntryIDs) == 0 || len(in.EntryIDs) > MaxPrepare {
		return httpx.BadRequest("invalid_entry_ids", "entry_ids: 1 to 500 ids")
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
	res := PrepareResult{Skipped: []PrepareSkip{}}
	var accounts, members []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, eid := range in.EntryIDs {
		if seen[eid] {
			continue
		}
		seen[eid] = true
		reason, acct, member, created, err := prepareOne(ctx, tx, q, c, eid)
		if err != nil {
			return err
		}
		if reason != "" {
			res.Skipped = append(res.Skipped, PrepareSkip{EntryID: eid, Reason: reason})
			continue
		}
		if created {
			res.Created++
		} else {
			res.Enrolled++
		}
		accounts, members = append(accounts, acct), append(members, member)
	}
	if res.Created+res.Enrolled > 0 {
		if err := audit.Org(ctx, q, a, c.OrgID, "class.roster_accounts_prepared", "class", c.ID, map[string]any{
			"created": res.Created, "enrolled": res.Enrolled, "skipped": len(res.Skipped),
			"accounts": auditIDs(accounts), "members": auditIDs(members),
		}); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]PrepareResult{"result": res})
}

// prepareOne prepares one entry: a skip reason, or the account and the
// member it made (created false: an existing prepared account enrolled).
func prepareOne(ctx context.Context, tx pgx.Tx, q *dbq.Queries, c dbq.Class, eid uuid.UUID) (reason string, acct, member uuid.UUID, created bool, err error) {
	e, err := q.GetRosterEntryForUpdate(ctx, dbq.GetRosterEntryForUpdateParams{ID: eid, OrgID: c.OrgID, ClassID: c.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "not_found", uuid.Nil, uuid.Nil, false, nil
	} else if err != nil {
		return "", uuid.Nil, uuid.Nil, false, err
	}
	if e.ClaimedBy != nil {
		return "claimed", uuid.Nil, uuid.Nil, false, nil
	}
	if e.Email == nil || strings.TrimSpace(*e.Email) == "" {
		return "no_email", uuid.Nil, uuid.Nil, false, nil
	}
	email := strings.TrimSpace(*e.Email)
	if !validEmail(email) {
		return "invalid_email", uuid.Nil, uuid.Nil, false, nil
	}
	rid := ""
	if e.InstitutionalID != nil {
		rid = normID(*e.InstitutionalID)
	}
	existing, err := q.OrgStudentByEmail(ctx, dbq.OrgStudentByEmailParams{OrgID: &c.OrgID, Email: email})
	switch {
	case err == nil && !existing.Prepared:
		return "has_account", uuid.Nil, uuid.Nil, false, nil
	case err == nil:
		acct = existing.ID
	case errors.Is(err, pgx.ErrNoRows):
		if rid != "" {
			taken, err := q.OrgIDTaken(ctx, dbq.OrgIDTakenParams{OrgID: c.OrgID, InstitutionalID: &rid})
			if err != nil {
				return "", uuid.Nil, uuid.Nil, false, err
			}
			if taken {
				return "has_account", uuid.Nil, uuid.Nil, false, nil
			}
		}
		used, err := auth.AddressInUse(ctx, tx, email)
		if err != nil {
			return "", uuid.Nil, uuid.Nil, false, err
		}
		if used {
			return "email_taken", uuid.Nil, uuid.Nil, false, nil
		}
		// A savepoint: a lost race on the address (the unique indexes and
		// the login-email guard decide) skips the entry, not the call.
		sp, err := tx.Begin(ctx)
		if err != nil {
			return "", uuid.Nil, uuid.Nil, false, err
		}
		acct, err = dbq.New(sp).CreatePreparedAccount(ctx, dbq.CreatePreparedAccountParams{ID: db.NewID(), OrgID: &c.OrgID, Email: email,
			DisplayName: e.Name, DisplayNameAr: e.NameAr})
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			_ = sp.Rollback(ctx)
			return "email_taken", uuid.Nil, uuid.Nil, false, nil
		} else if err != nil {
			_ = sp.Rollback(ctx)
			return "", uuid.Nil, uuid.Nil, false, err
		}
		if err := sp.Commit(ctx); err != nil {
			return "", uuid.Nil, uuid.Nil, false, err
		}
		created = true
	default:
		return "", uuid.Nil, uuid.Nil, false, err
	}
	if !created {
		// An existing prepared account already in this class (another of
		// its entries claimed, or a request): leave it to the professor.
		if _, err := q.GetClassMemberByAccount(ctx, dbq.GetClassMemberByAccountParams{OrgID: c.OrgID, ClassID: c.ID, AccountID: acct}); err == nil {
			return "has_account", uuid.Nil, uuid.Nil, false, nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return "", uuid.Nil, uuid.Nil, false, err
		}
	}
	if err := q.EnsureStudentProfile(ctx, dbq.EnsureStudentProfileParams{AccountID: acct, OrgID: c.OrgID}); err != nil {
		return "", uuid.Nil, uuid.Nil, false, err
	}
	if rid != "" {
		p, err := q.LockStudentProfile(ctx, dbq.LockStudentProfileParams{AccountID: acct, OrgID: c.OrgID})
		if err != nil {
			return "", uuid.Nil, uuid.Nil, false, err
		}
		// A prepared account's confirmed ID stays (another list set it).
		if p.InstitutionalIDConfirmedAt == nil {
			if err := q.ConfirmInstitutionalID(ctx, dbq.ConfirmInstitutionalIDParams{InstitutionalID: &rid, AccountID: acct, OrgID: c.OrgID}); err != nil {
				return "", uuid.Nil, uuid.Nil, false, err
			}
		}
	}
	m, err := q.CreateClassMember(ctx, dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, AccountID: acct, Status: "active"})
	if err != nil {
		return "", uuid.Nil, uuid.Nil, false, err
	}
	if err := q.ClaimRosterEntry(ctx, dbq.ClaimRosterEntryParams{MemberID: &m.ID, ID: e.ID, OrgID: c.OrgID, ClassID: c.ID}); err != nil {
		return "", uuid.Nil, uuid.Nil, false, err
	}
	if len(e.GroupIds) > 0 {
		if err := q.ApplyEntryGroups(ctx, dbq.ApplyEntryGroupsParams{MemberID: m.ID, OrgID: c.OrgID, ClassID: c.ID, GroupIds: e.GroupIds}); err != nil {
			return "", uuid.Nil, uuid.Nil, false, err
		}
	}
	return "", acct, m.ID, created, nil
}
