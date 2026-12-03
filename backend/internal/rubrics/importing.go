package rubrics

// Importing a rubric (UX12-T05s, decision 13 of docs/plans/UX.md): a copy
// of a rubric attached to a question of a course of the professor's or
// shared with them at copy or edit (M10-T04), or a CSV of rows (criterion,
// level, points, description). Either way the library gets a new rubric of
// the professor's, with new ids, in one transaction, under the cap.

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Bounds of an import.
const (
	// MaxCSVBytes bounds the CSV text (UTF-8 bytes).
	MaxCSVBytes = 256 << 10
	// MaxCSVRows bounds the data rows: a level per row, the largest rubric.
	MaxCSVRows = MaxCriteria * MaxLevels
	// maxRowErrors bounds the row errors one refusal lists.
	maxRowErrors = 20
	// maxCourseRubrics bounds the rubrics a course offers.
	maxCourseRubrics = 100
)

// withNewIDs gives every criterion and level of cs a new id.
func withNewIDs(cs []Criterion) []Criterion {
	for i := range cs {
		cs[i].ID = db.NewID()
		for j := range cs[i].Levels {
			cs[i].Levels[j].ID = db.NewID()
		}
	}
	return cs
}

// sourceCourse resolves the actor's access to course id: theirs, or shared
// with them at copy or edit. Another course (unknown, not shared, the share
// ended or suspended) is 404 not_found; a read share 403 forbidden.
func sourceCourse(r *http.Request, a auth.Actor, q *dbq.Queries, id uuid.UUID) (owner uuid.UUID, err error) {
	row, err := q.CourseAccess(r.Context(), dbq.CourseAccessParams{ID: id, AccountID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, httpx.NotFound("not_found")
	} else if err != nil {
		return uuid.Nil, err
	}
	switch row.Role {
	case "owner", "copy", "edit":
		return row.OwnerID, nil
	case "read":
		return uuid.Nil, httpx.Forbidden(authz.CodeForbidden)
	}
	return uuid.Nil, httpx.NotFound("not_found")
}

// CourseRubric is a rubric a course offers for import: the snapshot on one
// of its questions.
type CourseRubric struct {
	QuestionID  uuid.UUID   `json:"question_id"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Criteria    []Criterion `json:"criteria"`
	TotalPoints float64     `json:"total_points"`
}

// courseRubrics answers GET /app/rubrics/import/course/{courseId}:
// {rubrics}, the rubrics attached to the course's live questions, one per
// distinct content (100 at most), the latest attached first.
func (s *Service) courseRubrics(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := uuid.Parse(r.PathValue("courseId"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	owner, err := sourceCourse(r, a, q, id)
	if err != nil {
		return err
	}
	rows, err := q.CourseRubrics(r.Context(), dbq.CourseRubricsParams{CourseID: id, OwnerID: owner})
	if err != nil {
		return err
	}
	out := make([]CourseRubric, 0, len(rows))
	for _, x := range rows {
		sn, err := Decode(x.Rubric)
		if err != nil {
			return err
		}
		if sn == nil {
			continue
		}
		out = append(out, CourseRubric{QuestionID: x.QuestionID, Title: sn.Title, Description: sn.Description, Criteria: sn.Criteria, TotalPoints: Total(sn.Criteria)})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"rubrics": out})
}

// importCourse answers POST /app/rubrics/import/course {course_id,
// question_id}: 201 {rubric}, a copy of the question's rubric (its title,
// description and criteria, new ids). A question of another course, retired
// or without a rubric is 404 rubric_not_found.
func (s *Service) importCourse(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		CourseID   *uuid.UUID `json:"course_id"`
		QuestionID *uuid.UUID `json:"question_id"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, 4<<10); err != nil {
		return err
	}
	if in.CourseID == nil || in.QuestionID == nil {
		return httpx.BadRequest("bad_request", "course_id and question_id are required")
	}
	owner, err := sourceCourse(r, a, q, *in.CourseID)
	if err != nil {
		return err
	}
	raw, err := q.CourseQuestionRubric(r.Context(), dbq.CourseQuestionRubricParams{ID: *in.QuestionID, CourseID: *in.CourseID, OwnerID: owner})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("rubric_not_found")
	} else if err != nil {
		return err
	}
	sn, err := Decode(raw)
	if err != nil {
		return err
	}
	if sn == nil {
		return httpx.NotFound("rubric_not_found")
	}
	x, err := insert(r, a, q, sn.Title, sn.Description, withNewIDs(sn.Criteria),
		map[string]any{"import": "course", "course": *in.CourseID, "question": *in.QuestionID})
	if err != nil {
		return err
	}
	return respond(w, http.StatusCreated, x)
}

// RowError is one refused row of a CSV: its line in the file (1-based; a
// quoted cell may span lines, the row's first line), a stable code and a
// message naming the column.
type RowError struct {
	Line    int    `json:"line"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// csvPoints: up to four digits, then a decimal point or comma and up to
// two digits (no sign, exponent, hex, NaN or infinity).
var csvPoints = regexp.MustCompile(`^[0-9]{1,4}(?:[.,][0-9]{1,2})?$`)

func parsePoints(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if !csvPoints.MatchString(s) {
		return 0, false
	}
	p, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
	if err != nil || !ValidPoints(p) {
		return 0, false
	}
	return math.Round(p*100) / 100, true
}

// formula says whether a cell would be read as a formula by a spreadsheet
// (CSV injection): it starts with =, +, @, a tab or a carriage return, or
// with - not followed by a space (a dash bullet stays allowed).
func formula(s string) bool {
	if s != "" && (s[0] == '\t' || s[0] == '\r') {
		return true
	}
	// Judged on the text as stored: oneLine and text trim every Unicode
	// space and line break, so a leading newline or NBSP must not hide it.
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	switch s[0] {
	case '=', '+', '@':
		return true
	case '-':
		return len(s) > 1 && s[1] != ' '
	}
	return false
}

// delimiter picks the CSV's separator from its first line: a semicolon (a
// French spreadsheet's export) or a tab when they outnumber the commas.
func delimiter(data string) rune {
	first, _, _ := strings.Cut(data, "\n")
	c, sc, tab := strings.Count(first, ","), strings.Count(first, ";"), strings.Count(first, "\t")
	switch {
	case sc > c && sc >= tab:
		return ';'
	case tab > c && tab > sc:
		return '\t'
	}
	return ','
}

// parseCSV reads a rubric's criteria from CSV rows (criterion, level,
// points, description). An optional first row is a header (its third cell
// is not a number). The rows of one criterion title form that criterion,
// in the order of first appearance; its levels in row order. A refusal
// lists the row errors (20 at most); a malformed file stops at its first.
func parseCSV(data string) ([]criterionIn, []RowError) {
	data = strings.TrimPrefix(data, "\uFEFF")
	rd := csv.NewReader(strings.NewReader(data))
	rd.Comma = delimiter(data)
	rd.FieldsPerRecord = -1
	var errs []RowError
	add := func(line int, code, msg string) {
		if len(errs) < maxRowErrors {
			errs = append(errs, RowError{Line: line, Code: code, Message: msg})
		}
	}
	var out []criterionIn
	index := map[string]int{}
	rows, first := 0, true
	for {
		rec, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			line := 0
			if errors.As(err, &pe) {
				line = pe.StartLine
			}
			add(line, "csv_malformed", "the file is not valid CSV: "+strings.TrimPrefix(fmt.Sprint(errors.Unwrap(err)), "csv: "))
			return nil, errs
		}
		line, _ := rd.FieldPos(0)
		blank := true
		for _, c := range rec {
			if strings.TrimSpace(c) != "" {
				blank = false
			}
		}
		if blank {
			continue
		}
		if first {
			first = false
			if len(rec) < 3 || !csvPoints.MatchString(strings.TrimSpace(rec[2])) {
				continue // the header
			}
		}
		rows++
		if rows > MaxCSVRows {
			add(line, "csv_too_many_rows", fmt.Sprintf("a rubric has %d levels at most (one per row)", MaxCSVRows))
			return nil, errs
		}
		extra := false
		for _, c := range rec[min(len(rec), 4):] {
			if strings.TrimSpace(c) != "" {
				extra = true
			}
		}
		if len(rec) < 3 || extra {
			add(line, "csv_columns", "a row has 3 or 4 columns: criterion, level, points, description")
			continue
		}
		cells := map[string]string{"criterion": rec[0], "level": rec[1]}
		if len(rec) > 3 {
			cells["description"] = rec[3]
		}
		bad := false
		for _, col := range []string{"criterion", "level", "description"} {
			if formula(cells[col]) {
				add(line, "csv_formula", col+": a cell may not start with =, +, - or @ (a spreadsheet formula)")
				bad = true
			}
		}
		if bad {
			continue
		}
		crit, ok := oneLine(rec[0], MaxCriterionTitle)
		if !ok {
			add(line, "invalid_criterion_title", "criterion: a title of 1 to 200 characters is required")
			continue
		}
		lt, ok := oneLine(rec[1], MaxLevelTitle)
		if !ok {
			add(line, "invalid_level_title", "level: a title of 1 to 100 characters is required")
			continue
		}
		pts, ok := parsePoints(rec[2])
		if !ok {
			add(line, "invalid_points", "points: a number from 0 to 1000 with two decimals at most")
			continue
		}
		desc, ok := text(cells["description"], MaxLevelDescription)
		if !ok {
			add(line, "invalid_level_description", "description: at most 1000 characters")
			continue
		}
		i, seen := index[crit]
		if !seen {
			if len(out) == MaxCriteria {
				add(line, "invalid_criteria", "a rubric has 20 criteria at most")
				continue
			}
			i = len(out)
			index[crit] = i
			out = append(out, criterionIn{Title: crit})
		}
		if len(out[i].Levels) == MaxLevels {
			add(line, "invalid_levels", "criterion "+at(i)+": a criterion has 10 levels at most")
			continue
		}
		out[i].Levels = append(out[i].Levels, levelIn{Title: lt, Description: desc, Points: &pts})
	}
	if len(errs) == 0 && len(out) == 0 {
		add(0, "csv_empty", "the file has no rows")
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return out, nil
}

// importCSV answers POST /app/rubrics/import/csv {title, description, csv}:
// 201 {rubric}. A refused file is 400 invalid_csv with errors [{line, code,
// message}]; csv_too_large over MaxCSVBytes. Nothing is stored unless every
// row is taken.
func (s *Service) importCSV(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		CSV         string `json:"csv"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	if len(in.CSV) > MaxCSVBytes {
		return httpx.BadRequest("csv_too_large", "the file is over 256 KB")
	}
	cs, errs := parseCSV(in.CSV)
	if len(errs) > 0 {
		return rowErrors(w, errs)
	}
	body := input{Title: in.Title, Description: in.Description, Criteria: cs}
	checked, err := body.check()
	if err != nil {
		return err
	}
	x, err := insert(r, a, q, body.Title, body.Description, checked, map[string]any{"import": "csv"})
	if err != nil {
		return err
	}
	return respond(w, http.StatusCreated, x)
}

func rowErrors(w http.ResponseWriter, errs []RowError) error {
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusBadRequest, map[string]any{
		"error":  map[string]string{"code": "invalid_csv", "message": "some rows are refused"},
		"errors": errs,
	})
}
