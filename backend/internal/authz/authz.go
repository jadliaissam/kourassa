// Package authz is the one place that decides who may do what: the route
// registry (every HTTP route goes through it), the guard that enforces roles
// and the read-only impersonation rule, and Authorize for resource checks.
// See docs/specs/authz.md.
package authz

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Error codes returned by the guards.
const (
	CodeForbidden             = "forbidden"
	CodeReadOnlyImpersonation = "read_only_impersonation"
)

// Access says which accounts a route (or a WebSocket message) is for.
type Access int

const (
	// Public routes need no session (login, health).
	Public Access = iota
	// Self routes serve any signed-in account about itself (/app/me, logout).
	Self
	// Platform routes are the admin console: platform admin only. Impersonation
	// acts as the impersonated account, so it never reaches them.
	Platform
	// Academic routes touch classes, courses, attendance, quizzes or grades: professors
	// and students. The platform admin has no access except through
	// read-only impersonation (ROADMAP 2.3).
	Academic
	// Professor and Student narrow Academic to one role.
	Professor
	Student
)

func (a Access) String() string {
	names := [...]string{"public", "self", "platform", "academic", "professor", "student"}
	if a < 0 || int(a) >= len(names) {
		return "unknown"
	}
	return names[a]
}

// Permits reports whether an account of this kind may use the access class.
func (a Access) Permits(kind string) bool {
	switch a {
	case Public, Self:
		return true
	case Platform:
		return kind == db.RolePlatformAdmin
	case Academic:
		return kind == db.RoleProfessor || kind == db.RoleStudent
	case Professor:
		return kind == db.RoleProfessor
	case Student:
		return kind == db.RoleStudent
	}
	return false
}

// Guard is the check every REST route runs after authentication and every
// WebSocket write must run per message (same function, so the rules cannot
// drift): the actor's kind must fit the access class, and a read-only
// (impersonation) session may not write unless the route is on the
// allow-list (impersonationWrite).
func Guard(a auth.Actor, access Access, write, impersonationWrite bool) error {
	if !access.Permits(a.Kind) {
		return httpx.Forbidden(CodeForbidden)
	}
	if write && a.Impersonating() && !impersonationWrite {
		return httpx.Forbidden(CodeReadOnlyImpersonation)
	}
	return nil
}

// ReadOnlyRefusal turns a write Postgres refused in an impersonation's READ
// ONLY transaction (httpx.IsReadOnlyTx) into the impersonation 403, logged as
// the bug it is; any other error, or another actor, is returned unchanged
// (httpx then answers the neutral read_only). The registry and the WebSocket
// dispatcher both run it on their handler's error.
func ReadOnlyRefusal(ctx context.Context, a auth.Actor, where string, err error) error {
	if err == nil || !a.Impersonating() || !httpx.IsReadOnlyTx(err) {
		return err
	}
	slog.ErrorContext(ctx, "write in an impersonation's read-only transaction", "where", where, "err", err)
	return httpx.Forbidden(CodeReadOnlyImpersonation)
}

// Category is what kind of data a resource is, which decides who owns it.
type Category int

const (
	// PlatformData: orgs, professors, invites, audit, usage, feedback. Only the
	// platform admin reaches it.
	PlatformData Category = iota
	// OrgData: rows with org_id (classes, members, attendance, grades...). Visible
	// inside the actor's active org only.
	OrgData
	// OwnedData: professor-owned rows with owner_id and no org_id (courses,
	// sections, questions). Visible to the owner only.
	OwnedData
	// AccountData: one account's own settings.
	AccountData
)

// Action is what is being done to the resource.
type Action int

const (
	Read Action = iota
	Create
	Update
	Delete
)

// IsWrite reports whether the action changes data.
func (a Action) IsWrite() bool { return a != Read }

// Resource identifies the thing being accessed. Fill the fields its Category
// uses: OrgID for OrgData, OwnerID for OwnedData, AccountID for AccountData.
type Resource struct {
	Category  Category
	OrgID     uuid.UUID
	OwnerID   uuid.UUID
	AccountID uuid.UUID
}

// Authorize is the choke point for resource access: every handler that loads
// or changes something by id calls it with the resource's real owner, taken
// from the database row, never from the request. It returns nil, a 403 when
// the actor's role can never do this, or a 404 when the resource belongs to
// someone else (so ids of other orgs and owners are not confirmed to exist).
// Finer rules (class membership, the read-only class predicate) layer on top
// in the domain packages that add those resources.
func Authorize(a auth.Actor, r Resource, act Action) error {
	if act.IsWrite() && a.Impersonating() {
		return httpx.Forbidden(CodeReadOnlyImpersonation)
	}
	switch r.Category {
	case PlatformData:
		if a.Kind != db.RolePlatformAdmin {
			return httpx.Forbidden(CodeForbidden)
		}
		return nil
	case OrgData:
		if !Academic.Permits(a.Kind) {
			return httpx.Forbidden(CodeForbidden)
		}
		if a.ActiveOrgID == uuid.Nil || r.OrgID != a.ActiveOrgID {
			return httpx.NotFound("not_found")
		}
		return nil
	case OwnedData:
		if a.Kind != db.RoleProfessor {
			return httpx.Forbidden(CodeForbidden)
		}
		if r.OwnerID == uuid.Nil || r.OwnerID != a.AccountID {
			return httpx.NotFound("not_found")
		}
		return nil
	case AccountData:
		if r.AccountID == uuid.Nil || r.AccountID != a.AccountID {
			return httpx.NotFound("not_found")
		}
		return nil
	}
	return httpx.Forbidden(CodeForbidden)
}
