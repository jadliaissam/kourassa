// Package writtenexams serves the written exams of a class (WE-T01). A
// written exam is a manual column of the gradebook (grading.CreateManual)
// that a written_exams row marks: its title, category, points and date are
// the column's, and its marks are the column's cells, typed, overridden,
// published and exported by the gradebook unchanged. This package lists the
// class's written exams, creates one, and keeps the scans of the students'
// copies (the file pipeline, purpose written_exam_copy): the professor
// attaches a phone photo or a file to one active student's copy, reads and
// removes them; the student reads her own once the exam is published.
// The exam's changes and its deletion are the gradebook's column routes.
package writtenexams

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	// MaxCopies bounds the scans of one student's copy (one photo per page).
	MaxCopies = 30
	// MaxExams bounds a class's written exams (the gradebook's manual
	// columns bound them too).
	MaxExams = grading.MaxManualColumns
)

// Service serves the written exam routes on the request pool.
type Service struct {
	pool  *pgxpool.Pool
	files *files.Service // nil: file storage not configured (copies refused)
}

// New returns a Service.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// WithFiles sets the files service the scans are checked and served with.
func (s *Service) WithFiles(fs *files.Service) *Service { s.files = fs; return s }

// Routes registers the professor's and the students' routes.
func (s *Service) Routes(reg *authz.Registry) {
	base := "/app/classes/{id}/written-exams"
	reg.Handle("GET "+base, authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST "+base, authz.Professor, s.run(authz.Create, s.create))
	reg.Handle("GET "+base+"/{aid}", authz.Professor, s.run(authz.Read, s.get))
	reg.Handle("POST "+base+"/{aid}/copies", authz.Professor, s.addCopy)
	reg.Handle("POST "+base+"/{aid}/copies/inline", authz.Professor, s.addInlineCopy)
	reg.Handle("GET "+base+"/{aid}/copies/{cid}", authz.Professor, s.run(authz.Read, s.download))
	reg.Handle("DELETE "+base+"/{aid}/copies/{cid}", authz.Professor, s.run(authz.Update, s.removeCopy))

	me := "/app/me/classes/{id}/written-exams"
	reg.Handle("GET "+me+"/{aid}/copies/{cid}", authz.Student, s.run(authz.Read, s.myDownload))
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

// Exam is a written exam as the professor sees it. ID is its gradebook
// column's (the gradebook's routes change and delete it, and take its
// marks).
type Exam struct {
	ID         uuid.UUID  `json:"id"`
	ClassID    uuid.UUID  `json:"class_id"`
	Title      string     `json:"title"`
	CategoryID *uuid.UUID `json:"category_id"`
	MaxPoints  float64    `json:"max_points"`
	// Date: the exam's date, from which an empty mark counts as 0 (the
	// column's closes_at); null: none.
	Date *time.Time `json:"date"`
	// PublishedAt: when its marks were published; null: a draft.
	PublishedAt *time.Time `json:"published_at"`
	Excluded    bool       `json:"excluded"`
	// Copies: the active students' scans; StudentsWithCopies: how many
	// students have one; Marked: how many have a typed mark.
	CopiesCount        int       `json:"copies_count"`
	StudentsWithCopies int       `json:"students_with_copies"`
	Marked             int       `json:"marked"`
	CreatedAt          time.Time `json:"created_at"`
	// Copies is set on one exam's answer (GET, and the writes), by student
	// then upload.
	Copies []Copy `json:"copies,omitempty"`
}

// Copy is one scan of a student's copy.
type Copy struct {
	ID        uuid.UUID `json:"id"`
	MemberID  uuid.UUID `json:"member_id"`
	Name      string    `json:"name"`
	Mime      string    `json:"mime"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
	// URL is the download route: a redirect to a signed URL.
	URL string `json:"url"`
}

func examOf(class uuid.UUID, x dbq.ListWrittenExamsRow) Exam {
	return Exam{ID: x.ID, ClassID: class, Title: x.Title, CategoryID: x.CategoryID, MaxPoints: x.MaxPoints, Date: x.ClosesAt,
		PublishedAt: x.GradesPublishedAt, Excluded: x.ExcludedFromAverage, CopiesCount: int(x.Copies),
		StudentsWithCopies: int(x.StudentsWithCopies), Marked: int(x.Marked), CreatedAt: x.CreatedAt}
}

func copyURL(class, exam, id uuid.UUID) string {
	return "/app/classes/" + class.String() + "/written-exams/" + exam.String() + "/copies/" + id.String()
}

// MyCopyURL is the student's download route of one of her scans.
func MyCopyURL(class, exam, id uuid.UUID) string {
	return "/app/me/classes/" + class.String() + "/written-exams/" + exam.String() + "/copies/" + id.String()
}

// owned loads the caller's class of the path for a read.
func owned(r *http.Request, a auth.Actor, q *dbq.Queries) (dbq.Class, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return dbq.Class{}, err
	}
	return classes.Owned(r.Context(), q, a, id)
}

// locked loads the caller's class of the path for a write, then the written
// exam of the path, both locked until the commit.
func locked(r *http.Request, a auth.Actor, q *dbq.Queries) (dbq.Class, uuid.UUID, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return dbq.Class{}, uuid.Nil, err
	}
	c, err := classes.Locked(r.Context(), q, a, id)
	if err != nil {
		return c, uuid.Nil, err
	}
	aid, err := pathID(r, "aid")
	if err != nil {
		return c, uuid.Nil, err
	}
	x, err := q.LockWrittenExam(r.Context(), dbq.LockWrittenExamParams{AssessmentID: aid, ClassID: c.ID, OrgID: c.OrgID})
	return c, x, noRows(err)
}

// load reads one written exam with its copies: 404 when it is not one of
// the class's.
func load(ctx context.Context, q *dbq.Queries, c dbq.Class, id uuid.UUID) (Exam, error) {
	x, err := q.ListWrittenExams(ctx, dbq.ListWrittenExamsParams{ClassID: c.ID, OrgID: c.OrgID, ID: &id})
	if err != nil {
		return Exam{}, err
	}
	if len(x) == 0 {
		return Exam{}, httpx.NotFound("not_found")
	}
	e := examOf(c.ID, x[0])
	rows, err := q.WrittenExamCopies(ctx, dbq.WrittenExamCopiesParams{AssessmentID: id, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return Exam{}, err
	}
	e.Copies = make([]Copy, 0, len(rows))
	for _, y := range rows {
		e.Copies = append(e.Copies, Copy{ID: y.ID, MemberID: y.MemberID, Name: y.Name, Mime: y.Mime, Size: y.Size, CreatedAt: y.CreatedAt,
			URL: copyURL(c.ID, id, y.ID)})
	}
	return e, nil
}

func answer(w http.ResponseWriter, r *http.Request, q *dbq.Queries, c dbq.Class, id uuid.UUID, status int) error {
	e, err := load(r.Context(), q, c, id)
	if err != nil {
		return err
	}
	return httpx.JSON(w, status, map[string]Exam{"exam": e})
}

// ---- Professor ----

// list answers GET /app/classes/{id}/written-exams: {exams}, newest date
// first (undated first), without their copies.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := owned(r, a, q)
	if err != nil {
		return err
	}
	rows, err := q.ListWrittenExams(r.Context(), dbq.ListWrittenExamsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	out := make([]Exam, 0, len(rows))
	for _, x := range rows {
		out = append(out, examOf(c.ID, x))
	}
	return httpx.JSON(w, http.StatusOK, map[string][]Exam{"exams": out})
}

// get answers GET /app/classes/{id}/written-exams/{aid}: {exam} with its
// copies.
func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := owned(r, a, q)
	if err != nil {
		return err
	}
	aid, err := pathID(r, "aid")
	if err != nil {
		return err
	}
	return answer(w, r, q, c, aid, http.StatusOK)
}

type examInput struct {
	Title      string     `json:"title"`
	CategoryID *uuid.UUID `json:"category_id"`
	MaxPoints  *float64   `json:"max_points"`
	// Date: the exam's date (an instant: the day's start in the
	// institution's zone); null: none.
	Date *time.Time `json:"date"`
}

// create answers POST /app/classes/{id}/written-exams {title, category_id,
// max_points (default 20), date}: 201 {exam}, a draft column of the
// gradebook. 400 invalid_title, invalid_max_points, invalid_closes_at,
// invalid_category; 409 too_many past the gradebook's manual columns.
// Audited gradebook.column_created and written_exam.created.
func (s *Service) create(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in examInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	points := 20.0
	if in.MaxPoints != nil {
		points = *in.MaxPoints
	}
	col, err := grading.CreateManual(r, q, a, c, grading.ManualColumn{Title: in.Title, CategoryID: in.CategoryID, MaxPoints: points, ClosesAt: in.Date})
	if err != nil {
		return err
	}
	if err := q.CreateWrittenExam(ctx, dbq.CreateWrittenExamParams{AssessmentID: col, OrgID: c.OrgID, ClassID: c.ID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "written_exam.created", "assessment", col, nil); err != nil {
		return err
	}
	return answer(w, r, q, c, col, http.StatusCreated)
}

// copyInput is the body of a scan's upload: the student's copy it belongs
// to, and a file the caller signed with purpose written_exam_copy and sent.
type copyInput struct {
	MemberID uuid.UUID `json:"member_id"`
	FileID   uuid.UUID `json:"file_id"`
}

// ownFile loads the caller's uploaded scan, checked in the bucket (outside
// any transaction: a round trip): 400 invalid_file_id when it is not theirs
// or not a written exam copy.
func (s *Service) ownFile(ctx context.Context, a auth.Actor, id uuid.UUID) (dbq.File, error) {
	if s.files == nil {
		return dbq.File{}, files.ErrNotConfigured
	}
	bad := httpx.BadRequest("invalid_file_id", "a scan you uploaded for a written exam")
	var f dbq.File
	scope := a.Scope()
	scope.ReadOnly = true
	err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		var err error
		f, err = dbq.New(tx).GetOrgFile(ctx, dbq.GetOrgFileParams{ID: id, OrgID: &a.ActiveOrgID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (f.Purpose != files.PurposeWrittenExamCopy || f.OwnerID != a.AccountID)) {
			return bad
		}
		return err
	})
	if err != nil {
		return f, err
	}
	return f, s.files.CheckUploaded(ctx, f)
}

// addCopy answers POST /app/classes/{id}/written-exams/{aid}/copies
// {member_id, file_id}: the professor attaches a scan to an active
// student's copy (whatever the exam's publication); 201 {exam}. 400
// invalid_member, invalid_file_id; 409 too_many_copies past MaxCopies for
// the student. Audited written_exam.copy_added {copy, member, file}.
func (s *Service) addCopy(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return err
	}
	var in copyInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	f, err := s.ownFile(ctx, a, in.FileID)
	if err != nil {
		return err
	}
	return s.attachCopy(w, r, a, in.MemberID, f)
}

// MaxInlineCopyBytes bounds a scan sent in the request itself (the MCP
// tools), below the 20 MB of an upload.
const MaxInlineCopyBytes = 5 << 20

// addInlineCopy answers POST /app/classes/{id}/written-exams/{aid}/copies/inline
// {member_id, name, content_base64}: the scan's bytes come in the request
// (5 MB at most) and are attached as addCopy does. 400 invalid_content,
// file_too_large, and addCopy's codes.
func (s *Service) addInlineCopy(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return err
	}
	if s.files == nil {
		return files.ErrNotConfigured
	}
	var in struct {
		MemberID      uuid.UUID `json:"member_id"`
		Name          string    `json:"name"`
		ContentBase64 string    `json:"content_base64"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, MaxInlineCopyBytes*4/3+64<<10); err != nil {
		return err
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(in.ContentBase64))
	if err != nil || len(data) == 0 {
		return httpx.BadRequest("invalid_content", "content_base64 is the scan's bytes in standard base64")
	}
	if len(data) > MaxInlineCopyBytes {
		return httpx.BadRequest("file_too_large", "a scan sent in the request has at most 5 MB")
	}
	ctx := r.Context()
	// Who may and which exam: checked before storing anything.
	if err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		_, _, err := locked(r, a, dbq.New(tx))
		return err
	}); err != nil {
		return err
	}
	f, err := s.files.StoreWrittenExamCopy(ctx, a, in.Name, data)
	if err != nil {
		return err
	}
	return s.attachCopy(w, r, a, in.MemberID, f)
}

// attachCopy attaches scan f to member's copy of the exam {aid}: 201 {exam}.
func (s *Service) attachCopy(w http.ResponseWriter, r *http.Request, a auth.Actor, member uuid.UUID, f dbq.File) error {
	ctx := r.Context()
	in := copyInput{MemberID: member, FileID: f.ID}
	w.Header().Set("Cache-Control", "no-store")
	return db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		c, exam, err := locked(r, a, q)
		if err != nil {
			return err
		}
		if _, err := q.WrittenExamMember(ctx, dbq.WrittenExamMemberParams{MemberID: in.MemberID, ClassID: c.ID, OrgID: c.OrgID}); errors.Is(err, pgx.ErrNoRows) {
			return httpx.BadRequest("invalid_member", "member_id is an active student of the class")
		} else if err != nil {
			return err
		}
		n, err := q.CountMemberCopies(ctx, dbq.CountMemberCopiesParams{AssessmentID: exam, MemberID: in.MemberID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		if n >= MaxCopies {
			return httpx.Conflict("too_many_copies", "at most 30 scans per student's copy")
		}
		id, err := attach(ctx, q, c, exam, in.MemberID, f)
		if err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "written_exam.copy_added", "assessment", exam, map[string]any{"copy": id, "member": in.MemberID, "file": f.ID}); err != nil {
			return err
		}
		return answer(w, r, q, c, exam, http.StatusCreated)
	})
}

// attach links scan f to the copy of member: 400 invalid_file_id for a file
// already attached or gone meanwhile.
func attach(ctx context.Context, q *dbq.Queries, c dbq.Class, exam, member uuid.UUID, f dbq.File) (uuid.UUID, error) {
	bad := httpx.BadRequest("invalid_file_id", "a scan you uploaded for a written exam, not attached yet")
	// Still there (the unreferenced-file cleanup may have taken it since).
	if _, err := q.GetOrgFile(ctx, dbq.GetOrgFileParams{ID: f.ID, OrgID: &c.OrgID}); errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, bad
	} else if err != nil {
		return uuid.Nil, err
	}
	// The update locks the file's row until the commit: a concurrent attach
	// of the same file waits here, then sees it taken.
	if err := q.MarkFileUploaded(ctx, dbq.MarkFileUploadedParams{ID: f.ID, OrgID: f.OrgID}); err != nil {
		return uuid.Nil, err
	}
	taken, err := q.WrittenExamFileTaken(ctx, dbq.WrittenExamFileTakenParams{FileID: f.ID, OrgID: c.OrgID})
	if err != nil {
		return uuid.Nil, err
	}
	if taken {
		return uuid.Nil, bad
	}
	id := db.NewID()
	if err := q.CreateWrittenExamCopy(ctx, dbq.CreateWrittenExamCopyParams{ID: id, AssessmentID: exam, OrgID: c.OrgID, ClassID: c.ID,
		MemberID: member, FileID: f.ID}); err != nil {
		// Backstop of the lock: the file attached meanwhile.
		if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) && pe.Code == "23505" {
			return uuid.Nil, bad
		}
		return uuid.Nil, err
	}
	return id, nil
}

// download answers GET /app/classes/{id}/written-exams/{aid}/copies/{cid}:
// a 302 to the scan's signed URL.
func (s *Service) download(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := owned(r, a, q)
	if err != nil {
		return err
	}
	aid, err := pathID(r, "aid")
	if err != nil {
		return err
	}
	cid, err := pathID(r, "cid")
	if err != nil {
		return err
	}
	x, err := q.WrittenExamCopy(r.Context(), dbq.WrittenExamCopyParams{ID: cid, AssessmentID: aid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	return s.redirect(w, r, q, c.OrgID, x.FileID)
}

// removeCopy answers DELETE
// /app/classes/{id}/written-exams/{aid}/copies/{cid}: 204; the file goes
// with the unreferenced-file cleanup. Audited written_exam.copy_removed
// {copy, member, file}.
func (s *Service) removeCopy(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, exam, err := locked(r, a, q)
	if err != nil {
		return err
	}
	cid, err := pathID(r, "cid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	x, err := q.WrittenExamCopy(ctx, dbq.WrittenExamCopyParams{ID: cid, AssessmentID: exam, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	if _, err := q.DeleteWrittenExamCopy(ctx, dbq.DeleteWrittenExamCopyParams{ID: cid, AssessmentID: exam, OrgID: c.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "written_exam.copy_removed", "assessment", exam, map[string]any{"copy": cid, "member": x.MemberID, "file": x.FileID}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- Student ----

// myDownload answers GET /app/me/classes/{id}/written-exams/{aid}/copies/{cid}:
// a 302 to the signed URL of one of the student's own scans, once the exam
// is published; 404 otherwise (someone else's, a draft).
func (s *Service) myDownload(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	m, err := q.MyActiveMember(ctx, dbq.MyActiveMemberParams{ClassID: id, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if err != nil {
		return noRows(err)
	}
	aid, err := pathID(r, "aid")
	if err != nil {
		return err
	}
	cid, err := pathID(r, "cid")
	if err != nil {
		return err
	}
	file, err := q.MyWrittenExamCopy(ctx, dbq.MyWrittenExamCopyParams{ID: cid, AssessmentID: aid, MemberID: m, ClassID: id, OrgID: a.ActiveOrgID})
	if err != nil {
		return noRows(err)
	}
	return s.redirect(w, r, q, a.ActiveOrgID, file)
}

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
