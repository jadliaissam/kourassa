// Package audit writes rows of the append-only audit_log for org events.
package audit

import (
	"context"
	"encoding/json"
	"maps"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/names"
)

// Platform writes an event with no org (org_id NULL), such as an action on a
// professor's global account. Same meta rules as Org.
func Platform(ctx context.Context, q *dbq.Queries, a auth.Actor, action, targetType string, target uuid.UUID, meta map[string]any) error {
	return write(ctx, q, a, nil, action, targetType, target, meta)
}

// Org writes an event of org (org_id set) done by a, about one target row.
// meta holds IDs, numbers, codes and field names only (ROADMAP 2.3), never
// names, dates or other values typed by a user; nil is an empty object.
func Org(ctx context.Context, q *dbq.Queries, a auth.Actor, org uuid.UUID, action, targetType string, target uuid.UUID, meta map[string]any) error {
	return write(ctx, q, a, &org, action, targetType, target, meta)
}

// System writes an event of a background task (no actor: the sweeper's
// cleanups); meta as for Platform.
func System(ctx context.Context, q *dbq.Queries, action, targetType string, target uuid.UUID, meta map[string]any) error {
	if meta == nil {
		meta = map[string]any{}
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	return q.InsertAudit(ctx, dbq.InsertAuditParams{ID: db.NewID(), Action: action, TargetType: &targetType, TargetID: &target, Meta: b})
}

// OrgSystem writes an event of a background task in one org (no actor):
// the org's audit readers and the admin's org filter find it.
func OrgSystem(ctx context.Context, q *dbq.Queries, org uuid.UUID, action, targetType string, target uuid.UUID, meta map[string]any) error {
	if meta == nil {
		meta = map[string]any{}
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	return q.InsertAudit(ctx, dbq.InsertAuditParams{ID: db.NewID(), OrgID: &org, Action: action, TargetType: &targetType, TargetID: &target, Meta: b})
}

func write(ctx context.Context, q *dbq.Queries, a auth.Actor, org *uuid.UUID, action, targetType string, target uuid.UUID, meta map[string]any) error {
	if meta == nil {
		meta = map[string]any{}
	}
	if a.Via != "" {
		// A call through an MCP client (docs/specs/mcp.md "Audit"): the
		// channel and the grant, beside the action's own meta.
		meta = maps.Clone(meta)
		meta["via"] = a.Via
		if a.GrantID != uuid.Nil {
			meta["grant_id"] = a.GrantID
		}
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	var impersonator *uuid.UUID
	if a.Impersonating() {
		impersonator = &a.ImpersonatorID
	}
	return q.InsertAudit(ctx, dbq.InsertAuditParams{
		ID: db.NewID(), OrgID: org, ActorID: &a.AccountID, ImpersonatorID: impersonator, Action: action,
		TargetType: &targetType, TargetID: &target, Meta: b,
	})
}

// Entry is an audit row as the admin console shows it (GET /app/admin/audit
// and the admin home's recent events). Meta holds IDs, numbers and codes only.
type Entry struct {
	ID             uuid.UUID       `json:"id"`
	At             time.Time       `json:"at"`
	Action         string          `json:"action"`
	OrgID          *uuid.UUID      `json:"org_id"`
	OrgName        *string         `json:"org_name"`
	ActorID        *uuid.UUID      `json:"actor_id"`
	ActorEmail     *string         `json:"actor_email"`
	ActorName      *string         `json:"actor_name"`
	ImpersonatorID *uuid.UUID      `json:"impersonator_id"`
	TargetType     *string         `json:"target_type"`
	TargetID       *uuid.UUID      `json:"target_id"`
	Meta           json.RawMessage `json:"meta"`
	// OrgTimezone is the row's org IANA zone (M7-T09), null for a row
	// without an org: the console shows the time in it.
	OrgTimezone *string `json:"org_timezone"`
}

// EntryOf converts a row of the admin's audit query.
func EntryOf(e dbq.ListAuditForAdminRow) Entry {
	return Entry{e.ID, e.At, e.Action, e.OrgID, e.OrgName, e.ActorID, e.ActorEmail, names.Shown(e.ActorName),
		e.ImpersonatorID, e.TargetType, e.TargetID, json.RawMessage(e.Meta), e.OrgTimezone}
}
