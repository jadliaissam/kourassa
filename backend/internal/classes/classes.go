// Package classes serves a professor's classes in their active org (M1-T02):
// the class (linked to one of their courses and a semester of the org), its
// settings, its join code, and the read-only predicate later write paths
// share. Spec: docs/specs/classes.md.
package classes

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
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
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// PageSize bounds one page of the list.
	PageSize    = 50
	maxTitleLen = 200
	// JoinCodeAlphabet has no 0/O, 1/I: codes are typed from a projector.
	JoinCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	joinCodeLen      = 8
	// MaxAllocatedMinutes bounds an allocation of teaching time (1000 h, H-T02s).
	MaxAllocatedMinutes = 60000
)

// Service serves the class routes on the request pool.
type Service struct {
	pool *pgxpool.Pool
	// files signs and checks the class's logo and banner (MD-T01s); nil:
	// no media (URLs null, uploads files_not_configured).
	files *files.Service
	// baseURL (PUBLIC_BASE_URL) builds the links in the join emails.
	baseURL string
	// now reads the re-authentication window of a member's deletion
	// (M10-T07c1); nil is time.Now (SetClock, tests).
	now func() time.Time
}

// New returns a Service on pool, the request pool.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// WithBaseURL sets the site's address for the links in emails.
func (s *Service) WithBaseURL(u string) *Service { s.baseURL = u; return s }

// WithFiles gives the service the files service for the class's logo and
// banner (MD-T01s).
func (s *Service) WithFiles(fs *files.Service) *Service { s.files = fs; return s }

// Routes registers the professor's class routes and the join flow's.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/classes", authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST /app/classes", authz.Professor, s.run(authz.Create, s.create))
	reg.Handle("GET /app/classes/{id}", authz.Professor, s.run(authz.Read, s.get))
	reg.Handle("PUT /app/classes/{id}", authz.Professor, s.run(authz.Update, s.update))
	reg.Handle("POST /app/classes/{id}/join-code", authz.Professor, s.run(authz.Update, s.regenerate))
	reg.Handle("POST /app/classes/{id}/archive", authz.Professor, s.run(authz.Update, s.setArchived(true)))
	reg.Handle("POST /app/classes/{id}/unarchive", authz.Professor, s.run(authz.Update, s.setArchived(false)))
	// A new class from an archived one (UX12-T03s, reuse.go).
	reg.Handle("POST /app/classes/{id}/reuse", authz.Professor, s.run(authz.Create, s.reuse))
	// Groups and members (M1-T03).
	reg.Handle("GET /app/classes/{id}/groups", authz.Professor, s.run(authz.Read, s.listGroups))
	reg.Handle("POST /app/classes/{id}/groups", authz.Professor, s.run(authz.Create, s.createGroup))
	reg.Handle("PUT /app/classes/{id}/groups/{groupId}", authz.Professor, s.run(authz.Update, s.renameGroup))
	reg.Handle("DELETE /app/classes/{id}/groups/{groupId}", authz.Professor, s.run(authz.Delete, s.deleteGroup))
	reg.Handle("GET /app/classes/{id}/members", authz.Professor, s.run(authz.Read, s.listMembers))
	reg.Handle("POST /app/classes/{id}/members/move", authz.Professor, s.run(authz.Update, s.moveMembers))
	reg.Handle("POST /app/classes/{id}/members/{memberId}/remove", authz.Professor, s.run(authz.Update, s.removeMember))
	// Deleting a student from the class permanently (M10-T07c1): the delete
	// runs its own transaction (retried on a deadlock).
	reg.Handle("GET /app/classes/{id}/members/{memberId}/deletion-preview", authz.Professor, s.run(authz.Read, s.deletionPreview))
	reg.Handle("POST /app/classes/{id}/members/{memberId}/delete", authz.Professor, s.deleteMember)
	// The emails to the students (M7-T01d4).
	reg.Handle("PUT /app/classes/{id}/email-settings", authz.Professor, s.run(authz.Update, s.setEmail))
	// The AI comment language (M9-T07, ai.go).
	reg.Handle("PUT /app/classes/{id}/ai-settings", authz.Professor, s.run(authz.Update, s.setAI))
	// The attendance automation switch (UX5-T01s, attendance_settings.go).
	reg.Handle("PUT /app/classes/{id}/attendance-settings", authz.Professor, s.run(authz.Update, s.setAttendance))
	s.joinRoutes(reg)
	s.detailRoutes(reg)
	// The logo and the banner (MD-T01s, media.go).
	s.mediaRoutes(reg)
}

// Settings are the class's editable settings (ROADMAP 2.6).
type Settings struct {
	Title                   string    `json:"title"`
	CourseID                uuid.UUID `json:"course_id"`
	SemesterID              uuid.UUID `json:"semester_id"`
	JoinEnabled             bool      `json:"join_enabled"`
	JoinAutoApprove         bool      `json:"join_auto_approve"`
	ProjectorShowNames      bool      `json:"projector_show_names"`
	DefaultSessionMinutes   int32     `json:"default_session_minutes"`
	DefaultLateAfterMinutes int32     `json:"default_late_after_minutes"`
	QrStepSeconds           int32     `json:"qr_step_seconds"`
	GradeRelease            string    `json:"grade_release"`
	// The teaching minutes allocated per activity type for the whole class
	// (H-T02s), each 0 to 60000 or null (none). In a PUT, null clears one and
	// an absent key keeps it.
	AllocatedCoursMinutes *int32 `json:"allocated_cours_minutes"`
	AllocatedTdMinutes    *int32 `json:"allocated_td_minutes"`
	AllocatedTpMinutes    *int32 `json:"allocated_tp_minutes"`
}

// View is a class as the API returns it.
type View struct {
	ID uuid.UUID `json:"id"`
	Settings
	CourseTitle   string     `json:"course_title"`
	SemesterLabel string     `json:"semester_label"`
	JoinCode      string     `json:"join_code"`
	ArchivedAt    *time.Time `json:"archived_at"`
	PurgeAt       *time.Time `json:"purge_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	// Email: the professor's switches for the emails to the students
	// (M7-T01d4); set by PUT /app/classes/{id}/email-settings only.
	Email EmailSettings `json:"email"`
	// AbsenceLimit: the absence alerts' limit (M7-T07a), null when off;
	// set by PUT /app/classes/{id}/email-settings only.
	AbsenceLimit *int16 `json:"absence_limit"`
	// ChatClassEnabled: the class channel's switch (M8-T01a); set by PUT
	// /app/classes/{id}/chat-settings only (internal/chat).
	ChatClassEnabled bool `json:"chat_class_enabled"`
	// ChatDMEnabled: the DMs' switch (M8-T02a); set by PUT
	// /app/classes/{id}/chat-settings only (internal/chat).
	ChatDMEnabled bool `json:"chat_dm_enabled"`
	// AILanguage: the AI's grading comments' language, fr|ar|en (M9-T07).
	// Set by PUT /app/classes/{id}/ai-settings only.
	AILanguage string `json:"ai_language"`
	// AttendanceAutoOpen: the sweeper opens the class's planned sessions at
	// their start (UX5-T01s); off by default. Set by PUT
	// /app/classes/{id}/attendance-settings only.
	AttendanceAutoOpen bool `json:"attendance_auto_open"`
	// NotifyOnRelease: releasing a section or chapter tells the class's
	// students (UX6-T01s); on by default (the bell always went out). Set by
	// PUT /app/classes/{id}/materials/settings only.
	NotifyOnRelease bool `json:"notify_on_release"`
	// LogoURL and BannerURL show the class's own logo and banner (MD-T01s,
	// files.MediaURL); null when unset or without storage. Media is what the
	// class shows after the fallback (class, else course, else none).
	LogoURL   *string     `json:"logo_url"`
	BannerURL *string     `json:"banner_url"`
	Media     files.Media `json:"media"`
}

func settingsOf(c dbq.Class) Settings {
	return Settings{c.Title, c.CourseID, c.SemesterID, c.JoinEnabled, c.JoinAutoApprove, c.ProjectorShowNames,
		c.DefaultSessionMinutes, c.DefaultLateAfterMinutes, c.QrStepSeconds, c.GradeRelease,
		c.AllocatedCoursMinutes, c.AllocatedTdMinutes, c.AllocatedTpMinutes}
}

// view is c's answer with its course (title and media) and semester label.
func (s *Service) view(c dbq.Class, course dbq.Course, semester string) View {
	return View{c.ID, settingsOf(c), course.Title, semester, c.JoinCode, c.ArchivedAt, c.PurgeAt, c.CreatedAt, c.UpdatedAt, emailOf(c), c.AbsenceLimit, c.ChatClassEnabled, c.ChatDmEnabled, c.AiLanguage, c.AttendanceAutoOpen, c.NotifyOnRelease,
		s.files.OrgMediaURL(c.OrgID, c.LogoFileID), s.files.OrgMediaURL(c.OrgID, c.BannerFileID),
		s.files.ClassMedia(c.OrgID, c.LogoFileID, c.BannerFileID, course.OwnerID, course.LogoFileID, course.BannerFileID)}
}

// Defaults are the settings a new class starts with (ROADMAP 2.6).
func Defaults() Settings {
	return Settings{JoinEnabled: true, ProjectorShowNames: true, DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10,
		QrStepSeconds: 20, GradeRelease: "manual"}
}

// ReadOnlyReason says why a class refuses changes, or "" when it accepts
// them: an archived class (M1-T22), an archived org, or an owner who is no
// longer active (deactivated professor). Every write path on a class (join,
// check-in, justification, materials, quizzes) checks it from M1-T11 on;
// students keep read access.
func ReadOnlyReason(c dbq.Class, org dbq.Org, ownerStatus string) string {
	switch {
	case c.ArchivedAt != nil:
		return "class_archived"
	case org.ArchivedAt != nil:
		return "org_archived"
	case ownerStatus != "active":
		return "owner_inactive"
	}
	return ""
}

// ReadOnly is ReadOnlyReason != "".
func ReadOnly(c dbq.Class, org dbq.Org, ownerStatus string) bool {
	return ReadOnlyReason(c, org, ownerStatus) != ""
}

// ErrReadOnly is the refusal of a write on a read-only class.
func ErrReadOnly(reason string) error {
	return httpx.Conflict("class_read_only", "this class is read-only ("+reason+")")
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error

// run checks that the actor works in an active org, then runs h in its
// scope (read-only for reads). Org RLS backs the org_id filter every query
// carries; ownership is the owner_id filter.
func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, tx) })
	}
}

func (in *Settings) normalize() error {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || utf8.RuneCountInString(in.Title) > maxTitleLen ||
		strings.ContainsFunc(in.Title, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return httpx.BadRequest("invalid_title", "a title of 1 to 200 characters is required")
	}
	switch {
	case in.DefaultSessionMinutes < 10 || in.DefaultSessionMinutes > 480:
		return httpx.BadRequest("invalid_session_minutes", "default_session_minutes must be 10 to 480")
	case in.DefaultLateAfterMinutes < 0 || in.DefaultLateAfterMinutes > 120:
		return httpx.BadRequest("invalid_late_after_minutes", "default_late_after_minutes must be 0 to 120")
	case in.QrStepSeconds < 10 || in.QrStepSeconds > 120:
		return httpx.BadRequest("invalid_qr_step_seconds", "qr_step_seconds must be 10 to 120")
	case in.GradeRelease != "manual" && in.GradeRelease != "auto":
		return httpx.BadRequest("invalid_grade_release", "grade_release must be manual or auto")
	}
	for _, x := range []struct {
		v    *int32
		name string
	}{{in.AllocatedCoursMinutes, "allocated_cours_minutes"}, {in.AllocatedTdMinutes, "allocated_td_minutes"}, {in.AllocatedTpMinutes, "allocated_tp_minutes"}} {
		if x.v != nil && (*x.v < 0 || *x.v > MaxAllocatedMinutes) {
			return httpx.BadRequest("invalid_"+x.name, x.name+" must be 0 to 60000 minutes, or null")
		}
	}
	return nil
}

// links checks the course (the actor's own; owner RLS backs it) and the
// semester (of the active org) and returns the course and the semester's
// label.
func links(ctx context.Context, q *dbq.Queries, a auth.Actor, in Settings) (dbq.Course, string, error) {
	c, err := q.GetCourse(ctx, dbq.GetCourseParams{ID: in.CourseID, OwnerID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return c, "", httpx.BadRequest("invalid_course", "course_id is not one of your courses")
	} else if err != nil {
		return c, "", err
	}
	sem, err := q.GetSemesterInOrg(ctx, dbq.GetSemesterInOrgParams{ID: in.SemesterID, OrgID: a.ActiveOrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return c, "", httpx.BadRequest("invalid_semester", "semester_id is not a semester of this org")
	} else if err != nil {
		return c, "", err
	}
	return c, sem.Label, nil
}

// NewJoinCode returns a random code of JoinCodeAlphabet.
func NewJoinCode() (string, error) {
	b := make([]byte, joinCodeLen)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = JoinCodeAlphabet[int(b[i])%len(JoinCodeAlphabet)] // 256 is a multiple of 32: no bias
	}
	return string(b), nil
}

// withFreshCode runs write with new codes until one is not taken (a unique
// violation on join_code), in a savepoint so the transaction survives.
func withFreshCode(ctx context.Context, tx pgx.Tx, write func(q *dbq.Queries, code string) (dbq.Class, error)) (dbq.Class, error) {
	for range 5 {
		code, err := NewJoinCode()
		if err != nil {
			return dbq.Class{}, err
		}
		sp, err := tx.Begin(ctx)
		if err != nil {
			return dbq.Class{}, err
		}
		c, err := write(dbq.New(sp), code)
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "classes_join_code_key" {
			if rerr := sp.Rollback(ctx); rerr != nil {
				return dbq.Class{}, rerr
			}
			continue
		}
		if err != nil {
			_ = sp.Rollback(ctx)
			return dbq.Class{}, err
		}
		return c, sp.Commit(ctx)
	}
	return dbq.Class{}, errors.New("classes: no free join code after 5 tries")
}

func cursor(created time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(created.Format(time.RFC3339Nano) + " " + id.String()))
}

func parseCursor(c string) (*time.Time, *uuid.UUID, error) {
	bad := httpx.BadRequest("bad_cursor", "invalid cursor")
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return nil, nil, bad
	}
	at, id, ok := strings.Cut(string(b), " ")
	if !ok {
		return nil, nil, bad
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return nil, nil, bad
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return nil, nil, bad
	}
	return &t, &u, nil
}

// list answers GET /app/classes?cursor=&limit=: the actor's classes in the
// active org, newest first.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	qs := r.URL.Query()
	lim := PageSize
	if l := qs.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > PageSize {
			return httpx.BadRequest("bad_limit", "limit must be between 1 and 50")
		}
		lim = n
	}
	p := dbq.ListClassesParams{OrgID: a.ActiveOrgID, OwnerID: a.AccountID, Lim: int32(lim + 1)}
	if c := qs.Get("cursor"); c != "" {
		var err error
		if p.BeforeAt, p.BeforeID, err = parseCursor(c); err != nil {
			return err
		}
	}
	rows, err := dbq.New(tx).ListClasses(r.Context(), p)
	if err != nil {
		return err
	}
	out := struct {
		Classes []View `json:"classes"`
		Next    string `json:"next"`
	}{Classes: []View{}}
	for i, c := range rows {
		if i == lim {
			out.Next = cursor(rows[i-1].CreatedAt, rows[i-1].ID)
			break
		}
		// Every column of the row, so the view and ReadOnlyReason see a whole class.
		cl := dbq.Class{ID: c.ID, OrgID: c.OrgID, CourseID: c.CourseID, SemesterID: c.SemesterID, OwnerID: c.OwnerID, Title: c.Title,
			JoinCode: c.JoinCode, JoinEnabled: c.JoinEnabled, JoinAutoApprove: c.JoinAutoApprove, ProjectorShowNames: c.ProjectorShowNames,
			DefaultSessionMinutes: c.DefaultSessionMinutes, DefaultLateAfterMinutes: c.DefaultLateAfterMinutes, QrStepSeconds: c.QrStepSeconds,
			GradeRelease: c.GradeRelease, GradingConfig: c.GradingConfig, ArchivedAt: c.ArchivedAt, PurgeAt: c.PurgeAt,
			CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, PurgeNoticeAt: c.PurgeNoticeAt,
			EmailAnnouncements: c.EmailAnnouncements, EmailGrades: c.EmailGrades, EmailAbsence: c.EmailAbsence,
			EmailActivity: c.EmailActivity, EmailJoinDecisions: c.EmailJoinDecisions,
			AllocatedCoursMinutes: c.AllocatedCoursMinutes, AllocatedTdMinutes: c.AllocatedTdMinutes, AllocatedTpMinutes: c.AllocatedTpMinutes,
			LogoFileID: c.LogoFileID, BannerFileID: c.BannerFileID}
		course := dbq.Course{Title: c.CourseTitle, OwnerID: c.CourseOwnerID, LogoFileID: c.CourseLogoFileID, BannerFileID: c.CourseBannerFileID}
		out.Classes = append(out.Classes, s.view(cl, course, c.SemesterLabel))
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// decode reads a class body over the defaults, so a client may send only
// some settings.
func decode(w http.ResponseWriter, r *http.Request, base Settings) (Settings, error) {
	in := base
	// Fresh pointers: decoding into base's would change the settings it was
	// copied from, and the change would compare as none.
	in.AllocatedCoursMinutes, in.AllocatedTdMinutes, in.AllocatedTpMinutes = clone(base.AllocatedCoursMinutes), clone(base.AllocatedTdMinutes), clone(base.AllocatedTpMinutes)
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return in, err
	}
	return in, in.normalize()
}

func (s *Service) create(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	in, err := decode(w, r, Defaults())
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	course, semester, err := links(ctx, q, a, in)
	if err != nil {
		return err
	}
	id := db.NewID()
	c, err := withFreshCode(ctx, tx, func(q *dbq.Queries, code string) (dbq.Class, error) {
		return q.CreateClass(ctx, dbq.CreateClassParams{
			ID: id, OrgID: a.ActiveOrgID, CourseID: in.CourseID, SemesterID: in.SemesterID, OwnerID: a.AccountID, Title: in.Title,
			JoinCode: code, JoinEnabled: in.JoinEnabled, JoinAutoApprove: in.JoinAutoApprove, ProjectorShowNames: in.ProjectorShowNames,
			DefaultSessionMinutes: in.DefaultSessionMinutes, DefaultLateAfterMinutes: in.DefaultLateAfterMinutes,
			QrStepSeconds: in.QrStepSeconds, GradeRelease: in.GradeRelease,
			AllocatedCoursMinutes: in.AllocatedCoursMinutes, AllocatedTdMinutes: in.AllocatedTdMinutes, AllocatedTpMinutes: in.AllocatedTpMinutes,
		})
	})
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, a.ActiveOrgID, "class.created", "class", c.ID, map[string]any{"course": c.CourseID, "semester": c.SemesterID}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]View{"class": s.view(c, course, semester)})
}

func classID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	return err
}

// names loads the course (its title and media) and the semester label of c.
func names(ctx context.Context, q *dbq.Queries, a auth.Actor, c dbq.Class) (dbq.Course, string, error) {
	course, err := q.GetCourse(ctx, dbq.GetCourseParams{ID: c.CourseID, OwnerID: a.AccountID})
	if err != nil {
		return course, "", err
	}
	sem, err := q.GetSemesterInOrg(ctx, dbq.GetSemesterInOrgParams{ID: c.SemesterID, OrgID: c.OrgID})
	if err != nil {
		return course, "", err
	}
	return course, sem.Label, nil
}

func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := classID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := q.GetClass(ctx, dbq.GetClassParams{ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	course, semester, err := names(ctx, q, a, c)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]View{"class": s.view(c, course, semester)})
}

// locked loads the actor's class for a change and refuses a read-only one.
func locked(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID) (dbq.Class, error) {
	c, err := q.GetClassForUpdate(ctx, dbq.GetClassForUpdateParams{ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	if err != nil {
		return c, notFoundIfNoRows(err)
	}
	org, err := q.GetOrg(ctx, c.OrgID)
	if err != nil {
		return c, err
	}
	// The owner is the actor, active by construction of the session.
	if reason := ReadOnlyReason(c, org, "active"); reason != "" {
		return c, ErrReadOnly(reason)
	}
	return c, nil
}

// update answers PUT /app/classes/{id}; a save that changes nothing writes
// nothing. The course link is fixed once the class has a quiz (ROADMAP issue
// 18, M3-T05): its questions come from that course's bank (409
// course_locked). A released section does not fix it yet.
func (s *Service) update(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := classID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	before, err := locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	in, err := decode(w, r, settingsOf(before))
	if err != nil {
		return err
	}
	course, semester, err := links(ctx, q, a, in)
	if err != nil {
		return err
	}
	if in.CourseID != before.CourseID {
		used, err := q.ClassHasAssessments(ctx, dbq.ClassHasAssessmentsParams{ClassID: id, OrgID: before.OrgID})
		if err != nil {
			return err
		}
		if used {
			return httpx.Conflict("course_locked", "the class has quizzes built from its course: its course no longer changes")
		}
	}
	fields := changed(settingsOf(before), in)
	c := before
	if len(fields) > 0 {
		if c, err = q.UpdateClass(ctx, dbq.UpdateClassParams{
			ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID, CourseID: in.CourseID, SemesterID: in.SemesterID, Title: in.Title,
			JoinEnabled: in.JoinEnabled, JoinAutoApprove: in.JoinAutoApprove, ProjectorShowNames: in.ProjectorShowNames,
			DefaultSessionMinutes: in.DefaultSessionMinutes, DefaultLateAfterMinutes: in.DefaultLateAfterMinutes,
			QrStepSeconds: in.QrStepSeconds, GradeRelease: in.GradeRelease,
			AllocatedCoursMinutes: in.AllocatedCoursMinutes, AllocatedTdMinutes: in.AllocatedTdMinutes, AllocatedTpMinutes: in.AllocatedTpMinutes,
		}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "class.updated", "class", id, map[string]any{"fields": fields}); err != nil {
			return err
		}
		if before.GradeRelease != c.GradeRelease {
			if err := SyncAutoRelease(ctx, q, c, s.clock()); err != nil {
				return err
			}
		}
		// Another course: the students' open pages read it now (M2-T10a).
		// Last in the transaction (realtime.Emit).
		if before.CourseID != c.CourseID {
			if _, err := realtime.Emit(ctx, tx, ClassTopic(id), realtime.ContentUpdated, nil); err != nil {
				return err
			}
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"class": s.view(c, course, semester)})
}

// changed lists the JSON names of the settings that differ.
func changed(a, b Settings) []string {
	var out []string
	add := func(diff bool, name string) {
		if diff {
			out = append(out, name)
		}
	}
	add(a.Title != b.Title, "title")
	add(a.CourseID != b.CourseID, "course_id")
	add(a.SemesterID != b.SemesterID, "semester_id")
	add(a.JoinEnabled != b.JoinEnabled, "join_enabled")
	add(a.JoinAutoApprove != b.JoinAutoApprove, "join_auto_approve")
	add(a.ProjectorShowNames != b.ProjectorShowNames, "projector_show_names")
	add(a.DefaultSessionMinutes != b.DefaultSessionMinutes, "default_session_minutes")
	add(a.DefaultLateAfterMinutes != b.DefaultLateAfterMinutes, "default_late_after_minutes")
	add(a.QrStepSeconds != b.QrStepSeconds, "qr_step_seconds")
	add(a.GradeRelease != b.GradeRelease, "grade_release")
	add(!samePtr(a.AllocatedCoursMinutes, b.AllocatedCoursMinutes), "allocated_cours_minutes")
	add(!samePtr(a.AllocatedTdMinutes, b.AllocatedTdMinutes), "allocated_td_minutes")
	add(!samePtr(a.AllocatedTpMinutes, b.AllocatedTpMinutes), "allocated_tp_minutes")
	return out
}

// clone copies the value p points to.
func clone(p *int32) *int32 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// samePtr: both null, or both set to the same value.
func samePtr(a, b *int32) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// regenerate answers POST /app/classes/{id}/join-code: a new code; the old
// one stops working at once.
func (s *Service) regenerate(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := classID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	if _, err := locked(ctx, q, a, id); err != nil {
		return err
	}
	c, err := withFreshCode(ctx, tx, func(q *dbq.Queries, code string) (dbq.Class, error) {
		return q.SetClassJoinCode(ctx, dbq.SetClassJoinCodeParams{ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID, JoinCode: code})
	})
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, a.ActiveOrgID, "class.join_code_regenerated", "class", id, nil); err != nil {
		return err
	}
	course, semester, err := names(ctx, q, a, c)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"class": s.view(c, course, semester)})
}

// setArchived answers POST /app/classes/{id}/archive|unarchive (M1-T22).
// Archiving makes the class read-only (every write refuses with 409
// class_read_only; students keep reading) and sets purge_at a year later;
// the sweeper closes its open sessions within seconds. Unarchiving clears
// both; it is refused while the org is archived (archiving is not). Archiving an archived
// class (or the reverse) changes nothing. Audited.
func (s *Service) setArchived(archive bool) handler {
	action := "class.unarchived"
	if archive {
		action = "class.archived"
	}
	return func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
		id, err := classID(r)
		if err != nil {
			return err
		}
		ctx := r.Context()
		q := dbq.New(tx)
		c, err := q.GetClassForUpdate(ctx, dbq.GetClassForUpdateParams{ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
		if err != nil {
			return notFoundIfNoRows(err)
		}
		org, err := q.GetOrg(ctx, c.OrgID)
		if err != nil {
			return err
		}
		if !archive && org.ArchivedAt != nil {
			return ErrReadOnly("org_archived")
		}
		if (c.ArchivedAt != nil) != archive {
			// The database's clock: purge_at is a year after archived_at.
			if c, err = q.SetClassArchived(ctx, dbq.SetClassArchivedParams{Archive: archive, ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID}); err != nil {
				return err
			}
			if err := audit.Org(ctx, q, a, a.ActiveOrgID, action, "class", id, nil); err != nil {
				return err
			}
			// Archived: nothing is published automatically any more, so its
			// columns' checks go; unarchived, they are armed again if the class is in auto mode.
			if err := SyncAutoRelease(ctx, q, c, s.clock()); err != nil {
				return err
			}
		}
		course, semester, err := names(ctx, q, a, c)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]View{"class": s.view(c, course, semester)})
	}
}

// AutoReleaseSettle is how long a draft manual column of a class in auto
// mode stays as it is after its last write before the automatic release
// checks it (grading.AutoSettle, docs/specs/gradebook.md): a grade is never
// sent while it is being typed.
const AutoReleaseSettle = 10 * time.Minute

// SyncAutoRelease follows the class's release mode on its columns' checks
// (UX11-T01s): a writable class in auto mode has its draft manual columns
// (not a rattrapage, not withdrawn) checked AutoReleaseSettle from now; any
// other has none. Called once the class row is written, in its transaction.
func SyncAutoRelease(ctx context.Context, q *dbq.Queries, c dbq.Class, now time.Time) error {
	if c.GradeRelease == "auto" && c.ArchivedAt == nil {
		at := now.Add(AutoReleaseSettle)
		return q.ArmClassAutoRelease(ctx, dbq.ArmClassAutoReleaseParams{At: &at, ClassID: c.ID, OrgID: c.OrgID})
	}
	return q.DisarmClassAutoRelease(ctx, dbq.DisarmClassAutoReleaseParams{ClassID: c.ID, OrgID: c.OrgID})
}
