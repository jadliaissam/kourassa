package labs

// Lab submissions (M4-T02b): a student answers an exercise of a lab they see
// with text and files (any type, under 10 MB each, at most MaxAnswerFiles);
// each save that changes something is a new revision, and the latest is the
// answer. Saves are taken while the lab is open and before its due date,
// on the server's clock, or while the student's reopen runs (M4-T06). The professor reads every submission and its
// revisions; each new revision is pushed to the owner's grid (M4-T04).
// Spec: docs/specs/labs.md (Submissions).

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	// MaxAnswerFiles is the files of one answer (one revision).
	MaxAnswerFiles = 5
	maxAnswerLen   = 50000
)

// SubmissionRoutes registers the submission routes: the student's save and
// the professor's reads.
func (s *Service) SubmissionRoutes(reg *authz.Registry) {
	reg.Handle("PUT /app/me/classes/{id}/labs/{lid}/exercises/{eid}/submission", authz.Student, s.save)
	reg.Handle("GET /app/classes/{id}/labs/{lid}/submissions", authz.Professor, s.run(authz.Read, s.submissions))
	reg.Handle("GET /app/classes/{id}/labs/{lid}/submissions/{sid}", authz.Professor, s.run(authz.Read, s.submission))
}

// Answer is a student's latest answer to an exercise.
type Answer struct {
	ID        uuid.UUID `json:"id"`
	Rev       int32     `json:"rev"`
	TextMD    string    `json:"text_md"`
	Files     []File    `json:"files"`
	UpdatedAt time.Time `json:"updated_at"`
	// Feedback is the professor's mark (M4-T05), null without one.
	Feedback *Feedback `json:"feedback"`
}

// answers returns the student's answers in the lab, by exercise.
func answers(r *http.Request, q *dbq.Queries, org, lab, member uuid.UUID) (map[uuid.UUID]*Answer, error) {
	rows, err := q.MySubmissions(r.Context(), dbq.MySubmissionsParams{LabID: lab, MemberID: member, OrgID: org})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]*Answer, len(rows))
	for _, x := range rows {
		fs, err := q.SubmissionFiles(r.Context(), dbq.SubmissionFilesParams{SubmissionID: x.ID, OrgID: org})
		if err != nil {
			return nil, err
		}
		a := &Answer{ID: x.ID, Rev: x.Rev, TextMD: x.TextMd, Files: make([]File, 0, len(fs)), UpdatedAt: x.UpdatedAt,
			Feedback: feedbackView(x.FeedbackStatus, x.FeedbackComment, x.FeedbackRev, x.FeedbackAt, x.Rev)}
		for _, f := range fs {
			a.Files = append(a.Files, fileView(f.ID, f.Name, f.Mime, f.Size))
		}
		out[x.ExerciseID] = a
	}
	return out, nil
}

// save answers PUT /app/me/classes/{id}/labs/{lid}/exercises/{eid}/submission
// {rev, text_md, file_ids}: {answer}. rev is the revision the student edited
// from (0: none yet); another one is 409 submission_changed with the stored
// answer (another device saved meanwhile). Each file is a lab_submission
// file the student uploaded, in the bucket. Nothing changed: no revision.
// 404 for a lab the student does not see; 409 lab_closed once closed or
// past its due date (the server's clock), unless reopened for the student
// until a later instant (M4-T06), which also lifts a live lab's presence
// rule.
func (s *Service) save(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	var in struct {
		Rev     int32       `json:"rev"`
		TextMD  string      `json:"text_md"`
		FileIDs []uuid.UUID `json:"file_ids"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	text := strings.TrimRight(in.TextMD, " \n\t")
	if utf8.RuneCountInString(text) > maxAnswerLen || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return httpx.BadRequest("invalid_answer", "the answer is at most 50,000 characters")
	}
	if len(in.FileIDs) > MaxAnswerFiles {
		return httpx.BadRequest("too_many_files", "an answer has at most 5 files")
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range in.FileIDs {
		if seen[id] {
			return httpx.BadRequest("invalid_file_id", "a file is listed twice")
		}
		seen[id] = true
	}
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	lid, err := pathID(r, "lid")
	if err != nil {
		return err
	}
	eid, err := pathID(r, "eid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	// The files: the student's own answer files, checked in the bucket
	// (outside the transaction: a round trip each).
	fs := make([]dbq.File, 0, len(in.FileIDs))
	if len(in.FileIDs) > 0 {
		if s.files == nil {
			return files.ErrNotConfigured
		}
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Role: a.Kind, ReadOnly: true}, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			for _, id := range in.FileIDs {
				f, err := q.GetOrgFile(ctx, dbq.GetOrgFileParams{ID: id, OrgID: &a.ActiveOrgID})
				if errors.Is(err, pgx.ErrNoRows) || (err == nil && (f.Purpose != files.PurposeLabSubmission || f.OwnerID != a.AccountID)) {
					return httpx.BadRequest("invalid_file_id", "a file is not one you uploaded for a lab answer")
				} else if err != nil {
					return err
				}
				fs = append(fs, f)
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, f := range fs {
			if err := s.files.CheckUploaded(ctx, f); err != nil {
				return err
			}
		}
	}
	var (
		out    Answer
		pushed *Submission // a new revision, pushed once committed (M4-T04)
	)
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		pushed = nil
		q := dbq.New(tx)
		member, err := q.MyActiveMember(ctx, dbq.MyActiveMemberParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		// The lab under a shared lock (saves run side by side; a close by
		// the professor or the sweeper waits for them, or is seen), then as
		// the student sees it.
		lab, err := q.SaveContext(ctx, dbq.SaveContextParams{ID: lid, ClassID: cid, OrgID: a.ActiveOrgID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		// The lab as the student sees it, with their reopen (M4-T06) while
		// it runs on the same clock as the due date.
		now := s.now()
		mine, err := q.MyLab(ctx, dbq.MyLabParams{ID: lid, ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID, Now: now})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		reopened := mine.ExtensionUntil != nil
		// An archived class or org, or an owner no longer active: read only.
		if reason := classes.ReadOnlyReason(dbq.Class{ArchivedAt: lab.ClassArchivedAt}, dbq.Org{ArchivedAt: lab.OrgArchivedAt}, lab.OwnerStatus); reason != "" {
			return classes.ErrReadOnly(reason)
		}
		// Open and before its due date, or reopened for this student.
		if !reopened && (lab.State != Open || (lab.ClosesAt != nil && !lab.ClosesAt.After(now))) {
			return httpx.Conflict("lab_closed", "the lab is closed")
		}
		ex, err := q.LabExerciseOf(ctx, dbq.LabExerciseOfParams{ID: eid, LabID: lid, OrgID: a.ActiveOrgID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && lab.Kind == Live && ex.ReleasedAt == nil) {
			// Another lab's, or a live lab's exercise not released yet.
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		// A live lab: only a student checked in, marked present or late in
		// its session answers (M4-T03), or one it was reopened for (an
		// excused absence, M4-T06).
		if lab.Kind == Live && lab.SessionID != nil && !reopened {
			if ok, err := isPresent(ctx, q, a.ActiveOrgID, *lab.SessionID, member); err != nil {
				return err
			} else if !ok {
				return httpx.Forbidden("not_present")
			}
		}
		cur, err := q.LockSubmission(ctx, dbq.LockSubmissionParams{ExerciseID: eid, MemberID: member, OrgID: a.ActiveOrgID})
		exists := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var base int32
		if exists {
			base = cur.Rev
		}
		if in.Rev != base {
			return httpx.Conflict("submission_changed", "the answer changed since you opened it (another device?)")
		}
		subID := cur.ID
		if exists {
			// Nothing changed: no revision.
			prev, err := q.SubmissionFiles(ctx, dbq.SubmissionFilesParams{SubmissionID: cur.ID, OrgID: a.ActiveOrgID})
			if err != nil {
				return err
			}
			ids := make([]uuid.UUID, 0, len(prev))
			for _, f := range prev {
				ids = append(ids, f.ID)
			}
			if cur.TextMd == text && slices.Equal(ids, in.FileIDs) {
				return nil
			}
		} else {
			if text == "" && len(fs) == 0 {
				return httpx.BadRequest("invalid_answer", "an answer has text or a file")
			}
			subID = db.NewID()
			n, err := q.CreateSubmission(ctx, dbq.CreateSubmissionParams{ID: subID, OrgID: a.ActiveOrgID, ClassID: cid, LabID: lid, ExerciseID: eid, MemberID: member, TextMd: text})
			if err != nil {
				return err
			} else if n == 0 {
				// Another first save of the same student (another device) made it first.
				return httpx.Conflict("submission_changed", "the answer changed since you opened it (another device?)")
			}
		}
		rev := base + 1
		if exists {
			if err := q.UpdateSubmission(ctx, dbq.UpdateSubmissionParams{ID: subID, OrgID: a.ActiveOrgID, Rev: rev, TextMd: text}); err != nil {
				return err
			}
		}
		revID := db.NewID()
		if err := q.CreateRevision(ctx, dbq.CreateRevisionParams{ID: revID, OrgID: a.ActiveOrgID, ClassID: cid, SubmissionID: subID, Rev: rev, TextMd: text}); err != nil {
			return err
		}
		for i, f := range fs {
			// Still there (the unreferenced-file cleanup may have taken an
			// old unattached file since the check above).
			if _, err := q.GetOrgFile(ctx, dbq.GetOrgFileParams{ID: f.ID, OrgID: &a.ActiveOrgID}); errors.Is(err, pgx.ErrNoRows) {
				return httpx.BadRequest("invalid_file_id", "a file is not one you uploaded for a lab answer")
			} else if err != nil {
				return err
			}
			if err := q.MarkFileUploaded(ctx, dbq.MarkFileUploadedParams{ID: f.ID, OrgID: f.OrgID}); err != nil {
				return err
			}
			if err := q.AddRevisionFile(ctx, dbq.AddRevisionFileParams{RevisionID: revID, FileID: f.ID, OrgID: a.ActiveOrgID, ClassID: cid, Position: int32(i)}); err != nil {
				return err
			}
		}
		pushed = &Submission{LabID: lid, ExerciseID: eid, MemberID: member, SubmissionID: subID, Rev: rev}
		return audit.Org(ctx, q, a, a.ActiveOrgID, "lab.answer_saved", "lab", lid, map[string]any{"exercise": eid, "rev": rev, "files": len(fs)})
	})
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) && he.Code == "submission_changed" {
			return s.answerConflict(w, r, a, cid, lid, eid)
		}
		return err
	}
	if pushed != nil {
		s.publish(lid, SubmissionUpdated, *pushed)
	}
	// The stored answer, as the lab view gives it.
	err = db.InTx(ctx, s.pool, db.Scope{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Role: a.Kind, ReadOnly: true}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		member, err := q.MyActiveMember(ctx, dbq.MyActiveMemberParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
		if err != nil {
			return err
		}
		all, err := answers(r, q, a.ActiveOrgID, lid, member)
		if err != nil {
			return err
		}
		if x := all[eid]; x != nil {
			out = *x
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Answer{"answer": out})
}

// answerConflict answers 409 submission_changed with the stored answer, so
// the student sees what is there and can save over it.
func (s *Service) answerConflict(w http.ResponseWriter, r *http.Request, a auth.Actor, cid, lid, eid uuid.UUID) error {
	var cur *Answer
	err := db.InTx(r.Context(), s.pool, db.Scope{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Role: a.Kind, ReadOnly: true}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		member, err := q.MyActiveMember(r.Context(), dbq.MyActiveMemberParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
		if err != nil {
			return err
		}
		all, err := answers(r, q, a.ActiveOrgID, lid, member)
		cur = all[eid]
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusConflict, map[string]any{
		"error":  map[string]string{"code": "submission_changed", "message": "the answer changed since you opened it"},
		"answer": cur,
	})
}

// SubmissionSummary is one student's answer to one exercise, in the
// professor's list.
type SubmissionSummary struct {
	ID         uuid.UUID `json:"id"`
	ExerciseID uuid.UUID `json:"exercise_id"`
	MemberID   uuid.UUID `json:"member_id"`
	Name       string    `json:"name"`
	Rev        int32     `json:"rev"`
	Files      int32     `json:"files"`
	UpdatedAt  time.Time `json:"updated_at"`
	// Feedback is the mark and the revision it was given on (M4-T05).
	Feedback *Mark `json:"feedback"`
}

// GridStudent is a row of the progress grid (M4-T04): a student expected
// to answer.
type GridStudent struct {
	MemberID uuid.UUID `json:"member_id"`
	Name     string    `json:"name"`
	// ExtensionUntil is the lab's reopen for this student (M4-T06), past
	// or not; null: none.
	ExtensionUntil *time.Time `json:"extension_until"`
}

// GridExtension is a lab's reopen for a student (M4-T06), listed or not
// (a member no longer in the grid's rows keeps it until removed).
type GridExtension struct {
	MemberID uuid.UUID `json:"member_id"`
	Name     string    `json:"name"`
	Until    time.Time `json:"until"`
}

// submissions answers GET /app/classes/{id}/labs/{lid}/submissions:
// {students, submissions, extensions}: the students expected to answer (the class's
// active members; a live lab's session group only, when it has one; M4-T04)
// and every answer of the lab with its student, and every reopen (M4-T06)
// with its student (the class's owner; another professor's class 404).
func (s *Service) submissions(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := class(r, a, q, false)
	if err != nil {
		return err
	}
	lid, err := pathID(r, "lid")
	if err != nil {
		return err
	}
	if _, err := q.GetLab(r.Context(), dbq.GetLabParams{ID: lid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return noRows(err)
	}
	students, err := q.LabStudents(r.Context(), dbq.LabStudentsParams{LabID: lid, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	rows, err := q.LabSubmissions(r.Context(), dbq.LabSubmissionsParams{LabID: lid, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	exts, err := q.LabExtensions(r.Context(), dbq.LabExtensionsParams{LabID: lid, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	reopens := make([]GridExtension, 0, len(exts))
	for _, x := range exts {
		reopens = append(reopens, GridExtension{x.MemberID, x.Name, x.Until})
	}
	who := make([]GridStudent, 0, len(students))
	for _, x := range students {
		who = append(who, GridStudent{x.MemberID, x.Name, x.ExtensionUntil})
	}
	out := make([]SubmissionSummary, 0, len(rows))
	for _, x := range rows {
		out = append(out, SubmissionSummary{x.ID, x.ExerciseID, x.MemberID, x.Name, x.Rev, x.Files, x.UpdatedAt, markView(x.FeedbackStatus, x.FeedbackRev)})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"students": who, "submissions": out, "extensions": reopens})
}

// Revision is one save of an answer.
type Revision struct {
	Rev       int32     `json:"rev"`
	TextMD    string    `json:"text_md"`
	Files     []File    `json:"files"`
	CreatedAt time.Time `json:"created_at"`
}

// SubmissionDetail is an answer with its revisions, newest first.
type SubmissionDetail struct {
	ID         uuid.UUID  `json:"id"`
	ExerciseID uuid.UUID  `json:"exercise_id"`
	MemberID   uuid.UUID  `json:"member_id"`
	Name       string     `json:"name"`
	Rev        int32      `json:"rev"`
	UpdatedAt  time.Time  `json:"updated_at"`
	Revisions  []Revision `json:"revisions"`
	// Feedback is the professor's mark (M4-T05), null without one.
	Feedback *Feedback `json:"feedback"`
}

// submission answers GET /app/classes/{id}/labs/{lid}/submissions/{sid}:
// {submission} with its revisions (the class's owner).
func (s *Service) submission(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := class(r, a, q, false)
	if err != nil {
		return err
	}
	lid, err := pathID(r, "lid")
	if err != nil {
		return err
	}
	sid, err := pathID(r, "sid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.GetLab(ctx, dbq.GetLabParams{ID: lid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return noRows(err)
	}
	x, err := q.GetLabSubmission(ctx, dbq.GetLabSubmissionParams{ID: sid, LabID: lid, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	revs, err := q.SubmissionRevisions(ctx, dbq.SubmissionRevisionsParams{SubmissionID: sid, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	fs, err := q.RevisionFiles(ctx, dbq.RevisionFilesParams{SubmissionID: sid, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	byRev := map[uuid.UUID][]File{}
	for _, f := range fs {
		byRev[f.RevisionID] = append(byRev[f.RevisionID], fileView(f.ID, f.Name, f.Mime, f.Size))
	}
	out := SubmissionDetail{ID: x.ID, ExerciseID: x.ExerciseID, MemberID: x.MemberID, Name: x.Name, Rev: x.Rev, UpdatedAt: x.UpdatedAt, Revisions: make([]Revision, 0, len(revs)),
		Feedback: feedbackView(x.FeedbackStatus, x.FeedbackComment, x.FeedbackRev, x.FeedbackAt, x.Rev)}
	for _, rv := range revs {
		f := byRev[rv.ID]
		if f == nil {
			f = []File{}
		}
		out.Revisions = append(out.Revisions, Revision{rv.Rev, rv.TextMd, f, rv.CreatedAt})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]SubmissionDetail{"submission": out})
}
