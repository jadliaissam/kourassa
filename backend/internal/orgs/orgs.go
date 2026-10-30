// Package orgs is the platform admin's management of institutions (orgs):
// create, edit settings, set the logo, archive. Every route is authz.Platform.
package orgs

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Limits on the settings form.
const (
	maxNameLen = 200
	// MaxUploadBytes caps the per-org upload size override (1 GiB): documents,
	// images and archives only, no video (ROADMAP 2.2).
	MaxUploadBytes = 1 << 30
	maxUploadTypes = 50
	// PageSize is the default and maximum page of the orgs list.
	PageSize = 50
)

var (
	// Same rule as the orgs.slug CHECK constraint.
	slugRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	// A file extension without the dot.
	uploadTypeRe = regexp.MustCompile(`^[a-z0-9]{1,10}$`)
)

// Service serves the /app/admin/orgs routes on the request pool.
type Service struct {
	pool  *pgxpool.Pool
	files *files.Service
}

// New returns a Service on pool, the request pool. fs checks logo uploads.
func New(pool *pgxpool.Pool, fs *files.Service) *Service { return &Service{pool: pool, files: fs} }

// Routes registers the admin org routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/admin/orgs", authz.Platform, s.HandleList)
	reg.Handle("POST /app/admin/orgs", authz.Platform, s.HandleCreate)
	reg.Handle("GET /app/admin/orgs/{id}", authz.Platform, s.HandleGet)
	reg.Handle("PUT /app/admin/orgs/{id}", authz.Platform, s.HandleUpdate)
	reg.Handle("POST /app/admin/orgs/{id}/archive", authz.Platform, s.handleSetArchived(true))
	reg.Handle("POST /app/admin/orgs/{id}/unarchive", authz.Platform, s.handleSetArchived(false))
	reg.Handle("PUT /app/admin/orgs/{id}/logo", authz.Platform, s.HandleSetLogo)
	reg.Handle("DELETE /app/admin/orgs/{id}/logo", authz.Platform, s.HandleRemoveLogo)
}

// View is an org as the admin console sees it.
type View struct {
	ID                uuid.UUID `json:"id"`
	Name              string    `json:"name"`
	Slug              string    `json:"slug"`
	Timezone          string    `json:"timezone"`
	LocaleDefault     string    `json:"locale_default"`
	UploadMaxBytes    *int64    `json:"upload_max_bytes"`
	UploadTypes       []string  `json:"upload_types"`
	GradeEmailEnabled bool      `json:"grade_email_enabled"`
	// LogoFileID is the logo, served by GET /app/files/{id}; null: none.
	LogoFileID *uuid.UUID `json:"logo_file_id"`
	ArchivedAt *time.Time `json:"archived_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

func viewOf(o dbq.Org) View {
	return View{
		ID: o.ID, Name: o.Name, Slug: o.Slug, Timezone: o.Timezone, LocaleDefault: o.LocaleDefault,
		UploadMaxBytes: o.UploadMaxBytes, UploadTypes: o.UploadTypes, GradeEmailEnabled: o.GradeEmailEnabled,
		LogoFileID: o.LogoFileID, ArchivedAt: o.ArchivedAt, CreatedAt: o.CreatedAt,
	}
}

// Settings is the body of create (name, slug, timezone, locale_default) and
// of update (every field: the form sends the whole object).
type Settings struct {
	Name              string   `json:"name"`
	Slug              string   `json:"slug"`
	Timezone          string   `json:"timezone"`
	LocaleDefault     string   `json:"locale_default"`
	UploadMaxBytes    *int64   `json:"upload_max_bytes"`
	UploadTypes       []string `json:"upload_types"`
	GradeEmailEnabled bool     `json:"grade_email_enabled"`
}

func invalid(field, message string) error { return httpx.BadRequest("invalid_"+field, message) }

// normalize trims and validates s in place. Errors name the field in their
// code (invalid_name, invalid_slug, ...), so the form can show them inline.
func (s *Settings) normalize() error {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" || utf8.RuneCountInString(s.Name) > maxNameLen || strings.ContainsFunc(s.Name, unicode.IsControl) {
		return invalid("name", "name is required, at most 200 characters")
	}
	s.Slug = strings.ToLower(strings.TrimSpace(s.Slug))
	if !slugRe.MatchString(s.Slug) {
		return invalid("slug", "slug: lowercase letters, digits and inner hyphens, at most 63")
	}
	if s.Timezone == "" {
		s.Timezone = "Africa/Casablanca"
	}
	if !validTimezone(s.Timezone) {
		return invalid("timezone", "timezone must be an IANA zone such as Africa/Casablanca")
	}
	if s.LocaleDefault == "" {
		s.LocaleDefault = "fr"
	}
	if s.LocaleDefault != "fr" && s.LocaleDefault != "ar" {
		return invalid("locale_default", "locale_default must be fr or ar")
	}
	if s.UploadMaxBytes != nil && (*s.UploadMaxBytes < 1 || *s.UploadMaxBytes > MaxUploadBytes) {
		return invalid("upload_max_bytes", "upload_max_bytes must be between 1 byte and 1 GiB, or null")
	}
	if s.UploadTypes != nil {
		seen := make([]string, 0, len(s.UploadTypes))
		for _, t := range s.UploadTypes {
			t = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(t)), ".")
			if !uploadTypeRe.MatchString(t) {
				return invalid("upload_types", "upload_types are file extensions such as pdf or docx")
			}
			if !slices.Contains(seen, t) {
				seen = append(seen, t)
			}
		}
		if len(seen) == 0 || len(seen) > maxUploadTypes {
			return invalid("upload_types", "upload_types: 1 to 50 extensions, or null for the default")
		}
		s.UploadTypes = seen
	}
	return nil
}

// validTimezone accepts IANA zone names, not "Local" or a bare offset.
func validTimezone(tz string) bool {
	if tz == "Local" || len(tz) > 64 {
		return false
	}
	_, err := time.LoadLocation(tz)
	return err == nil
}

func pathID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

func actor(r *http.Request) auth.Actor {
	a, _ := auth.ActorFrom(r.Context())
	return a
}

// inTx runs fn in the actor's scope after the PlatformData check.
func (s *Service) inTx(ctx context.Context, a auth.Actor, act authz.Action, fn func(*dbq.Queries) error) error {
	if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, act); err != nil {
		return err
	}
	return db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error { return fn(dbq.New(tx)) })
}

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	return err
}

func slugTaken(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "orgs_slug_key" {
		return httpx.Conflict("slug_taken", "another org already uses this slug")
	}
	return err
}

type listResponse struct {
	Orgs []View `json:"orgs"`
	// Next is the cursor of the next page, empty on the last one.
	Next string `json:"next"`
}

// cursor encodes the keyset position of a row: its id and its name as
// stored (the query lowers it, like the sort key, so Go and Postgres never
// disagree on case folding).
func cursor(o dbq.Org) string {
	return base64.RawURLEncoding.EncodeToString([]byte(o.ID.String() + o.Name))
}

func parseCursor(c string) (*uuid.UUID, *string, error) {
	if c == "" {
		return nil, nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil || len(b) < 36 {
		return nil, nil, httpx.BadRequest("bad_cursor", "invalid cursor")
	}
	id, err := uuid.Parse(string(b[:36]))
	if err != nil {
		return nil, nil, httpx.BadRequest("bad_cursor", "invalid cursor")
	}
	name := string(b[36:])
	return &id, &name, nil
}

// HandleList answers GET /app/admin/orgs?status=active|archived|all&cursor=&limit=.
func (s *Service) HandleList(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	status := q.Get("status")
	if status == "" {
		status = "active"
	}
	if status != "active" && status != "archived" && status != "all" {
		return httpx.BadRequest("bad_status", "status must be active, archived or all")
	}
	limit := PageSize
	if l := q.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > PageSize {
			return httpx.BadRequest("bad_limit", "limit must be between 1 and 50")
		}
		limit = n
	}
	afterID, afterName, err := parseCursor(q.Get("cursor"))
	if err != nil {
		return err
	}
	var rows []dbq.Org
	err = s.inTx(r.Context(), actor(r), authz.Read, func(qq *dbq.Queries) error {
		// One extra row tells whether there is a next page.
		rows, err = qq.ListOrgs(r.Context(), dbq.ListOrgsParams{Status: status, AfterID: afterID, AfterName: afterName, Lim: int32(limit + 1)})
		return err
	})
	if err != nil {
		return err
	}
	resp := listResponse{Orgs: make([]View, 0, min(len(rows), limit))}
	for i, o := range rows {
		if i == limit {
			resp.Next = cursor(rows[i-1])
			break
		}
		resp.Orgs = append(resp.Orgs, viewOf(o))
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, resp)
}

// HandleCreate answers POST /app/admin/orgs {name, slug, timezone?, locale_default?}.
func (s *Service) HandleCreate(w http.ResponseWriter, r *http.Request) error {
	var in Settings
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	// Overrides start at the defaults; they are set later in the settings form.
	in.UploadMaxBytes, in.UploadTypes = nil, nil
	if err := in.normalize(); err != nil {
		return err
	}
	a := actor(r)
	var org dbq.Org
	err := s.inTx(r.Context(), a, authz.Create, func(q *dbq.Queries) error {
		var err error
		org, err = q.CreateOrg(r.Context(), dbq.CreateOrgParams{
			ID: db.NewID(), Name: in.Name, Slug: in.Slug, Timezone: in.Timezone, LocaleDefault: in.LocaleDefault,
		})
		if err != nil {
			return slugTaken(err)
		}
		return audit.Org(r.Context(), q, a, org.ID, "org.created", "org", org.ID, nil)
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]View{"org": viewOf(org)})
}

// HandleGet answers GET /app/admin/orgs/{id}.
func (s *Service) HandleGet(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var org dbq.Org
	err = s.inTx(r.Context(), actor(r), authz.Read, func(q *dbq.Queries) error {
		org, err = q.GetOrg(r.Context(), id)
		return notFoundIfNoRows(err)
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]View{"org": viewOf(org)})
}

// changedFields lists the settings that differ between before and after, for
// the audit row (names only).
func changedFields(before dbq.Org, after Settings) []string {
	var out []string
	add := func(changed bool, name string) {
		if changed {
			out = append(out, name)
		}
	}
	add(before.Name != after.Name, "name")
	add(before.Slug != after.Slug, "slug")
	add(before.Timezone != after.Timezone, "timezone")
	add(before.LocaleDefault != after.LocaleDefault, "locale_default")
	add((before.UploadMaxBytes == nil) != (after.UploadMaxBytes == nil) ||
		(before.UploadMaxBytes != nil && *before.UploadMaxBytes != *after.UploadMaxBytes), "upload_max_bytes")
	add((before.UploadTypes == nil) != (after.UploadTypes == nil) || !slices.Equal(before.UploadTypes, after.UploadTypes), "upload_types")
	add(before.GradeEmailEnabled != after.GradeEmailEnabled, "grade_email_enabled")
	return out
}

// HandleUpdate answers PUT /app/admin/orgs/{id} with the whole settings object.
// An archived org can still be edited (e.g. to fix its name before restoring it).
func (s *Service) HandleUpdate(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in Settings
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := in.normalize(); err != nil {
		return err
	}
	a := actor(r)
	var org dbq.Org
	err = s.inTx(r.Context(), a, authz.Update, func(q *dbq.Queries) error {
		before, err := q.GetOrgForUpdate(r.Context(), id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		fields := changedFields(before, in)
		if len(fields) == 0 {
			org = before
			return nil
		}
		org, err = q.UpdateOrgSettings(r.Context(), dbq.UpdateOrgSettingsParams{
			ID: id, Name: in.Name, Slug: in.Slug, Timezone: in.Timezone, LocaleDefault: in.LocaleDefault,
			UploadMaxBytes: in.UploadMaxBytes, UploadTypes: in.UploadTypes, GradeEmailEnabled: in.GradeEmailEnabled,
		})
		if err != nil {
			return slugTaken(err)
		}
		return audit.Org(r.Context(), q, a, id, "org.updated", "org", id, map[string]any{"fields": fields})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"org": viewOf(org)})
}

// handleSetArchived answers POST /app/admin/orgs/{id}/archive and /unarchive.
// Both are idempotent: repeating one changes nothing and writes no audit row.
func (s *Service) handleSetArchived(archived bool) httpx.HandlerFunc {
	action := "org.unarchived"
	if archived {
		action = "org.archived"
	}
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		a := actor(r)
		var org dbq.Org
		err = s.inTx(r.Context(), a, authz.Update, func(q *dbq.Queries) error {
			before, err := q.GetOrgForUpdate(r.Context(), id)
			if err != nil {
				return notFoundIfNoRows(err)
			}
			if (before.ArchivedAt != nil) == archived {
				org = before
				return nil
			}
			if org, err = q.SetOrgArchived(r.Context(), dbq.SetOrgArchivedParams{ID: id, Archived: archived}); err != nil {
				return err
			}
			return audit.Org(r.Context(), q, a, id, action, "org", id, nil)
		})
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]View{"org": viewOf(org)})
	}
}

// orgTx runs fn in the admin's scope for org id (app.org_id set, so the org's
// files are visible and writable), after the PlatformData check.
func (s *Service) orgTx(ctx context.Context, a auth.Actor, id uuid.UUID, act authz.Action, fn func(*dbq.Queries) error) error {
	if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, act); err != nil {
		return err
	}
	scope := db.Scope{OrgID: id, AccountID: a.AccountID, Role: db.RolePlatformAdmin, ReadOnly: !act.IsWrite()}
	return db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error { return fn(dbq.New(tx)) })
}

type logoRequest struct {
	FileID uuid.UUID `json:"file_id"`
}

// HandleSetLogo answers PUT /app/admin/orgs/{id}/logo {file_id}: file_id is an
// org_logo file of this org (POST /app/files) whose upload is done. The file
// is checked in the bucket on first use, gains a reference and the previous
// logo loses one. Setting the current logo again changes nothing.
func (s *Service) HandleSetLogo(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in logoRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	a := actor(r)
	var f dbq.File
	err = s.orgTx(r.Context(), a, id, authz.Read, func(q *dbq.Queries) error {
		o, err := q.GetOrg(r.Context(), id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if o.ArchivedAt != nil {
			return files.ErrOrgArchived
		}
		f, err = q.GetOrgFile(r.Context(), dbq.GetOrgFileParams{ID: in.FileID, OrgID: &id})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && f.Purpose != files.PurposeOrgLogo) {
			return httpx.BadRequest("invalid_file_id", "file_id is not a logo uploaded for this org")
		}
		return err
	})
	if err != nil {
		return err
	}
	// Outside the transactions: a round trip to the bucket.
	if err := s.files.CheckUploaded(r.Context(), f); err != nil {
		return err
	}
	var org dbq.Org
	err = s.orgTx(r.Context(), a, id, authz.Update, func(q *dbq.Queries) error {
		before, err := q.GetOrgForUpdate(r.Context(), id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if before.ArchivedAt != nil { // archived since the check above
			return files.ErrOrgArchived
		}
		if before.LogoFileID != nil && *before.LogoFileID == f.ID {
			org = before
			return nil
		}
		if err := q.MarkFileUploaded(r.Context(), dbq.MarkFileUploadedParams{ID: f.ID, OrgID: &id}); err != nil {
			return err
		}
		if err := addRef(r.Context(), q, f.ID, id, 1); err != nil {
			return err
		}
		if before.LogoFileID != nil {
			if err := addRef(r.Context(), q, *before.LogoFileID, id, -1); err != nil {
				return err
			}
		}
		if org, err = q.SetOrgLogo(r.Context(), dbq.SetOrgLogoParams{ID: id, LogoFileID: &f.ID}); err != nil {
			return err
		}
		return audit.Org(r.Context(), q, a, id, "org.logo_set", "org", id, map[string]any{"file_id": f.ID})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"org": viewOf(org)})
}

// HandleRemoveLogo answers DELETE /app/admin/orgs/{id}/logo; idempotent (a
// repeat changes nothing and is not audited). The file stays in the bucket
// with one reference less.
func (s *Service) HandleRemoveLogo(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	a := actor(r)
	var org dbq.Org
	err = s.orgTx(r.Context(), a, id, authz.Update, func(q *dbq.Queries) error {
		before, err := q.GetOrgForUpdate(r.Context(), id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if before.LogoFileID == nil {
			org = before
			return nil
		}
		if err := addRef(r.Context(), q, *before.LogoFileID, id, -1); err != nil {
			return err
		}
		if org, err = q.SetOrgLogo(r.Context(), dbq.SetOrgLogoParams{ID: id}); err != nil {
			return err
		}
		return audit.Org(r.Context(), q, a, id, "org.logo_removed", "org", id, map[string]any{"file_id": *before.LogoFileID})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"org": viewOf(org)})
}

// addRef moves an org file's reference count by delta; the file must be an
// uploaded file of the org.
func addRef(ctx context.Context, q *dbq.Queries, file, org uuid.UUID, delta int32) error {
	n, err := q.AddOrgFileRef(ctx, dbq.AddOrgFileRefParams{ID: file, OrgID: &org, Delta: delta})
	if err == nil && n != 1 {
		err = fmt.Errorf("orgs: file %s of org %s: reference not updated", file, org)
	}
	return err
}
