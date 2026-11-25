package projects

// Project messaging reusing internal/chat (M12-T06a).
// Spec: docs/specs/projects.md "Project messaging (M12-T06a)".

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// ProjectChatChannel describes a project's chat channel for the caller.
type ProjectChatChannel struct {
	ID         uuid.UUID  `json:"id"`
	Kind       string     `json:"kind"`
	ProjectID  uuid.UUID  `json:"project_id"`
	Enabled    bool       `json:"enabled"`
	CanSend    bool       `json:"can_send"`
	ReadOnly   string     `json:"read_only"`
	Unread     int        `json:"unread"`
	LastReadID *uuid.UUID `json:"last_read_id"`
}

func (s *Service) getProjectChat(w http.ResponseWriter, r *http.Request) error {
	return s.handleGetProjectChat(w, r, true)
}

func (s *Service) getMyProjectChat(w http.ResponseWriter, r *http.Request) error {
	return s.handleGetProjectChat(w, r, false)
}

func (s *Service) postProjectChatMessage(w http.ResponseWriter, r *http.Request) error {
	return s.handlePostProjectChatMessage(w, r, true)
}

func (s *Service) postMyProjectChatMessage(w http.ResponseWriter, r *http.Request) error {
	return s.handlePostProjectChatMessage(w, r, false)
}

func (s *Service) checkProjectChatAccess(r *http.Request, q *dbq.Queries, a auth.Actor, id uuid.UUID, isProfessor bool) (string, error) {
	ctx := r.Context()
	if isProfessor {
		p, err := q.GetProject(ctx, dbq.GetProjectParams{
			ID:           id,
			OrgID:        a.ActiveOrgID,
			SupervisorID: a.AccountID,
		})
		if err != nil {
			return "", notFoundIfNoRows(err)
		}
		org, err := q.GetOrg(ctx, p.OrgID)
		if err != nil {
			return "", err
		}
		if p.State == "archived" {
			return "project_archived", nil
		}
		if org.ArchivedAt != nil {
			return "org_archived", nil
		}
		return "", nil
	}
	row, err := q.GetMyProject(ctx, dbq.GetMyProjectParams{
		ProjectID: id,
		OrgID:     a.ActiveOrgID,
		AccountID: a.AccountID,
	})
	if err != nil {
		return "", notFoundIfNoRows(err)
	}
	return ReadOnlyReason(row.State, row.OrgArchivedAt, row.MembershipStatus, row.SupervisorStatus), nil
}

func (s *Service) handleGetProjectChat(w http.ResponseWriter, r *http.Request, isProfessor bool) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Read); err != nil {
		return err
	}
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	before, after, lim, err := chat.ParseMessagesQuery(r)
	if err != nil {
		return err
	}

	ctx := r.Context()
	readScope := a.Scope()
	readScope.ReadOnly = true

	var (
		ro       string
		ch       dbq.GetProjectChatChannelRow
		hasCh    bool
		messages []chat.Message
		more     bool
	)

	err = db.InTx(ctx, s.pool, readScope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		var err error
		ro, err = s.checkProjectChatAccess(r, q, a, id, isProfessor)
		if err != nil {
			return err
		}
		ch, err = q.GetProjectChatChannel(ctx, dbq.GetProjectChatChannelParams{
			AccountID: &a.AccountID,
			OrgID:     a.ActiveOrgID,
			ProjectID: &id,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		hasCh = true
		messages, more, err = chat.ListMessages(ctx, q, a, ch.ID, before, after, lim)
		return err
	})
	if err != nil {
		return err
	}

	if !hasCh && !a.Scope().ReadOnly {
		err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
			q := dbq.New(tx)
			var err error
			ro, err = s.checkProjectChatAccess(r, q, a, id, isProfessor)
			if err != nil {
				return err
			}
			if err := q.EnsureProjectChatChannel(ctx, dbq.EnsureProjectChatChannelParams{
				ID:        db.NewID(),
				OrgID:     a.ActiveOrgID,
				ProjectID: &id,
			}); err != nil {
				return err
			}
			ch, err = q.GetProjectChatChannel(ctx, dbq.GetProjectChatChannelParams{
				AccountID: &a.AccountID,
				OrgID:     a.ActiveOrgID,
				ProjectID: &id,
			})
			if err != nil {
				return err
			}
			hasCh = true
			messages, more, err = chat.ListMessages(ctx, q, a, ch.ID, before, after, lim)
			return err
		})
		if err != nil {
			return err
		}
	}

	if messages == nil {
		messages = []chat.Message{}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{
		"channel": ProjectChatChannel{
			ID:         ch.ID,
			Kind:       chat.KindProject,
			ProjectID:  id,
			Enabled:    true,
			CanSend:    hasCh && ro == "" && !a.Impersonating(),
			ReadOnly:   ro,
			Unread:     int(ch.Unread),
			LastReadID: ch.LastReadID,
		},
		"messages": messages,
		"more":     more,
	})
}

func (s *Service) handlePostProjectChatMessage(w http.ResponseWriter, r *http.Request, isProfessor bool) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return err
	}
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}

	var in struct {
		ClientID      string      `json:"client_id"`
		Body          string      `json:"body"`
		FileID        *uuid.UUID  `json:"file_id"`
		AttachmentIDs []uuid.UUID `json:"attachment_ids"`
		ReplyTo       *string     `json:"reply_to"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}
	if len(in.AttachmentIDs) > 1 {
		return httpx.BadRequest("invalid_file", "at most one attachment is allowed")
	}
	if len(in.AttachmentIDs) == 1 {
		if in.FileID != nil && *in.FileID != in.AttachmentIDs[0] {
			return httpx.BadRequest("invalid_file", "conflicting file_id and attachment_ids")
		}
		fid := in.AttachmentIDs[0]
		in.FileID = &fid
	}

	ctx := r.Context()
	var channelID uuid.UUID
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		ro, err := s.checkProjectChatAccess(r, q, a, id, isProfessor)
		if err != nil {
			return err
		}
		if ro != "" {
			return httpx.Conflict(ro, readOnlyMessage(ro))
		}
		if err := q.EnsureProjectChatChannel(ctx, dbq.EnsureProjectChatChannelParams{
			ID:        db.NewID(),
			OrgID:     a.ActiveOrgID,
			ProjectID: &id,
		}); err != nil {
			return err
		}
		ch, err := q.GetProjectChatChannel(ctx, dbq.GetProjectChatChannelParams{
			AccountID: &a.AccountID,
			OrgID:     a.ActiveOrgID,
			ProjectID: &id,
		})
		if err != nil {
			return err
		}
		channelID = ch.ID
		return nil
	})
	if err != nil {
		return err
	}

	m, fresh, wait, err := s.chat.SendToChannel(ctx, a, channelID, chat.Input{
		ClientID: in.ClientID,
		Body:     in.Body,
		FileID:   in.FileID,
		ReplyTo:  in.ReplyTo,
	})
	return chat.SendHTTPStatus(w, m, fresh, wait, err)
}
