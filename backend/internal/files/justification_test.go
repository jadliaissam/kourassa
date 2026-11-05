package files_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
)

// TestJustificationFileReaders (M1-T21): a justification (often a medical
// certificate) is read by the student who uploaded it and the professor who
// owns its class; not by another professor of the org, another org, nor the
// platform admin.
func TestJustificationFileReaders(t *testing.T) {
	f := newFixture(t, files.TestStore(t))
	w := f.world
	ctx := context.Background()
	q := dbq.New(f.owner)
	org := w.A.Org.ID
	course, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: w.A.Professor.ID, Title: "Algo", Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	class, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course.ID, SemesterID: sem.ID, OwnerID: w.A.Professor.ID,
		Title: "L3", JoinCode: "JVSTFG23", DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	member, err := q.CreateClassMember(ctx, dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: org, ClassID: class.ID, AccountID: w.StudentA.ID, Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	session, err := q.CreateAttendanceSession(ctx, dbq.CreateAttendanceSessionParams{ID: db.NewID(), OrgID: org, ClassID: class.ID, Status: "open", OpenedAt: &now,
		EndsAt: now.Add(time.Hour), LateAfterMinutes: 10, Secret: make([]byte, 32), CreatedBy: w.A.Professor.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.CheckIn(ctx, dbq.CheckInParams{SessionID: session.ID, MemberID: member.ID, ClassID: class.ID, OrgID: org, Status: "late", Source: "manual"}); err != nil {
		t.Fatal(err)
	}
	file, err := q.CreateFile(ctx, dbq.CreateFileParams{ID: db.NewID(), OwnerKind: files.OwnerOrg, OrgID: &org, OwnerID: w.StudentA.ID, Purpose: files.PurposeJustification,
		ObjectKey: "orgs/" + org.String() + "/" + uuid.NewString(), Name: "certificat.pdf", Mime: "application/pdf", Size: 10})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE files SET uploaded_at = now() WHERE id = $1`, file.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateJustification(ctx, dbq.CreateJustificationParams{ID: db.NewID(), OrgID: org, ClassID: class.ID, SessionID: session.ID, MemberID: member.ID, FileID: &file.ID}); err != nil {
		t.Fatal(err)
	}
	prof2, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "p2@files.test", DisplayName: "P2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: org, ProfessorID: prof2.ID}); err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, prof2, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	s2 := &http.Cookie{Name: auth.CookieName, Value: sess.Token}
	for name, tc := range map[string]struct {
		c    *http.Cookie
		code int
	}{
		"the student":             {w.StudentAC, http.StatusFound},
		"the class's professor":   {w.ProfA, http.StatusFound},
		"another professor":       {s2, http.StatusNotFound},
		"another org's professor": {w.ProfB, http.StatusNotFound},
		"the platform admin":      {w.AdminC, http.StatusNotFound},
	} {
		if rec := download(t, f.h, file.ID, tc.c); rec.Code != tc.code {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
}
