package labs

// The drafting state (UX10-T01s): the grid's "en cours d'écriture". A
// student's lab page sends lab.drafting {class_id, lab_id, exercise_id} on
// its socket while they type an answer they could save now; the server
// keeps it in memory for DraftingFor (never stored: like chat.typing, an
// ephemeral signal of ids and an instant), pushes lab.drafting to the lab's
// staff channel and lists the cells still drafting in the grid's read. A
// save of that answer ends it. Spec: docs/specs/labs.md (Lab stats).

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// DraftingMessage is the student's socket message and the event pushed
	// to the lab's staff channel.
	DraftingMessage = "lab.drafting"
	// DraftingEvery is the least time between two signals of one exercise on
	// one connection (extras are acked and dropped).
	DraftingEvery = 15 * time.Second
	// DraftingFor is how long a signal holds without another one.
	DraftingFor = 45 * time.Second
	// maxDrafting bounds the cells held in memory (a new cell past it is
	// dropped until expired ones go).
	maxDrafting = 100000
)

// Drafting is a cell being written: the payload of lab.drafting on the lab's
// channel and an entry of the grid's drafting list. Until is when it lapses
// without a new signal.
type Drafting struct {
	LabID      uuid.UUID `json:"lab_id"`
	ExerciseID uuid.UUID `json:"exercise_id"`
	MemberID   uuid.UUID `json:"member_id"`
	Until      time.Time `json:"until"`
}

type cell struct{ exercise, member uuid.UUID }

// drafts holds the running drafting signals by lab, in memory (one API
// instance, like the staff channels).
type drafts struct {
	mu    sync.Mutex
	labs  map[uuid.UUID]map[cell]time.Time
	n     int
	swept time.Time
	// seen is each student's last signal by lab (UX10-T02s: their last
	// activity, for inactivity), kept for InactiveAfter; at most
	// maxDrafting students.
	seen  map[uuid.UUID]map[uuid.UUID]time.Time
	nSeen int
}

func newDrafts() *drafts {
	return &drafts{labs: map[uuid.UUID]map[cell]time.Time{}, seen: map[uuid.UUID]map[uuid.UUID]time.Time{}}
}

// sweep drops the lapsed cells of every lab, at most once per DraftingFor
// (mu held).
func (d *drafts) sweep(now time.Time) {
	if now.Sub(d.swept) < DraftingFor && d.n < maxDrafting && d.nSeen < maxDrafting {
		return
	}
	d.swept = now
	for lab, ms := range d.seen {
		for m, at := range ms {
			if now.Sub(at) > InactiveAfter {
				delete(ms, m)
				d.nSeen--
			}
		}
		if len(ms) == 0 {
			delete(d.seen, lab)
		}
	}
	for lab, cs := range d.labs {
		for c, until := range cs {
			if !until.After(now) {
				delete(cs, c)
				d.n--
			}
		}
		if len(cs) == 0 {
			delete(d.labs, lab)
		}
	}
}

// note records a signal; false: dropped (the bound reached).
func (d *drafts) note(lab, exercise, member uuid.UUID, until, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sweep(now)
	cs := d.labs[lab]
	if cs == nil {
		cs = map[cell]time.Time{}
		d.labs[lab] = cs
	}
	ms := d.seen[lab]
	if ms == nil {
		ms = map[uuid.UUID]time.Time{}
		d.seen[lab] = ms
	}
	if _, ok := ms[member]; ok || d.nSeen < maxDrafting {
		if !ok {
			d.nSeen++
		}
		ms[member] = now
	}
	c := cell{exercise, member}
	if _, ok := cs[c]; !ok {
		if d.n >= maxDrafting {
			return false
		}
		d.n++
	}
	cs[c] = until
	return true
}

// clear ends a cell's signal (its answer was saved).
func (d *drafts) clear(lab, exercise, member uuid.UUID) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if cs := d.labs[lab]; cs != nil {
		if _, ok := cs[cell{exercise, member}]; ok {
			delete(cs, cell{exercise, member})
			d.n--
		}
	}
}

// seenIn is the last signal of each student of the lab (a copy).
func (d *drafts) seenIn(lab uuid.UUID) map[uuid.UUID]time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make(map[uuid.UUID]time.Time, len(d.seen[lab]))
	for m, at := range d.seen[lab] {
		out[m] = at
	}
	return out
}

// of lists the lab's running cells.
func (d *drafts) of(lab uuid.UUID, now time.Time) []Drafting {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []Drafting{}
	for c, until := range d.labs[lab] {
		if until.After(now) {
			out = append(out, Drafting{LabID: lab, ExerciseID: c.exercise, MemberID: c.member, Until: until})
		}
	}
	return out
}

// drafting handles lab.drafting {class_id, lab_id, exercise_id} (a student,
// a write: an impersonation is refused): the caller is writing an answer to
// that exercise. Taken only when they could save it now (the save's rules:
// not_found, class_read_only, lab_closed, not_present); at most one per
// DraftingEvery per exercise and connection, checked before the database
// (extras acked ok and dropped; a refused one gives its slot back). The ack
// carries nothing.
func (s *Service) drafting(ctx context.Context, a auth.Actor, data json.RawMessage) (any, error) {
	var in struct {
		ClassID    uuid.UUID `json:"class_id"`
		LabID      uuid.UUID `json:"lab_id"`
		ExerciseID uuid.UUID `json:"exercise_id"`
	}
	if err := json.Unmarshal(data, &in); err != nil || in.ClassID == uuid.Nil || in.LabID == uuid.Nil || in.ExerciseID == uuid.Nil {
		return nil, httpx.BadRequest("bad_message", "class_id, lab_id and exercise_id are required")
	}
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return nil, err
	}
	key := DraftingMessage + ":" + in.ExerciseID.String()
	if !realtime.Throttle(ctx, key, DraftingEvery) {
		return nil, nil
	}
	var (
		member uuid.UUID
		now    time.Time
	)
	// Not read only: the save's checks take the lab's shared lock.
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) (err error) {
		member, now, err = answerable(ctx, dbq.New(tx), a, in.ClassID, in.LabID, in.ExerciseID, s.now)
		return err
	})
	if err != nil {
		realtime.Unthrottle(ctx, key)
		return nil, err
	}
	until := now.Add(DraftingFor)
	if s.drafts.note(in.LabID, in.ExerciseID, member, until, now) {
		s.publish(in.LabID, DraftingMessage, Drafting{LabID: in.LabID, ExerciseID: in.ExerciseID, MemberID: member, Until: until})
	}
	return nil, nil
}

// answerable checks that the actor may save an answer to exercise eid of lab
// lid of class cid now (clock read after the lab's shared lock; the save's rules, M4-T02b, M4-T03, M4-T06) and
// returns their member id and that instant: an active member who sees the lab (404), the
// lab under a shared lock, the class not read only (409), open and before
// its due date unless reopened for them (409 lab_closed), the exercise one
// of the lab's, released in a live lab (404), and in a live lab present or
// late in its session unless reopened (403 not_present).
func answerable(ctx context.Context, q *dbq.Queries, a auth.Actor, cid, lid, eid uuid.UUID, clock func() time.Time) (uuid.UUID, time.Time, error) {
	member, err := q.MyActiveMember(ctx, dbq.MyActiveMemberParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, time.Time{}, httpx.NotFound("not_found")
	} else if err != nil {
		return uuid.Nil, time.Time{}, err
	}
	// The lab under a shared lock (saves run side by side; a close by
	// the professor or the sweeper waits for them, or is seen), then as
	// the student sees it.
	lab, err := q.SaveContext(ctx, dbq.SaveContextParams{ID: lid, ClassID: cid, OrgID: a.ActiveOrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, time.Time{}, httpx.NotFound("not_found")
	} else if err != nil {
		return uuid.Nil, time.Time{}, err
	}
	// The lab as the student sees it, with their reopen (M4-T06) while
	// it runs on the same clock as the due date, read after the lab's
	// shared lock (a save that waited on it sees the time it got it).
	now := clock()
	mine, err := q.MyLab(ctx, dbq.MyLabParams{ID: lid, ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, time.Time{}, httpx.NotFound("not_found")
	} else if err != nil {
		return uuid.Nil, time.Time{}, err
	}
	reopened := mine.ExtensionUntil != nil
	// An archived class or org, or an owner no longer active: read only.
	if reason := classes.ReadOnlyReason(dbq.Class{ArchivedAt: lab.ClassArchivedAt}, dbq.Org{ArchivedAt: lab.OrgArchivedAt}, lab.OwnerStatus); reason != "" {
		return uuid.Nil, time.Time{}, classes.ErrReadOnly(reason)
	}
	// Open and before its due date, or reopened for this student.
	if !reopened && (lab.State != Open || (lab.ClosesAt != nil && !lab.ClosesAt.After(now))) {
		return uuid.Nil, time.Time{}, httpx.Conflict("lab_closed", "the lab is closed")
	}
	ex, err := q.LabExerciseOf(ctx, dbq.LabExerciseOfParams{ID: eid, LabID: lid, OrgID: a.ActiveOrgID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && lab.Kind == Live && ex.ReleasedAt == nil) {
		// Another lab's, or a live lab's exercise not released yet.
		return uuid.Nil, time.Time{}, httpx.NotFound("not_found")
	} else if err != nil {
		return uuid.Nil, time.Time{}, err
	}
	// A live lab: only a student checked in, marked present or late in
	// its session answers (M4-T03), or one it was reopened for (an
	// excused absence, M4-T06).
	if lab.Kind == Live && lab.SessionID != nil && !reopened {
		if ok, err := isPresent(ctx, q, a.ActiveOrgID, *lab.SessionID, member); err != nil {
			return uuid.Nil, time.Time{}, err
		} else if !ok {
			return uuid.Nil, time.Time{}, httpx.Forbidden("not_present")
		}
	}
	return member, now, nil
}
