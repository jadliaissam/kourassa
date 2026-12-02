package attendance

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The Attendance tab's history (M1-T18): the past sessions, a page at a
// time, and the students × sessions grid. Corrections go through PUT
// .../records/{memberId} (M1-T17). Spec: docs/specs/attendance.md.

const (
	pastPage     = 50
	gridSessions = 60
	gridStudents = 2000
)

func (s *Service) historyRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/attendance/past", authz.Professor, s.run(authz.Read, s.past))
	reg.Handle("GET /app/classes/{id}/attendance/grid", authz.Professor, s.run(authz.Read, s.grid))
}

// groupFilter reads ?group_id= (none: the whole class).
func groupFilter(r *http.Request) (*uuid.UUID, error) {
	v := r.URL.Query().Get("group_id")
	if v == "" {
		return nil, nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return nil, httpx.BadRequest("invalid_group", "group_id is not a group id")
	}
	return &id, nil
}

// past answers GET .../attendance/past?group_id=&before=&to_verify=true:
// {sessions, next, to_verify_count}, the closed sessions newest first with
// their counts, 50 a page; next is the cursor (<opened_at unix µs>_<id>) or "".
// to_verify=true keeps the sessions the system acted on that the professor has
// not confirmed (UX5-T01s); to_verify_count counts them whatever the filter
// (same group filter), for the filter's badge.
func (s *Service) past(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	group, err := groupFilter(r)
	if err != nil {
		return err
	}
	p := dbq.ListPastAttendanceSessionsParams{GroupID: group, Lim: pastPage + 1}
	if before := r.URL.Query().Get("before"); before != "" {
		us, idStr, ok := strings.Cut(before, "_")
		n, err1 := strconv.ParseInt(us, 10, 64)
		id, err2 := uuid.Parse(idStr)
		if !ok || err1 != nil || err2 != nil {
			return httpx.BadRequest("invalid_cursor", "bad cursor")
		}
		at := time.UnixMicro(n)
		p.BeforeAt, p.BeforeID = &at, &id
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Owned(ctx, q, a, cid)
	if err != nil {
		return err
	}
	if err := checkGroup(ctx, q, c, group); err != nil {
		return err
	}
	p.OrgID, p.ClassID = c.OrgID, c.ID
	var rows []dbq.ListPastAttendanceSessionsRow
	switch r.URL.Query().Get("to_verify") {
	case "", "false":
		rows, err = q.ListPastAttendanceSessions(ctx, p)
	case "true":
		var tv []dbq.ListPastToVerifySessionsRow
		tv, err = q.ListPastToVerifySessions(ctx, dbq.ListPastToVerifySessionsParams(p))
		for _, x := range tv {
			rows = append(rows, dbq.ListPastAttendanceSessionsRow(x))
		}
	default:
		return httpx.BadRequest("invalid_to_verify", "to_verify is true or false")
	}
	if err != nil {
		return err
	}
	toVerifyCount, err := q.CountPastToVerifySessions(ctx, dbq.CountPastToVerifySessionsParams{OrgID: c.OrgID, ClassID: c.ID, GroupID: group})
	if err != nil {
		return err
	}
	next := ""
	if len(rows) > pastPage {
		rows = rows[:pastPage]
		last := rows[len(rows)-1]
		next = strconv.FormatInt(last.OpenedAt.UnixMicro(), 10) + "_" + last.ID.String()
	}
	out := make([]Session, 0, len(rows))
	for _, x := range rows {
		out = append(out, Session{x.ID, x.GroupID, x.GroupName, x.GroupKind, x.Status, x.PlannedFor, x.OpenedAt, x.EndsAt,
			x.LateAfterMinutes, x.ClosedAt, x.SlotID, "", x.AutoOpened, x.ToVerify, nil, nil, Counts{x.Present, x.Late, x.Absent, x.Excused}})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"sessions": out, "next": next, "to_verify_count": toVerifyCount})
}

// GridSession is a column of the grid.
type GridSession struct {
	ID        uuid.UUID  `json:"id"`
	GroupID   *uuid.UUID `json:"group_id"`
	GroupName string     `json:"group_name"`
	GroupKind string     `json:"group_kind"`
	Status    string     `json:"status"`
	OpenedAt  *time.Time `json:"opened_at"`
	// AutoOpened and ToVerify as on Session (UX5-T01s).
	AutoOpened bool `json:"auto_opened"`
	ToVerify   bool `json:"to_verify"`
}

// GridRow is a student and one character per column: P present, L late,
// A absent, E excused, - expected without a record yet (an open session),
// . not in that session (another group's, or a closed session without a
// record: the student was not expected then, since the close writes an
// absent record for everyone expected).
type GridRow struct {
	MemberID uuid.UUID `json:"member_id"`
	Name     string    `json:"name"`
	Cells    string    `json:"cells"`
	// alt is the name's other version (app_alt_name, "" without an Arabic
	// name): the export's second column only.
	alt string
}

var cellOf = map[string]byte{"present": 'P', "late": 'L', "absent": 'A', "excused": 'E'}

// grid answers GET .../attendance/grid?group_id=: {sessions, students,
// truncated}: the latest 60 opened sessions (oldest first) and the active
// students (2000 at most), one compact row each.
func (s *Service) grid(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	group, err := groupFilter(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Owned(ctx, q, a, cid)
	if err != nil {
		return err
	}
	g, err := buildGrid(ctx, q, c, group, gridSessions)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"sessions": g.cols, "students": g.rows, "truncated": g.truncated})
}

type builtGrid struct {
	cols      []GridSession
	rows      []GridRow
	truncated map[string]bool
}

// buildGrid is the grid of the class (of a group) over its latest
// maxSessions opened sessions: the screen's and the export's.
func buildGrid(ctx context.Context, q *dbq.Queries, c dbq.Class, group *uuid.UUID, maxSessions int32) (builtGrid, error) {
	if err := checkGroup(ctx, q, c, group); err != nil {
		return builtGrid{}, err
	}
	sessions, err := q.GridSessions(ctx, dbq.GridSessionsParams{OrgID: c.OrgID, ClassID: c.ID, GroupID: group, Lim: maxSessions + 1})
	if err != nil {
		return builtGrid{}, err
	}
	students, err := q.GridStudents(ctx, dbq.GridStudentsParams{OrgID: c.OrgID, ClassID: c.ID, GroupID: group, Lim: gridStudents + 1})
	if err != nil {
		return builtGrid{}, err
	}
	truncated := map[string]bool{"sessions": len(sessions) > int(maxSessions), "students": len(students) > gridStudents}
	sessions, students = sessions[:min(len(sessions), int(maxSessions))], students[:min(len(students), gridStudents)]
	// Oldest first, left to right.
	cols := make([]GridSession, len(sessions))
	ids := make([]uuid.UUID, len(sessions))
	col := map[uuid.UUID]int{}
	for i, x := range sessions {
		j := len(sessions) - 1 - i
		cols[j] = GridSession{x.ID, x.GroupID, x.GroupName, x.GroupKind, x.Status, x.OpenedAt, x.AutoOpened, x.ToVerify}
		ids[j] = x.ID
		col[x.ID] = j
	}
	records, err := q.GridRecords(ctx, dbq.GridRecordsParams{OrgID: c.OrgID, ClassID: c.ID, SessionIds: ids})
	if err != nil {
		return builtGrid{}, err
	}
	memberships, err := q.ClassMemberGroups(ctx, dbq.ClassMemberGroupsParams{OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return builtGrid{}, err
	}
	inGroup := map[[2]uuid.UUID]bool{}
	for _, m := range memberships {
		inGroup[[2]uuid.UUID{m.MemberID, m.GroupID}] = true
	}
	rows := make([]GridRow, len(students))
	grid := make([][]byte, len(students))
	row := map[uuid.UUID]int{}
	for i, st := range students {
		cells := make([]byte, len(cols))
		grid[i] = cells
		for j, x := range cols {
			if x.Status == "open" && (x.GroupID == nil || inGroup[[2]uuid.UUID{st.MemberID, *x.GroupID}]) {
				cells[j] = '-'
			} else {
				cells[j] = '.'
			}
		}
		rows[i] = GridRow{MemberID: st.MemberID, Name: st.DisplayName, alt: st.AltName}
		row[st.MemberID] = i
	}
	for _, rec := range records {
		if i, ok := row[rec.MemberID]; ok { // else a student no longer active
			grid[i][col[rec.SessionID]] = cellOf[rec.Status]
		}
	}
	for i := range rows {
		rows[i].Cells = string(grid[i])
	}
	return builtGrid{cols, rows, truncated}, nil
}

// checkGroup refuses a group that is not one of the class's.
func checkGroup(ctx context.Context, q *dbq.Queries, c dbq.Class, group *uuid.UUID) error {
	if group == nil {
		return nil
	}
	if _, err := q.GetClassGroup(ctx, dbq.GetClassGroupParams{ID: *group, OrgID: c.OrgID, ClassID: c.ID}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.BadRequest("invalid_group", "this group is not one of the class's")
	} else if err != nil {
		return err
	}
	return nil
}
