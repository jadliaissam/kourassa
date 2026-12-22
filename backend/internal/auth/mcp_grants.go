package auth

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// Reasons a grant of an AI client (MCP connector, docs/specs/mcp.md) is
// revoked, stored on the grant and in the audit row's meta.
const (
	MCPRevokedByProfessor = "professor_revoked"
	// MCPRevokedByAdmin: the platform admin revoked it from the
	// professor's MCP usage card (MCP-T03).
	MCPRevokedByAdmin           = "admin"
	MCPRevokedPasswordChanged   = "password_changed"
	MCPRevokedPasswordReset     = "password_reset"
	MCPRevokedSessionsRevoked   = "sessions_revoked"
	MCPRevokedEmailChanged      = "email_changed"
	MCPRevokedAccountDisabled   = "account_disabled"
	MCPRevokedOrgArchived       = "org_archived"
	MCPRevokedProviderOff       = "provider_disabled"
	MCPRevokedLoginEmailRemoved = "login_email_removed"
	// MCPRevokedMembershipChanged is written by the database itself
	// (trigger app_mcp_membership_changed, migration 00176) when a
	// membership leaves 'active', comes back to it or is deleted.
	MCPRevokedMembershipChanged = "membership_changed"
	MCPRevokedReplaced          = "replaced"
	MCPRevokedClientRevoked     = "client_revoked"
	MCPRevokedTokenReuse        = "token_reuse"
)

// MCPGrantFilter names the active grants to revoke: every non-nil field must
// match, and at least one must be set.
type MCPGrantFilter struct {
	GrantID, AccountID, OrgID, ProviderID *uuid.UUID
	ClientID                              *string
}

// RevokeMCPGrants revokes the active grants f names, with their tokens and
// codes, in q's transaction, and writes one mcp.grant_revoked audit row each (org_id NULL:
// a platform event; meta holds ids and the reason code). by is the account
// that caused it (nil: the system). The transaction's scope must reach the
// grants: the account's own scope, or the platform admin's. It returns how
// many grants it revoked.
func RevokeMCPGrants(ctx context.Context, q *dbq.Queries, f MCPGrantFilter, reason string, by *uuid.UUID) (int, error) {
	if f.GrantID == nil && f.AccountID == nil && f.OrgID == nil && f.ProviderID == nil && f.ClientID == nil {
		return 0, nil
	}
	rows, err := q.RevokeMcpGrants(ctx, dbq.RevokeMcpGrantsParams{
		RevokedBy: by, Reason: &reason, GrantID: f.GrantID, AccountID: f.AccountID, OrgID: f.OrgID, ProviderID: f.ProviderID, ClientID: f.ClientID,
	})
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, g := range rows {
		ids[i] = g.ID
	}
	if err := q.RevokeOAuthTokensOfGrants(ctx, ids); err != nil {
		return 0, err
	}
	if err := q.DeleteOAuthCodesOfGrants(ctx, ids); err != nil {
		return 0, err
	}
	target := "mcp_grant"
	for _, g := range rows {
		meta, err := json.Marshal(map[string]any{
			"account": g.AccountID, "org": g.OrgID, "client": g.ClientID, "provider": g.ProviderID, "reason": reason,
		})
		if err != nil {
			return 0, err
		}
		id := g.ID
		if err := q.InsertAudit(ctx, dbq.InsertAuditParams{
			ID: db.NewID(), ActorID: by, Action: "mcp.grant_revoked", TargetType: &target, TargetID: &id, Meta: meta,
		}); err != nil {
			return 0, err
		}
	}
	return len(rows), nil
}
