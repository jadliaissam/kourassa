package attempts_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// student is a socket of the student's, for answer saves.
type student struct {
	t  *testing.T
	ws *websocket.Conn
}

func (f fixture) socket(t *testing.T, srv *httptest.Server, c *http.Cookie) student {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/app/ws?v=1", &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {c.String()}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	return student{t: t, ws: ws}
}

// save sends attempt.answer_save and returns its ack (other messages skipped).
func (s student) save(attempt, question uuid.UUID, rev int64, answer any) realtime.Envelope {
	s.t.Helper()
	id := uuid.NewString()
	b, _ := json.Marshal(map[string]any{"id": id, "type": attempts.AnswerSaveMessage,
		"data": map[string]any{"attempt_id": attempt, "question_id": question, "rev": rev, "answer": answer}})
	if err := s.ws.Write(context.Background(), websocket.MessageText, b); err != nil {
		s.t.Fatal(err)
	}
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, raw, err := s.ws.Read(ctx)
		cancel()
		if err != nil {
			s.t.Fatal(err)
		}
		var m realtime.Envelope
		if err := json.Unmarshal(raw, &m); err != nil {
			s.t.Fatal(err)
		}
		if m.Type == "ack" && m.ID == id {
			return m
		}
	}
}

// rev is a successful ack's stored rev; -1 (with the code in the test log) otherwise.
func (s student) rev(m realtime.Envelope) int64 {
	if m.OK == nil || !*m.OK {
		return -1
	}
	var v attempts.Saved
	_ = json.Unmarshal(m.Data, &v)
	return v.Rev
}

func code(m realtime.Envelope) string {
	if m.Error == nil {
		return ""
	}
	return m.Error.Code
}

// byKind is the attempt's question of a kind.
func byKind(a attempts.Attempt, kind string) attempts.Question {
	for _, q := range a.Questions {
		if q.Kind == kind {
			return q
		}
	}
	panic(kind)
}

func storedAnswer(a attempts.Attempt, q uuid.UUID) (int64, string) {
	for _, x := range a.Answers {
		if x.QuestionID == q {
			return x.Rev, string(x.Answer)
		}
	}
	return 0, ""
}

// TestAnswerSave (M3-T08 acceptance): the protocol. A save applies only
// above the stored rev (out of order and duplicates change nothing and are
// acked with the stored rev), fits its question, and is refused past the
// deadline; a read on another device resumes from the stored answers.
func TestAnswerSave(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	x := f.world(t, true)
	*f.now = at(9, 30)
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	s := f.socket(t, srv, w.StudentAC)
	single := byKind(a, "single")
	right, wrong := single.Choices[0].ID, single.Choices[1].ID

	if r := s.rev(s.save(a.ID, single.QuestionID, 1, right)); r != 1 {
		t.Fatalf("first save: %d", r)
	}
	// Out of order: rev 3 arrives before rev 2; rev 2 is acked with 3 and changes nothing.
	if r := s.rev(s.save(a.ID, single.QuestionID, 3, wrong)); r != 3 {
		t.Errorf("rev 3: %d", r)
	}
	if r := s.rev(s.save(a.ID, single.QuestionID, 2, right)); r != 3 {
		t.Errorf("stale rev 2: %d", r)
	}
	// A duplicate (a resend after a reconnect): the same ack, nothing written.
	if r := s.rev(s.save(a.ID, single.QuestionID, 3, right)); r != 3 {
		t.Errorf("duplicate rev 3: %d", r)
	}
	b := attempt(t, f.do("GET", "/app/attempts/"+a.ID.String(), "", w.StudentAC))
	if rev, ans := storedAnswer(b, single.QuestionID); rev != 3 || ans != fmt.Sprintf("%q", wrong) {
		t.Errorf("stored: %d %s", rev, ans)
	}

	// Each kind's shape.
	multi, tf, bag := byKind(a, "multiple"), byKind(a, "true_false"), byKind(a, "word_bag")
	for name, tc := range map[string]struct {
		q      uuid.UUID
		answer any
		ok     bool
	}{
		"single, unknown choice":      {single.QuestionID, "zz", false},
		"single, an array":            {single.QuestionID, []string{right}, false},
		"multiple":                    {multi.QuestionID, []string{multi.Choices[0].ID, multi.Choices[2].ID}, true},
		"multiple, twice":             {multi.QuestionID, []string{multi.Choices[0].ID, multi.Choices[0].ID}, false},
		"multiple, none":              {multi.QuestionID, []string{}, true},
		"true/false":                  {tf.QuestionID, "false", true},
		"true/false, other":           {tf.QuestionID, "peut-être", false},
		"word bag":                    {bag.QuestionID, []string{bag.Words[0].ID, ""}, true},
		"word bag, too many blanks":   {bag.QuestionID, []string{bag.Words[0].ID, "", ""}, false},
		"word bag, a word twice":      {bag.QuestionID, []string{bag.Words[0].ID, bag.Words[0].ID}, false},
		"word bag, another's word id": {bag.QuestionID, []string{multi.Choices[0].ID, ""}, false},
		"cleared":                     {tf.QuestionID, nil, true},
		"a question of another quiz":  {uuid.New(), "true", false},
	} {
		got := s.save(a.ID, tc.q, time.Now().UnixNano(), tc.answer)
		if (got.OK != nil && *got.OK) != tc.ok || (!tc.ok && code(got) != "invalid_answer") {
			t.Errorf("%s: ok %v %s", name, got.OK != nil && *got.OK, code(got))
		}
	}
	if m := s.save(a.ID, single.QuestionID, 9, strings.Repeat("x", 3)); code(m) != "invalid_answer" {
		t.Errorf("not a choice: %s", code(m))
	}
	// Somebody else's attempt, an unknown one.
	if m := s.save(uuid.New(), single.QuestionID, 10, right); code(m) != "not_found" {
		t.Errorf("unknown attempt: %s", code(m))
	}
	// A professor may not send it.
	prof := f.socket(t, srv, w.ProfA)
	if m := prof.save(a.ID, single.QuestionID, 10, right); code(m) != "forbidden" {
		t.Errorf("professor: %s", code(m))
	}

	// Past the deadline (09:50): refused, and nothing changes.
	*f.now = at(9, 50)
	if m := s.save(a.ID, single.QuestionID, 10, right); code(m) != "attempt_closed" {
		t.Errorf("past the deadline: %s", code(m))
	}
}

// TestSequentialSaves: in sequential navigation, an answer cannot change
// once a later question has one.
func TestSequentialSaves(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	x := f.world(t, false)
	if _, err := f.owner.Exec(context.Background(), `UPDATE assessments SET navigation = 'sequential' WHERE id = $1`, x.quiz); err != nil {
		t.Fatal(err)
	}
	*f.now = at(9, 30)
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	s := f.socket(t, srv, w.StudentAC)
	first, second := a.Questions[0], a.Questions[1]
	if r := s.rev(s.save(a.ID, first.QuestionID, 1, first.Choices[0].ID)); r != 1 {
		t.Fatalf("first: %d", r)
	}
	if r := s.rev(s.save(a.ID, first.QuestionID, 2, first.Choices[1].ID)); r != 2 {
		t.Errorf("first, changed before going on: %d", r)
	}
	if r := s.rev(s.save(a.ID, second.QuestionID, 1, []string{second.Choices[0].ID})); r != 1 {
		t.Fatalf("second: %d", r)
	}
	if m := s.save(a.ID, first.QuestionID, 3, first.Choices[0].ID); code(m) != "sequential_locked" {
		t.Errorf("back to the first: %s", code(m))
	}
}

// TestSubmit: the submit checks the client's revs against the stored ones
// (an answer not saved yet makes it wait), past the deadline it takes what
// is stored, and a submitted attempt takes no more saves.
func TestSubmit(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	x := f.world(t, false)
	*f.now = at(9, 30)
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	s := f.socket(t, srv, w.StudentAC)
	q := a.Questions[0]
	s.save(a.ID, q.QuestionID, 1, q.Choices[0].ID)
	submit := "/app/attempts/" + a.ID.String() + "/submit"
	// The client has rev 2, the server rev 1: not saved yet.
	if rec := f.do("POST", submit, fmt.Sprintf(`{"revs":{%q:2}}`, q.QuestionID), w.StudentAC); rec.Code != http.StatusConflict || errCode(rec) != "unsaved_answers" {
		t.Fatalf("unsaved: %d %s", rec.Code, rec.Body)
	}
	s.save(a.ID, q.QuestionID, 2, q.Choices[1].ID)
	// A classmate, or a professor, cannot submit it.
	if rec := f.do("POST", submit, `{"revs":{}}`, w.ProfA); rec.Code != http.StatusForbidden {
		t.Errorf("professor: %d", rec.Code)
	}
	*f.now = at(9, 31)
	rec := f.do("POST", submit, fmt.Sprintf(`{"revs":{%q:2}}`, q.QuestionID), w.StudentAC)
	b := attempt(t, rec)
	if rec.Code != http.StatusOK || b.State != attempts.Submitted || b.SubmittedAt == nil || !b.SubmittedAt.Equal(at(9, 31)) || len(b.Answers) != 0 {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body)
	}
	// Twice: the same attempt, as it is.
	if b2 := attempt(t, f.do("POST", submit, `{"revs":{}}`, w.StudentAC)); !b2.SubmittedAt.Equal(*b.SubmittedAt) {
		t.Errorf("twice: %+v", b2)
	}
	if m := s.save(a.ID, q.QuestionID, 3, q.Choices[0].ID); code(m) != "attempt_closed" {
		t.Errorf("save after the submit: %s", code(m))
	}
	var stored string
	_ = f.owner.QueryRow(context.Background(), `SELECT answer::text FROM attempt_answers WHERE attempt_id = $1`, a.ID).Scan(&stored)
	if stored != fmt.Sprintf("%q", q.Choices[1].ID) {
		t.Errorf("stored: %s", stored)
	}

	// The second attempt, submitted past its deadline with an answer the
	// server never got: what is stored counts, at the deadline.
	*f.now = at(9, 40)
	c := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	*f.now = at(10, 5)
	rec = f.do("POST", "/app/attempts/"+c.ID.String()+"/submit", fmt.Sprintf(`{"revs":{%q:5}}`, c.Questions[0].QuestionID), w.StudentAC)
	if d := attempt(t, rec); rec.Code != http.StatusOK || d.State != attempts.Submitted || !d.SubmittedAt.Equal(c.DeadlineAt) {
		t.Errorf("late submit: %d %s", rec.Code, rec.Body)
	}
}

// newStudent signs in a new student of org; with class, an active member of it.
func (f fixture) newStudent(t *testing.T, org uuid.UUID, class *uuid.UUID, email string) *http.Cookie {
	t.Helper()
	ctx := context.Background()
	acct, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org, Email: email, DisplayName: "Voisine"})
	if err != nil {
		t.Fatal(err)
	}
	if class != nil {
		if _, err := f.owner.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, db.NewID(), org, *class, acct.ID); err != nil {
			t.Fatal(err)
		}
	}
	sess, _, err := f.authn.StartSession(ctx, acct, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.CookieName, Value: sess.Token}
}

// TestAnswerOwnership: only the attempt's student saves or submits it: not
// a classmate, a student of another org, the student once removed from the
// class, nor an impersonation (which only reads).
func TestAnswerOwnership(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	x := f.world(t, false)
	*f.now = at(9, 30)
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	q := a.Questions[0]
	submit := "/app/attempts/" + a.ID.String() + "/submit"
	for name, c := range map[string]*http.Cookie{
		"a classmate":              f.newStudent(t, w.A.Org.ID, &x.class, "voisine@etu.test"),
		"a student of another org": f.newStudent(t, w.B.Org.ID, nil, "autre@etu.test"),
	} {
		s := f.socket(t, srv, c)
		if m := s.save(a.ID, q.QuestionID, 1, q.Choices[0].ID); code(m) != "not_found" {
			t.Errorf("%s saves: %s", name, code(m))
		}
		if rec := f.do("POST", submit, `{"revs":{}}`, c); rec.Code != http.StatusNotFound {
			t.Errorf("%s submits: %d", name, rec.Code)
		}
	}
	// An impersonation of the student: refused, a write.
	imp := "imp-answers-" + uuid.NewString()
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id, impersonator_id, impersonation_reason)
		VALUES ($1, $2, sha256($3::bytea), now() + interval '1 hour', $4, $5, 'test')`, db.NewID(), w.StudentA.ID, imp, w.A.Org.ID, w.Admin.ID); err != nil {
		t.Fatal(err)
	}
	impC := &http.Cookie{Name: auth.CookieName, Value: imp}
	if m := f.socket(t, srv, impC).save(a.ID, q.QuestionID, 1, q.Choices[0].ID); code(m) != "read_only_impersonation" {
		t.Errorf("impersonation saves: %s", code(m))
	}
	if rec := f.do("POST", submit, `{"revs":{}}`, impC); rec.Code != http.StatusForbidden || errCode(rec) != "read_only_impersonation" {
		t.Errorf("impersonation submits: %d %s", rec.Code, rec.Body)
	}
	// Text answers: 200 characters at most.
	s := f.socket(t, srv, w.StudentAC)
	if _, err := f.owner.Exec(context.Background(), `UPDATE attempt_questions SET snapshot = jsonb_set(snapshot, '{kind}', '"short_text"') WHERE attempt_id = $1 AND question_id = $2`, a.ID, q.QuestionID); err != nil {
		t.Fatal(err)
	}
	if r := s.rev(s.save(a.ID, q.QuestionID, 1, strings.Repeat("é", 200))); r != 1 {
		t.Errorf("200 characters: %d", r)
	}
	if m := s.save(a.ID, q.QuestionID, 2, strings.Repeat("é", 201)); code(m) != "invalid_answer" {
		t.Errorf("201 characters: %s", code(m))
	}
	// Removed from the class: the attempt is no longer the student's to change.
	if _, err := f.owner.Exec(context.Background(), `UPDATE class_members SET status = 'removed' WHERE id = $1`, x.member); err != nil {
		t.Fatal(err)
	}
	if m := s.save(a.ID, q.QuestionID, 3, "x"); code(m) != "not_found" {
		t.Errorf("removed member saves: %s", code(m))
	}
	if rec := f.do("POST", submit, `{"revs":{}}`, w.StudentAC); rec.Code != http.StatusNotFound {
		t.Errorf("removed member submits: %d", rec.Code)
	}
}
