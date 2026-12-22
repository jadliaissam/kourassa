// Package professors is the platform admin's professor directory (deactivate,
// reactivate) and the audit log view. Every route is authz.Platform.
package professors

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/adminhome"
	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
)

// PageSize is the default and maximum page of both lists.
const PageSize = 50

// Service serves the admin's professor and audit routes on the request pool.
type Service struct {
	pool *pgxpool.Pool
}

// New returns a Service on pool, the request pool.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Routes registers the routes. The reset link is auth's
// POST /app/admin/professors/{accountId}/password-reset.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/admin/professors", authz.Platform, s.read(s.list))
	reg.Handle("GET /app/admin/professors/{id}", authz.Platform, s.read(s.get))
	reg.Handle("POST /app/admin/professors/{id}/deactivate", authz.Platform, s.write(s.setStatus("disabled")))
	reg.Handle("POST /app/admin/professors/{id}/reactivate", authz.Platform, s.write(s.setStatus("active")))
	reg.Handle("GET /app/admin/audit", authz.Platform, s.read(s.auditLog))
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error

func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, tx) })
	}
}

func (s *Service) read(h handler) httpx.HandlerFunc  { return s.run(authz.Read, h) }
func (s *Service) write(h handler) httpx.HandlerFunc { return s.run(authz.Update, h) }

// Professor is a row of the directory. AltName is the version of the name
// not shown, or null (docs/plans/NAMES.md decision 9).
type Professor struct {
	ID          uuid.UUID  `json:"id"`
	Email       string     `json:"email"`
	DisplayName string     `json:"display_name"`
	AltName     *string    `json:"alt_name"`
	Status      string     `json:"status"`
	LastSeenAt  *time.Time `json:"last_seen_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

func encodeCursor(parts ...string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join(parts, "\n")))
}

func decodeCursor(c string, n int) ([]string, error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return nil, httpx.BadRequest("bad_cursor", "invalid cursor")
	}
	parts := strings.SplitN(string(b), "\n", n)
	if len(parts) != n {
		return nil, httpx.BadRequest("bad_cursor", "invalid cursor")
	}
	return parts, nil
}

// likePattern turns a search into a case-insensitive LIKE pattern on a
// substring, with the LIKE wildcards escaped.
func likePattern(q string) *string {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	p := "%" + r.Replace(q) + "%"
	return &p
}

func limit(r *http.Request) (int, error) {
	l := r.URL.Query().Get("limit")
	if l == "" {
		return PageSize, nil
	}
	n, err := strconv.Atoi(l)
	if err != nil || n < 1 || n > PageSize {
		return 0, httpx.BadRequest("bad_limit", "limit must be between 1 and 50")
	}
	return n, nil
}

// list answers GET /app/admin/professors?q=&status=active|disabled|all&cursor=&limit=.
func (s *Service) list(w http.ResponseWriter, r *http.Request, _ auth.Actor, tx pgx.Tx) error {
	q := dbq.New(tx)
	qs := r.URL.Query()
	status := qs.Get("status")
	if status == "" {
		status = "all"
	}
	if status != "all" && status != "active" && status != "disabled" {
		return httpx.BadRequest("bad_status", "status must be active, disabled or all")
	}
	lim, err := limit(r)
	if err != nil {
		return err
	}
	search := qs.Get("q")
	if len([]rune(search)) > 100 {
		return httpx.BadRequest("bad_q", "q is at most 100 characters")
	}
	p := dbq.ListProfessorsParams{Status: status, Pattern: likePattern(search), Lim: int32(lim + 1)}
	if c := qs.Get("cursor"); c != "" {
		parts, err := decodeCursor(c, 2)
		if err != nil {
			return err
		}
		id, err := uuid.Parse(parts[1])
		if err != nil {
			return httpx.BadRequest("bad_cursor", "invalid cursor")
		}
		p.AfterEmail, p.AfterID = &parts[0], &id
	}
	rows, err := q.ListProfessors(r.Context(), p)
	if err != nil {
		return err
	}
	out := struct {
		Professors []Professor `json:"professors"`
		Next       string      `json:"next"`
	}{Professors: []Professor{}}
	for i, row := range rows {
		if i == lim {
			prev := rows[i-1]
			out.Next = encodeCursor(prev.Email, prev.ID.String())
			break
		}
		out.Professors = append(out.Professors, Professor{row.ID, row.Email, row.DisplayName, names.Alt(row.AltName), row.Status, row.LastSeenAt, row.CreatedAt})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// Membership is one org of a professor.
type Membership struct {
	OrgID       uuid.UUID `json:"org_id"`
	OrgName     string    `json:"org_name"`
	OrgArchived bool      `json:"org_archived"`
	Status      string    `json:"status"`
	Since       time.Time `json:"since"`
	// OrgTimezone is the org's IANA zone (M7-T09): the console shows the date in it.
	OrgTimezone string `json:"org_timezone"`
}

// PendingInvite is an open invite for the professor's address.
type PendingInvite struct {
	ID        uuid.UUID `json:"id"`
	OrgID     uuid.UUID `json:"org_id"`
	OrgName   string    `json:"org_name"`
	ExpiresAt time.Time `json:"expires_at"`
	Expired   bool      `json:"expired"`
	// OrgTimezone is the org's IANA zone (M7-T09): the expiry is shown in it.
	OrgTimezone string `json:"org_timezone"`
}

func (s *Service) professor(r *http.Request, q *dbq.Queries) (dbq.Account, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return dbq.Account{}, httpx.NotFound("not_found")
	}
	p, err := q.GetProfessor(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, httpx.NotFound("not_found")
	}
	return p, err
}

// shown is p as the admin sees it: the name in the request's language
// (GetProfessor reads the whole row; docs/plans/NAMES.md decision 5).
func shown(r *http.Request, p dbq.Account) Professor {
	loc := db.LocaleFrom(r.Context())
	return Professor{p.ID, p.Email, names.Pick(p.DisplayName, p.DisplayNameAr, loc), names.Other(p.DisplayName, p.DisplayNameAr, loc), p.Status, p.LastSeenAt, p.CreatedAt}
}

// get answers GET /app/admin/professors/{id}: the professor, their orgs and
// the open invites for their address.
func (s *Service) get(w http.ResponseWriter, r *http.Request, _ auth.Actor, tx pgx.Tx) error {
	q := dbq.New(tx)
	p, err := s.professor(r, q)
	if err != nil {
		return err
	}
	orgs, err := q.ListProfessorOrgs(r.Context(), p.ID)
	if err != nil {
		return err
	}
	invs, err := q.ListOpenInvitesForEmail(r.Context(), p.Email)
	if err != nil {
		return err
	}
	out := struct {
		Professor Professor       `json:"professor"`
		Orgs      []Membership    `json:"orgs"`
		Invites   []PendingInvite `json:"invites"`
	}{Professor: shown(r, p), Orgs: []Membership{}, Invites: []PendingInvite{}}
	for _, o := range orgs {
		out.Orgs = append(out.Orgs, Membership{o.ID, o.Name, o.ArchivedAt != nil, o.Status, o.CreatedAt, o.Timezone})
	}
	now := time.Now()
	for _, i := range invs {
		out.Invites = append(out.Invites, PendingInvite{i.ID, i.OrgID, i.OrgName, i.ExpiresAt, !now.Before(i.ExpiresAt), i.OrgTimezone})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// setStatus answers POST …/deactivate and …/reactivate. Deactivating ends
// every session of the professor at once (login is refused for a disabled
// account, and so is any later request of a surviving session). Repeating
// an action changes nothing and writes no audit row.
func (s *Service) setStatus(status string) handler {
	action := "professor.reactivated"
	if status == "disabled" {
		action = "professor.deactivated"
	}
	return func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
		q := dbq.New(tx)
		p, err := s.professor(r, q)
		if err != nil {
			return err
		}
		// One conditional update: concurrent requests change the status (and
		// audit) once, and never overwrite pending_deletion.
		n, err := q.SetProfessorStatus(r.Context(), dbq.SetProfessorStatusParams{ID: p.ID, Status: status})
		if err != nil {
			return err
		}
		if n == 0 {
			if p, err = s.professor(r, q); err != nil {
				return err
			}
			if p.Status == "pending_deletion" {
				return httpx.Conflict("pending_deletion", "this account is being deleted")
			}
		} else {
			meta := map[string]any{}
			if status == "disabled" {
				// Impersonations of the professor end too, each audited.
				imps, err := auth.EndImpersonations(r.Context(), tx, dbq.DeleteImpersonationsEndingParams{AccountID: &p.ID}, "deactivated")
				if err != nil {
					return err
				}
				ended, err := q.DeleteAllAccountSessions(r.Context(), p.ID)
				if err != nil {
					return err
				}
				// The AI clients connected to the account lose access too (MCP).
				if _, err := auth.RevokeMCPGrants(r.Context(), q, auth.MCPGrantFilter{AccountID: &p.ID}, auth.MCPRevokedAccountDisabled, &a.AccountID); err != nil {
					return err
				}
				meta["sessions_ended"] = ended + int64(imps)
			}
			if err := audit.Platform(r.Context(), q, a, action, "account", p.ID, meta); err != nil {
				return err
			}
			// The admin home's professor counters (M0-T23).
			if err := adminhome.Notify(r.Context(), tx, "professor"); err != nil {
				return err
			}
			p.Status = status
		}
		return httpx.JSON(w, http.StatusOK, map[string]Professor{"professor": shown(r, p)})
	}
}

// auditLog answers GET /app/admin/audit?org=&actor=<email>&action=<prefix>&from=&to=&cursor=&limit=.
// from/to are RFC 3339 instants (the console sends the bounds of the chosen
// days); an unknown actor email gives an empty page.
func (s *Service) auditLog(w http.ResponseWriter, r *http.Request, _ auth.Actor, tx pgx.Tx) error {
	q := dbq.New(tx)
	qs := r.URL.Query()
	lim, err := limit(r)
	if err != nil {
		return err
	}
	p := dbq.ListAuditForAdminParams{Lim: int32(lim + 1)}
	if v := qs.Get("org"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return httpx.BadRequest("bad_org", "org must be an id")
		}
		p.OrgID = &id
	}
	if v := strings.TrimSpace(qs.Get("action")); v != "" {
		p.ActionPrefix = &v
	}
	for name, dst := range map[string]**time.Time{"from": &p.Since, "to": &p.Until} {
		if v := qs.Get(name); v != "" {
			t, err := time.Parse(time.RFC3339Nano, v)
			if err != nil {
				return httpx.BadRequest("bad_"+name, name+" must be an RFC 3339 time")
			}
			*dst = &t
		}
	}
	empty := false
	if v := strings.TrimSpace(qs.Get("actor")); v != "" {
		acct, err := q.GetGlobalAccountByEmail(r.Context(), v)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			empty = true
		case err != nil:
			return err
		default:
			p.ActorID = &acct.ID
		}
	}
	if c := qs.Get("cursor"); c != "" {
		parts, err := decodeCursor(c, 2)
		if err != nil {
			return err
		}
		at, err1 := time.Parse(time.RFC3339Nano, parts[0])
		id, err2 := uuid.Parse(parts[1])
		if err1 != nil || err2 != nil {
			return httpx.BadRequest("bad_cursor", "invalid cursor")
		}
		p.BeforeAt, p.BeforeID = &at, &id
	}
	out := struct {
		Entries []audit.Entry `json:"entries"`
		Next    string        `json:"next"`
	}{Entries: []audit.Entry{}}
	if !empty {
		rows, err := q.ListAuditForAdmin(r.Context(), p)
		if err != nil {
			return err
		}
		for i, e := range rows {
			if i == lim {
				prev := rows[i-1]
				out.Next = encodeCursor(prev.At.Format(time.RFC3339Nano), prev.ID.String())
				break
			}
			out.Entries = append(out.Entries, audit.EntryOf(e))
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}
