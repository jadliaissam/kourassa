package grading

// The student's grades and the professor's view of one student (M3-T17).
// Both come from the class's gradebook as LoadBook computes it (one engine,
// one formula), then reduced:
//   - a student gets their own line, the published columns only, and each
//     published column's numbers over the class (never a name or an id of
//     someone else, and nothing under StatsMin grades);
//   - the class's owner gets one student's line as the gradebook shows it,
//     with the student's attempts at each quiz and their device log.
//
// Spec: docs/specs/gradebook.md (Student grades), docs/specs/class-members.md.

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

// StatsMin is the fewest counted grades a column needs before its numbers
// are shown to students: under it they would say too much about a few.
const StatsMin = 5

func (s *Service) studentRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/me/classes/{id}/grades", authz.Student, s.run(authz.Read, s.myGrades))
	reg.Handle("GET /app/classes/{id}/members/{memberId}/grades", authz.Professor, s.run(authz.Read, s.memberGrades))
}

// ColumnStats are a column's numbers over the class, on 20: how many grades
// count, their mean and median, and how many fall in [0,5), [5,10), [10,15)
// and [15,20]. No minimum and no maximum: each is one student's grade. The
// mean and the median are rounded to two decimals.
type ColumnStats struct {
	Count        int     `json:"count"`
	Mean         float64 `json:"mean"`
	Median       float64 `json:"median"`
	Distribution [4]int  `json:"distribution"`
}

// Stats computes a column's numbers from its counted grades on 20; nil
// under StatsMin of them.
func Stats(values []float64) *ColumnStats {
	if len(values) < StatsMin {
		return nil
	}
	v := slices.Clone(values)
	slices.Sort(v)
	st := ColumnStats{Count: len(v)}
	sum := 0.0
	for _, x := range v {
		sum += x
		st.Distribution[min(max(int(x/5), 0), 3)]++
	}
	st.Mean = round2(sum / float64(len(v)))
	mid := len(v) / 2
	st.Median = v[mid]
	if len(v)%2 == 0 {
		st.Median = (v[mid-1] + v[mid]) / 2
	}
	st.Median = round2(st.Median)
	return &st
}

// round2 keeps two decimals, what the student's screen shows: a mean kept
// exact, read before and after one more grade, gives that grade away.
func round2(v float64) float64 { return math.Round(v*100) / 100 }

// StudentCell is a student's own cell of a published column.
type StudentCell struct {
	Status string `json:"status"`
	// Value is what the cell counts for by itself, on 20: the grade (the
	// professor's when overridden), 0 when missing, null when pending or
	// excused.
	Value *float64 `json:"value"`
	// Points is a manual cell's entry in the column's points.
	Points *float64 `json:"points,omitempty"`
	// Overridden: the professor set the grade or the excusal. Raw is then,
	// on a quiz, the student's own result on 20 (absent without one). The
	// override's reason is never sent.
	Overridden bool     `json:"overridden,omitempty"`
	Raw        *float64 `json:"raw,omitempty"`
	// Counts: what the cell counts for with the student's rattrapage grade,
	// once the rattrapage column is published too.
	Counts *float64 `json:"counts,omitempty"`
	// Dropped: the category's drop-lowest left the cell out of its average
	// ("non comptée"). Sent only once the category is complete (every column
	// published): before, it would tell where the cell stands among grades
	// not yet shown.
	Dropped bool `json:"dropped,omitempty"`
}

// StudentColumn is a published column with the student's cell and the
// class's numbers.
type StudentColumn struct {
	ID         uuid.UUID  `json:"id"`
	Kind       string     `json:"kind"`
	Title      string     `json:"title"`
	CategoryID *uuid.UUID `json:"category_id"`
	// ReplacesID: the published column this one is the rattrapage of.
	ReplacesID  *uuid.UUID  `json:"replaces_id"`
	MaxPoints   float64     `json:"max_points"`
	PublishedAt time.Time   `json:"published_at"`
	Cell        StudentCell `json:"cell"`
	// Stats is null under StatsMin counted grades.
	Stats *ColumnStats `json:"stats"`
	// Feedback is the professor's on an assignment's cell (M5-T05), absent
	// without any.
	Feedback *ColumnFeedback `json:"feedback,omitempty"`
	// Excluded: the professor left the column out of the averages
	// (UX11-T01s): it counts in nothing.
	Excluded bool `json:"excluded"`
	// Provisional: published, not yet added to the gradebook as final
	// (GF-T01): it counts in nothing for now.
	Provisional bool `json:"provisional"`
	// WrittenExam: the column is a written exam (WE-T01); Copies are then
	// the scans of the student's copy, by upload.
	WrittenExam bool          `json:"written_exam,omitempty"`
	Copies      []StudentCopy `json:"copies,omitempty"`
}

// StudentCopy is one scan of the student's copy of a published written
// exam; URL redirects to a signed URL.
type StudentCopy struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Mime      string    `json:"mime"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
	URL       string    `json:"url"`
}

// ColumnFeedback is the professor's feedback on the student's work for a
// published assignment column: the overall comment, and the rubric's
// detail when the professor shows it ("Montrer la grille"; null otherwise).
type ColumnFeedback struct {
	Comment string                  `json:"comment"`
	Rubric  *rubrics.RubricFeedback `json:"rubric"`
	// LatePenalty: the points the class's late-penalty rule took off the
	// grade shown (UX9-T01s; null: none, or the cell is overridden).
	LatePenalty *float64 `json:"late_penalty"`
}

// StudentCategory is a category that has a published column. Average is
// the student's, once every column of the category is published (Complete).
type StudentCategory struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Weight   float64   `json:"weight"`
	Complete bool      `json:"complete"`
	Average  *float64  `json:"average"`
}

// StudentGradesView is the answer of GET /app/me/classes/{id}/grades.
type StudentGradesView struct {
	Rules      Rules             `json:"rules"`
	Categories []StudentCategory `json:"categories"`
	Columns    []StudentColumn   `json:"columns"`
	// FinalReady: every column that counts in the final is published. Final
	// is then the student's average on 20, rounded by the class's rule, and
	// Passed whether it reaches the pass mark (both null without a counted
	// grade).
	FinalReady bool      `json:"final_ready"`
	Final      *float64  `json:"final"`
	Passed     *bool     `json:"passed"`
	ServerTime time.Time `json:"server_time"`
}

// StudentGrades reduces the class's gradebook to what the student member
// may see: the published columns, their own cells, and numbers over the
// class. A draft column gives nothing, not even through its rattrapage link
// or an average it is part of. False when member has no line in the book.
func StudentGrades(book Book, member uuid.UUID) (StudentGradesView, bool) {
	out := StudentGradesView{Categories: []StudentCategory{}, Columns: []StudentColumn{}}
	at := slices.IndexFunc(book.Students, func(r BookRow) bool { return r.MemberID == member })
	if at < 0 {
		return out, false
	}
	row := book.Students[at]
	index := make(map[uuid.UUID]int, len(book.Columns))
	for j, c := range book.Columns {
		index[c.ID] = j
	}
	// rattOf[j]: the rattrapage column of column j, -1 without one.
	rattOf := make([]int, len(book.Columns))
	for j := range rattOf {
		rattOf[j] = -1
	}
	for j, c := range book.Columns {
		if c.ReplacesID != nil {
			if x, ok := index[*c.ReplacesID]; ok {
				rattOf[x] = j
			}
		}
	}
	// Per category: its columns (a rattrapage is listed under its exam's),
	// and how many are published.
	catAt := make(map[uuid.UUID]int, len(book.Categories))
	for i, c := range book.Categories {
		catAt[c.ID] = i
	}
	total, published := make([]int, len(book.Categories)), make([]int, len(book.Categories))
	// shown[i]: a published column is listed under category i, excluded or
	// not.
	shown := make([]bool, len(book.Categories))
	counting, drafts := 0, 0 // the columns of the categories that weigh in the final
	for j, c := range book.Columns {
		// A presentation column the student presents nothing in (PR-T05) is
		// not theirs: neither listed nor waited for.
		if c.CategoryID == nil || row.Cells[j].Outside {
			continue
		}
		i, ok := catAt[*c.CategoryID]
		if !ok {
			continue
		}
		shown[i] = shown[i] || c.PublishedAt != nil
		// A column left out of the averages (UX11-T01s), or provisional
		// (GF-T01), counts in nothing: it holds nothing back.
		if c.Excluded || c.Provisional {
			continue
		}
		total[i]++
		if c.PublishedAt != nil {
			published[i]++
		}
		if book.Categories[i].Weight > 0 {
			counting++
			if c.PublishedAt == nil {
				drafts++
			}
		}
	}

	values := make([]float64, 0, len(book.Students))
	for j, c := range book.Columns {
		if c.PublishedAt == nil || row.Cells[j].Outside {
			continue
		}
		cell := row.Cells[j]
		col := StudentColumn{ID: c.ID, Kind: c.Kind, Title: c.Title, CategoryID: c.CategoryID, MaxPoints: c.MaxPoints, PublishedAt: *c.PublishedAt,
			Cell: StudentCell{Status: cell.Status, Value: cell.Value, Points: cell.Points, Overridden: cell.Overridden}, Excluded: c.Excluded,
			Provisional: c.Provisional}
		if cell.Overridden && c.Kind == KindQuiz {
			col.Cell.Raw = cell.Raw
		}
		// The link and what the exam counts for only once both are published.
		if c.ReplacesID != nil {
			if x, ok := index[*c.ReplacesID]; ok && book.Columns[x].PublishedAt != nil {
				col.ReplacesID = c.ReplacesID
			}
		}
		if r := rattOf[j]; r >= 0 && book.Columns[r].PublishedAt != nil {
			col.Cell.Counts = cell.Counts
		}
		// The numbers are over the counted cells (graded, and missing as 0),
		// but only once StatsMin cells are graded (M3-T23, Round 104): a 0
		// for each absent classmate would otherwise tell one graded student
		// that the others scored nothing.
		if cell.Dropped {
			if i, ok := catAt[*c.CategoryID]; ok && published[i] == total[i] {
				col.Cell.Dropped = true
			}
		}
		values = values[:0]
		graded := 0
		for _, s := range book.Students {
			if x := s.Cells[j]; (x.Status == Graded || x.Status == Missing) && x.Value != nil {
				values = append(values, *x.Value)
				if x.Status == Graded {
					graded++
				}
			}
		}
		if graded >= StatsMin {
			col.Stats = Stats(values)
		}
		out.Columns = append(out.Columns, col)
	}
	for i, c := range book.Categories {
		if !shown[i] {
			continue
		}
		cat := StudentCategory{ID: c.ID, Name: c.Name, Weight: c.Weight, Complete: published[i] == total[i]}
		if cat.Complete {
			cat.Average = row.Averages[i]
		}
		out.Categories = append(out.Categories, cat)
	}
	if counting > 0 && drafts == 0 {
		out.FinalReady, out.Final, out.Passed = true, row.FinalRounded, row.Passed
	}
	return out, true
}

// myGrades answers GET /app/me/classes/{id}/grades: the student's published
// grades of a class they are an active member of (404 otherwise).
func (s *Service) myGrades(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	mine, err := q.MyGradesClass(r.Context(), dbq.MyGradesClassParams{ClassID: id, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	now := s.now()
	book, err := LoadBook(r.Context(), q, mine.Class, now)
	if err != nil {
		return err
	}
	v, ok := StudentGrades(book, mine.MemberID)
	if !ok {
		return httpx.NotFound("not_found")
	}
	if err := addFeedback(r.Context(), q, &v, mine.Class, mine.MemberID); err != nil {
		return err
	}
	if err := addCopies(r.Context(), q, &v, mine.Class, mine.MemberID); err != nil {
		return err
	}
	v.Rules, v.ServerTime = rulesOf(mine.Class), now
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, v)
}

// MemberColumn is a column of the gradebook with one student's cell, as the
// class's owner sees it (drafts included).
type MemberColumn struct {
	ID          uuid.UUID  `json:"id"`
	Kind        string     `json:"kind"`
	Title       string     `json:"title"`
	CategoryID  *uuid.UUID `json:"category_id"`
	ReplacesID  *uuid.UUID `json:"replaces_id"`
	MaxPoints   float64    `json:"max_points"`
	PublishedAt *time.Time `json:"published_at"`
	// FinalAt: when its marks were added to the gradebook (GF-T01); null:
	// provisional, counted in nothing.
	FinalAt *time.Time `json:"final_at"`
	Cell    Cell       `json:"cell"`
	// Excluded: left out of the averages (UX11-T01s).
	Excluded bool `json:"excluded"`
}

// MemberCategory is a category with the student's average.
type MemberCategory struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Weight  float64   `json:"weight"`
	Average *float64  `json:"average"`
}

// DeviceVisit is an entry of an attempt's device log: when a device took
// the attempt up, and which one, numbered in the order the student's
// devices first appear in the class's attempts. The stored hash stays here.
type DeviceVisit struct {
	At     time.Time `json:"at"`
	Device int       `json:"device"`
}

// MemberAttempt is one of the student's attempts at a quiz. Score is in
// points over Total, null until the attempt is scored.
type MemberAttempt struct {
	ID          uuid.UUID     `json:"id"`
	AttemptNo   int32         `json:"attempt_no"`
	State       string        `json:"state"`
	StartedAt   time.Time     `json:"started_at"`
	SubmittedAt *time.Time    `json:"submitted_at"`
	Score       *float64      `json:"score"`
	Total       float64       `json:"total"`
	Devices     []DeviceVisit `json:"devices"`
	// DeviceSwitch: more than one device appears in the log.
	DeviceSwitch bool `json:"device_switch"`
}

// MemberQuiz is a quiz the student has attempts at.
type MemberQuiz struct {
	QuizID   uuid.UUID       `json:"quiz_id"`
	Title    string          `json:"title"`
	Attempts []MemberAttempt `json:"attempts"`
}

// MemberGradesView is the answer of GET
// /app/classes/{id}/members/{memberId}/grades. Listed is false for a member
// the gradebook does not list (pending, removed): no columns then, the
// attempts only.
type MemberGradesView struct {
	Listed       bool             `json:"listed"`
	Rules        Rules            `json:"rules"`
	Categories   []MemberCategory `json:"categories"`
	Columns      []MemberColumn   `json:"columns"`
	Final        *float64         `json:"final"`
	FinalRounded *float64         `json:"final_rounded"`
	Passed       *bool            `json:"passed"`
	Quizzes      []MemberQuiz     `json:"quizzes"`
	ServerTime   time.Time        `json:"server_time"`
}

// memberGrades answers GET /app/classes/{id}/members/{memberId}/grades: one
// student's line of the gradebook and their attempts, the class's owner
// only (another professor's class, another class's member: 404).
func (s *Service) memberGrades(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	ctx := r.Context()
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	mid, err := pathID(r, "memberId")
	if err != nil {
		return err
	}
	c, err := classes.Owned(ctx, q, a, id)
	if err != nil {
		return err
	}
	m, err := q.GradesMember(ctx, dbq.GradesMemberParams{MemberID: mid, ClassID: c.ID, OrgID: c.OrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	now := s.now()
	book, err := LoadBook(ctx, q, c, now)
	if err != nil {
		return err
	}
	out := MemberGradesView{Rules: rulesOf(c), Categories: []MemberCategory{}, Columns: []MemberColumn{}, Quizzes: []MemberQuiz{}, ServerTime: now}
	if at := slices.IndexFunc(book.Students, func(x BookRow) bool { return x.MemberID == m.ID }); at >= 0 {
		row := book.Students[at]
		out.Listed, out.Final, out.FinalRounded, out.Passed = true, row.Final, row.FinalRounded, row.Passed
		for i, cat := range book.Categories {
			out.Categories = append(out.Categories, MemberCategory{ID: cat.ID, Name: cat.Name, Weight: cat.Weight, Average: row.Averages[i]})
		}
		for j, col := range book.Columns {
			out.Columns = append(out.Columns, MemberColumn{ID: col.ID, Kind: col.Kind, Title: col.Title, CategoryID: col.CategoryID, ReplacesID: col.ReplacesID,
				MaxPoints: col.MaxPoints, PublishedAt: col.PublishedAt, FinalAt: col.FinalAt, Cell: row.Cells[j], Excluded: col.Excluded})
		}
	}
	attempts, err := q.MemberQuizAttempts(ctx, dbq.MemberQuizAttemptsParams{MemberID: m.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	devices := map[string]int{}
	for _, t := range attempts {
		if n := len(out.Quizzes); n == 0 || out.Quizzes[n-1].QuizID != t.AssessmentID {
			out.Quizzes = append(out.Quizzes, MemberQuiz{QuizID: t.AssessmentID, Title: t.Title, Attempts: []MemberAttempt{}})
		}
		at := MemberAttempt{ID: t.ID, AttemptNo: t.AttemptNo, State: t.State, StartedAt: t.StartedAt, SubmittedAt: t.SubmittedAt, Total: t.Total, Devices: []DeviceVisit{}}
		if t.State == "scored" {
			score := t.Score
			at.Score = &score
		}
		// The log as recorded: the time and the device, by number.
		var log []struct {
			At time.Time `json:"at"`
			FP string    `json:"fp"`
		}
		if json.Unmarshal(t.DeviceLog, &log) != nil {
			log = nil // a log that does not parse shows nothing
		}
		first := 0
		for _, e := range log {
			if e.FP == "" {
				continue
			}
			n, ok := devices[e.FP]
			if !ok {
				n = len(devices) + 1
				devices[e.FP] = n
			}
			if first == 0 {
				first = n
			}
			at.DeviceSwitch = at.DeviceSwitch || n != first
			at.Devices = append(at.Devices, DeviceVisit{At: e.At, Device: n})
		}
		q := &out.Quizzes[len(out.Quizzes)-1]
		q.Attempts = append(q.Attempts, at)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// addFeedback puts the professor's feedback (M5-T05) on the student's
// published assignment columns: the overall comment, and the rubric's
// detail where the assignment shows it. Only the columns already listed
// get any (a column published between the two reads waits for the next).
// One read always, so a student's read takes the same statements whatever
// the class holds.
func addFeedback(ctx context.Context, q *dbq.Queries, v *StudentGradesView, c dbq.Class, member uuid.UUID) error {
	rows, err := q.MyAssignmentFeedback(ctx, dbq.MyAssignmentFeedbackParams{MemberID: member, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	for _, x := range rows {
		at := slices.IndexFunc(v.Columns, func(col StudentColumn) bool { return col.ID == x.AssessmentID })
		if at < 0 {
			continue
		}
		col := &v.Columns[at]
		fb := ColumnFeedback{Comment: x.Comment}
		// An overridden or excused cell is not the rubric's total: its
		// detail would contradict the grade shown, so only the comment.
		if x.ShowRubric && !col.Cell.Overridden {
			snap, err := rubrics.Decode(x.Rubric)
			if err != nil {
				return err
			}
			sc, err := rubrics.DecodeScores(x.RubricScores)
			if err != nil {
				return err
			}
			fb.Rubric = rubrics.Feedback(snap, sc, col.MaxPoints)
		}
		if x.LatePenalty > 0 && !col.Cell.Overridden {
			p := x.LatePenalty
			fb.LatePenalty = &p
		}
		if fb.Comment != "" || fb.Rubric != nil || fb.LatePenalty != nil {
			col.Feedback = &fb
		}
	}
	return nil
}

// addCopies marks the student's published written exam columns (WE-T01) and
// puts the scans of the student's copy on them. Only the columns already
// listed get any.
func addCopies(ctx context.Context, q *dbq.Queries, v *StudentGradesView, c dbq.Class, member uuid.UUID) error {
	ids, err := q.WrittenExamIDs(ctx, dbq.WrittenExamIDsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	for i := range v.Columns {
		if slices.Contains(ids, v.Columns[i].ID) {
			v.Columns[i].WrittenExam = true
		}
	}
	rows, err := q.MyWrittenExamCopies(ctx, dbq.MyWrittenExamCopiesParams{MemberID: member, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	for _, x := range rows {
		at := slices.IndexFunc(v.Columns, func(col StudentColumn) bool { return col.ID == x.AssessmentID })
		if at < 0 {
			continue
		}
		v.Columns[at].Copies = append(v.Columns[at].Copies, StudentCopy{ID: x.ID, Name: x.Name, Mime: x.Mime, Size: x.Size, CreatedAt: x.CreatedAt,
			URL: "/app/me/classes/" + c.ID.String() + "/written-exams/" + x.AssessmentID.String() + "/copies/" + x.ID.String()})
	}
	return nil
}
