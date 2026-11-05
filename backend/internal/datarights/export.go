// Package datarights serves the student's data rights (M1-T23): the export
// of their own data (M1-T23a); account deletion comes with M1-T23b.
// Spec: docs/specs/data-rights.md.
package datarights

import (
	"archive/zip"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// rowLimit bounds each list of the export; a cut list says so (truncated).
const rowLimit = 10000

// Service serves the data rights routes on the request pool.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// New returns a Service.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// Routes registers the student's data rights routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/me/export", authz.Student, s.export)
}

// Export is the export's data.json: everything the CSV files hold, and the
// account. No professor-written note is in it: neither the private note
// nor a participation mark's note (Round 102).
type Export struct {
	GeneratedAt    time.Time       `json:"generated_at"`
	Account        Account         `json:"account"`
	Classes        []Class         `json:"classes"`
	Attendance     []Attendance    `json:"attendance"`
	Justifications []Justification `json:"justifications"`
	Participation  []Participation `json:"participation"`
	// Truncated names the lists cut at rowLimit rows.
	Truncated []string `json:"truncated"`
}

// Account is the student's account and profile.
type Account struct {
	Organization                 string     `json:"organization"`
	Email                        string     `json:"email"`
	EmailVerifiedAt              *time.Time `json:"email_verified_at"`
	DisplayName                  string     `json:"display_name"`
	Locale                       string     `json:"locale"`
	Theme                        string     `json:"theme"`
	Phone                        *string    `json:"phone"`
	HasPhoto                     bool       `json:"has_photo"`
	CreatedAt                    time.Time  `json:"created_at"`
	LastSeenAt                   *time.Time `json:"last_seen_at"`
	InstitutionalID              *string    `json:"institutional_id"`
	InstitutionalIDConfirmedAt   *time.Time `json:"institutional_id_confirmed_at"`
	InstitutionalEmail           *string    `json:"institutional_email"`
	InstitutionalEmailVerifiedAt *time.Time `json:"institutional_email_verified_at"`
}

// Class is one of the student's class memberships.
type Class struct {
	Title     string    `json:"title"`
	Professor string    `json:"professor"`
	Status    string    `json:"status"`
	JoinedAt  time.Time `json:"joined_at"`
	Groups    string    `json:"groups"`
}

// Attendance is one of the student's attendance records.
type Attendance struct {
	Class            string     `json:"class"`
	SessionAt        *time.Time `json:"session_at"`
	Group            string     `json:"group"`
	Status           string     `json:"status"`
	CheckedInAt      *time.Time `json:"checked_in_at"`
	Source           string     `json:"source"`
	CorrectionReason *string    `json:"correction_reason"`
	CheckInIP        string     `json:"check_in_ip"`
	CheckInUserAgent *string    `json:"check_in_user_agent"`
}

// Justification is one of the student's absence justifications.
type Justification struct {
	Class        string     `json:"class"`
	SessionAt    *time.Time `json:"session_at"`
	Note         *string    `json:"note"`
	File         *string    `json:"file"`
	Status       string     `json:"status"`
	CreatedAt    time.Time  `json:"created_at"`
	DecidedAt    *time.Time `json:"decided_at"`
	DecisionNote *string    `json:"decision_note"`
}

// Participation is one of the student's participation marks.
type Participation struct {
	Class     string    `json:"class"`
	Value     int16     `json:"value"`
	Tag       *string   `json:"tag"`
	CreatedAt time.Time `json:"created_at"`
}

// export answers GET /app/me/export: a zip of data.json and one CSV per
// list, of the student's own data in their org, streamed at once (bounded:
// no job, no stored file). Audited (student.data_exported, counts only). An
// impersonation is refused: the export writes its audit row, and an admin
// reads a student's data only through the audited screens.
func (s *Service) export(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	var out Export
	err := db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) (err error) {
		out, err = s.collect(r, a, tx)
		if err != nil {
			return err
		}
		return audit.Org(r.Context(), dbq.New(tx), a, a.ActiveOrgID, "student.data_exported", "account", a.AccountID, map[string]any{
			"classes": len(out.Classes), "attendance": len(out.Attendance), "justifications": len(out.Justifications),
			"participation": len(out.Participation), "truncated": len(out.Truncated) > 0,
		})
	})
	if err != nil {
		return err
	}
	name := "kourassa-export-" + out.GeneratedAt.Format("2006-01-02") + ".zip"
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	// The status and some bytes are out: an error (most often the client
	// gone) is logged, never answered (it would land inside the zip).
	if err := writeZip(w, out); err != nil {
		slog.WarnContext(r.Context(), "datarights: export stream failed", "err", err)
	}
	return nil
}

func (s *Service) collect(r *http.Request, a auth.Actor, tx pgx.Tx) (Export, error) {
	ctx := r.Context()
	q := dbq.New(tx)
	out := Export{GeneratedAt: s.now().UTC(), Truncated: []string{}}
	acc, err := q.ExportAccount(ctx, dbq.ExportAccountParams{AccountID: a.AccountID, OrgID: &a.ActiveOrgID})
	if err != nil {
		return out, err
	}
	out.Account = Account{acc.OrgName, acc.Email, acc.EmailVerifiedAt, acc.DisplayName, acc.Locale, acc.Theme, acc.Phone,
		acc.PhotoFileID != nil, acc.CreatedAt, acc.LastSeenAt, acc.InstitutionalID, acc.InstitutionalIDConfirmedAt,
		acc.InstitutionalEmail, acc.InstitutionalEmailVerifiedAt}
	lim := int32(rowLimit + 1)
	cut := func(name string, n int) bool {
		if n > rowLimit {
			out.Truncated = append(out.Truncated, name)
			return true
		}
		return false
	}

	classes, err := q.ExportClasses(ctx, dbq.ExportClassesParams{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("classes", len(classes)) {
		classes = classes[:rowLimit]
	}
	out.Classes = make([]Class, 0, len(classes))
	for _, c := range classes {
		out.Classes = append(out.Classes, Class{c.Title, c.ProfessorName, c.Status, c.JoinedAt, c.Groups})
	}

	att, err := q.ExportAttendance(ctx, dbq.ExportAttendanceParams{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("attendance", len(att)) {
		att = att[:rowLimit]
	}
	out.Attendance = make([]Attendance, 0, len(att))
	for _, x := range att {
		out.Attendance = append(out.Attendance, Attendance{x.ClassTitle, x.OpenedAt, x.GroupName, x.Status, x.CheckedInAt, x.Source,
			x.CorrectionReason, x.CheckInIp, x.CheckInUserAgent})
	}

	js, err := q.ExportJustifications(ctx, dbq.ExportJustificationsParams{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("justifications", len(js)) {
		js = js[:rowLimit]
	}
	out.Justifications = make([]Justification, 0, len(js))
	for _, j := range js {
		out.Justifications = append(out.Justifications, Justification{j.ClassTitle, j.OpenedAt, j.Note, j.FileName, j.Status, j.CreatedAt, j.DecidedAt, j.DecisionNote})
	}

	ps, err := q.ExportParticipation(ctx, dbq.ExportParticipationParams{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Lim: lim})
	if err != nil {
		return out, err
	}
	if cut("participation", len(ps)) {
		ps = ps[:rowLimit]
	}
	out.Participation = make([]Participation, 0, len(ps))
	for _, p := range ps {
		out.Participation = append(out.Participation, Participation{p.ClassTitle, p.Value, p.Tag, p.CreatedAt})
	}
	return out, nil
}

// cell keeps free text from starting a spreadsheet formula (M1-T19 lesson).
func cell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return cell(*p)
}

func at(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

const readme = `Kourassa — export de vos données / تصدير بياناتك

data.json : toutes vos données (compte, profil, classes, présences,
justificatifs, participation). Les fichiers CSV en reprennent les listes
(UTF-8, séparateur virgule). Les dates sont en UTC (ISO 8601).

data.json: جميع بياناتك (الحساب، الملف الشخصي، الأقسام، الحضور، المبررات،
المشاركة). ملفات CSV تتضمن القوائم نفسها (UTF-8). التواريخ بتوقيت UTC.
`

// writeZip writes the archive: README.txt, data.json and the CSV files.
func writeZip(w http.ResponseWriter, e Export) error {
	z := zip.NewWriter(w)
	file := func(name string) (*csv.Writer, error) {
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: e.GeneratedAt})
		if err != nil {
			return nil, err
		}
		// A BOM so spreadsheets read the UTF-8 (Arabic names) right.
		if _, err := f.Write([]byte("\xef\xbb\xbf")); err != nil {
			return nil, err
		}
		return csv.NewWriter(f), nil
	}
	table := func(name string, header []string, rows [][]string) error {
		c, err := file(name)
		if err != nil {
			return err
		}
		if err := c.Write(header); err != nil {
			return err
		}
		if err := c.WriteAll(rows); err != nil {
			return err
		}
		return c.Error()
	}

	f, err := z.CreateHeader(&zip.FileHeader{Name: "README.txt", Method: zip.Deflate, Modified: e.GeneratedAt})
	if err != nil {
		return err
	}
	if _, err := f.Write([]byte(readme)); err != nil {
		return err
	}
	f, err = z.CreateHeader(&zip.FileHeader{Name: "data.json", Method: zip.Deflate, Modified: e.GeneratedAt})
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(e); err != nil {
		return err
	}

	ac := e.Account
	if err := table("account.csv", []string{"field", "value"}, [][]string{
		{"organization", cell(ac.Organization)}, {"email", cell(ac.Email)}, {"email_verified_at", at(ac.EmailVerifiedAt)},
		{"display_name", cell(ac.DisplayName)}, {"locale", ac.Locale}, {"theme", ac.Theme}, {"phone", str(ac.Phone)},
		{"has_photo", strconv.FormatBool(ac.HasPhoto)}, {"created_at", at(&ac.CreatedAt)}, {"last_seen_at", at(ac.LastSeenAt)},
		{"institutional_id", str(ac.InstitutionalID)}, {"institutional_id_confirmed_at", at(ac.InstitutionalIDConfirmedAt)},
		{"institutional_email", str(ac.InstitutionalEmail)}, {"institutional_email_verified_at", at(ac.InstitutionalEmailVerifiedAt)},
	}); err != nil {
		return err
	}
	rows := make([][]string, 0, len(e.Classes))
	for _, c := range e.Classes {
		rows = append(rows, []string{cell(c.Title), cell(c.Professor), c.Status, at(&c.JoinedAt), cell(c.Groups)})
	}
	if err := table("classes.csv", []string{"class", "professor", "status", "joined_at", "groups"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.Attendance))
	for _, x := range e.Attendance {
		rows = append(rows, []string{cell(x.Class), at(x.SessionAt), cell(x.Group), x.Status, at(x.CheckedInAt), x.Source,
			str(x.CorrectionReason), x.CheckInIP, str(x.CheckInUserAgent)})
	}
	if err := table("attendance.csv", []string{"class", "session_at", "group", "status", "checked_in_at", "source", "correction_reason", "check_in_ip", "check_in_user_agent"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.Justifications))
	for _, j := range e.Justifications {
		rows = append(rows, []string{cell(j.Class), at(j.SessionAt), str(j.Note), str(j.File), j.Status, at(&j.CreatedAt), at(j.DecidedAt), str(j.DecisionNote)})
	}
	if err := table("justifications.csv", []string{"class", "session_at", "note", "file", "status", "created_at", "decided_at", "decision_note"}, rows); err != nil {
		return err
	}
	rows = make([][]string, 0, len(e.Participation))
	for _, p := range e.Participation {
		rows = append(rows, []string{cell(p.Class), fmt.Sprintf("%+d", p.Value), str(p.Tag), at(&p.CreatedAt)})
	}
	if err := table("participation.csv", []string{"class", "value", "tag", "created_at"}, rows); err != nil {
		return err
	}
	return z.Close()
}
