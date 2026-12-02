package attendance

import (
	"encoding/csv"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/xlsx"
)

// Stats and exports (M1-T19). A student's rate is (present + late) over
// (present + late + absent): excused sessions are left out. The export is the
// grid (same students and sessions, in the same order, up to 500 sessions)
// with each student's totals and rate, as CSV (UTF-8 with a BOM, ";") or
// XLSX, streamed; audited. Spec: docs/specs/attendance.md.

const exportSessions = 500

func (s *Service) statsRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/attendance/stats", authz.Professor, s.run(authz.Read, s.stats))
	reg.Handle("GET /app/classes/{id}/attendance/export", authz.Professor, s.export)
}

// Rate is (present+late)/(present+late+absent), or nil without any.
func Rate(present, late, absent int32) *float64 {
	d := present + late + absent
	if d == 0 {
		return nil
	}
	r := math.Round(float64(present+late)/float64(d)*1000) / 1000
	return &r
}

// StudentStats is a student's totals.
type StudentStats struct {
	MemberID uuid.UUID `json:"member_id"`
	Name     string    `json:"name"`
	Present  int32     `json:"present"`
	Late     int32     `json:"late"`
	Absent   int32     `json:"absent"`
	Excused  int32     `json:"excused"`
	Rate     *float64  `json:"rate"`
}

// GroupStats is a group's rate.
type GroupStats struct {
	GroupID uuid.UUID `json:"group_id"`
	Kind    string    `json:"kind"`
	Name    string    `json:"name"`
	Rate    *float64  `json:"rate"`
}

// TrendPoint is a closed session's absences.
type TrendPoint struct {
	SessionID uuid.UUID  `json:"session_id"`
	OpenedAt  *time.Time `json:"opened_at"`
	GroupName string     `json:"group_name"`
	Absent    int32      `json:"absent"`
	Counted   int32      `json:"counted"`
}

// stats answers GET .../attendance/stats?group_id=: {students, groups,
// class: {rate}, trend} (trend oldest first, the latest 30 closed sessions).
func (s *Service) stats(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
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
	if err := checkGroup(ctx, q, c, group); err != nil {
		return err
	}
	st, err := q.StudentAttendanceTotals(ctx, dbq.StudentAttendanceTotalsParams{OrgID: c.OrgID, ClassID: c.ID, GroupID: group})
	if err != nil {
		return err
	}
	students := make([]StudentStats, 0, len(st))
	var p, l, ab int32
	for _, x := range st {
		students = append(students, StudentStats{x.MemberID, x.DisplayName, x.Present, x.Late, x.Absent, x.Excused, Rate(x.Present, x.Late, x.Absent)})
		p, l, ab = p+x.Present, l+x.Late, ab+x.Absent
	}
	gs, err := q.GroupAttendanceTotals(ctx, dbq.GroupAttendanceTotalsParams{OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return err
	}
	groups := make([]GroupStats, 0, len(gs))
	for _, x := range gs {
		groups = append(groups, GroupStats{x.GroupID, x.Kind, x.Name, Rate(x.Came, 0, x.Absent)})
	}
	tr, err := q.AbsenceTrend(ctx, dbq.AbsenceTrendParams{OrgID: c.OrgID, ClassID: c.ID, GroupID: group})
	if err != nil {
		return err
	}
	trend := make([]TrendPoint, len(tr))
	for i, x := range tr {
		trend[len(tr)-1-i] = TrendPoint{x.ID, x.OpenedAt, x.GroupName, x.Absent, x.Counted}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"students": students, "groups": groups, "class": map[string]any{"rate": Rate(p, l, ab)}, "trend": trend})
}

// exportLabels are the export's words per language.
var exportLabels = map[string]struct {
	name, alt, whole, present, late, absent, excused, rate, sheet string
	letters                                                       map[byte]string
}{
	"fr": {"Nom", "Nom en arabe", "Toute la classe", "Présent", "Retard", "Absent", "Excusé", "Taux (%)", "Présences",
		map[byte]string{'P': "P", 'L': "R", 'A': "A", 'E': "E", '-': "-", '.': ""}},
	"ar": {"الاسم", "الاسم بالحروف اللاتينية", "القسم كله", "حاضر", "متأخر", "غائب", "معذور", "النسبة (%)", "الحضور",
		map[byte]string{'P': "ح", 'L': "م", 'A': "غ", 'E': "ع", '-': "-", '.': ""}},
}

// export answers GET .../attendance/export?format=csv|xlsx&group_id=&lang=fr|ar:
// the grid as a file, with the totals and the rate. Audited before the
// stream (attendance.exported).
func (s *Service) export(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	format := r.URL.Query().Get("format")
	if format != "csv" && format != "xlsx" {
		return httpx.BadRequest("invalid_format", "format is csv or xlsx")
	}
	lang := r.URL.Query().Get("lang")
	if _, ok := exportLabels[lang]; !ok {
		lang = "fr"
	}
	L := exportLabels[lang]
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	group, err := groupFilter(r)
	if err != nil {
		return err
	}
	// The audit row needs a write transaction (refused under an
	// impersonation: an export is a sensitive action, ROADMAP 2.9).
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	ctx := r.Context()
	var g builtGrid
	var info classes.ExportInfo
	var title string
	// Names in the export's language (app.locale), not the interface's:
	// that version first and the rows sorted by it, the other version in the
	// second column (docs/plans/NAMES.md decision 7).
	scope := a.Scope()
	scope.Locale = lang
	err = db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		c, err := classes.Owned(ctx, q, a, cid)
		if err != nil {
			return err
		}
		if g, err = buildGrid(ctx, q, c, group, exportSessions); err != nil {
			return err
		}
		title = c.Title
		if info, err = classes.LoadExportInfo(ctx, q, c); err != nil {
			return err
		}
		return audit.Org(ctx, q, a, c.OrgID, "attendance.exported", "class", c.ID,
			map[string]any{"format": format, "group": group, "students": len(g.rows), "sessions": len(g.cols),
				"truncated": g.truncated["sessions"] || g.truncated["students"]})
	})
	if err != nil {
		return err
	}
	// Free text (names, groups) never starts a CSV formula: a student sets
	// their own display name. Fixed cells (letters, numbers) are left as they
	// are; XLSX cells are inline strings, never formulas.
	text := func(v string) string {
		if format == "csv" && v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
			return "'" + v
		}
		return v
	}
	header := []string{L.name, L.alt}
	for _, col := range g.cols {
		name := col.GroupName
		if name == "" {
			name = L.whole
		}
		header = append(header, text(col.OpenedAt.In(info.Zone).Format("02/01/2006 15:04")+" · "+name))
	}
	header = append(header, L.present, L.late, L.absent, L.excused, L.rate)
	line := func(row GridRow) []string {
		out := make([]string, 0, len(header))
		out = append(out, text(row.Name), text(row.alt))
		var p, l, ab, ex int32
		for i := 0; i < len(row.Cells); i++ {
			c := row.Cells[i]
			out = append(out, L.letters[c])
			switch c {
			case 'P':
				p++
			case 'L':
				l++
			case 'A':
				ab++
			case 'E':
				ex++
			}
		}
		rate := ""
		if r := Rate(p, l, ab); r != nil {
			// A decimal comma: the file is ";" separated for a French-locale
			// spreadsheet (M3-T22 review).
			rate = strings.Replace(strconv.FormatFloat(*r*100, 'f', 1, 64), ".", ",", 1)
		}
		return append(out, strconv.Itoa(int(p)), strconv.Itoa(int(l)), strconv.Itoa(int(ab)), strconv.Itoa(int(ex)), rate)
	}
	w.Header().Set("Cache-Control", "no-store")
	if g.truncated["sessions"] || g.truncated["students"] {
		// The latest 500 sessions and the first 2000 students; the totals
		// cover the exported sessions only.
		w.Header().Set("X-Truncated", "true")
	}
	// A large file on a slow link outlasts the server's write timeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", httpx.ExportDisposition("presences", title, info.Semester, "csv", s.now(), info.Zone))
		_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF}) // Excel reads UTF-8 with a BOM
		cw := csv.NewWriter(w)
		cw.Comma = ';'
		_ = cw.Write(header)
		for _, row := range g.rows {
			// A client gone: stop formatting.
			if err := cw.Write(line(row)); err != nil {
				return nil
			}
		}
		cw.Flush()
		return nil
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", httpx.ExportDisposition("presences", title, info.Semester, "xlsx", s.now(), info.Zone))
	x, err := xlsx.New(w, L.sheet)
	if err != nil {
		return nil // headers are out: nothing else to answer
	}
	if err := x.WriteText(header); err != nil {
		return nil
	}
	for _, row := range g.rows {
		if err := x.WriteText(line(row)); err != nil {
			return nil // a client gone: stop formatting
		}
	}
	_ = x.Close()
	return nil
}
