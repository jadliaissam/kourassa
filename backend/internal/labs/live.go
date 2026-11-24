package labs

// Live lab tools (UX10-T02s): the room read (the help queue, inactivity,
// the auto-release state, the room's message), the auto-release threshold
// and its rule, the message to the room and the projector's names-free
// read. The room is the lab's students present or late in its session.
// Spec: docs/specs/labs.md (Live lab tools).

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// InactiveAfter is how long a student of the room may go without
	// activity before the room read lists them.
	InactiveAfter = 10 * time.Minute
	// RoomMessageType is the room message's push.
	RoomMessageType = "lab.room_message"
	// MaxRoomMessage bounds a room message (characters).
	MaxRoomMessage = 500
	// MessageEvery is the least time between two room messages of a lab.
	MessageEvery = 10 * time.Second
	// MessageFor is how long a lab's latest message is held.
	MessageFor = 30 * time.Minute
	// maxRooms bounds the labs whose message is held.
	maxRooms = 10000
)

// RoomMessage is a lab's latest message to its room.
type RoomMessage struct {
	Text  string    `json:"text"`
	At    time.Time `json:"at"`
	Until time.Time `json:"until"`
}

// RoomPush is lab.room_message, to the students and the staff channel.
type RoomPush struct {
	ClassID uuid.UUID `json:"class_id"`
	LabID   uuid.UUID `json:"lab_id"`
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
	Until   time.Time `json:"until"`
}

// rooms holds each lab's latest message, in memory (never stored; one API
// instance, like the staff channels).
type rooms struct {
	mu   sync.Mutex
	msgs map[uuid.UUID]RoomMessage
}

func newRooms() *rooms { return &rooms{msgs: map[uuid.UUID]RoomMessage{}} }

// wait is how long before lab may send another message (0: now).
func (r *rooms) wait(lab uuid.UUID, now time.Time) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	if m, ok := r.msgs[lab]; ok {
		if w := m.At.Add(MessageEvery).Sub(now); w > 0 {
			return w
		}
	}
	return 0
}

// put holds lab's message (lapsed ones swept when the bound is reached; a
// new lab past it is dropped).
func (r *rooms) put(lab uuid.UUID, m RoomMessage, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.msgs[lab]; !ok && len(r.msgs) >= maxRooms {
		for k, v := range r.msgs {
			if !v.Until.After(now) {
				delete(r.msgs, k)
			}
		}
		if len(r.msgs) >= maxRooms {
			return
		}
	}
	r.msgs[lab] = m
}

// get is lab's message while it holds (nil: none).
func (r *rooms) get(lab uuid.UUID, now time.Time) *RoomMessage {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.msgs[lab]
	if !ok || !m.Until.After(now) {
		return nil
	}
	return &m
}

// liveLab reads the lab of the path for the owner's reads: 404, or 409
// not_live for a normal lab.
func liveLab(r *http.Request, a auth.Actor, q *dbq.Queries) (dbq.Class, dbq.GetLabRow, error) {
	c, err := class(r, a, q, false)
	if err != nil {
		return c, dbq.GetLabRow{}, err
	}
	lid, err := pathID(r, "lid")
	if err != nil {
		return c, dbq.GetLabRow{}, err
	}
	l, err := q.GetLab(r.Context(), dbq.GetLabParams{ID: lid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return c, l, noRows(err)
	}
	if l.Kind != Live {
		return c, l, httpx.Conflict("not_live", "a normal lab has no room")
	}
	return c, l, nil
}

// nextRelease is the threshold's next exercise, the first unreleased one in
// the lab's order whose previous exercise is released, and that previous
// one (nil: none).
func nextRelease(ex []dbq.ListLabExercisesRow) (next, prev *dbq.ListLabExercisesRow) {
	for i := 1; i < len(ex); i++ {
		if ex[i].ReleasedAt == nil && ex[i-1].ReleasedAt != nil {
			return &ex[i], &ex[i-1]
		}
	}
	return nil, nil
}

// reached reports whether answered of room reach percent (a room of one at
// least).
func reached(answered, room int32, percent int16) bool {
	return room > 0 && int64(answered)*100 >= int64(percent)*int64(room)
}

// autoReleaseIn applies the threshold to live lab lid of class cid in q's
// transaction: under the lab's shared lock (or the caller's lock), the lab
// open and its class writable, the next exercise is released once the
// room's share with an answer to the previous one reaches the threshold
// (once: the release's released_at guard). Audited with no actor. It
// returns the release to push after the commit (nil: none).
func autoReleaseIn(ctx context.Context, q *dbq.Queries, org, cid, lid uuid.UUID) (*Released, error) {
	l, err := q.SaveContext(ctx, dbq.SaveContextParams{ID: lid, ClassID: cid, OrgID: org})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if l.Kind != Live || l.State != Open ||
		classes.ReadOnlyReason(dbq.Class{ArchivedAt: l.ClassArchivedAt}, dbq.Org{ArchivedAt: l.OrgArchivedAt}, l.OwnerStatus) != "" {
		return nil, nil
	}
	g, err := q.GetLab(ctx, dbq.GetLabParams{ID: lid, ClassID: cid, OrgID: org})
	if err != nil || g.AutoReleasePercent == nil {
		return nil, err
	}
	ex, err := q.ListLabExercises(ctx, dbq.ListLabExercisesParams{LabID: lid, OrgID: org})
	if err != nil {
		return nil, err
	}
	next, prev := nextRelease(ex)
	if next == nil {
		return nil, nil
	}
	n, err := q.AutoReleaseCount(ctx, dbq.AutoReleaseCountParams{LabID: lid, ClassID: cid, OrgID: org, ExerciseID: prev.ID})
	if err != nil || !reached(n.Answered, n.Room, *g.AutoReleasePercent) {
		return nil, err
	}
	done, err := q.ReleaseLabExercise(ctx, dbq.ReleaseLabExerciseParams{ID: next.ID, LabID: lid, OrgID: org})
	if err != nil || done == 0 {
		return nil, err
	}
	if err := audit.OrgSystem(ctx, q, org, "lab.exercise_released", "lab", lid, map[string]any{
		"exercise": next.ID, "auto": true, "percent": *g.AutoReleasePercent, "answered": n.Answered, "room": n.Room}); err != nil {
		return nil, err
	}
	return &Released{LabID: lid, ExerciseID: next.ID}, nil
}

// autoRelease applies the threshold after a student's first answer (its
// own transaction, the org's scope); a failure is logged: the save stands.
func (s *Service) autoRelease(ctx context.Context, org, cid, lid uuid.UUID) {
	var rel *Released
	err := db.InTx(ctx, s.pool, db.Scope{OrgID: org}, func(tx pgx.Tx) (err error) {
		rel, err = autoReleaseIn(ctx, dbq.New(tx), org, cid, lid)
		return err
	})
	if err != nil {
		slog.ErrorContext(ctx, "labs: auto-release failed", "lab", lid, "err", err)
		return
	}
	if rel != nil {
		s.publish(lid, ExerciseReleased, *rel)
	}
}

// setAutoRelease answers PUT /app/classes/{id}/labs/{lid}/auto-release
// {percent} (null: off): {lab}. A live lab not closed; set when already
// reached, it releases at once.
func (s *Service) setAutoRelease(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Percent *int `json:"percent"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Percent != nil && (*in.Percent < 1 || *in.Percent > 100) {
		return httpx.BadRequest("invalid_percent", "a percentage from 1 to 100, or null")
	}
	c, x, err := s.locked(r, a, q)
	if err != nil {
		return err
	}
	if x.Kind != Live {
		return httpx.Conflict("not_live", "a normal lab shows all its exercises")
	}
	if x.State == Closed {
		return httpx.Conflict("lab_closed", "the lab is closed")
	}
	ctx := r.Context()
	var p *int16
	if in.Percent != nil {
		v := int16(*in.Percent)
		p = &v
	}
	if (p == nil) != (x.AutoReleasePercent == nil) || (p != nil && *p != *x.AutoReleasePercent) {
		if err := q.SetAutoRelease(ctx, dbq.SetAutoReleaseParams{Percent: p, ID: x.ID, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "lab.auto_release_set", "lab", x.ID, map[string]any{"percent": p}); err != nil {
			return err
		}
		if p != nil {
			rel, err := autoReleaseIn(ctx, q, c.OrgID, c.ID, x.ID)
			if err != nil {
				return err
			}
			if rel != nil {
				afterCommit(ctx, func() { s.publish(rel.LabID, ExerciseReleased, *rel) })
			}
		}
	}
	return s.answer(w, r, q, c, x.ID, http.StatusOK)
}

// Inactive is a student of the room without activity since Since.
type Inactive struct {
	MemberID uuid.UUID `json:"member_id"`
	Since    time.Time `json:"since"`
}

// AutoRelease is the threshold's state in the room read.
type AutoRelease struct {
	Percent            int16      `json:"percent"`
	NextExerciseID     *uuid.UUID `json:"next_exercise_id"`
	PreviousExerciseID *uuid.UUID `json:"previous_exercise_id"`
	Answered           int32      `json:"answered"`
	Room               int32      `json:"room"`
}

// later is the latest of the instants.
func later(t time.Time, more ...time.Time) time.Time {
	for _, u := range more {
		if u.After(t) {
			t = u
		}
	}
	return t
}

// inactive lists the room's students without activity for InactiveAfter
// (an open lab with a released exercise; one who answered every released
// exercise is not listed).
func (s *Service) inactive(l dbq.GetLabRow, room []dbq.LabRoomStudentsRow, ex []dbq.ListLabExercisesRow, now time.Time) []Inactive {
	out := []Inactive{}
	released := int32(0)
	for _, e := range ex {
		if e.ReleasedAt != nil {
			released++
		}
	}
	if l.State != Open || released == 0 {
		return out
	}
	var opened time.Time
	if l.OpenedNotifiedAt != nil {
		opened = *l.OpenedNotifiedAt
	}
	seen := s.drafts.seenIn(l.ID)
	for _, m := range room {
		if m.Answered >= released {
			continue
		}
		last := later(m.StartedAt, opened, m.LastSave, m.LastHelp, seen[m.MemberID])
		if now.Sub(last) > InactiveAfter {
			out = append(out, Inactive{MemberID: m.MemberID, Since: last})
		}
	}
	return out
}

// room answers GET /app/classes/{id}/labs/{lid}/room (the class's owner):
// {room, help, inactive, inactive_after_seconds, auto_release, message,
// server_time}.
func (s *Service) room(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, l, err := liveLab(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	students, err := q.LabRoomStudents(ctx, dbq.LabRoomStudentsParams{LabID: l.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	ex, err := q.ListLabExercises(ctx, dbq.ListLabExercisesParams{LabID: l.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	queue, err := q.LabHelpQueue(ctx, dbq.LabHelpQueueParams{LabID: l.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	help := make([]HelpRequest, 0, len(queue))
	for _, h := range queue {
		help = append(help, HelpRequest{ID: h.ID, MemberID: h.MemberID, Name: h.Name, ExerciseID: h.ExerciseID, Note: h.Note, State: h.State, TakenBy: h.TakenBy, TakenAt: h.TakenAt, CreatedAt: h.CreatedAt})
	}
	var auto *AutoRelease
	if l.AutoReleasePercent != nil {
		auto = &AutoRelease{Percent: *l.AutoReleasePercent, Room: int32(len(students))}
		if next, prev := nextRelease(ex); next != nil {
			n, err := q.AutoReleaseCount(ctx, dbq.AutoReleaseCountParams{LabID: l.ID, ClassID: c.ID, OrgID: c.OrgID, ExerciseID: prev.ID})
			if err != nil {
				return err
			}
			auto.NextExerciseID, auto.PreviousExerciseID, auto.Answered, auto.Room = &next.ID, &prev.ID, n.Answered, n.Room
		}
	}
	now := s.now()
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{
		"room": len(students), "help": help, "inactive": s.inactive(l, students, ex, now),
		"inactive_after_seconds": int(InactiveAfter / time.Second), "auto_release": auto,
		"message": s.rooms.get(l.ID, now), "server_time": now,
	})
}

// ProjectedExercise is an exercise on the projector: an unreleased one has
// no title (the room does not see it yet).
type ProjectedExercise struct {
	ID         uuid.UUID  `json:"id"`
	Position   int32      `json:"position"`
	ReleasedAt *time.Time `json:"released_at"`
	Title      *string    `json:"title"`
	Answered   int        `json:"answered"`
}

// projection answers GET /app/classes/{id}/labs/{lid}/projection (the
// class's owner): the room's progress with no name or note.
func (s *Service) projection(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, l, err := liveLab(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	students, err := q.LabRoomStudents(ctx, dbq.LabRoomStudentsParams{LabID: l.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	inRoom := make(map[uuid.UUID]bool, len(students))
	for _, m := range students {
		inRoom[m.MemberID] = true
	}
	subs, err := q.LabSubmissions(ctx, dbq.LabSubmissionsParams{LabID: l.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	answered := map[uuid.UUID]int{}
	for _, x := range subs {
		if inRoom[x.MemberID] {
			answered[x.ExerciseID]++
		}
	}
	ex, err := q.ListLabExercises(ctx, dbq.ListLabExercisesParams{LabID: l.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	out := make([]ProjectedExercise, 0, len(ex))
	for _, e := range ex {
		p := ProjectedExercise{ID: e.ID, Position: e.Position, ReleasedAt: e.ReleasedAt, Answered: answered[e.ID]}
		if e.ReleasedAt != nil {
			t := e.Title
			p.Title = &t
		}
		out = append(out, p)
	}
	queue, err := q.LabHelpQueue(ctx, dbq.LabHelpQueueParams{LabID: l.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	waiting := 0
	for _, h := range queue {
		if h.State == HelpOpen {
			waiting++
		}
	}
	now := s.now()
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{
		"lab_id": l.ID, "title": l.Title, "state": l.State, "started_at": l.OpenedNotifiedAt, "room": len(students),
		"exercises": out, "help_waiting": waiting, "message": s.rooms.get(l.ID, now), "server_time": now,
	})
}

// sendMessage answers POST /app/classes/{id}/labs/{lid}/message {text}:
// {message}. Pushed to the lab's students and its staff channel after the
// commit, and held for MessageFor; never stored.
func (s *Service) sendMessage(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Text string `json:"text"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	text := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(in.Text, "\r\n", "\n"), "\r", "\n"))
	if text == "" || utf8.RuneCountInString(text) > MaxRoomMessage || !utf8.ValidString(text) || strings.ContainsFunc(text, badTextRune(true)) {
		return httpx.BadRequest("invalid_text", "a message of 1 to 500 characters is required")
	}
	c, x, err := s.locked(r, a, q)
	if err != nil {
		return err
	}
	if x.Kind != Live {
		return httpx.Conflict("not_live", "a normal lab has no room")
	}
	if x.State != Open {
		return httpx.Conflict("lab_closed", "the lab is not open")
	}
	now := s.now()
	if wait := s.rooms.wait(x.ID, now); wait > 0 {
		return rateLimited(wait)
	}
	ctx := r.Context()
	students, err := q.LabStudents(ctx, dbq.LabStudentsParams{LabID: x.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "lab.room_message_sent", "lab", x.ID, map[string]any{"students": len(students), "length": utf8.RuneCountInString(text)}); err != nil {
		return err
	}
	m := RoomMessage{Text: text, At: now, Until: now.Add(MessageFor)}
	push := RoomPush{ClassID: c.ID, LabID: x.ID, Text: m.Text, At: m.At, Until: m.Until}
	accounts := make([]uuid.UUID, 0, len(students))
	for _, st := range students {
		accounts = append(accounts, st.AccountID)
	}
	afterCommit(ctx, func() {
		s.rooms.put(push.LabID, m, now)
		s.publish(push.LabID, RoomMessageType, push)
		if s.pub != nil {
			for _, acc := range accounts {
				s.pub.Publish(realtime.UserTopic(acc), RoomMessageType, push)
			}
		}
	})
	return httpx.JSON(w, http.StatusOK, map[string]RoomMessage{"message": m})
}
