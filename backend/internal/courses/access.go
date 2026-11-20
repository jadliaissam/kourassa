package courses

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// The roles a professor holds on a course (M10-T04a): its owner, or one of
// the share roles. copy reads like read until copying arrives (M10-T04b).
const (
	RoleOwner = "owner"
	RoleRead  = "read"
	RoleCopy  = "copy"
	RoleEdit  = "edit"
)

// ShareRoles are the roles a course is shared with.
var ShareRoles = []string{RoleRead, RoleCopy, RoleEdit}

// Access is what the acting professor may do with one course: Owner is the
// course's owner (every content query filters by it), Role the actor's role.
type Access struct {
	CourseID uuid.UUID
	Owner    uuid.UUID
	Role     string
}

// IsOwner says the actor owns the course.
func (c Access) IsOwner() bool { return c.Role == RoleOwner }

// CanEdit says the actor may change the course's content and bank.
func (c Access) CanEdit() bool { return c.Role == RoleOwner || c.Role == RoleEdit }

// need is the least role a course route asks for.
type need int

const (
	needRead  need = iota // the owner or any collaborator
	needEdit              // the owner or an edit collaborator
	needOwner             // the owner only
)

// courseHandler is a handler of a route addressed by a course ({id}), with
// the actor's access to it.
type courseHandler func(w http.ResponseWriter, r *http.Request, a auth.Actor, c Access, q *dbq.Queries) error

// course is run for a route on one course: the actor's access is resolved
// first, in the route's transaction. A course that is neither the actor's nor
// shared with them (or an unknown id) is 404; a collaborator whose role is
// short of n is 403 forbidden (they know the course exists).
func (s *Service) course(n need, act authz.Action, h courseHandler) httpx.HandlerFunc {
	return s.run(act, func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
		c, err := courseAccess(r, a, q, n)
		if err != nil {
			return err
		}
		return h(w, r, a, c, q)
	})
}

// courseAccess resolves a's access to the course {id} and checks it against n.
func courseAccess(r *http.Request, a auth.Actor, q *dbq.Queries, n need) (Access, error) {
	id, err := courseID(r)
	if err != nil {
		return Access{}, err
	}
	row, err := q.CourseAccess(r.Context(), dbq.CourseAccessParams{ID: id, AccountID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Access{}, httpx.NotFound("not_found")
	} else if err != nil {
		return Access{}, err
	}
	c := Access{CourseID: id, Owner: row.OwnerID, Role: row.Role}
	switch c.Role {
	case RoleOwner, RoleRead, RoleCopy, RoleEdit:
	default:
		return Access{}, httpx.NotFound("not_found")
	}
	if (n == needEdit && !c.CanEdit()) || (n == needOwner && !c.IsOwner()) {
		return Access{}, httpx.Forbidden(authz.CodeForbidden)
	}
	return c, nil
}

// contentChanged emits ContentUpdated on each class of the course, across
// the owner's orgs, in the transaction of the change: two statements however
// many classes (realtime.EmitEach). An edit collaborator's change reaches the
// owner's classes through the shared definer. Call it last, after the audit
// row.
func contentChanged(ctx context.Context, q *dbq.Queries, c Access) error {
	var topics []string
	var err error
	if c.IsOwner() {
		topics, err = q.CourseClassTopics(ctx, dbq.CourseClassTopicsParams{CourseID: c.CourseID, OwnerID: c.Owner})
	} else {
		topics, err = q.SharedCourseClassTopics(ctx, c.CourseID)
	}
	if err != nil {
		return err
	}
	return realtime.EmitEach(ctx, q, topics, ContentUpdated, nil)
}

// notUsedByClasses refuses an edit collaborator's delete of content the
// owner's classes use (M10-T04a review): a section or chapter a class
// releases (any mode), or one holding an after_item prerequisite; an item in
// such a section, or a prerequisite itself. The delete would cascade into
// those classes (their release rows, the students' progress). The owner's
// delete is unchanged (the web confirms it, naming the classes).
func notUsedByClasses(ctx context.Context, q *dbq.Queries, c Access, section, item *uuid.UUID) error {
	if c.IsOwner() {
		return nil
	}
	used, err := q.CourseContentInUse(ctx, dbq.CourseContentInUseParams{CourseID: c.CourseID, SectionID: section, ItemID: item})
	if err != nil {
		return err
	}
	if used {
		return httpx.Conflict("used_by_classes", "a class of the course's owner uses this content: only the owner can delete it")
	}
	return nil
}
