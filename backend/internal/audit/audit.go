// Package audit writes rows of the append-only audit_log for org events.
package audit

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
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

func write(ctx context.Context, q *dbq.Queries, a auth.Actor, org *uuid.UUID, action, targetType string, target uuid.UUID, meta map[string]any) error {
	if meta == nil {
		meta = map[string]any{}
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
