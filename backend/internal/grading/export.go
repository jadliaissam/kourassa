package grading

// The gradebook export (M3-T22, Round 104): one CSV of a class's gradebook
// as its professor sees it, so the grades outlive the class (an archived
// class is purged a year later, M3-T19c). The numbers are the engine's
// (LoadBook, Compute): no second formula. Spec: docs/specs/gradebook.md
// (Export).

import (
	"encoding/csv"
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

type exportLabel struct {
	name, alt, id, average, final, result, passed, failed, excused, missing, draft, rattrapage, counts, sheet, dropped, excluded, provisional string
}

var exportLabels = map[string]exportLabel{
	"fr": {"Nom", "Nom en arabe", "N° étudiant", "Moyenne", "Moyenne générale (/20)", "Résultat", "Validé", "Non validé", "Dispensé", "Absent", "brouillon", "rattrapage de", "compte", "Notes", "non comptée", "hors moyenne", "provisoire"},
	"ar": {"الاسم", "الاسم بالحروف اللاتينية", "رقم الطالب", "معدل", "المعدل العام (/20)", "النتيجة", "ناجح", "غير ناجح", "معفى", "غائب", "مسودة", "استدراك", "يُحتسب", "النقط", "غير محتسبة", "خارج المعدل", "مؤقتة"},
}

// exportText keeps free text (names, titles) from starting a spreadsheet
// formula: a student sets their own display name.
func exportText(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

// exportNum writes a number with a decimal comma: the file is ";"
// separated for a French-locale spreadsheet, whose decimal mark is the
// comma (a dot would read 13.5 as text or a date).
func exportNum(v *float64) string {
	if v == nil {
		return ""
	}
	return strings.Replace(strconv.FormatFloat(*v, 'f', -1, 64), ".", ",", 1)
}

// export answers GET /app/classes/{id}/gradebook/export?format=xlsx|csv&lang=fr|ar
// (Excel by default): the
// class's owner only (another professor's class 404). The audit row
// (gradebook.exported) is a write, so an impersonation is refused (403).
func (s *Service) export(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	// Excel by default (owner, Round 104): numbers stay numbers and show
	// with the reader's decimal mark; CSV on request.
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "csv" {
		return httpx.BadRequest("invalid_format", "format is xlsx or csv")
	}
	lang := r.URL.Query().Get("lang")
	L, ok := exportLabels[lang]
	if !ok {
		lang, L = "fr", exportLabels["fr"]
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	ctx := r.Context()
	var book Book
	truncated := false
	var info classes.ExportInfo
	var className string
	ids, alts := map[uuid.UUID]string{}, map[uuid.UUID]string{}
	// Names in the export's language (app.locale), not the interface's:
	// that version first and the rows sorted by it, the other version in the
	// second column (docs/plans/NAMES.md decision 7).
	scope := a.Scope()
	scope.Locale = lang
	err = db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		c, err := classes.Owned(ctx, q, a, id)
		if err != nil {
			return err
		}
		// The class first (another's is 404 for everyone), then the write the
		// audit row needs: an impersonation is refused here, nothing read.
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: c.OrgID}, authz.Update); err != nil {
			return err
		}
		className = c.Title
		if info, err = classes.LoadExportInfo(ctx, q, c); err != nil {
			return err
		}
		if book, err = LoadBook(ctx, q, c, s.now()); err != nil {
			return err
		}
		rows, err := q.GradebookStudentIDs(ctx, dbq.GradebookStudentIDsParams{ClassID: c.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		for _, x := range rows {
			if x.InstitutionalID != nil {
				ids[x.MemberID] = *x.InstitutionalID
			}
		}
		others, err := q.GradebookAltNames(ctx, dbq.GradebookAltNamesParams{ClassID: c.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		for _, x := range others {
			alts[x.MemberID] = x.AltName
		}
		truncated = len(book.Students) >= maxBookStudents
		return audit.Org(ctx, q, a, c.OrgID, "gradebook.exported", "class", c.ID,
			map[string]any{"format": format, "students": len(book.Students), "columns": len(book.Columns), "truncated": truncated})
	})
	if err != nil {
		return err
	}

	// Each column under its category's name (two columns may share a
	// title); a rattrapage names the column it replaces.
	catName := map[uuid.UUID]string{}
	for _, c := range book.Categories {
		catName[c.ID] = c.Name
	}
	title := map[uuid.UUID]string{}
	for _, c := range book.Columns {
		title[c.ID] = c.Title
	}
	header := []string{L.name, L.alt, L.id}
	for _, c := range book.Columns {
		h := c.Title + " (/20)"
		if c.CategoryID != nil {
			h = catName[*c.CategoryID] + " — " + h
		}
		if c.ReplacesID != nil {
			h += " [" + L.rattrapage + " " + title[*c.ReplacesID] + "]"
		}
		if c.PublishedAt == nil {
			h += " [" + L.draft + "]"
		}
		if c.Excluded {
			h += " [" + L.excluded + "]"
		}
		if c.Provisional {
			h += " [" + L.provisional + "]"
		}
		header = append(header, exportText(h))
	}
	for _, c := range book.Categories {
		header = append(header, exportText(L.average+" "+c.Name+" (/20)"))
	}
	header = append(header, L.final, L.result)

	// Each line once, as typed cells: grades, averages and the final as
	// numbers; an excusal, an absence ("0 (Absent)", so the file keeps who
	// was absent) and a rattrapage's count as text.
	num := func(v *float64) xlsx.Cell { return xlsx.Num(v) }
	rows := make([][]xlsx.Cell, 0, len(book.Students))
	for _, st := range book.Students {
		line := make([]xlsx.Cell, 0, len(header))
		line = append(line, xlsx.Text(exportText(st.Name)), xlsx.Text(exportText(alts[st.MemberID])), xlsx.Text(exportText(ids[st.MemberID])))
		for _, cell := range st.Cells {
			n := len(line)
			switch cell.Status {
			case Excused:
				line = append(line, xlsx.Text(L.excused))
			case Missing:
				v := "0 (" + L.missing + ")"
				if cell.Counts != nil && *cell.Counts != 0 {
					v += " → " + L.counts + " " + exportNum(cell.Counts)
				}
				line = append(line, xlsx.Text(v))
			default: // graded, or pending (blank)
				// With its rattrapage the exam counts for another grade, as the
				// grid shows it: "6 → compte 14".
				if cell.Counts != nil && (cell.Value == nil || *cell.Counts != *cell.Value) {
					line = append(line, xlsx.Text(strings.TrimSpace(exportNum(cell.Value)+" → "+L.counts+" "+exportNum(cell.Counts))))
				} else {
					line = append(line, num(cell.Value))
				}
			}
			// A cell the category's drop-lowest left out says so, as text
			// ("12 (non comptée)"): the file agrees with the averages.
			if cell.Dropped {
				c := line[n]
				t := c.Text
				if c.Num != nil {
					t = exportNum(c.Num)
				}
				line[n] = xlsx.Text(t + " (" + L.dropped + ")")
			}
		}
		for _, avg := range st.Averages {
			line = append(line, num(avg))
		}
		result := ""
		if st.Passed != nil {
			result = L.failed
			if *st.Passed {
				result = L.passed
			}
		}
		line = append(line, num(st.FinalRounded), xlsx.Text(result))
		rows = append(rows, line)
	}

	w.Header().Set("Cache-Control", "no-store")
	if truncated {
		// LoadBook reads the first maxBookStudents students (by name).
		w.Header().Set("X-Truncated", "true")
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	if format == "xlsx" {
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", httpx.ExportDisposition("notes", className, info.Semester, "xlsx", s.now(), info.Zone))
		x, err := xlsx.New(w, L.sheet)
		if err != nil {
			return nil // headers are out: nothing else to answer
		}
		if err := x.WriteText(header); err != nil {
			return nil
		}
		for _, line := range rows {
			if err := x.Write(line); err != nil {
				return nil // a client gone: stop
			}
		}
		_ = x.Close()
		return nil
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", httpx.ExportDisposition("notes", className, info.Semester, "csv", s.now(), info.Zone))
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF}) // Excel reads UTF-8 with a BOM
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	_ = cw.Write(header)
	for _, line := range rows {
		out := make([]string, len(line))
		for i, c := range line {
			out[i] = c.Text
			if c.Num != nil {
				out[i] = exportNum(c.Num)
			}
		}
		if err := cw.Write(out); err != nil {
			return nil // a client gone: the status is out, nothing to answer
		}
	}
	cw.Flush()
	return nil
}

// maxBookStudents is GradebookStudents' LIMIT: a class with more active
// students is cut, and the export says so (X-Truncated, the audit row).
const maxBookStudents = 2000
