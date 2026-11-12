package attempts_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

type progressList struct {
	Students []attempts.Progress `json:"students"`
}

func (f fixture) progress(t *testing.T, x world, c *http.Cookie) (int, progressList) {
	t.Helper()
	rec := f.do("GET", "/app/classes/"+x.class.String()+"/quizzes/"+x.quiz.String()+"/progress", "", c)
	var v progressList
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	return rec.Code, v
}

// send sends a client message and returns its ack.
func (s student) send(typ string, data any) realtime.Envelope {
	s.t.Helper()
	id := uuid.NewString()
	b, _ := json.Marshal(map[string]any{"id": id, "type": typ, "data": data})
	if err := s.ws.Write(context.Background(), websocket.MessageText, b); err != nil {
		s.t.Fatal(err)
	}
	for {
		m := s.next()
		if m.Type == "ack" && m.ID == id {
			return m
		}
	}
}

func (s student) next() realtime.Envelope {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, raw, err := s.ws.Read(ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	var m realtime.Envelope
	if err := json.Unmarshal(raw, &m); err != nil {
		s.t.Fatal(err)
	}
	return m
}

// pushed waits for the next attempt.progress on the socket.
func (s student) pushed() attempts.Progress {
	s.t.Helper()
	for {
		m := s.next()
		if m.Type == attempts.ProgressEvent {
			var p attempts.Progress
			if err := json.Unmarshal(m.Data, &p); err != nil {
				s.t.Fatal(err)
			}
			return p
		}
	}
}

// quiet fails if an attempt.progress arrives within d (the socket is
// closed after: a read's timeout ends it).
func (s student) quiet(d time.Duration) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	for {
		_, raw, err := s.ws.Read(ctx)
		if err != nil {
			return
		}
		var m realtime.Envelope
		if json.Unmarshal(raw, &m) == nil && m.Type == attempts.ProgressEvent {
			s.t.Errorf("pushed after the leave: %s", raw)
			return
		}
	}
}

// TestLiveProgress (M3-T11): the professor's list of the class's students
// with their attempt, and each change pushed on the quiz's staff channel
// after its commit; another professor neither reads nor watches it; a
// reconnect reads the list again and finds what the database holds.
func TestLiveProgress(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	x := f.world(t, false)
	status, list := f.progress(t, x, w.ProfA)
	if status != http.StatusOK || len(list.Students) != 1 || list.Students[0].State != "not_started" || list.Students[0].AttemptID != nil {
		t.Fatalf("before: %d %+v", status, list)
	}
	if status, _ := f.progress(t, x, w.ProfB); status != http.StatusNotFound {
		t.Errorf("another professor reads: %d", status)
	}
	if status, _ := f.progress(t, x, w.StudentAC); status != http.StatusForbidden {
		t.Errorf("a student reads: %d", status)
	}
	other := f.socket(t, srv, w.ProfB)
	if m := other.send(attempts.ProgressWatch, map[string]any{"quiz_id": x.quiz}); code(m) != "not_found" {
		t.Errorf("another professor watches: %s", code(m))
	}
	prof := f.socket(t, srv, w.ProfA)
	if m := prof.send(attempts.ProgressWatch, map[string]any{"quiz_id": x.quiz}); m.OK == nil || !*m.OK {
		t.Fatalf("watch: %s", code(m))
	}

	*f.now = at(9, 30)
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	if p := prof.pushed(); p.State != attempts.InProgress || p.AttemptID == nil || *p.AttemptID != a.ID || *p.Answered != 0 || *p.Questions != 4 {
		t.Fatalf("start pushed: %+v", p)
	}
	s := f.socket(t, srv, w.StudentAC)
	q := a.Questions[0]
	s.save(a.ID, q.QuestionID, 1, q.Choices[0].ID)
	if p := prof.pushed(); *p.Answered != 1 {
		t.Errorf("save pushed: %+v", p)
	}
	s.save(a.ID, q.QuestionID, 2, nil) // cleared: not answered any more
	if p := prof.pushed(); *p.Answered != 0 {
		t.Errorf("clear pushed: %+v", p)
	}
	s.save(a.ID, q.QuestionID, 3, q.Choices[1].ID)
	prof.pushed()

	// A reconnect: the list holds what the database does.
	_, list = f.progress(t, x, w.ProfA)
	st := list.Students[0]
	if st.State != attempts.InProgress || *st.Answered != 1 || *st.Questions != 4 || !st.DeadlineAt.Equal(a.DeadlineAt) || st.Name == "" || *st.AttemptsUsed != 1 {
		t.Errorf("list: %+v", st)
	}
	f.do("POST", "/app/attempts/"+a.ID.String()+"/submit", `{"revs":{}}`, w.StudentAC)
	if p := prof.pushed(); p.State != attempts.Scored {
		t.Errorf("submit pushed: %+v", p)
	}
	_, list = f.progress(t, x, w.ProfA)
	if list.Students[0].State != attempts.Scored {
		t.Errorf("after the submit: %+v", list.Students[0])
	}
	// After the leave, nothing more (an extension would be pushed).
	prof.send(attempts.ProgressLeave, map[string]any{})
	ext := "/app/classes/" + x.class.String() + "/quizzes/" + x.quiz.String() + "/extensions/" + x.member.String()
	if rec := f.do("PUT", ext, `{"minutes":5}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("extend: %d %s", rec.Code, rec.Body)
	}
	prof.quiet(300 * time.Millisecond)
}

// TestExtensionPastClose (M3-T11 acceptance): an extension given on the
// spot, also once the quiz is closed for a student still in their attempt,
// moves their deadline past the close and they go on saving; the student is
// told (attempt.updated); without an attempt running, a closed quiz takes
// no extension.
func TestExtensionPastClose(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	x := f.world(t, false)
	ext := "/app/classes/" + x.class.String() + "/quizzes/" + x.quiz.String() + "/extensions/" + x.member.String()
	// 11:50 local (10:50 UTC): 20 minutes, but the quiz closes at 12:00 local.
	*f.now = at(10, 50)
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	if !a.DeadlineAt.Equal(at(11, 0)) {
		t.Fatalf("deadline: %s", a.DeadlineAt)
	}
	s := f.socket(t, srv, w.StudentAC)
	prof := f.socket(t, srv, w.ProfA)
	if m := prof.send(attempts.ProgressWatch, map[string]any{"quiz_id": x.quiz}); m.OK == nil || !*m.OK {
		t.Fatalf("watch: %s", code(m))
	}
	q := a.Questions[0]
	*f.now = at(10, 58)
	if rec := f.do("PUT", ext, `{"minutes":15}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("extend while open: %d %s", rec.Code, rec.Body)
	}
	// The panel follows: the new deadline and the extension.
	if p := prof.pushed(); p.MemberID != x.member || p.AttemptID == nil || *p.AttemptID != a.ID || !p.DeadlineAt.Equal(at(11, 15)) || p.ExtensionMinutes == nil || *p.ExtensionMinutes != 15 {
		t.Errorf("extension pushed: %+v", p)
	}
	// Past the close: the student goes on.
	*f.now = at(11, 5)
	if r := s.rev(s.save(a.ID, q.QuestionID, 1, q.Choices[0].ID)); r != 1 {
		t.Fatalf("save past the close: %d", r)
	}
	prof.pushed()
	// Closed, the attempt running: less time is refused (it would cut them off).
	*f.now = at(11, 10)
	for _, body := range []string{`{"minutes":0}`, `{"minutes":10}`, `{"minutes":15}`} {
		if rec := f.do("PUT", ext, body, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "quiz_locked" {
			t.Errorf("shorten once closed %s: %d %s", body, rec.Code, rec.Body)
		}
	}
	// 15 more minutes on the spot.
	if rec := f.do("PUT", ext, `{"minutes":30}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("extend once closed: %d %s", rec.Code, rec.Body)
	}
	if p := prof.pushed(); !p.DeadlineAt.Equal(at(11, 30)) || *p.ExtensionMinutes != 30 {
		t.Errorf("extension once closed pushed: %+v", p)
	}
	b := attempt(t, f.do("GET", "/app/attempts/"+a.ID.String(), "", w.StudentAC))
	if !b.DeadlineAt.Equal(at(11, 30)) {
		t.Errorf("new deadline: %s", b.DeadlineAt)
	}
	*f.now = at(11, 25)
	if r := s.rev(s.save(a.ID, q.QuestionID, 2, q.Choices[1].ID)); r != 2 {
		t.Errorf("save on the extension: %d", r)
	}
	var told int
	_ = f.owner.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE topic = $1 AND type = 'attempt.updated'`, "user:"+w.StudentA.ID.String()).Scan(&told)
	if told != 2 {
		t.Errorf("student told %d times", told)
	}
	// Past it, and once over, no more extension.
	*f.now = at(11, 31)
	if m := s.save(a.ID, q.QuestionID, 3, q.Choices[0].ID); code(m) != "attempt_closed" {
		t.Errorf("save after the extension: %s", code(m))
	}
	if rec := f.do("PUT", ext, `{"minutes":60}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "quiz_locked" {
		t.Errorf("extend a closed quiz, no attempt running: %d %s", rec.Code, rec.Body)
	}
	// The sweeper submits and scores it at its deadline: pushed with its
	// number and submit time.
	if err := f.att.SubmitDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	for {
		p := prof.pushed()
		if p.State != attempts.Scored {
			continue // the save pushed above
		}
		if p.AttemptNo == nil || *p.AttemptNo != 1 || p.SubmittedAt == nil || !p.SubmittedAt.Equal(at(11, 30)) {
			t.Errorf("sweeper pushed: %+v", p)
		}
		break
	}
}
