package attendance

// The weekly timetable (M7-T06a): a class's owner sets its weekly slots,
// and saving a slot (in the request's transaction) and the sweeper task
// attendance.timetable_generate create the slots' planned sessions of the
// next 14 days in the org's zone. A generated session is an ordinary
// planned session that remembers (slot_id, occurs_on), unique, so it is
// created once; deleting it or editing it by hand records a skip, so it is
// never recreated nor removed by a slot change. Spec: docs/specs/attendance.md
// ("Timetable (M7-T06)").

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// TimetableDays is the generation's window: the occurrences of today and
	// the 13 days after it, in the org's zone, that start after now.
	TimetableDays = 14
	// MaxSlots bounds a class's slots (so a generation is ≤ 14 × 50 rows).
	MaxSlots = 50
	// TimetableEvery is the sweeper task's interval. The window moves by a
	// day; running hourly (idempotent) adds each new day within the hour
	// and catches up soon after a class becomes writable again.
	TimetableEvery = time.Hour
	timetableBatch = 200
	maxRoomLen     = 60
	dateLayout     = time.DateOnly
	clockLayout    = "15:04"
)

// Slot is a timetable slot as the API returns it: starts_local is the
// wall-clock "HH:MM" in the org's zone, the dates "YYYY-MM-DD".
type Slot struct {
	ID          uuid.UUID  `json:"id"`
	GroupID     *uuid.UUID `json:"group_id"`
	Weekday     int16      `json:"weekday"`
	StartsLocal string     `json:"starts_local"`
	Minutes     int32      `json:"minutes"`
	Room        string     `json:"room"`
	ActiveFrom  string     `json:"active_from"`
	ActiveTo    *string    `json:"active_to"`
}

func slotView(x dbq.TimetableSlot) Slot {
	v := Slot{ID: x.ID, GroupID: x.GroupID, Weekday: x.Weekday, StartsLocal: clockString(x.StartsLocal), Minutes: x.Minutes,
		Room: x.Room, ActiveFrom: x.ActiveFrom.Format(dateLayout)}
	if x.ActiveTo != nil {
		s := x.ActiveTo.Format(dateLayout)
		v.ActiveTo = &s
	}
	return v
}

func clockString(t pgtype.Time) string {
	m := t.Microseconds / int64(time.Minute/time.Microsecond)
	return time.Date(2000, 1, 1, int(m/60), int(m%60), 0, 0, time.UTC).Format(clockLayout)
}

func (s *Service) timetableRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/timetable/slots", authz.Professor, s.run(authz.Read, s.listSlots))
	reg.Handle("POST /app/classes/{id}/timetable/slots", authz.Professor, s.run(authz.Create, s.createSlot))
	reg.Handle("PUT /app/classes/{id}/timetable/slots/{slotId}", authz.Professor, s.run(authz.Update, s.updateSlot))
	reg.Handle("DELETE /app/classes/{id}/timetable/slots/{slotId}", authz.Professor, s.run(authz.Delete, s.deleteSlot))
}

// zone loads the org's time zone (the embedded tzdata).
func zone(ctx context.Context, q *dbq.Queries, org uuid.UUID) (*time.Location, error) {
	o, err := q.GetOrg(ctx, org)
	if err != nil {
		return nil, err
	}
	return time.LoadLocation(o.Timezone)
}

// listSlots answers GET .../timetable/slots: {slots, timezone}, by weekday
// and start.
func (s *Service) listSlots(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Owned(ctx, q, a, cid)
	if err != nil {
		return err
	}
	rows, err := q.ListTimetableSlots(ctx, dbq.ListTimetableSlotsParams{OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return err
	}
	o, err := q.GetOrg(ctx, c.OrgID)
	if err != nil {
		return err
	}
	out := make([]Slot, 0, len(rows))
	for _, x := range rows {
		out = append(out, slotView(x))
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"slots": out, "timezone": o.Timezone})
}

// slotBody is a slot's create or update body. On an update an absent field
// keeps its value; group_id null is the whole class, active_to null is
// open-ended.
type slotBody struct {
	GroupID     json.RawMessage `json:"group_id"`
	Weekday     *int16          `json:"weekday"`
	StartsLocal *string         `json:"starts_local"`
	Minutes     *int32          `json:"minutes"`
	Room        *string         `json:"room"`
	ActiveFrom  *string         `json:"active_from"`
	ActiveTo    json.RawMessage `json:"active_to"`
}

// slotFields is a slot's settable fields, merged from the stored slot (or
// the defaults) and the body.
type slotFields struct {
	groupID     *uuid.UUID
	weekday     int16
	startsLocal pgtype.Time
	minutes     int32
	room        string
	activeFrom  time.Time
	activeTo    *time.Time
}

func parseClock(s string) (pgtype.Time, error) {
	t, err := time.Parse(clockLayout, s)
	if err != nil || len(s) != len(clockLayout) {
		return pgtype.Time{}, httpx.BadRequest("invalid_starts_local", "starts_local must be a time of day, HH:MM")
	}
	return pgtype.Time{Microseconds: int64(t.Hour()*60+t.Minute()) * int64(time.Minute/time.Microsecond), Valid: true}, nil
}

func parseDate(s, code, field string) (time.Time, error) {
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return time.Time{}, httpx.BadRequest(code, field+" must be a date, YYYY-MM-DD")
	}
	return t, nil
}

func cleanRoom(s string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxRoomLen || !utf8.ValidString(s) ||
		strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return "", httpx.BadRequest("invalid_room", "room must be at most 60 characters, without control characters")
	}
	return s, nil
}

// merge applies the body over f; required says a create (weekday and
// starts_local must be given).
func (in slotBody) merge(ctx context.Context, q *dbq.Queries, c dbq.Class, f slotFields, required bool) (slotFields, error) {
	if in.Weekday != nil {
		f.weekday = *in.Weekday
	}
	if f.weekday < 1 || f.weekday > 7 {
		return f, httpx.BadRequest("invalid_weekday", "weekday must be 1 (Monday) to 7 (Sunday)")
	}
	if in.StartsLocal != nil {
		t, err := parseClock(*in.StartsLocal)
		if err != nil {
			return f, err
		}
		f.startsLocal = t
	} else if required {
		return f, httpx.BadRequest("invalid_starts_local", "starts_local must be a time of day, HH:MM")
	}
	if in.Minutes != nil {
		f.minutes = *in.Minutes
	}
	if err := validMinutes(f.minutes); err != nil {
		return f, err
	}
	if in.Room != nil {
		room, err := cleanRoom(*in.Room)
		if err != nil {
			return f, err
		}
		f.room = room
	}
	if len(in.GroupID) > 0 {
		gid, _, err := group(ctx, q, c, in.GroupID)
		if err != nil {
			return f, err
		}
		f.groupID = gid
	}
	if in.ActiveFrom != nil {
		t, err := parseDate(*in.ActiveFrom, "invalid_active_from", "active_from")
		if err != nil {
			return f, err
		}
		f.activeFrom = t
	}
	if len(in.ActiveTo) > 0 {
		f.activeTo = nil
		if string(in.ActiveTo) != "null" {
			var raw string
			if err := json.Unmarshal(in.ActiveTo, &raw); err != nil {
				return f, httpx.BadRequest("invalid_active_to", "active_to must be a date, YYYY-MM-DD, or null")
			}
			t, err := parseDate(raw, "invalid_active_to", "active_to")
			if err != nil {
				return f, err
			}
			f.activeTo = &t
		}
	}
	if f.activeTo != nil && f.activeTo.Before(f.activeFrom) {
		return f, httpx.BadRequest("invalid_active_to", "active_to must be on or after active_from")
	}
	return f, nil
}

func fieldsOf(x dbq.TimetableSlot) slotFields {
	return slotFields{groupID: x.GroupID, weekday: x.Weekday, startsLocal: x.StartsLocal, minutes: x.Minutes, room: x.Room,
		activeFrom: x.ActiveFrom, activeTo: x.ActiveTo}
}

// localDate is t's calendar date in loc, as a UTC midnight (a date value).
func localDate(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func isoWeekday(d time.Time) int16 {
	return int16((int(d.Weekday())+6)%7 + 1)
}

// generate creates the planned sessions of slots (the class's, or the one
// just saved) in the window: each occurrence on a day from today to today
// + 13 in the org's zone, within the slot's active dates, starting after
// now. Its wall-clock start is time.Date's in loc: a time that does not
// exist on a clock-change day moves forward by the change (02:30 in a gap
// from 02:00 to 03:00 is 03:30), an ambiguous one takes the later offset.
// Occurrences generated already (the unique (slot_id, occurs_on)) or
// skipped are left out in the insert. It returns the new sessions' ids.
// The caller checked that the class is writable.
func generate(ctx context.Context, q *dbq.Queries, c dbq.Class, loc *time.Location, now time.Time, slots []dbq.TimetableSlot) ([]uuid.UUID, error) {
	today := localDate(now, loc)
	var p dbq.InsertTimetableSessionsParams
	for _, x := range slots {
		mins := int(x.StartsLocal.Microseconds / int64(time.Minute/time.Microsecond))
		for i := range TimetableDays {
			d := today.AddDate(0, 0, i)
			if isoWeekday(d) != x.Weekday || d.Before(x.ActiveFrom) || (x.ActiveTo != nil && d.After(*x.ActiveTo)) {
				continue
			}
			start := time.Date(d.Year(), d.Month(), d.Day(), mins/60, mins%60, 0, 0, loc)
			if !start.After(now) {
				continue
			}
			secret, err := newSecret()
			if err != nil {
				return nil, err
			}
			p.Ids = append(p.Ids, db.NewID())
			p.SlotIds = append(p.SlotIds, x.ID)
			p.OccursOn = append(p.OccursOn, d)
			p.PlannedFor = append(p.PlannedFor, start)
			p.Secrets = append(p.Secrets, secret)
		}
	}
	if len(p.Ids) == 0 {
		return nil, nil
	}
	p.OrgID, p.ClassID = c.OrgID, c.ID
	return q.InsertTimetableSessions(ctx, p)
}

// emitTimetable tells the class's connections that its planned sessions
// changed: the sessions list's event, {status: planned, slot} (no session:
// several may have changed); last in the transaction.
func emitTimetable(ctx context.Context, tx pgx.Tx, class uuid.UUID, slot *uuid.UUID) error {
	payload := map[string]any{"status": "planned"}
	if slot != nil {
		payload["slot"] = *slot
	}
	_, err := realtime.Emit(ctx, tx, classes.ClassTopic(class), SessionChanged, payload)
	return err
}

// createSlot answers POST .../timetable/slots: 201 {slot, created}, with
// the slot's planned sessions of the next 14 days created in the same
// transaction.
func (s *Service) createSlot(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in slotBody
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return err
	}
	loc, err := zone(ctx, q, c.OrgID)
	if err != nil {
		return err
	}
	now := s.now()
	f, err := in.merge(ctx, q, c, slotFields{minutes: c.DefaultSessionMinutes, activeFrom: localDate(now, loc)}, true)
	if err != nil {
		return err
	}
	// The class is locked: the count cannot race another create.
	if n, err := q.CountTimetableSlots(ctx, dbq.CountTimetableSlotsParams{OrgID: c.OrgID, ClassID: c.ID}); err != nil {
		return err
	} else if n >= MaxSlots {
		return httpx.Conflict("too_many_slots", "a class has at most 50 timetable slots")
	}
	x, err := q.CreateTimetableSlot(ctx, dbq.CreateTimetableSlotParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, GroupID: f.groupID,
		Weekday: f.weekday, StartsLocal: f.startsLocal, Minutes: f.minutes, Room: f.room, ActiveFrom: f.activeFrom, ActiveTo: f.activeTo})
	if err != nil {
		return err
	}
	created, err := generate(ctx, q, c, loc, now, []dbq.TimetableSlot{x})
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "timetable.slot_created", "class", c.ID,
		map[string]any{"slot": x.ID, "group": x.GroupID, "sessions_created": len(created)}); err != nil {
		return err
	}
	if len(created) > 0 {
		if err := emitTimetable(ctx, tx, c.ID, &x.ID); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusCreated, map[string]any{"slot": slotView(x), "created": len(created)})
}

// lockedSlot loads the actor's class (refusing a read-only one) and one of
// its slots, both locked until the commit.
func lockedSlot(ctx context.Context, q *dbq.Queries, a auth.Actor, r *http.Request) (dbq.Class, dbq.TimetableSlot, error) {
	cid, err := pathID(r, "id")
	if err != nil {
		return dbq.Class{}, dbq.TimetableSlot{}, err
	}
	sid, err := pathID(r, "slotId")
	if err != nil {
		return dbq.Class{}, dbq.TimetableSlot{}, err
	}
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return c, dbq.TimetableSlot{}, err
	}
	x, err := q.GetTimetableSlotForUpdate(ctx, dbq.GetTimetableSlotForUpdateParams{ID: sid, OrgID: c.OrgID, ClassID: c.ID})
	return c, x, notFound(err)
}

// updateSlot answers PUT .../timetable/slots/{slotId}: 200 {slot, created,
// removed}. A change of the schedule (weekday, start, length, group, active
// dates) deletes the slot's untouched future planned sessions and
// generates again; a room-only change touches no session. An unchanged
// save writes nothing.
func (s *Service) updateSlot(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in slotBody
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, x, err := lockedSlot(ctx, q, a, r)
	if err != nil {
		return err
	}
	before := fieldsOf(x)
	f, err := in.merge(ctx, q, c, before, false)
	if err != nil {
		return err
	}
	var fields []string
	add := func(diff bool, name string) {
		if diff {
			fields = append(fields, name)
		}
	}
	add(!sameID(f.groupID, before.groupID), "group_id")
	add(f.weekday != before.weekday, "weekday")
	add(f.startsLocal.Microseconds != before.startsLocal.Microseconds, "starts_local")
	add(f.minutes != before.minutes, "minutes")
	add(!f.activeFrom.Equal(before.activeFrom), "active_from")
	add(!sameDate(f.activeTo, before.activeTo), "active_to")
	schedule := len(fields) > 0
	add(f.room != before.room, "room")
	if len(fields) == 0 {
		return httpx.JSON(w, http.StatusOK, map[string]any{"slot": slotView(x), "created": 0, "removed": 0})
	}
	if x, err = q.UpdateTimetableSlot(ctx, dbq.UpdateTimetableSlotParams{ID: x.ID, OrgID: c.OrgID, ClassID: c.ID, GroupID: f.groupID,
		Weekday: f.weekday, StartsLocal: f.startsLocal, Minutes: f.minutes, Room: f.room, ActiveFrom: f.activeFrom, ActiveTo: f.activeTo}); err != nil {
		return err
	}
	var removed, created []uuid.UUID
	if schedule {
		now := s.now()
		if removed, err = q.DeleteUntouchedSlotSessions(ctx, dbq.DeleteUntouchedSlotSessionsParams{OrgID: c.OrgID, ClassID: c.ID, SlotID: x.ID, Now: now}); err != nil {
			return err
		}
		loc, err := zone(ctx, q, c.OrgID)
		if err != nil {
			return err
		}
		if created, err = generate(ctx, q, c, loc, now, []dbq.TimetableSlot{x}); err != nil {
			return err
		}
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "timetable.slot_updated", "class", c.ID,
		map[string]any{"slot": x.ID, "fields": fields, "sessions_removed": len(removed), "sessions_created": len(created)}); err != nil {
		return err
	}
	if len(removed)+len(created) > 0 {
		if err := emitTimetable(ctx, tx, c.ID, &x.ID); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"slot": slotView(x), "created": len(created), "removed": len(removed)})
}

func sameDate(a, b *time.Time) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && a.Equal(*b))
}

// deleteSlot answers DELETE .../timetable/slots/{slotId}: 204. Its
// untouched future planned sessions go with it; its touched, open and
// closed sessions stay, without a slot (the foreign key sets slot_id NULL);
// its skips go.
func (s *Service) deleteSlot(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	c, x, err := lockedSlot(ctx, q, a, r)
	if err != nil {
		return err
	}
	removed, err := q.DeleteUntouchedSlotSessions(ctx, dbq.DeleteUntouchedSlotSessionsParams{OrgID: c.OrgID, ClassID: c.ID, SlotID: x.ID, Now: s.now()})
	if err != nil {
		return err
	}
	if _, err := q.DeleteTimetableSlot(ctx, dbq.DeleteTimetableSlotParams{ID: x.ID, OrgID: c.OrgID, ClassID: c.ID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "timetable.slot_deleted", "class", c.ID,
		map[string]any{"slot": x.ID, "sessions_removed": len(removed)}); err != nil {
		return err
	}
	if len(removed) > 0 {
		if err := emitTimetable(ctx, tx, c.ID, &x.ID); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// skipOccurrence records that a generated session was deleted or edited by
// hand: its occurrence is never generated again, nor removed by a slot
// change. Nothing for a session not generated (or whose slot is gone).
func skipOccurrence(ctx context.Context, q *dbq.Queries, x dbq.AttendanceSession) error {
	if x.SlotID == nil || x.OccursOn == nil {
		return nil
	}
	return q.SkipTimetableOccurrence(ctx, dbq.SkipTimetableOccurrenceParams{SlotID: *x.SlotID, OccursOn: *x.OccursOn, OrgID: x.OrgID, ClassID: x.ClassID})
}

// GenerateTimetable is the sweeper task attendance.timetable_generate: for
// every writable class with an active slot, each in its own transaction in
// its org's scope (the class share-locked and its read-only predicate
// checked again there, on the clock read then), it prunes the generated
// sessions never opened that ended more than StaleAfter ago and creates the
// planned sessions of the next 14 days. Idempotent: a second run, a
// concurrent one or a save racing it creates nothing more. It returns the
// first error after trying every class.
func (s *Service) GenerateTimetable(ctx context.Context) error {
	// The slots' dates are in their org's zone; a slot that ended up to 3
	// days ago keeps its class listed, so its last sessions are pruned.
	from := s.now().UTC().AddDate(0, 0, -3)
	var after *uuid.UUID
	var first error
	created, pruned := 0, 0
	for {
		var batch []dbq.TimetableClassesRow
		if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
			batch, err = dbq.New(tx).TimetableClasses(ctx, dbq.TimetableClassesParams{FromDate: from, After: after, Lim: timetableBatch})
			return err
		}); err != nil {
			return err
		}
		for _, d := range batch {
			if s.beforeTimetableClass != nil {
				s.beforeTimetableClass(d.ClassID)
			}
			var c, p int
			err := db.InTx(ctx, s.pool, db.Scope{OrgID: d.OrgID}, func(tx pgx.Tx) (err error) {
				c, p, err = s.generateClass(ctx, tx, d.OrgID, d.ClassID)
				return err
			})
			if err != nil {
				slog.ErrorContext(ctx, "attendance: timetable generation failed", "class", d.ClassID, "err", err)
				if first == nil {
					first = err
				}
				continue
			}
			// Counted once committed.
			created, pruned = created+c, pruned+p
		}
		if len(batch) < timetableBatch {
			break
		}
		after = &batch[len(batch)-1].ClassID
	}
	if created+pruned > 0 {
		slog.InfoContext(ctx, "attendance: timetable sessions", "created", created, "pruned", pruned)
	}
	return first
}

// StaleAfter: a generated session never opened is pruned this long after
// its end (M7-T06a review), so stale occurrences do not pile up.
const StaleAfter = 24 * time.Hour

// pruneBatch bounds one class's prune per run.
const pruneBatch = 500

// generateClass prunes and generates one class's sessions in tx (its org's
// scope), unless the class became read-only or went since the batch was
// read. It reads the clock once the class is locked.
func (s *Service) generateClass(ctx context.Context, tx pgx.Tx, org, class uuid.UUID) (created, pruned int, err error) {
	q := dbq.New(tx)
	cc, err := q.TimetableClassContext(ctx, dbq.TimetableClassContextParams{ID: class, OrgID: org})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && cc.ReadOnly) {
		return 0, 0, nil
	} else if err != nil {
		return 0, 0, err
	}
	now := s.now()
	loc, err := time.LoadLocation(cc.Timezone)
	if err != nil {
		return 0, 0, err
	}
	gone, err := q.PruneStaleTimetableSessions(ctx, dbq.PruneStaleTimetableSessionsParams{OrgID: org, ClassID: class, Before: now.Add(-StaleAfter), Lim: pruneBatch})
	if err != nil {
		return 0, 0, err
	}
	slots, err := q.ListTimetableSlots(ctx, dbq.ListTimetableSlotsParams{OrgID: org, ClassID: class})
	if err != nil {
		return 0, 0, err
	}
	ids, err := generate(ctx, q, dbq.Class{ID: class, OrgID: org}, loc, now, slots)
	if err != nil {
		return 0, 0, err
	}
	if len(ids)+len(gone) == 0 {
		return 0, 0, nil
	}
	return len(ids), len(gone), emitTimetable(ctx, tx, class, nil)
}
