package calendar

// Office hours (UX12-T02s, docs/plans/UX.md decision 12): a professor's
// "Permanence de bureau" in the active org, one-off or weekly, in a room,
// shown to the classes they choose. The professor manages theirs under
// /app/office-hours; they appear in the professor's calendar, the iCal feed
// and the chosen classes' students' calendars (calendar.go, feed.go), each
// occurrence of a weekly series expanded over the read's bounded window.
// Spec: docs/specs/calendar.md, "Office hours (UX12-T02s)".

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	// MaxOfficeHours bounds a professor's office hours in one org.
	MaxOfficeHours = 100
	// maxOfficeHourClasses bounds the classes one office hour is shown to.
	maxOfficeHourClasses = 100
	// maxRoom is a room's length in characters.
	maxRoom = 120
	// maxOccurrences bounds one series' expansion, whatever the window (a
	// 62-day read has at most 10 occurrences, the feed's 104 days 16).
	maxOccurrences = 1000
	dayLayout      = "2006-01-02"
	clockLayout    = "15:04"
)

// OfficeHourInfo is what an office hour item adds to an Item.
type OfficeHourInfo struct {
	Room   string `json:"room"`
	Weekly bool   `json:"weekly"`
	// Classes are those it is shown to: a professor's every chosen class
	// (not archived), a student's own among them.
	Classes []ClassRef `json:"classes"`
}

// ClassRef names a class.
type ClassRef struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
}

// OfficeHour is a professor's office hour as the management routes show it:
// Date is a one-off's day or a weekly series' first day (its weekday), the
// times wall-clock in the org's zone, Until a weekly series' last day.
type OfficeHour struct {
	ID        uuid.UUID   `json:"id"`
	Room      string      `json:"room"`
	Date      string      `json:"date"`
	StartTime string      `json:"start_time"`
	EndTime   string      `json:"end_time"`
	Weekly    bool        `json:"weekly"`
	Until     *string     `json:"until"`
	ClassIDs  []uuid.UUID `json:"class_ids"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}

func officeHourOf(x dbq.ListOfficeHoursRow) OfficeHour {
	var until *string
	if x.UntilOn != nil {
		u := x.UntilOn.Format(dayLayout)
		until = &u
	}
	ids := x.ClassIds
	if ids == nil {
		ids = []uuid.UUID{}
	}
	return OfficeHour{ID: x.ID, Room: x.Room, Date: x.FirstOn.Format(dayLayout), StartTime: clock(x.StartMinute), EndTime: clock(x.EndMinute),
		Weekly: x.Weekly, Until: until, ClassIDs: ids, CreatedAt: x.CreatedAt, UpdatedAt: x.UpdatedAt}
}

func clock(minute int16) string {
	return time.Date(2000, 1, 1, int(minute)/60, int(minute)%60, 0, 0, time.UTC).Format(clockLayout)
}

// officeHourInput is the body of a create or a replace.
type officeHourInput struct {
	Room      string      `json:"room"`
	Date      string      `json:"date"`
	StartTime string      `json:"start_time"`
	EndTime   string      `json:"end_time"`
	Weekly    bool        `json:"weekly"`
	Until     *string     `json:"until"`
	ClassIDs  []uuid.UUID `json:"class_ids"`
}

// officeHourFields is a checked input.
type officeHourFields struct {
	room       string
	first      time.Time
	start, end int16
	weekly     bool
	until      *time.Time
	classes    []uuid.UUID
}

// minuteOf reads "HH:MM" (00:00 to 23:59) as minutes of the day.
func minuteOf(s string) (int16, bool) {
	t, err := time.Parse(clockLayout, s)
	if err != nil || len(s) != 5 {
		return 0, false
	}
	return int16(t.Hour()*60 + t.Minute()), true
}

// dayOf reads "YYYY-MM-DD" between 2000 and 2100.
func dayOf(s string) (time.Time, bool) {
	d, err := time.Parse(dayLayout, s)
	if err != nil || d.Year() < 2000 || d.Year() > 2100 {
		return time.Time{}, false
	}
	return d, true
}

// check validates an input: 400 invalid_office_hour with what is wrong.
func (in officeHourInput) check() (officeHourFields, error) {
	bad := func(msg string) error { return httpx.BadRequest("invalid_office_hour", msg) }
	var f officeHourFields
	f.room = strings.TrimSpace(in.Room)
	if f.room == "" || utf8.RuneCountInString(f.room) > maxRoom || strings.ContainsFunc(f.room, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return f, bad("room: 1 to 120 characters on one line")
	}
	var ok bool
	if f.first, ok = dayOf(in.Date); !ok {
		return f, bad("date: YYYY-MM-DD")
	}
	start, okS := minuteOf(in.StartTime)
	end, okE := minuteOf(in.EndTime)
	if !okS || !okE || end <= start {
		return f, bad("start_time and end_time: HH:MM, the end after the start on the same day")
	}
	f.start, f.end, f.weekly = start, end, in.Weekly
	if in.Until != nil {
		u, ok := dayOf(*in.Until)
		if !ok || !in.Weekly || u.Before(f.first) {
			return f, bad("until: YYYY-MM-DD, a weekly series' last day, not before date")
		}
		f.until = &u
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range in.ClassIDs {
		if !seen[id] {
			seen[id] = true
			f.classes = append(f.classes, id)
		}
	}
	if len(f.classes) > maxOfficeHourClasses {
		return f, bad("class_ids: at most 100 classes")
	}
	return f, nil
}

// officeHourRoutes registers the professor's office hour routes.
func (s *Service) officeHourRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/office-hours", authz.Professor, s.inOrg(authz.Read, s.listOfficeHours))
	reg.Handle("POST /app/office-hours", authz.Professor, s.inOrg(authz.Create, s.createOfficeHour))
	reg.Handle("PUT /app/office-hours/{id}", authz.Professor, s.inOrg(authz.Update, s.replaceOfficeHour))
	reg.Handle("DELETE /app/office-hours/{id}", authz.Professor, s.inOrg(authz.Delete, s.deleteOfficeHour))
}

type orgHandler func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error

// inOrg runs h in the active org's scope (read-only for reads; under
// impersonation the registry refuses the writes first).
func (s *Service) inOrg(act authz.Action, h orgHandler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		scope := a.Scope()
		scope.ReadOnly = scope.ReadOnly || !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, dbq.New(tx)) })
	}
}

// ownOfficeHour reads one of the actor's office hours: 404 for an unknown
// id, another professor's, another org's.
func ownOfficeHour(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID) (OfficeHour, error) {
	rows, err := q.ListOfficeHours(ctx, dbq.ListOfficeHoursParams{OrgID: a.ActiveOrgID, OwnerID: a.AccountID, ID: &id})
	if err != nil {
		return OfficeHour{}, err
	}
	if len(rows) == 0 {
		return OfficeHour{}, httpx.NotFound("not_found")
	}
	return officeHourOf(rows[0]), nil
}

func pathID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

// listOfficeHours answers GET /app/office-hours: {office_hours: [...]}, the
// actor's in the active org, by date and start.
func (s *Service) listOfficeHours(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	rows, err := q.ListOfficeHours(r.Context(), dbq.ListOfficeHoursParams{OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	out := make([]OfficeHour, 0, len(rows))
	for _, x := range rows {
		out = append(out, officeHourOf(x))
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"office_hours": out})
}

// setClasses replaces an office hour's classes: 400 unknown_class when one
// is not the actor's class in the active org, or archived.
func setClasses(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID, classes []uuid.UUID) error {
	if err := q.ClearOfficeHourClasses(ctx, dbq.ClearOfficeHourClassesParams{OfficeHourID: id, OrgID: a.ActiveOrgID}); err != nil {
		return err
	}
	if len(classes) == 0 {
		return nil
	}
	n, err := q.AddOfficeHourClasses(ctx, dbq.AddOfficeHourClassesParams{OfficeHourID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID, ClassIds: classes})
	if err != nil {
		return err
	}
	if n != int64(len(classes)) {
		return httpx.BadRequest("unknown_class", "class_ids: your classes in this organization, not archived")
	}
	return nil
}

// createOfficeHour answers POST /app/office-hours: 201 {office_hour};
// 409 too_many_office_hours past MaxOfficeHours. Audited
// office_hour.created (ids only).
func (s *Service) createOfficeHour(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in officeHourInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	f, err := in.check()
	if err != nil {
		return err
	}
	ctx := r.Context()
	if err := q.LockOfficeHoursOfOwner(ctx, "office_hours:"+a.AccountID.String()); err != nil {
		return err
	}
	n, err := q.CountOfficeHours(ctx, dbq.CountOfficeHoursParams{OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	if n >= MaxOfficeHours {
		return httpx.Conflict("too_many_office_hours", "at most 100 office hours per organization")
	}
	id := db.NewID()
	if err := q.CreateOfficeHour(ctx, dbq.CreateOfficeHourParams{ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID, Room: f.room, FirstOn: f.first,
		StartMinute: f.start, EndMinute: f.end, Weekly: f.weekly, UntilOn: f.until}); err != nil {
		return err
	}
	if err := setClasses(ctx, q, a, id, f.classes); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, a.ActiveOrgID, "office_hour.created", "office_hour", id, map[string]any{"class_ids": f.classes}); err != nil {
		return err
	}
	oh, err := ownOfficeHour(ctx, q, a, id)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]any{"office_hour": oh})
}

// replaceOfficeHour answers PUT /app/office-hours/{id}: every field
// replaced (the classes too), 200 {office_hour}. Audited
// office_hour.updated (ids only).
func (s *Service) replaceOfficeHour(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in officeHourInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	f, err := in.check()
	if err != nil {
		return err
	}
	ctx := r.Context()
	n, err := q.UpdateOfficeHour(ctx, dbq.UpdateOfficeHourParams{Room: f.room, FirstOn: f.first, StartMinute: f.start, EndMinute: f.end,
		Weekly: f.weekly, UntilOn: f.until, ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := setClasses(ctx, q, a, id, f.classes); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, a.ActiveOrgID, "office_hour.updated", "office_hour", id, map[string]any{"class_ids": f.classes}); err != nil {
		return err
	}
	oh, err := ownOfficeHour(ctx, q, a, id)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"office_hour": oh})
}

// deleteOfficeHour answers DELETE /app/office-hours/{id}: 204 (the classes
// go with it). Audited office_hour.deleted.
func (s *Service) deleteOfficeHour(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	n, err := q.DeleteOfficeHour(r.Context(), dbq.DeleteOfficeHourParams{ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := audit.Org(r.Context(), q, a, a.ActiveOrgID, "office_hour.deleted", "office_hour", id, nil); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// series is an office hour's dates: First a civil day (UTC midnight), the
// times minutes of the day in Zone, Until a weekly series' last day.
type series struct {
	First      time.Time
	Start, End int
	Weekly     bool
	Until      *time.Time
	Zone       *time.Location
}

// occurrences are the series' [start, end) instants overlapping w, in
// order. Each occurrence is its day's wall-clock times in the zone, so a
// weekly 10:00 stays 10:00 across a DST change; a time skipped by a change
// (a spring-forward gap) is where Go's time.Date puts it, an hour later or
// earlier. At most maxOccurrences.
func (s series) occurrences(w Window) [][2]time.Time {
	civil := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	// A day's margin each side: the window's ends are read in the zone.
	from := civil(w.From.In(s.Zone)).AddDate(0, 0, -1)
	to := civil(w.To.In(s.Zone)).AddDate(0, 0, 1)
	last := s.First
	if s.Weekly {
		last = to
		if s.Until != nil && s.Until.Before(last) {
			last = civil(*s.Until)
		}
	}
	d := civil(s.First)
	if s.Weekly && d.Before(from) {
		weeks := int(from.Sub(d).Hours()/24) / 7
		d = d.AddDate(0, 0, 7*weeks)
	}
	var out [][2]time.Time
	for i := 0; !d.After(last) && i < maxOccurrences; i++ {
		start := time.Date(d.Year(), d.Month(), d.Day(), s.Start/60, s.Start%60, 0, 0, s.Zone)
		end := time.Date(d.Year(), d.Month(), d.Day(), s.End/60, s.End%60, 0, 0, s.Zone)
		if end.Before(start) { // a skipped start moved past a valid end
			end = start
		}
		if start.Before(w.To) && end.After(w.From) {
			out = append(out, [2]time.Time{start.UTC(), end.UTC()})
		}
		if !s.Weekly {
			break
		}
		d = d.AddDate(0, 0, 7)
	}
	return out
}

// zones caches the locations of one read.
type zones map[string]*time.Location

// get is name's location, UTC when unknown (an org's zone is checked when
// it is set).
func (z zones) get(name string) *time.Location {
	if l, ok := z[name]; ok {
		return l
	}
	l, err := time.LoadLocation(name)
	if err != nil {
		l = time.UTC
	}
	z[name] = l
	return l
}

type officeHourRow struct {
	id          uuid.UUID
	room        string
	first       time.Time
	start, end  int16
	weekly      bool
	until       *time.Time
	timezone    string
	classIDs    []uuid.UUID
	classTitles []string
}

// officeHourItems expands rows over w: one item per occurrence, with the
// office hour's id (an occurrence is told by its start).
func officeHourItems(rows []officeHourRow, w Window) []Item {
	var items []Item
	z := zones{}
	for _, x := range rows {
		classes := make([]ClassRef, 0, len(x.classIDs))
		for i, id := range x.classIDs {
			if i < len(x.classTitles) {
				classes = append(classes, ClassRef{ID: id, Title: x.classTitles[i]})
			}
		}
		s := series{First: x.first, Start: int(x.start), End: int(x.end), Weekly: x.weekly, Until: x.until, Zone: z.get(x.timezone)}
		for _, o := range s.occurrences(w) {
			items = append(items, Item{Kind: OfficeHourKind, ID: x.id, Start: o[0], End: ptr(o[1]), TimeZone: x.timezone,
				OfficeHour: &OfficeHourInfo{Room: x.room, Weekly: x.weekly, Classes: classes}})
		}
	}
	return items
}

func studentOfficeHours(ctx context.Context, q *dbq.Queries, org, account uuid.UUID, w Window) ([]Item, error) {
	rows, err := q.StudentCalendarOfficeHours(ctx, dbq.StudentCalendarOfficeHoursParams{OrgID: org, AccountID: account, FromAt: w.From, ToAt: w.To})
	if err != nil {
		return nil, err
	}
	in := make([]officeHourRow, 0, len(rows))
	for _, x := range rows {
		in = append(in, officeHourRow{x.ID, x.Room, x.FirstOn, x.StartMinute, x.EndMinute, x.Weekly, x.UntilOn, x.Timezone, x.ClassIds, x.ClassTitles})
	}
	return officeHourItems(in, w), nil
}

func professorOfficeHours(ctx context.Context, q *dbq.Queries, org, account uuid.UUID, w Window) ([]Item, error) {
	rows, err := q.ProfessorCalendarOfficeHours(ctx, dbq.ProfessorCalendarOfficeHoursParams{OrgID: org, AccountID: account, FromAt: w.From, ToAt: w.To})
	if err != nil {
		return nil, err
	}
	in := make([]officeHourRow, 0, len(rows))
	for _, x := range rows {
		in = append(in, officeHourRow{x.ID, x.Room, x.FirstOn, x.StartMinute, x.EndMinute, x.Weekly, x.UntilOn, x.Timezone, x.ClassIds, x.ClassTitles})
	}
	return officeHourItems(in, w), nil
}
