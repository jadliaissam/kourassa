package labs_test

import (
	"context"
	"net/http"
	"testing"
)

// TestLiveLabManualClose (owner 2026-12-05): the professor's close of a
// running live lab closes the lab alone: its session stays open, the
// student still sees the lab, closed, and a save is 409 lab_closed; the
// same again changes nothing. A live lab opened while its session is
// planned stays unseen until the session opens (the spec's rule: the cause
// of "a live lab is not visible to students").
func TestLiveLabManualClose(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, planned, open, _ := f.class(t, "LBCLSDRA")
	base := "/app/classes/" + class.String() + "/labs"
	student, member := f.liveMember(t, class, nil)
	f.record(t, class, open, member, "present", "qr")

	// The planned session's live lab, open: unseen.
	early := lab(t, f.do("POST", base, `{"title":"Plus tard","kind":"live","session_id":"`+planned.String()+`"}`, w.ProfA))
	if rec := f.do("POST", base+"/"+early.ID.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open on a planned session: %d %s", rec.Code, rec.Body)
	}
	if got := myLabs(t, f, class, student); len(got) != 0 {
		t.Errorf("a live lab of a planned session listed: %+v", got)
	}

	// The open session's live lab: seen, answered.
	l := lab(t, f.do("POST", base, `{"title":"En direct","kind":"live","session_id":"`+open.String()+`"}`, w.ProfA))
	one := base + "/" + l.ID.String()
	ex := lab(t, f.do("POST", one+"/exercises", `{"title":"Ex","body_md":""}`, w.ProfA)).Items[0].ID
	f.do("POST", one+"/exercises/"+ex.String()+"/release", "", w.ProfA)
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	if got := myLabs(t, f, class, student); len(got) != 1 || got[0].ID != l.ID || got[0].State != "open" {
		t.Fatalf("the open live lab: %+v", got)
	}
	saveURL := "/app/me/classes/" + class.String() + "/labs/" + l.ID.String() + "/exercises/" + ex.String() + "/submission"
	if rec := f.do("PUT", saveURL, `{"rev":0,"text_md":"a","file_ids":[]}`, student); rec.Code != http.StatusOK {
		t.Fatalf("a save while open: %d %s", rec.Code, rec.Body)
	}

	// The professor closes it by hand, twice.
	for range 2 {
		if rec := f.do("POST", one+"/close", "", w.ProfA); rec.Code != http.StatusOK || lab(t, rec).State != "closed" {
			t.Fatalf("close: %d %s", rec.Code, rec.Body)
		}
	}
	var status string
	if err := f.owner.QueryRow(context.Background(), `SELECT status FROM attendance_sessions WHERE id = $1`, open).Scan(&status); err != nil || status != "open" {
		t.Errorf("the session after the lab's close: %q %v", status, err)
	}
	if got := myLabs(t, f, class, student); len(got) != 1 || got[0].State != "closed" {
		t.Errorf("the student's list after the close: %+v", got)
	}
	if code, v := myLab(t, f, class, l.ID, student); code != http.StatusOK || v.State != "closed" || len(v.Exercises) != 1 || v.Exercises[0].Answer == nil {
		t.Errorf("the student's lab after the close: %d %+v", code, v)
	}
	if rec := f.do("PUT", saveURL, `{"rev":1,"text_md":"b","file_ids":[]}`, student); rec.Code != http.StatusConflict || errCode(rec) != "lab_closed" {
		t.Errorf("a save after the close: %d %s", rec.Code, rec.Body)
	}
	// A closed lab does not open again.
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "invalid_state" {
		t.Errorf("open a closed lab: %d %s", rec.Code, rec.Body)
	}
}
