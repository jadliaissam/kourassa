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
)

type exportLabel struct {
	student, id, average, final, result, passed, failed, excused, missing, draft, rattrapage, counts string
}

var exportLabels = map[string]exportLabel{
	"fr": {"Étudiant", "N° étudiant", "Moyenne", "Moyenne générale (/20)", "Résultat", "Validé", "Non validé", "Dispensé", "Absent", "brouillon", "rattrapage de", "compte"},
	"ar": {"الطالب", "رقم الطالب", "معدل", "المعدل العام (/20)", "النتيجة", "ناجح", "غير ناجح", "معفى", "غائب", "مسودة", "استدراك", "يُحتسب"},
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

// export answers GET /app/classes/{id}/gradebook/export?lang=fr|ar: the
// class's owner only (another professor's class 404). The audit row
// (gradebook.exported) is a write, so an impersonation is refused (403).
func (s *Service) export(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	lang := r.URL.Query().Get("lang")
	L, ok := exportLabels[lang]
	if !ok {
		L = exportLabels["fr"]
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	ctx := r.Context()
	var book Book
	truncated := false
	ids := map[uuid.UUID]string{}
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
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
		truncated = len(book.Students) >= maxBookStudents
		return audit.Org(ctx, q, a, c.OrgID, "gradebook.exported", "class", c.ID,
			map[string]any{"students": len(book.Students), "columns": len(book.Columns), "truncated": truncated})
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
	header := []string{L.student, L.id}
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
		header = append(header, exportText(h))
	}
	for _, c := range book.Categories {
		header = append(header, exportText(L.average+" "+c.Name+" (/20)"))
	}
	header = append(header, L.final, L.result)

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="notes.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	if truncated {
		// LoadBook reads the first maxBookStudents students (by name).
		w.Header().Set("X-Truncated", "true")
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF}) // Excel reads UTF-8 with a BOM
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	_ = cw.Write(header)
	for _, st := range book.Students {
		line := make([]string, 0, len(header))
		line = append(line, exportText(st.Name), exportText(ids[st.MemberID]))
		for _, cell := range st.Cells {
			switch cell.Status {
			case Excused:
				line = append(line, L.excused)
			case Missing:
				v := "0 (" + L.missing + ")"
				if cell.Counts != nil && *cell.Counts != 0 {
					v += " → " + L.counts + " " + exportNum(cell.Counts)
				}
				line = append(line, v)
			default: // graded, or pending (empty)
				v := exportNum(cell.Value)
				// With its rattrapage the exam counts for another grade, as the
				// grid shows it: "6 → 14".
				if cell.Counts != nil && (cell.Value == nil || *cell.Counts != *cell.Value) {
					v = strings.TrimSpace(v + " → " + L.counts + " " + exportNum(cell.Counts))
				}
				line = append(line, v)
			}
		}
		for _, avg := range st.Averages {
			line = append(line, exportNum(avg))
		}
		result := ""
		if st.Passed != nil {
			result = L.failed
			if *st.Passed {
				result = L.passed
			}
		}
		line = append(line, exportNum(st.FinalRounded), result)
		if err := cw.Write(line); err != nil {
			return nil // a client gone: the status is out, nothing to answer
		}
	}
	cw.Flush()
	return nil
}

// maxBookStudents is GradebookStudents' LIMIT: a class with more active
// students is cut, and the export says so (X-Truncated, the audit row).
const maxBookStudents = 2000
