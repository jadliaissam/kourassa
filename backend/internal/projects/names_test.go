package projects_test

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
)

// The org's student look-up in the viewer's language (docs/plans/NAMES.md
// decisions 5 and 6): French keeps the index's order on the Latin name; Arabic
// shows and sorts the Arabic names, the Latin one when there is none.
func TestStudentLookupNamesByLocale(t *testing.T) {
	f := newFixture(t)
	w := f.world
	var fr, ar []string
	for _, s := range []struct{ latin, arabic string }{{"Zineb Look", "زينب"}, {"Amine Look", "أمين"}, {"Karim Look", ""}} {
		id, _ := f.student(t, w.A.Org.ID, s.latin, "active", "")
		fr, ar = append(fr, s.latin), append(ar, s.latin)
		if s.arabic != "" {
			authztest.SetArabicName(t, f.owner, id, s.arabic)
			ar[len(ar)-1] = s.arabic
		}
	}
	for _, x := range []struct {
		locale string
		want   []string
	}{{"fr", authztest.ByShownName(t, f.owner, fr)}, {"ar", authztest.ByShownName(t, f.owner, ar)}} {
		rec := authztest.RequestIn(f.h, x.locale, "GET", "/app/projects/students?q=look", "", w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", x.locale, rec.Code, rec.Body)
		}
		var got []string
		for _, s := range decode[studentsResp](t, rec).Students {
			got = append(got, s.DisplayName)
		}
		if !slices.Equal(got, x.want) {
			t.Errorf("%s: %q, want %q", x.locale, got, x.want)
		}
	}
}

// What a post answers names its author in the poster's language
// (names.Pick in the scope's locale): the feedback's author and the report's
// submitter.
func TestPostedAuthorNameByLocale(t *testing.T) {
	rf := newReportsFixture(t)
	w := rf.world
	authztest.SetArabicName(t, rf.owner, w.A.Professor.ID, "سعيد بنعلي")
	authztest.SetArabicName(t, rf.owner, w.StudentA.ID, "سارة")
	p := rf.create(t, w.ProfA, fmt.Sprintf(`{"title":"PFE Names","kind":"pfe","student_ids":[%q]}`, w.StudentA.ID))
	for i, x := range []struct{ locale, prof, student string }{
		{"fr", w.A.Professor.DisplayName, w.StudentA.DisplayName}, {"ar", "سعيد بنعلي", "سارة"},
	} {
		fid := rf.uploadReportFile(t, w.StudentAC, fmt.Sprintf("rapport-%d.pdf", i), []byte("%PDF-1.4\nnames\n"))
		rec := authztest.RequestIn(rf.h, x.locale, "POST", "/app/me/projects/"+p.ID.String()+"/reports", fmt.Sprintf(`{"note_md":"v","file_ids":[%q]}`, fid), w.StudentAC)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s submit: %d %s", x.locale, rec.Code, rec.Body)
		}
		rep := decode[reportResp](t, rec).Report
		if rep.SubmittedByName != x.student {
			t.Errorf("%s submitted_by_name %q, want %q", x.locale, rep.SubmittedByName, x.student)
		}
		rec = authztest.RequestIn(rf.h, x.locale, "POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p.ID, rep.ID), `{"status":"commented","comment_md":"ok"}`, w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s feedback: %d %s", x.locale, rec.Code, rec.Body)
		}
		if got := decode[feedbackResp](t, rec).Feedback.AuthorName; got != x.prof {
			t.Errorf("%s author_name %q, want %q", x.locale, got, x.prof)
		}
	}
}
