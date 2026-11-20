package courses

import (
	"errors"
	"net/http"
	"slices"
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
)

// MaxCollaborators bounds the professors one course is shared with.
const MaxCollaborators = 50

// shareRoutes registers the sharing routes (M10-T04a): the owner's only; a
// collaborator gets 403, anyone else 404.
func (s *Service) shareRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/courses/{id}/collaborators", authz.Professor, s.course(needOwner, authz.Read, s.listCollaborators))
	// A POST so the address is never in a URL (access logs); it writes nothing.
	reg.Handle("POST /app/courses/{id}/collaborators/lookup", authz.Professor, s.course(needOwner, authz.Read, s.lookupColleague))
	reg.Handle("PUT /app/courses/{id}/collaborators/{professorId}", authz.Professor, s.course(needOwner, authz.Update, s.shareCourse))
	reg.Handle("DELETE /app/courses/{id}/collaborators/{professorId}", authz.Professor, s.course(needOwner, authz.Delete, s.unshareCourse))
}

// Colleague is a professor a course can be shared with.
type Colleague struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
}

// Collaborator is one share of a course. Active is false while the
// professor and the owner no longer share an active org: the share is kept
// but gives no access until they do again (or the owner removes it).
type Collaborator struct {
	Professor Colleague `json:"professor"`
	Role      string    `json:"role"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// listCollaborators answers GET /app/courses/{id}/collaborators:
// {collaborators}, oldest share first (MaxCollaborators at most).
func (s *Service) listCollaborators(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	rows, err := q.ListCollaborators(r.Context(), dbq.ListCollaboratorsParams{CourseID: ca.CourseID, OwnerID: ca.Owner})
	if err != nil {
		return err
	}
	out := make([]Collaborator, 0, len(rows))
	for _, x := range rows {
		out = append(out, Collaborator{
			Professor: Colleague{ID: x.ProfessorID, DisplayName: x.DisplayName, Email: x.Email},
			Role:      x.Role, Active: x.Active, CreatedAt: x.CreatedAt, UpdatedAt: x.UpdatedAt,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Collaborator{"collaborators": out})
}

// lookupColleague answers POST /app/courses/{id}/collaborators/lookup
// {email}: 200 {professor}, the professor with that address among the orgs
// the owner belongs to, or {professor: null} for anyone else (an unknown
// address, a professor of another org only, a student, the owner): the same
// answer, so it says nothing about accounts outside those orgs.
func (s *Service) lookupColleague(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	var in struct {
		Email string `json:"email"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	email := strings.TrimSpace(in.Email)
	if n := utf8.RuneCountInString(email); n < 3 || n > 320 || !strings.Contains(email, "@") ||
		strings.ContainsFunc(email, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return httpx.BadRequest("invalid_email", "an email address is required")
	}
	out := struct {
		Professor *Colleague `json:"professor"`
	}{}
	x, err := q.FindColleague(r.Context(), email)
	if err == nil {
		out.Professor = &Colleague{ID: x.ID, DisplayName: x.DisplayName, Email: x.Email}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// shareCourse answers PUT /app/courses/{id}/collaborators/{professorId}
// {role}: shares the course with a colleague (201 {collaborator}, audited
// course.shared) or changes their role (200, course.share_changed; the same
// role writes nothing). A professor who is not a colleague (no active org in
// common, another org's only, a student, the owner, an unknown id) is 404;
// 409 too_many past MaxCollaborators.
func (s *Service) shareCourse(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	pid, err := pathUUID(r, "professorId")
	if err != nil {
		return err
	}
	var in struct {
		Role string `json:"role"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if !slices.Contains(ShareRoles, in.Role) {
		return httpx.BadRequest("invalid_role", "role is read, copy or edit")
	}
	ctx := r.Context()
	// The course's lock: the count below holds.
	if _, err := lockedCourse(r, ca, q); err != nil {
		return err
	}
	p, err := q.GetColleague(ctx, pid)
	if err != nil {
		return notFoundIfNoRows(err)
	}
	key := dbq.GetCollaboratorForUpdateParams{CourseID: ca.CourseID, OwnerID: ca.Owner, ProfessorID: pid}
	x, err := q.GetCollaboratorForUpdate(ctx, key)
	status := http.StatusOK
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		n, err := q.CountCollaborators(ctx, dbq.CountCollaboratorsParams{CourseID: ca.CourseID, OwnerID: ca.Owner})
		if err != nil {
			return err
		}
		if int(n) >= MaxCollaborators {
			return httpx.Conflict("too_many", "this course is shared with too many professors")
		}
		if x, err = q.InsertCollaborator(ctx, dbq.InsertCollaboratorParams{CourseID: ca.CourseID, OwnerID: ca.Owner, ProfessorID: pid, Role: in.Role, CreatedBy: a.AccountID}); err != nil {
			return err
		}
		if err := audit.Platform(ctx, q, a, "course.shared", "course", ca.CourseID, map[string]any{"professor": pid, "role": in.Role}); err != nil {
			return err
		}
		status = http.StatusCreated
	case err != nil:
		return err
	case x.Role != in.Role:
		from := x.Role
		if x, err = q.SetCollaboratorRole(ctx, dbq.SetCollaboratorRoleParams{CourseID: ca.CourseID, OwnerID: ca.Owner, ProfessorID: pid, Role: in.Role}); err != nil {
			return err
		}
		if err := audit.Platform(ctx, q, a, "course.share_changed", "course", ca.CourseID, map[string]any{"professor": pid, "from": from, "to": in.Role}); err != nil {
			return err
		}
	}
	return httpx.JSON(w, status, map[string]Collaborator{"collaborator": {
		Professor: Colleague{ID: p.ID, DisplayName: p.DisplayName, Email: p.Email},
		Role:      x.Role, Active: true, CreatedAt: x.CreatedAt, UpdatedAt: x.UpdatedAt,
	}})
}

// unshareCourse answers DELETE /app/courses/{id}/collaborators/{professorId}:
// 204; the professor's access ends with this transaction (course.unshared).
// Removing a share that is not there changes nothing (204, no audit row).
func (s *Service) unshareCourse(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	pid, err := pathUUID(r, "professorId")
	if err != nil {
		return err
	}
	ctx := r.Context()
	n, err := q.DeleteCollaborator(ctx, dbq.DeleteCollaboratorParams{CourseID: ca.CourseID, OwnerID: ca.Owner, ProfessorID: pid})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Platform(ctx, q, a, "course.unshared", "course", ca.CourseID, map[string]any{"professor": pid}); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
