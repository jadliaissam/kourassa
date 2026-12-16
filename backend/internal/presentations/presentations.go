// Package presentations serves the student presentations of a class
// (PR-T01s, docs/plans/PRESENTATIONS.md). The class's professor creates
// presentations, assigns active students to each one (a group), defines its
// mark categories (a name, a maximum), marks each assigned student per
// category and publishes the marks; the students assigned to a presentation
// read it, set its status (a motif for cancelled and excused) and upload
// resources through the file pipeline (purpose presentation_resource).
// Dated presentations reach the calendars and the iCal feed
// (internal/calendar). Spec: docs/specs/presentations.md.
package presentations

import (
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	// MaxPresentations bounds a class's presentations.
	MaxPresentations = 200
	// MaxAssignees bounds a presentation's group.
	MaxAssignees = 20
	// MaxCategories bounds a presentation's mark categories.
	MaxCategories = 20
	// MaxResources bounds a presentation's resources.
	MaxResources = 20

	maxTitle        = 200
	maxDescription  = 5000
	maxRoom         = 120
	maxCategoryName = 100
	maxMotif        = 500
	maxDuration     = 600
	maxPoints       = 1000
	localLayout     = "2006-01-02T15:04"
	// bodyLimit caps a write's JSON body (a marks grid of 400 cells, a
	// 5,000-character description).
	bodyLimit = 256 << 10
)

// The statuses. cancelled and excused carry a motif.
const (
	InProgress     = "in_progress"
	ReadyToPresent = "ready_to_present"
	Done           = "done"
	Cancelled      = "cancelled"
	Excused        = "excused"
)

var statuses = []string{InProgress, ReadyToPresent, Done, Cancelled, Excused}

// needsMotif reports whether status carries a motif.
func needsMotif(status string) bool { return status == Cancelled || status == Excused }

// uploadsOpen reports whether the assigned students may upload or remove
// resources: before a closing status, or when the professor reopened them.
func uploadsOpen(status string, reopened bool) bool {
	return status == InProgress || status == ReadyToPresent || reopened
}

// Service serves the presentation routes on the request pool.
type Service struct {
	pool  *pgxpool.Pool
	files *files.Service // nil: file storage not configured (resources refused)
	now   func() time.Time
}

// New returns a Service.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// WithFiles sets the files service resources are checked and served with.
func (s *Service) WithFiles(fs *files.Service) *Service { s.files = fs; return s }

// WithClock sets the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Routes registers the professor's and the students' routes.
func (s *Service) Routes(reg *authz.Registry) {
	base := "/app/classes/{id}/presentations"
	reg.Handle("GET "+base, authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST "+base, authz.Professor, s.run(authz.Create, s.create))
	reg.Handle("GET "+base+"/{pid}", authz.Professor, s.run(authz.Read, s.get))
	reg.Handle("PUT "+base+"/{pid}", authz.Professor, s.run(authz.Update, s.update))
	reg.Handle("DELETE "+base+"/{pid}", authz.Professor, s.run(authz.Delete, s.delete))
	reg.Handle("PUT "+base+"/{pid}/assignees", authz.Professor, s.run(authz.Update, s.setAssignees))
	reg.Handle("PUT "+base+"/{pid}/categories", authz.Professor, s.run(authz.Update, s.setCategories))
	reg.Handle("PUT "+base+"/{pid}/marks", authz.Professor, s.run(authz.Update, s.setMarks))
	reg.Handle("POST "+base+"/{pid}/marks/publish", authz.Professor, s.run(authz.Update, s.publish))
	reg.Handle("DELETE "+base+"/{pid}/marks/publish", authz.Professor, s.run(authz.Update, s.publish))
	reg.Handle("PUT "+base+"/{pid}/status", authz.Professor, s.run(authz.Update, s.setStatus))
	reg.Handle("PUT "+base+"/{pid}/uploads", authz.Professor, s.run(authz.Update, s.setUploads))
	reg.Handle("PUT "+base+"/{pid}/gradebook", authz.Professor, s.run(authz.Update, s.setGradebook))
	reg.Handle("DELETE "+base+"/{pid}/gradebook", authz.Professor, s.run(authz.Update, s.removeGradebook))
	reg.Handle("POST "+base+"/{pid}/resources", authz.Professor, s.addResource)
	reg.Handle("GET "+base+"/{pid}/resources/{rid}", authz.Professor, s.run(authz.Read, s.download))
	reg.Handle("DELETE "+base+"/{pid}/resources/{rid}", authz.Professor, s.run(authz.Update, s.removeResource))

	me := "/app/me/classes/{id}/presentations"
	reg.Handle("GET "+me, authz.Student, s.run(authz.Read, s.mine))
	reg.Handle("GET "+me+"/{pid}", authz.Student, s.run(authz.Read, s.myOne))
	reg.Handle("PUT "+me+"/{pid}/status", authz.Student, s.run(authz.Update, s.myStatus))
	reg.Handle("POST "+me+"/{pid}/resources", authz.Student, s.myAddResource)
	reg.Handle("GET "+me+"/{pid}/resources/{rid}", authz.Student, s.run(authz.Read, s.myDownload))
	reg.Handle("DELETE "+me+"/{pid}/resources/{rid}", authz.Student, s.run(authz.Update, s.myRemoveResource))
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error

// run checks the actor works in an active org (writes refused under
// impersonation), then runs h in its scope, read-only for reads.
func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		scope := a.Scope()
		scope.ReadOnly = scope.ReadOnly || !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, dbq.New(tx)) })
	}
}

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

func noRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	return err
}

// ---- Views ----

// Assignee is a member of a presentation's group.
type Assignee struct {
	MemberID uuid.UUID `json:"member_id"`
	Name     string    `json:"name"`
	// Status is the membership's (active, removed) in the professor's
	// answer; a student sees the active members only, without it.
	Status string `json:"status,omitempty"`
	// Me marks the student's own entry (a student's answer only).
	Me bool `json:"me,omitempty"`
}

// Category is a mark category: a criterion with its maximum.
type Category struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	MaxPoints float64   `json:"max_points"`
}

// Mark is one student's mark in one category.
type Mark struct {
	MemberID   uuid.UUID `json:"member_id"`
	CategoryID uuid.UUID `json:"category_id"`
	Value      float64   `json:"value"`
}

// Total is one student's sum over the marked categories (null: none
// marked) out of the presentation's MaxTotal.
type Total struct {
	MemberID uuid.UUID `json:"member_id"`
	Total    *float64  `json:"total"`
	Marked   int       `json:"marked"`
}

// Resource is an uploaded file of a presentation.
type Resource struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Mime string    `json:"mime"`
	Size int64     `json:"size"`
	// UploadedBy is the uploader's shown name.
	UploadedBy string `json:"uploaded_by"`
	// ByProfessor: uploaded by the class's professor.
	ByProfessor bool `json:"by_professor"`
	// Mine: uploaded by the reading student (a student may remove only
	// their own); always false for the professor.
	Mine      bool      `json:"mine"`
	CreatedAt time.Time `json:"created_at"`
	// URL is the download route (a 302 to a signed URL).
	URL string `json:"url"`
}

// Presentation is a presentation as the routes answer it. A student reads
// only the presentations they are assigned to; their marks and total only
// once published, never a classmate's.
type Presentation struct {
	ID              uuid.UUID  `json:"id"`
	ClassID         uuid.UUID  `json:"class_id"`
	Title           string     `json:"title"`
	Description     string     `json:"description"`
	ScheduledAt     *time.Time `json:"scheduled_at"`
	DurationMinutes *int16     `json:"duration_minutes"`
	Room            *string    `json:"room"`
	// Timezone is the org's zone (dates are entered in it).
	Timezone        string    `json:"timezone"`
	Status          string    `json:"status"`
	Motif           *string   `json:"motif"`
	StatusChangedAt time.Time `json:"status_changed_at"`
	// UploadsOpen: the assigned students may upload and remove resources.
	UploadsOpen bool `json:"uploads_open"`
	// UploadsReopened: the professor reopened the uploads of a closed status.
	UploadsReopened  bool       `json:"uploads_reopened"`
	MarksPublishedAt *time.Time `json:"marks_published_at"`
	Assignees        []Assignee `json:"assignees"`
	Categories       []Category `json:"categories"`
	MaxTotal         float64    `json:"max_total"`
	Marks            []Mark     `json:"marks"`
	Totals           []Total    `json:"totals"`
	Resources        []Resource `json:"resources"`
	// Gradebook: the gradebook column the presentation feeds (PR-T05); null:
	// none. The professor's answer only.
	Gradebook *GradeLink `json:"gradebook"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// row is a presentation's stored fields (either list query).
type row struct {
	p      Presentation
	member uuid.UUID  // the reading student's membership
	column *uuid.UUID // the gradebook column it feeds (the professor's list)
}

func fromList(x dbq.ListPresentationsRow) row {
	return row{p: Presentation{ID: x.ID, ClassID: x.ClassID, Title: x.Title, Description: x.Description, ScheduledAt: x.ScheduledAt,
		DurationMinutes: x.DurationMinutes, Room: x.Room, Status: x.Status, Motif: x.StatusMotif, StatusChangedAt: x.StatusChangedAt,
		UploadsReopened: x.UploadsReopened, MarksPublishedAt: x.MarksPublishedAt, CreatedAt: x.CreatedAt, UpdatedAt: x.UpdatedAt}, column: x.AssessmentID}
}

func fromMine(x dbq.MyPresentationsRow) row {
	return row{p: Presentation{ID: x.ID, ClassID: x.ClassID, Title: x.Title, Description: x.Description, ScheduledAt: x.ScheduledAt,
		DurationMinutes: x.DurationMinutes, Room: x.Room, Status: x.Status, Motif: x.StatusMotif, StatusChangedAt: x.StatusChangedAt,
		UploadsReopened: x.UploadsReopened, MarksPublishedAt: x.MarksPublishedAt, CreatedAt: x.CreatedAt, UpdatedAt: x.UpdatedAt}, member: x.MemberID}
}

// viewer is who reads: the professor, or a student (their membership).
type viewer struct {
	student bool
	member  uuid.UUID
}

// build completes rows of one class with their groups, categories, marks,
// totals and resources, and for the professor their gradebook columns: six
// statements whatever their number.
func build(ctx context.Context, q *dbq.Queries, org, class uuid.UUID, rows []row, v viewer) ([]Presentation, error) {
	out := make([]Presentation, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	o, err := q.GetOrg(ctx, org)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(rows))
	idx := map[uuid.UUID]int{}
	for i, x := range rows {
		ids[i] = x.p.ID
		idx[x.p.ID] = i
		p := &rows[i].p
		p.Timezone = o.Timezone
		p.UploadsOpen = uploadsOpen(p.Status, p.UploadsReopened)
		p.Assignees, p.Categories, p.Marks, p.Totals, p.Resources = []Assignee{}, []Category{}, []Mark{}, []Total{}, []Resource{}
	}
	as, err := q.PresentationAssignees(ctx, dbq.PresentationAssigneesParams{Ids: ids, ClassID: class, OrgID: org})
	if err != nil {
		return nil, err
	}
	for _, x := range as {
		p := &rows[idx[x.PresentationID]].p
		if v.student {
			if x.MemberStatus != "active" {
				continue
			}
			p.Assignees = append(p.Assignees, Assignee{MemberID: x.MemberID, Name: x.Name, Me: x.MemberID == rows[idx[x.PresentationID]].member})
			continue
		}
		p.Assignees = append(p.Assignees, Assignee{MemberID: x.MemberID, Name: x.Name, Status: x.MemberStatus})
	}
	cs, err := q.PresentationCategories(ctx, dbq.PresentationCategoriesParams{Ids: ids, ClassID: class, OrgID: org})
	if err != nil {
		return nil, err
	}
	for _, x := range cs {
		p := &rows[idx[x.PresentationID]].p
		p.Categories = append(p.Categories, Category{ID: x.ID, Name: x.Name, MaxPoints: x.MaxPoints})
		p.MaxTotal = round2(p.MaxTotal + x.MaxPoints)
	}
	var only *uuid.UUID
	if v.student {
		only = &v.member
	}
	ms, err := q.PresentationMarks(ctx, dbq.PresentationMarksParams{Ids: ids, ClassID: class, OrgID: org, MemberID: only})
	if err != nil {
		return nil, err
	}
	for _, x := range ms {
		p := &rows[idx[x.PresentationID]].p
		// A student's own marks, once published.
		if v.student && (p.MarksPublishedAt == nil || x.MemberID != rows[idx[x.PresentationID]].member) {
			continue
		}
		p.Marks = append(p.Marks, Mark{MemberID: x.MemberID, CategoryID: x.CategoryID, Value: x.Value})
	}
	rs, err := q.PresentationResources(ctx, dbq.PresentationResourcesParams{Ids: ids, ClassID: class, OrgID: org})
	if err != nil {
		return nil, err
	}
	for _, x := range rs {
		i := idx[x.PresentationID]
		p := &rows[i].p
		url := "/app/classes/" + class.String() + "/presentations/" + p.ID.String() + "/resources/" + x.ID.String()
		mine := false
		if v.student {
			url = "/app/me/classes/" + class.String() + "/presentations/" + p.ID.String() + "/resources/" + x.ID.String()
			mine = x.MemberID != nil && *x.MemberID == rows[i].member
		}
		p.Resources = append(p.Resources, Resource{ID: x.ID, Name: x.Name, Mime: x.Mime, Size: x.Size, UploadedBy: x.UploaderName,
			ByProfessor: x.MemberID == nil, Mine: mine, CreatedAt: x.CreatedAt, URL: url})
	}
	var cols map[uuid.UUID]GradeLink
	for _, x := range rows {
		if x.column != nil && !v.student {
			if cols, err = links(ctx, q, org, class); err != nil {
				return nil, err
			}
			break
		}
	}
	for i := range rows {
		p := &rows[i].p
		p.Totals = totals(p, rows[i].member, v)
		if x := rows[i].column; x != nil {
			if l, ok := cols[*x]; ok {
				p.Gradebook = &l
			}
		}
		out = append(out, *p)
	}
	return out, nil
}

// totals sums each student's marks: every assignee for the professor; the
// student's own, once published.
func totals(p *Presentation, me uuid.UUID, v viewer) []Total {
	sum := map[uuid.UUID]float64{}
	n := map[uuid.UUID]int{}
	for _, m := range p.Marks {
		sum[m.MemberID] += m.Value
		n[m.MemberID]++
	}
	var who []uuid.UUID
	if v.student {
		if p.MarksPublishedAt == nil {
			return []Total{}
		}
		who = []uuid.UUID{me}
	} else {
		for _, a := range p.Assignees {
			who = append(who, a.MemberID)
		}
	}
	out := make([]Total, 0, len(who))
	for _, id := range who {
		t := Total{MemberID: id, Marked: n[id]}
		if n[id] > 0 {
			total := round2(sum[id])
			t.Total = &total
		}
		out = append(out, t)
	}
	return out
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }

// twoDecimals reports whether x has at most two decimals (numeric(6, 2)).
func twoDecimals(x float64) bool { return math.Abs(x*100-math.Round(x*100)) < 1e-6 }

// ---- Inputs ----

// oneLine trims s and checks 1 to max characters on one line.
func oneLine(s string, max int) (string, bool) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	return s, utf8.ValidString(s) && n >= 1 && n <= max && !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// text checks a multi-line text of at most max characters (CR LF made LF;
// no control character but newlines and tabs).
func text(s string, max int) (string, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	return s, utf8.ValidString(s) && utf8.RuneCountInString(s) <= max &&
		!strings.ContainsFunc(s, func(r rune) bool { return (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f })
}

// input is the body of a create or a replace.
type input struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	// ScheduledAt is the org's wall clock, YYYY-MM-DDTHH:MM; null: no date.
	ScheduledAt     *string `json:"scheduled_at"`
	DurationMinutes *int    `json:"duration_minutes"`
	Room            *string `json:"room"`
}

type fields struct {
	title, description string
	scheduledAt        *time.Time
	duration           *int16
	room               *string
}

// check validates an input: 400 invalid_presentation with what is wrong.
func (in input) check(ctx context.Context, q *dbq.Queries, org uuid.UUID) (fields, error) {
	bad := func(msg string) error { return httpx.BadRequest("invalid_presentation", msg) }
	var f fields
	var ok bool
	if f.title, ok = oneLine(in.Title, maxTitle); !ok {
		return f, bad("title: 1 to 200 characters on one line")
	}
	if f.description, ok = text(in.Description, maxDescription); !ok {
		return f, bad("description: at most 5,000 characters")
	}
	if in.ScheduledAt != nil {
		o, err := q.GetOrg(ctx, org)
		if err != nil {
			return f, err
		}
		loc, err := time.LoadLocation(o.Timezone)
		if err != nil {
			loc = time.UTC
		}
		t, err := time.ParseInLocation(localLayout, *in.ScheduledAt, loc)
		if err != nil || t.Year() < 2000 || t.Year() > 2100 {
			return f, bad("scheduled_at: the org's local date and time, YYYY-MM-DDTHH:MM, or null")
		}
		f.scheduledAt = &t
	}
	if in.DurationMinutes != nil {
		if *in.DurationMinutes < 1 || *in.DurationMinutes > maxDuration {
			return f, bad("duration_minutes: 1 to 600, or null")
		}
		d := int16(*in.DurationMinutes)
		f.duration = &d
	}
	if in.Room != nil && strings.TrimSpace(*in.Room) != "" {
		room, ok := oneLine(*in.Room, maxRoom)
		if !ok {
			return f, bad("room: 1 to 120 characters on one line, or null")
		}
		f.room = &room
	}
	return f, nil
}

// statusInput is the body of a status change.
type statusInput struct {
	Status string  `json:"status"`
	Motif  *string `json:"motif"`
}

// check validates a status change: 400 invalid_status. A motif (1 to 500
// characters) for cancelled and excused, none for the others.
func (in statusInput) check() (string, *string, error) {
	if !slices.Contains(statuses, in.Status) {
		return "", nil, httpx.BadRequest("invalid_status", "status: in_progress, ready_to_present, done, cancelled or excused")
	}
	motif := ""
	if in.Motif != nil {
		var ok bool
		if motif, ok = text(*in.Motif, maxMotif); !ok {
			return "", nil, httpx.BadRequest("invalid_status", "motif: 1 to 500 characters")
		}
	}
	if !needsMotif(in.Status) {
		if motif != "" {
			return "", nil, httpx.BadRequest("invalid_status", "motif: only for cancelled and excused")
		}
		return in.Status, nil, nil
	}
	if motif == "" {
		return "", nil, httpx.BadRequest("invalid_status", "motif: 1 to 500 characters, required for cancelled and excused")
	}
	return in.Status, &motif, nil
}

func sameMotif(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// fileInput is the body of a resource upload: a file the caller signed
// with purpose presentation_resource and sent.
type fileInput struct {
	FileID uuid.UUID `json:"file_id"`
}

// ownFile loads the caller's uploaded file for a resource, checked in the
// bucket (outside any transaction: a round trip): 400 invalid_file_id when
// it is not theirs or not a presentation resource.
func (s *Service) ownFile(ctx context.Context, a auth.Actor, id uuid.UUID) (dbq.File, error) {
	if s.files == nil {
		return dbq.File{}, files.ErrNotConfigured
	}
	bad := httpx.BadRequest("invalid_file_id", "a file you uploaded for a presentation")
	var f dbq.File
	scope := a.Scope()
	scope.ReadOnly = true
	err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		var err error
		f, err = dbq.New(tx).GetOrgFile(ctx, dbq.GetOrgFileParams{ID: id, OrgID: &a.ActiveOrgID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (f.Purpose != files.PurposePresentationResource || f.OwnerID != a.AccountID)) {
			return bad
		}
		return err
	})
	if err != nil {
		return f, err
	}
	return f, s.files.CheckUploaded(ctx, f)
}

// attach links file f to presentation pid of class (member: the uploading
// student; nil: the professor): 409 too_many_resources past MaxResources,
// 400 invalid_file_id for a file already attached or gone meanwhile.
func attach(ctx context.Context, q *dbq.Queries, org, class, pid uuid.UUID, member *uuid.UUID, f dbq.File) (uuid.UUID, error) {
	n, err := q.CountPresentationResources(ctx, dbq.CountPresentationResourcesParams{PresentationID: pid, OrgID: org})
	if err != nil {
		return uuid.Nil, err
	}
	if n >= MaxResources {
		return uuid.Nil, httpx.Conflict("too_many_resources", "at most 20 resources per presentation")
	}
	bad := httpx.BadRequest("invalid_file_id", "a file you uploaded for a presentation, not attached yet")
	// Still there (the unreferenced-file cleanup may have taken it since).
	if _, err := q.GetOrgFile(ctx, dbq.GetOrgFileParams{ID: f.ID, OrgID: &org}); errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, bad
	} else if err != nil {
		return uuid.Nil, err
	}
	// The update locks the file's row until the commit: a concurrent attach
	// of the same file waits here, then sees it taken.
	if err := q.MarkFileUploaded(ctx, dbq.MarkFileUploadedParams{ID: f.ID, OrgID: f.OrgID}); err != nil {
		return uuid.Nil, err
	}
	taken, err := q.PresentationFileTaken(ctx, dbq.PresentationFileTakenParams{FileID: f.ID, OrgID: org})
	if err != nil {
		return uuid.Nil, err
	}
	if taken {
		return uuid.Nil, bad
	}
	id := db.NewID()
	if err := q.CreatePresentationResource(ctx, dbq.CreatePresentationResourceParams{ID: id, PresentationID: pid, OrgID: org, ClassID: class,
		FileID: f.ID, MemberID: member}); err != nil {
		// Backstop of the lock: the file attached meanwhile.
		if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) && pe.Code == "23505" {
			return uuid.Nil, bad
		}
		return uuid.Nil, err
	}
	return id, nil
}

// download answers a resource's file: a 302 to a signed URL.
func (s *Service) redirect(w http.ResponseWriter, r *http.Request, q *dbq.Queries, org uuid.UUID, file uuid.UUID) error {
	if s.files == nil {
		return files.ErrNotConfigured
	}
	f, err := q.GetOrgFile(r.Context(), dbq.GetOrgFileParams{ID: file, OrgID: &org})
	if err != nil {
		return noRows(err)
	}
	return s.files.RedirectDownload(w, r, f)
}

// notice is the payload of the presentation notifications.
func notice(class uuid.UUID, classTitle string, pid uuid.UUID, title string) map[string]any {
	return map[string]any{"class": class, "class_title": classTitle, "presentation": pid, "presentation_title": title}
}
