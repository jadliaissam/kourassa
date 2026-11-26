package phd

// Publications and conferences of PhD records (M13-T04a).
// Spec: docs/specs/phd.md "Publications and conferences (M13-T04a)".

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

const (
	// MaxDeliverables bounds how many publications and conferences one PhD
	// record can hold.
	MaxDeliverables = 100

	maxDeliverableTitle   = 300
	maxDeliverableVenue   = 300
	maxDeliverableAuthors = 2000
	maxDeliverableNotes   = 10000
	maxDoiOrURL           = 500
	minDeliverableYear    = 1990
	maxDeliverableYear    = 2100

	roleSupervisor = "supervisor"
	roleStudent    = "student"
)

// DeliverableKinds are the supported publication and conference kinds.
var DeliverableKinds = []string{"journal", "conference", "book_chapter", "patent"}

// DeliverableStatuses are the supported publication statuses.
var DeliverableStatuses = []string{"draft", "submitted", "accepted", "published"}

var doiRe = regexp.MustCompile(`^10\.[0-9]{4,9}/\S+$`)

// Deliverable is a publication or conference entry as the API returns it.
type Deliverable struct {
	ID            uuid.UUID `json:"id"`
	PhdID         uuid.UUID `json:"phd_id"`
	Kind          string    `json:"kind"`
	Title         string    `json:"title"`
	Venue         string    `json:"venue"`
	Year          *int      `json:"year"`
	Status        string    `json:"status"`
	DoiOrURL      string    `json:"doi_or_url"`
	AuthorsText   string    `json:"authors_text"`
	NotesMD       string    `json:"notes_md"`
	CreatedByRole string    `json:"created_by_role"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func deliverableView(d dbq.PhdDeliverable) Deliverable {
	var year *int
	if d.Year != nil {
		y := int(*d.Year)
		year = &y
	}
	return Deliverable{
		ID:            d.ID,
		PhdID:         d.PhdID,
		Kind:          d.Kind,
		Title:         d.Title,
		Venue:         d.Venue,
		Year:          year,
		Status:        d.Status,
		DoiOrURL:      d.DoiOrUrl,
		AuthorsText:   d.AuthorsText,
		NotesMD:       d.NotesMd,
		CreatedByRole: d.CreatedByRole,
		CreatedAt:     d.CreatedAt,
		UpdatedAt:     d.UpdatedAt,
	}
}

var errInvalidDoiOrURL = httpx.BadRequest("invalid_doi_or_url", "doi_or_url must be a DOI such as 10.1000/xyz or an http(s) URL")

// validateDoiOrURL accepts "" (none), a DOI ("10.<registrant>/<suffix>",
// an optional "doi:" prefix is dropped) or an absolute http(s) URL with a
// host and no user info. Any other scheme (javascript:, data:, ...) is refused.
func validateDoiOrURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if utf8.RuneCountInString(s) > maxDoiOrURL || strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	}) {
		return "", errInvalidDoiOrURL
	}
	if len(s) > 4 && strings.EqualFold(s[:4], "doi:") {
		s = s[4:]
	}
	if doiRe.MatchString(s) {
		return s, nil
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Opaque != "" {
		return "", errInvalidDoiOrURL
	}
	if lower := strings.ToLower(s); !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return "", errInvalidDoiOrURL
	}
	return s, nil
}

func validateDeliverableYear(y *int) (*int16, error) {
	if y == nil {
		return nil, nil
	}
	if *y < minDeliverableYear || *y > maxDeliverableYear {
		return nil, httpx.BadRequest("invalid_year", "year must be between 1990 and 2100")
	}
	v := int16(*y)
	return &v, nil
}

func validateDeliverableKind(k *string) (string, error) {
	if k == nil || !slices.Contains(DeliverableKinds, *k) {
		return "", httpx.BadRequest("invalid_kind", "kind must be journal, conference, book_chapter or patent")
	}
	return *k, nil
}

func validateDeliverableStatus(s *string) (string, error) {
	if s == nil || !slices.Contains(DeliverableStatuses, *s) {
		return "", httpx.BadRequest("invalid_status", "status must be draft, submitted, accepted or published")
	}
	return *s, nil
}

func validateDeliverableTitle(s *string) (string, error) {
	msg := "a title of 1 to 300 characters is required"
	if s == nil {
		return "", httpx.BadRequest("invalid_title", msg)
	}
	return validateLine(*s, true, maxDeliverableTitle, "invalid_title", msg)
}

// strOrEmpty reads an optional string field where null clears it.
func strOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// deliverableInput is the create and patch body. Omitted fields keep their
// value on PATCH; venue, year, doi_or_url, authors_text and notes_md accept
// null (or "") to clear them.
type deliverableInput struct {
	Kind        opt[string] `json:"kind"`
	Title       opt[string] `json:"title"`
	Venue       opt[string] `json:"venue"`
	Year        opt[int]    `json:"year"`
	Status      opt[string] `json:"status"`
	DoiOrURL    opt[string] `json:"doi_or_url"`
	AuthorsText opt[string] `json:"authors_text"`
	NotesMD     opt[string] `json:"notes_md"`
}

// apply validates the set fields of in onto d. On create every required
// field must be present (kind, title); status defaults to draft.
func (in deliverableInput) apply(d dbq.PhdDeliverable, create bool) (dbq.PhdDeliverable, error) {
	var err error
	if in.Kind.Set || create {
		if d.Kind, err = validateDeliverableKind(in.Kind.Val); err != nil {
			return d, err
		}
	}
	if in.Title.Set || create {
		if d.Title, err = validateDeliverableTitle(in.Title.Val); err != nil {
			return d, err
		}
	}
	if in.Venue.Set {
		if d.Venue, err = validateLine(strOrEmpty(in.Venue.Val), false, maxDeliverableVenue, "invalid_venue", "venue has at most 300 characters"); err != nil {
			return d, err
		}
	}
	if in.Year.Set {
		if d.Year, err = validateDeliverableYear(in.Year.Val); err != nil {
			return d, err
		}
	}
	if in.Status.Set {
		if d.Status, err = validateDeliverableStatus(in.Status.Val); err != nil {
			return d, err
		}
	} else if create {
		d.Status = "draft"
	}
	if in.DoiOrURL.Set {
		if d.DoiOrUrl, err = validateDoiOrURL(strOrEmpty(in.DoiOrURL.Val)); err != nil {
			return d, err
		}
	}
	if in.AuthorsText.Set {
		if d.AuthorsText, err = validateLine(strOrEmpty(in.AuthorsText.Val), false, maxDeliverableAuthors, "invalid_authors", "authors_text has at most 2000 characters"); err != nil {
			return d, err
		}
	}
	if in.NotesMD.Set {
		if d.NotesMd, err = validateMarkdownCode(strOrEmpty(in.NotesMD.Val), maxDeliverableNotes, "invalid_notes", "notes_md has at most 10000 characters"); err != nil {
			return d, err
		}
	}
	return d, nil
}

func changedDeliverableFields(a, b dbq.PhdDeliverable) []string {
	var out []string
	if a.Kind != b.Kind {
		out = append(out, "kind")
	}
	if a.Title != b.Title {
		out = append(out, "title")
	}
	if a.Venue != b.Venue {
		out = append(out, "venue")
	}
	if (a.Year == nil) != (b.Year == nil) || (a.Year != nil && *a.Year != *b.Year) {
		out = append(out, "year")
	}
	if a.Status != b.Status {
		out = append(out, "status")
	}
	if a.DoiOrUrl != b.DoiOrUrl {
		out = append(out, "doi_or_url")
	}
	if a.AuthorsText != b.AuthorsText {
		out = append(out, "authors_text")
	}
	if a.NotesMd != b.NotesMd {
		out = append(out, "notes_md")
	}
	return out
}

func writeDeliverableList(ctx context.Context, w http.ResponseWriter, q *dbq.Queries, phdID, orgID uuid.UUID) error {
	rows, err := q.ListPhdDeliverables(ctx, dbq.ListPhdDeliverablesParams{PhdID: phdID, OrgID: orgID, Lim: MaxDeliverables})
	if err != nil {
		return err
	}
	out := make([]Deliverable, 0, len(rows))
	for _, r := range rows {
		out = append(out, deliverableView(r))
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Deliverable{"deliverables": out})
}

// deliverableTarget is the PhD record a deliverable write applies to.
type deliverableTarget struct {
	ID, OrgID, SupervisorID, StudentID uuid.UUID
	Title                              string
	// Role is the caller's party: supervisor or student.
	Role string
}

func notifyDeliverableEvent(ctx context.Context, q *dbq.Queries, t deliverableTarget, actorID uuid.UUID, d dbq.PhdDeliverable, event string) error {
	return notifyParticipants(ctx, q, t.OrgID, t.ID, t.SupervisorID, t.StudentID, actorID,
		// A student write is refused unless the supervisor is active; the
		// supervisor never notifies themself.
		t.Role == roleStudent, notify.PhdDeliverable, map[string]any{
			"phd":               t.ID,
			"phd_title":         t.Title,
			"deliverable":       d.ID,
			"deliverable_title": d.Title,
			"kind":              d.Kind,
			"status":            d.Status,
			"event":             event,
		})
}

func (s *Service) lockSupervisorDeliverableTarget(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID, archivedMsg string) (deliverableTarget, error) {
	rec, err := s.lockWritableSupervisorPhd(ctx, q, id, a.ActiveOrgID, a.AccountID, archivedMsg)
	if err != nil {
		return deliverableTarget{}, err
	}
	return deliverableTarget{ID: rec.ID, OrgID: rec.OrgID, SupervisorID: rec.SupervisorID, StudentID: rec.StudentID, Title: rec.Title, Role: roleSupervisor}, nil
}

func lockStudentDeliverableTarget(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID) (deliverableTarget, error) {
	rec, err := q.GetMyPhdRecordForUpdate(ctx, dbq.GetMyPhdRecordForUpdateParams{ID: id, OrgID: a.ActiveOrgID, StudentID: a.AccountID})
	if err != nil {
		return deliverableTarget{}, notFoundIfNoRows(err)
	}
	if reason := ReadOnlyReason(rec.State, rec.OrgArchivedAt, rec.MembershipStatus, rec.SupervisorStatus); reason != "" {
		return deliverableTarget{}, httpx.Conflict(reason, "this PhD record is read-only")
	}
	return deliverableTarget{ID: rec.ID, OrgID: rec.OrgID, SupervisorID: rec.SupervisorID, StudentID: rec.StudentID, Title: rec.Title, Role: roleStudent}, nil
}

func (s *Service) createDeliverableIn(ctx context.Context, w http.ResponseWriter, q *dbq.Queries, a auth.Actor, t deliverableTarget, in deliverableInput) error {
	d, err := in.apply(dbq.PhdDeliverable{}, true)
	if err != nil {
		return err
	}
	n, err := q.CountPhdDeliverables(ctx, dbq.CountPhdDeliverablesParams{PhdID: t.ID, OrgID: t.OrgID})
	if err != nil {
		return err
	}
	if n >= MaxDeliverables {
		return httpx.Conflict("deliverable_limit", "a PhD record has at most 100 publications and conferences")
	}
	d, err = q.CreatePhdDeliverable(ctx, dbq.CreatePhdDeliverableParams{
		ID:            db.NewID(),
		OrgID:         t.OrgID,
		PhdID:         t.ID,
		Kind:          d.Kind,
		Title:         d.Title,
		Venue:         d.Venue,
		Year:          d.Year,
		Status:        d.Status,
		DoiOrUrl:      d.DoiOrUrl,
		AuthorsText:   d.AuthorsText,
		NotesMd:       d.NotesMd,
		CreatedByRole: t.Role,
	})
	if err != nil {
		return err
	}
	if err := q.TouchPhdRecordUpdated(ctx, dbq.TouchPhdRecordUpdatedParams{ID: t.ID, OrgID: t.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, t.OrgID, "phd.deliverable_created", "phd", t.ID, map[string]any{
		"deliverable": d.ID,
		"kind":        d.Kind,
		"status":      d.Status,
		"by":          t.Role,
	}); err != nil {
		return err
	}
	if err := notifyDeliverableEvent(ctx, q, t, a.AccountID, d, "created"); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Deliverable{"deliverable": deliverableView(d)})
}

func (s *Service) patchDeliverableIn(ctx context.Context, w http.ResponseWriter, q *dbq.Queries, a auth.Actor, t deliverableTarget, deliverableID uuid.UUID, in deliverableInput) error {
	before, err := q.GetPhdDeliverableForUpdate(ctx, dbq.GetPhdDeliverableForUpdateParams{ID: deliverableID, PhdID: t.ID, OrgID: t.OrgID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	next, err := in.apply(before, false)
	if err != nil {
		return err
	}
	fields := changedDeliverableFields(before, next)
	if len(fields) == 0 {
		return httpx.JSON(w, http.StatusOK, map[string]Deliverable{"deliverable": deliverableView(before)})
	}
	updated, err := q.UpdatePhdDeliverable(ctx, dbq.UpdatePhdDeliverableParams{
		Kind:        next.Kind,
		Title:       next.Title,
		Venue:       next.Venue,
		Year:        next.Year,
		Status:      next.Status,
		DoiOrUrl:    next.DoiOrUrl,
		AuthorsText: next.AuthorsText,
		NotesMd:     next.NotesMd,
		ID:          before.ID,
		PhdID:       t.ID,
		OrgID:       t.OrgID,
	})
	if err != nil {
		return err
	}
	if err := q.TouchPhdRecordUpdated(ctx, dbq.TouchPhdRecordUpdatedParams{ID: t.ID, OrgID: t.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, t.OrgID, "phd.deliverable_updated", "phd", t.ID, map[string]any{
		"deliverable": updated.ID,
		"fields":      fields,
		"status":      updated.Status,
		"by":          t.Role,
	}); err != nil {
		return err
	}
	if before.Status != updated.Status {
		if err := notifyDeliverableEvent(ctx, q, t, a.AccountID, updated, "status_changed"); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Deliverable{"deliverable": deliverableView(updated)})
}

// deleteDeliverableIn deletes an entry the caller's party added: the
// supervisor deletes supervisor entries, the student deletes student
// entries (403 not_author otherwise), so neither party can erase the
// other's record of a publication.
func (s *Service) deleteDeliverableIn(ctx context.Context, w http.ResponseWriter, q *dbq.Queries, a auth.Actor, t deliverableTarget, deliverableID uuid.UUID) error {
	d, err := q.GetPhdDeliverableForUpdate(ctx, dbq.GetPhdDeliverableForUpdateParams{ID: deliverableID, PhdID: t.ID, OrgID: t.OrgID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if d.CreatedByRole != t.Role {
		return httpx.Forbidden("not_author")
	}
	n, err := q.DeletePhdDeliverable(ctx, dbq.DeletePhdDeliverableParams{ID: d.ID, PhdID: t.ID, OrgID: t.OrgID, CreatedByRole: t.Role})
	if err != nil {
		return err
	}
	if n != 1 {
		return httpx.NotFound("not_found")
	}
	if err := q.TouchPhdRecordUpdated(ctx, dbq.TouchPhdRecordUpdatedParams{ID: t.ID, OrgID: t.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, t.OrgID, "phd.deliverable_deleted", "phd", t.ID, map[string]any{
		"deliverable": d.ID,
		"kind":        d.Kind,
		"by":          t.Role,
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func decodeDeliverableInput(w http.ResponseWriter, r *http.Request) (deliverableInput, error) {
	var in deliverableInput
	err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody)
	return in, err
}

// listDeliverables answers GET /app/phd/{id}/deliverables (supervisor or linked co-supervisor).
func (s *Service) listDeliverables(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	if err := professorPhdAccess(ctx, q, a, id); err != nil {
		return err
	}
	return writeDeliverableList(ctx, w, q, id, a.ActiveOrgID)
}

// createDeliverable answers POST /app/phd/{id}/deliverables (supervisor only).
func (s *Service) createDeliverable(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	in, err := decodeDeliverableInput(w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	t, err := s.lockSupervisorDeliverableTarget(ctx, q, a, id, "unarchive this PhD record before adding publications")
	if err != nil {
		return err
	}
	return s.createDeliverableIn(ctx, w, q, a, t, in)
}

// patchDeliverable answers PATCH /app/phd/{id}/deliverables/{deliverableId} (supervisor only).
func (s *Service) patchDeliverable(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	did, err := pathUUID(r, "deliverableId")
	if err != nil {
		return err
	}
	in, err := decodeDeliverableInput(w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	t, err := s.lockSupervisorDeliverableTarget(ctx, q, a, id, "unarchive this PhD record before editing publications")
	if err != nil {
		return err
	}
	return s.patchDeliverableIn(ctx, w, q, a, t, did, in)
}

// deleteDeliverable answers DELETE /app/phd/{id}/deliverables/{deliverableId} (supervisor only).
func (s *Service) deleteDeliverable(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	did, err := pathUUID(r, "deliverableId")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	t, err := s.lockSupervisorDeliverableTarget(ctx, q, a, id, "unarchive this PhD record before deleting publications")
	if err != nil {
		return err
	}
	return s.deleteDeliverableIn(ctx, w, q, a, t, did)
}

// listMyDeliverables answers GET /app/me/phd/{id}/deliverables for the linked PhD student.
func (s *Service) listMyDeliverables(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	if _, err := q.GetMyPhdRecord(ctx, dbq.GetMyPhdRecordParams{ID: id, OrgID: a.ActiveOrgID, StudentID: a.AccountID}); err != nil {
		return notFoundIfNoRows(err)
	}
	return writeDeliverableList(ctx, w, q, id, a.ActiveOrgID)
}

// createMyDeliverable answers POST /app/me/phd/{id}/deliverables for the linked PhD student.
func (s *Service) createMyDeliverable(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	in, err := decodeDeliverableInput(w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	t, err := lockStudentDeliverableTarget(ctx, q, a, id)
	if err != nil {
		return err
	}
	return s.createDeliverableIn(ctx, w, q, a, t, in)
}

// patchMyDeliverable answers PATCH /app/me/phd/{id}/deliverables/{deliverableId}
// for the linked PhD student (any entry of the record).
func (s *Service) patchMyDeliverable(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	did, err := pathUUID(r, "deliverableId")
	if err != nil {
		return err
	}
	in, err := decodeDeliverableInput(w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	t, err := lockStudentDeliverableTarget(ctx, q, a, id)
	if err != nil {
		return err
	}
	return s.patchDeliverableIn(ctx, w, q, a, t, did, in)
}

// deleteMyDeliverable answers DELETE /app/me/phd/{id}/deliverables/{deliverableId}
// for the linked PhD student (own entries only).
func (s *Service) deleteMyDeliverable(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	did, err := pathUUID(r, "deliverableId")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	t, err := lockStudentDeliverableTarget(ctx, q, a, id)
	if err != nil {
		return err
	}
	return s.deleteDeliverableIn(ctx, w, q, a, t, did)
}
