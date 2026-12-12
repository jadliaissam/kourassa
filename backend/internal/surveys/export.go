package surveys

// The export engine's routes (SV-T05s): the professor exports a survey's
// stored responses (never the web's data) as CSV, XLSX or JSON, wide or
// long, with per-column control (selection, order, name, type, date
// format), a missing-data rule, an ordered cleaning pipeline and one-hot
// encoding, then row operations; or previews the first 20 rows with the
// data dictionary. Generated in the request, bounded (2,000 responses, 200
// columns, a size cap, a time budget) and not stored. Anonymity: an
// anonymous survey has no identity column, and the anonymous responses of
// a filtered set below MinAnonymousResults are left out as in the results.
// Spec: docs/specs/surveys.md §9.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	// MaxExportResponses bounds the responses one export reads (the class
	// size cap); a larger filtered set is narrowed with the filters.
	MaxExportResponses = 2000
	// MaxExportColumns bounds the file's columns, after every expansion.
	MaxExportColumns = 200
	// PreviewRows is the preview's length.
	PreviewRows = 20
	// MaxRecipes bounds a survey's recipes.
	MaxRecipes = 50

	maxExportCells    = 1_000_000 // the table built in memory
	maxExportBytes    = 32 << 20  // the file
	maxConfigColumns  = 500
	maxColumnName     = 100
	maxRecipeName     = 100
	maxRecipeBytes    = 65536 // survey_recipes.recipe's CHECK
	exportBodyLimit   = 64 << 10
	defaultSeparator  = "; "
	identityAnonymous = "identity_on_anonymous"
)

// exportBudget is an export's time budget.
var exportBudget = 20 * time.Second

// Available is a column an export can hold.
type Available struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Kind     string `json:"kind"`
	Question string `json:"question,omitempty"`
	Identity bool   `json:"identity,omitempty"`
	// Default: in the export when no column is listed.
	Default bool `json:"default"`
}

// source is an available column and where its values come from.
type source struct {
	Available
	q    *cquestion
	part string // wide: "", other, option, row, rank; long: question, label, item, value, other
	item string
	cats []string
}

type catalog struct {
	list     []*source
	byID     map[string]*source
	long     bool
	expanded bool
	qs       []*cquestion // the answerable questions, in order
}

func (c *catalog) has(id string) bool { return c.byID[id] != nil }

var metaColumns = []struct {
	id, label, kind string
	ident, def      bool
}{
	{"_response_id", "response id", kindText, false, true},
	{"_source", "source", kindText, false, true},
	{"_submitted_at", "submitted at", kindInstant, false, true},
	{"_updated_at", "updated at", kindInstant, false, false},
	{"_student_name", "student name", kindText, true, false},
	{"_student_id", "institutional ID", kindText, true, false},
	{"_groups", "groups", kindText, true, false},
}

func isIdentity(id string) bool {
	return id == "_student_name" || id == "_student_id" || id == "_groups"
}

// buildCatalog lists the columns of a layout: the metadata (no identity
// column on an anonymous survey), then per question in the form's order.
func buildCatalog(cf *compiled, anonymous, long, expanded bool) *catalog {
	cat := &catalog{byID: map[string]*source{}, long: long, expanded: expanded}
	for _, cq := range cf.questions {
		if cq.q.Type != Statement {
			cat.qs = append(cat.qs, cq)
		}
	}
	add := func(s *source) {
		cat.list = append(cat.list, s)
		cat.byID[s.ID] = s
	}
	for _, m := range metaColumns {
		if m.ident && anonymous {
			continue
		}
		add(&source{Available: Available{ID: m.id, Label: m.label, Kind: m.kind, Identity: m.ident, Default: m.def}})
	}
	if long {
		for _, x := range []struct{ id, label string }{{"question", "question"}, {"label", "label"}, {"item", "item"}, {"value", "value"},
			{"other", "other"}} {
			add(&source{Available: Available{ID: x.id, Label: x.label, Kind: kindText, Default: x.id != "label"}, part: x.id})
		}
		return cat
	}
	for _, cq := range cf.questions {
		q := cq.q
		if q.Type == Statement {
			continue
		}
		base := Available{ID: q.Key, Label: q.Label, Kind: kindText, Question: q.Key, Default: true}
		var values []string
		for _, o := range q.Options {
			values = append(values, o.Value)
		}
		other := func() {
			if q.Settings.AllowOther {
				a := base
				a.ID, a.Label = q.Key+".other", q.Label+" (other)"
				add(&source{Available: a, q: cq, part: "other"})
			}
		}
		withOther := values
		if q.Settings.AllowOther {
			withOther = append(slices.Clone(values), "other")
		}
		switch q.Type {
		case Number, Slider, Rating:
			base.Kind = kindNumber
			add(&source{Available: base, q: cq})
		case Date:
			base.Kind = kindDate
			add(&source{Available: base, q: cq})
		case Time:
			base.Kind = kindTime
			add(&source{Available: base, q: cq})
		case DateTime:
			base.Kind = kindDateTime
			add(&source{Available: base, q: cq})
		case YesNo:
			base.Kind = kindBool
			add(&source{Available: base, q: cq})
		case SingleChoice:
			add(&source{Available: base, q: cq, cats: withOther})
			other()
		case MultipleChoice:
			if expanded {
				for _, o := range q.Options {
					a := base
					a.ID, a.Label, a.Kind = q.Key+"."+o.Value, q.Label+": "+o.Label, kindNumber
					add(&source{Available: a, q: cq, part: "option", item: o.Value})
				}
			} else {
				base.Kind = kindList
				add(&source{Available: base, q: cq, cats: withOther})
			}
			other()
		case Likert:
			if expanded {
				for _, row := range q.Rows {
					a := base
					a.ID, a.Label = q.Key+"."+row.Value, q.Label+": "+row.Label
					add(&source{Available: a, q: cq, part: "row", item: row.Value, cats: values})
				}
			} else {
				base.Kind = kindList
				add(&source{Available: base, q: cq})
			}
		case Ranking:
			if expanded {
				for _, o := range q.Options {
					a := base
					a.ID, a.Label, a.Kind = q.Key+"."+o.Value, q.Label+": "+o.Label, kindNumber
					add(&source{Available: a, q: cq, part: "rank", item: o.Value})
				}
			} else {
				base.Kind = kindList
				add(&source{Available: base, q: cq, cats: values})
			}
		default:
			add(&source{Available: base, q: cq})
		}
	}
	return cat
}

// defaultName is a column's header when not renamed: the question key
// with "_" for "." (as {column}_{value}), a metadata column without its
// leading "_".
func defaultName(id string) string {
	if strings.HasPrefix(id, "_") {
		return id[1:]
	}
	return strings.ReplaceAll(id, ".", "_")
}

// ---- The plan ----

type colPlan struct {
	src     *source
	cfg     ColumnConfig
	include bool
	name    string
	pat     *datePattern
	zone    *time.Location
	steps   []stepFn
}

type exportPlan struct {
	cfg   *ExportConfig
	cols  []*colPlan
	extra []*source // read by a row operation, an order or a diff, not listed
	diffs []string  // the columns a diff reads
}

// normalizeConfig checks the layout fields and sets the defaults.
func normalizeConfig(cfg *ExportConfig) error {
	if cfg.Layout == "" {
		cfg.Layout = "wide"
	}
	if cfg.Layout != "wide" && cfg.Layout != "long" {
		return recipeError("layout", "wide or long")
	}
	if cfg.Multi == "" {
		cfg.Multi = "joined"
	}
	if cfg.Multi != "joined" && cfg.Multi != "expanded" {
		return recipeError("multi", "joined or expanded")
	}
	if cfg.Separator == "" {
		cfg.Separator = defaultSeparator
	}
	if runes(cfg.Separator) > 10 {
		return recipeError("separator", "at most 10 characters")
	}
	if len(cfg.Columns) > maxConfigColumns {
		return recipeError("columns", "at most %d columns", maxConfigColumns)
	}
	return checkFormat(&cfg.Format)
}

func catalogOf(cf *compiled, anonymous bool, cfg *ExportConfig) *catalog {
	return buildCatalog(cf, anonymous, cfg.Layout == "long", cfg.Multi == "expanded")
}

// compilePlan checks a configuration against the survey's columns.
func compilePlan(cfg *ExportConfig, cat *catalog) (*exportPlan, error) {
	if err := normalizeConfig(cfg); err != nil {
		return nil, err
	}
	p := &exportPlan{cfg: cfg}
	known := func(path, id string) (*source, error) {
		if s := cat.byID[id]; s != nil {
			return s, nil
		}
		if isIdentity(id) {
			return nil, httpx.BadRequest(identityAnonymous, path+": an anonymous survey has no identity column")
		}
		return nil, httpx.BadRequest("unknown_column", path+": no column "+cut(id, 100))
	}
	listed := map[string]bool{}
	extra := map[string]bool{}
	need := func(path, id string) error {
		s, err := known(path, id)
		if err != nil {
			return err
		}
		if !listed[id] && !extra[id] {
			extra[id] = true
			p.extra = append(p.extra, s)
		}
		return nil
	}
	cols := cfg.Columns
	if len(cols) == 0 {
		for _, s := range cat.list {
			if s.Default {
				cols = append(cols, ColumnConfig{Source: s.ID})
			}
		}
	}
	for i, cc := range cols {
		if _, err := known(fmt.Sprintf("columns[%d].source", i), cc.Source); err != nil {
			return nil, err
		}
		if listed[cc.Source] {
			return nil, recipeError(fmt.Sprintf("columns[%d].source", i), "listed twice")
		}
		listed[cc.Source] = true
	}
	for i, cc := range cols {
		path := fmt.Sprintf("columns[%d]", i)
		src := cat.byID[cc.Source]
		cp := &colPlan{src: src, cfg: cc, include: cc.Include == nil || *cc.Include, name: cc.Name}
		if cp.name == "" {
			cp.name = defaultName(cc.Source)
		}
		if runes(cp.name) > maxColumnName || strings.IndexFunc(cp.name, unicode.IsControl) >= 0 {
			return nil, recipeError(path+".name", "at most %d characters, no control character", maxColumnName)
		}
		switch cc.Type {
		case "", outText, outInteger, outDecimal, outBoolean:
		case outDate:
			if cc.DateFormat != "" && cc.DateFormat != "iso" {
				pat, err := compileDatePattern(cc.DateFormat)
				if err != nil {
					return nil, recipeError(path+".date_format", "%v", err)
				}
				cp.pat = pat
			}
			if cc.Zone != "" {
				z, err := time.LoadLocation(cc.Zone)
				if err != nil || len(cc.Zone) > 64 {
					return nil, recipeError(path+".zone", "an IANA time zone")
				}
				cp.zone = z
			}
		default:
			return nil, recipeError(path+".type", "text, integer, decimal, date or boolean")
		}
		if cc.Type != outDate && (cc.DateFormat != "" || cc.Zone != "") {
			return nil, recipeError(path+".date_format", "for a date column only")
		}
		if m := cc.Missing; m != nil {
			if m.Empty != "" && m.Empty != "spaces" && m.Empty != "exact" {
				return nil, recipeError(path+".missing.empty", "spaces or exact")
			}
			if len(m.Tokens) > maxTokens {
				return nil, recipeError(path+".missing.tokens", "at most %d tokens", maxTokens)
			}
			for _, t := range m.Tokens {
				if runes(t) > maxColumnName {
					return nil, recipeError(path+".missing.tokens", "at most %d characters each", maxColumnName)
				}
			}
			if !slices.Contains([]string{"", "blank", "placeholder", "mean", "median", "mode", "min", "max", "ffill", "bfill", "drop_row"}, m.Action) {
				return nil, recipeError(path+".missing.action", "blank, placeholder, mean, median, mode, min, max, ffill, bfill or drop_row")
			}
			if runes(m.Value) > maxParamRunes || (m.Action == "placeholder" && m.Value == "") {
				return nil, recipeError(path+".missing.value", "1 to %d characters for a placeholder", maxParamRunes)
			}
			if m.OrderBy != "" {
				if m.Action != "ffill" && m.Action != "bfill" {
					return nil, recipeError(path+".missing.order_by", "for ffill and bfill only")
				}
				if err := need(path+".missing.order_by", m.OrderBy); err != nil {
					return nil, err
				}
			}
		}
		if len(cc.Pipeline) > maxOpsPerCol {
			return nil, recipeError(path+".pipeline", "at most %d steps", maxOpsPerCol)
		}
		for j, o := range cc.Pipeline {
			sp := fmt.Sprintf("%s.pipeline[%d]", path, j)
			if o.Op == "diff" && o.Column != "" {
				if err := need(sp+".column", o.Column); err != nil {
					return nil, err
				}
				if !slices.Contains(p.diffs, o.Column) {
					p.diffs = append(p.diffs, o.Column)
				}
			}
			fn, err := compileOp(sp, o, colInfo{id: cc.Source, ident: src.Identity, has: cat.has})
			if err != nil {
				return nil, err
			}
			cp.steps = append(cp.steps, stepFn{name: o.Op, fn: fn})
		}
		if h := cc.OneHot; h != nil {
			if runes(h.Prefix) > maxColumnName || (h.Separator != nil && runes(*h.Separator) > 10) || runes(h.OtherLabel) > maxColumnName ||
				h.MinCount < 0 || h.MinCount > MaxClassResponses+MaxPublicCap {
				return nil, recipeError(path+".onehot", "prefix and other_label at most %d characters, separator at most 10, min_count 0 or more", maxColumnName)
			}
		}
		p.cols = append(p.cols, cp)
	}
	if err := checkRowOps(cfg.Rows); err != nil {
		return nil, err
	}
	for i, o := range cfg.Rows {
		ids := slices.Clone(o.Columns)
		for _, c := range o.Conditions {
			ids = append(ids, c.Column)
		}
		for _, k := range o.By {
			ids = append(ids, k.Column)
		}
		for _, id := range ids {
			// A derived column (a flag, a one-hot column) is checked when run.
			if cat.has(id) || isIdentity(id) {
				if err := need(fmt.Sprintf("rows[%d]", i), id); err != nil {
					return nil, err
				}
			}
		}
	}
	return p, nil
}

// DictionaryEntry describes an output column.
type DictionaryEntry struct {
	Name   string   `json:"name"`
	Source string   `json:"source"`
	Label  string   `json:"label"`
	Type   string   `json:"type"`
	Steps  []string `json:"steps"`
}

// naturalType is a column's type when none is set: a number or a boolean
// column whose every value still reads as one keeps it, else text.
func naturalType(r *runner, c *xcol, mask []bool) string {
	if c.kind != kindNumber && c.kind != kindBool {
		return outText
	}
	for i, x := range c.cells {
		if mask[i] {
			continue
		}
		s := x.text(r.sep)
		if c.kind == kindNumber {
			if _, ok := parseNum(s); !ok {
				return outText
			}
		} else if _, ok := boolOf(s); !ok {
			return outText
		}
	}
	if c.kind == kindNumber {
		return outDecimal
	}
	return outBoolean
}

// runPlan runs a plan on the table: each column's pipeline, type, missing
// rule and one-hot, the dropped rows, the row operations, then the
// selection.
func runPlan(r *runner, p *exportPlan, t *table) (*output, error) {
	r.base = map[string][]cell{}
	for _, id := range p.diffs {
		r.base[id] = slices.Clone(t.col(id).cells)
	}
	drop := make([]bool, t.n)
	var cols []*xcol
	// The derived columns (one-hot, flags) are counted before they are
	// made: the file's columns and the table's cells stay bounded.
	total, included := len(t.cols), 0
	// fresh: new columns (a column of the table is already counted in total).
	budget := func(n int, include, fresh bool) error {
		if include && included+n > MaxExportColumns {
			return httpx.BadRequest("too_many_columns", fmt.Sprintf("more than %d columns", MaxExportColumns))
		}
		added := n
		if !fresh {
			added = 0
		}
		if (total+added)*max(t.n, 1) > maxExportCells {
			return tooLarge()
		}
		total += added
		if include {
			included += n
		}
		return nil
	}
	for _, cp := range p.cols {
		c := t.col(cp.src.ID)
		c.name, c.include = cp.name, cp.include
		for _, st := range cp.steps {
			n, err := st.fn(r, t, c)
			if err != nil {
				return nil, err
			}
			r.note(c.id, st.name, n)
			c.steps = append(c.steps, st.name)
			if err := r.check(); err != nil {
				return nil, err
			}
		}
		mask := missingMask(r, c, cp.cfg.Missing)
		c.typ = cp.cfg.Type
		if cp.cfg.OneHot != nil {
			// One-hot reads the values themselves: a list keeps each value.
			c.typ = outText
		} else {
			if c.typ == "" {
				c.typ = naturalType(r, c, mask)
			}
			convert(r, c, mask, cp.pat, cp.zone)
			if err := budget(1, c.include, false); err != nil {
				return nil, err
			}
		}
		if m := cp.cfg.Missing; m != nil && m.Flag {
			if err := budget(1, c.include, true); err != nil {
				return nil, err
			}
		}
		flag, err := fillMissing(r, t, c, cp.cfg.Missing, mask, drop)
		if err != nil {
			return nil, err
		}
		if m := cp.cfg.Missing; m != nil && m.Action != "" && m.Action != "blank" {
			c.steps = append(c.steps, "missing:"+m.Action)
		}
		if cp.cfg.OneHot != nil {
			hot, err := oneHot(r, c, cp.cfg.OneHot, func(n int) error { return budget(n, c.include, true) })
			if err != nil {
				return nil, err
			}
			cols = append(cols, hot...)
		} else {
			cols = append(cols, c)
		}
		if flag != nil {
			cols = append(cols, flag)
		}
		if err := r.check(); err != nil {
			return nil, err
		}
	}
	for _, s := range p.extra {
		c := t.col(s.ID)
		c.include = false
		c.typ = naturalType(r, c, missingMask(r, c, nil))
		cols = append(cols, c)
	}
	t.cols = cols
	if slices.Contains(drop, true) {
		keep := make([]bool, len(drop))
		for i, d := range drop {
			keep[i] = !d
		}
		r.note("", "missing:drop_row", t.keep(keep))
	}
	if err := runRowOps(r, t, p.cfg.Rows); err != nil {
		return nil, err
	}
	out := &output{rows: t.n, sep: r.sep}
	names := map[string]bool{}
	for _, c := range t.cols {
		if !c.include {
			continue
		}
		if names[c.name] {
			return nil, httpx.BadRequest("duplicate_column_name", "two columns are named "+cut(c.name, 100))
		}
		names[c.name] = true
		out.cols = append(out.cols, c)
		steps := c.steps
		if steps == nil {
			steps = []string{}
		}
		out.dictionary = append(out.dictionary, DictionaryEntry{Name: c.name, Source: c.id, Label: c.label, Type: c.typ, Steps: steps})
	}
	if len(out.cols) > MaxExportColumns {
		return nil, httpx.BadRequest("too_many_columns", fmt.Sprintf("%d columns: at most %d", len(out.cols), MaxExportColumns))
	}
	if out.log = r.log; out.log == nil {
		out.log = []LogEntry{}
	}
	return out, nil
}

// ---- The table from the database ----

// exportData is what the export reads: the responses, oldest first, their
// answers by response and question, and the identified members' IDs and
// groups.
type exportData struct {
	rows    []dbq.SurveyResponsesPageRow
	answers map[uuid.UUID]map[uuid.UUID][]dbq.SurveyExportAnswersRow
	members map[uuid.UUID]dbq.SurveyExportMembersRow
}

// answerCell is a stored answer as a cell (wide layout).
func answerCell(s *source, vals []dbq.SurveyExportAnswersRow) cell {
	if len(vals) == 0 {
		return nullCell
	}
	v := vals[0]
	str := func(p *string) cell {
		if p == nil {
			return nullCell
		}
		return val(*p)
	}
	nonEmpty := func(s string) cell {
		if s == "" {
			return nullCell
		}
		return val(s)
	}
	q := s.q.q
	switch s.part {
	case "other":
		return str(v.ValueOther)
	case "option":
		return val(map[bool]string{true: "1", false: "0"}[slices.Contains(v.ValueChoices, s.item)])
	case "rank":
		if i := slices.Index(v.ValueChoices, s.item); i >= 0 {
			return val(strconv.Itoa(i + 1))
		}
		return nullCell
	case "row":
		for _, x := range vals {
			if x.Item == s.item && len(x.ValueChoices) > 0 {
				return val(x.ValueChoices[0])
			}
		}
		return nullCell
	}
	switch q.Type {
	case Number, Slider, Rating:
		return nonEmpty(v.ValueNumber)
	case Date:
		return nonEmpty(v.ValueDate)
	case Time:
		return nonEmpty(v.ValueTime)
	case DateTime:
		return nonEmpty(v.ValueDatetime)
	case YesNo:
		if v.ValueBool == nil {
			return nullCell
		}
		return val(strconv.FormatBool(*v.ValueBool))
	case SingleChoice:
		if v.ValueOther != nil {
			return val("other")
		}
		if len(v.ValueChoices) > 0 {
			return val(v.ValueChoices[0])
		}
		return nullCell
	case MultipleChoice:
		l := slices.Clone(v.ValueChoices)
		if v.ValueOther != nil {
			l = append(l, "other")
		}
		if l == nil {
			l = []string{}
		}
		return cell{list: l}
	case Ranking:
		return cell{list: slices.Clone(v.ValueChoices)}
	case Likert:
		var l []string
		for _, row := range q.Rows {
			for _, x := range vals {
				if x.Item == row.Value && len(x.ValueChoices) > 0 {
					l = append(l, row.Value+"="+x.ValueChoices[0])
				}
			}
		}
		if l == nil {
			return nullCell
		}
		return cell{list: l}
	}
	return str(v.ValueText)
}

// metaCell is a response's metadata cell. An anonymous response's times
// are kept to the day (as stored) and it has no identity.
func metaCell(id string, x dbq.SurveyResponsesPageRow, d *exportData, loc *time.Location) cell {
	at := func(t time.Time) cell {
		if x.MemberID == nil {
			return val(t.UTC().Format("2006-01-02"))
		}
		return val(t.In(loc).Format(time.RFC3339))
	}
	switch id {
	case "_response_id":
		return val(x.ID.String())
	case "_source":
		return val(x.Source)
	case "_submitted_at":
		return at(x.SubmittedAt)
	case "_updated_at":
		return at(x.UpdatedAt)
	}
	if x.MemberID == nil {
		return nullCell
	}
	m, ok := d.members[*x.MemberID]
	switch id {
	case "_student_name":
		return val(x.DisplayName)
	case "_student_id":
		if ok && m.InstitutionalID != nil {
			return val(*m.InstitutionalID)
		}
	case "_groups":
		if ok && m.GroupNames != "" {
			return val(m.GroupNames)
		}
	}
	return nullCell
}

// materialize builds the table of the plan's columns.
func materialize(cat *catalog, p *exportPlan, d *exportData, loc *time.Location) (*table, error) {
	var srcs []*source
	for _, cp := range p.cols {
		srcs = append(srcs, cp.src)
	}
	srcs = append(srcs, p.extra...)
	t := &table{}
	for _, s := range srcs {
		t.cols = append(t.cols, &xcol{id: s.ID, name: defaultName(s.ID), label: s.Label, kind: s.Kind, ident: s.Identity, cats: s.cats})
	}
	add := func(x dbq.SurveyResponsesPageRow, cells func(i int, s *source) cell) error {
		if (t.n+1)*len(srcs) > maxExportCells {
			return tooLarge()
		}
		for i, s := range srcs {
			t.cols[i].cells = append(t.cols[i].cells, cells(i, s))
		}
		t.members = append(t.members, x.MemberID)
		t.n++
		return nil
	}
	for _, x := range d.rows {
		byQ := d.answers[x.ID]
		if !cat.long {
			if err := add(x, func(_ int, s *source) cell {
				if s.q == nil {
					return metaCell(s.ID, x, d, loc)
				}
				return answerCell(s, byQ[s.q.id])
			}); err != nil {
				return nil, err
			}
			continue
		}
		// Long: one row per question (per grid row; per chosen value or
		// ranked item when expanded).
		type longRow struct{ question, label, item, value, other cell }
		for _, cq := range cat.qs {
			q := cq.q
			vals := byQ[cq.id]
			base := longRow{question: val(q.Key), label: val(q.Label), item: nullCell, value: nullCell, other: nullCell}
			var lines []longRow
			s := &source{q: cq}
			switch {
			case q.Type == Likert:
				for _, row := range q.Rows {
					l := base
					l.item = val(row.Value)
					l.value = answerCell(&source{q: cq, part: "row", item: row.Value}, vals)
					lines = append(lines, l)
				}
			case (q.Type == MultipleChoice || q.Type == Ranking) && cat.expanded && len(vals) > 0:
				for i, v := range vals[0].ValueChoices {
					l := base
					if q.Type == Ranking {
						l.item, l.value = val(v), val(strconv.Itoa(i+1))
					} else {
						l.value = val(v)
					}
					lines = append(lines, l)
				}
				if vals[0].ValueOther != nil {
					l := base
					l.value, l.other = val("other"), val(*vals[0].ValueOther)
					lines = append(lines, l)
				}
			default:
				l := base
				l.value = answerCell(s, vals)
				if len(vals) > 0 && vals[0].ValueOther != nil {
					l.other = val(*vals[0].ValueOther)
				}
				lines = append(lines, l)
			}
			if len(lines) == 0 {
				lines = append(lines, base)
			}
			for _, l := range lines {
				if err := add(x, func(_ int, s *source) cell {
					switch s.part {
					case "question":
						return l.question
					case "label":
						return l.label
					case "item":
						return l.item
					case "value":
						return l.value
					case "other":
						return l.other
					}
					return metaCell(s.ID, x, d, loc)
				}); err != nil {
					return nil, err
				}
			}
		}
	}
	for _, c := range t.cols {
		if c.cells == nil {
			c.cells = []cell{}
		}
	}
	return t, nil
}

// ---- The routes ----

type exportRequest struct {
	RecipeID *uuid.UUID    `json:"recipe_id"`
	Config   *ExportConfig `json:"config"`
}

// exportRun is a prepared export.
type exportRun struct {
	holder holder
	sv     dbq.Survey
	loc    *time.Location
	cfg    *ExportConfig
	cat    *catalog
	out    *output
	counts ResultCounts
	recipe *uuid.UUID
}

// decodeConfig reads a stored recipe strictly.
func decodeConfig(b []byte) (*ExportConfig, error) {
	var cfg ExportConfig
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, httpx.BadRequest("invalid_recipe", "the recipe is not a valid configuration")
	}
	return &cfg, nil
}

// prepare reads the request, the survey, its form and its responses, and
// runs the plan.
func (s *Service) prepare(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) (*exportRun, error) {
	c, x, err := holderSurvey(r, a, q, ow)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	sv := x.Survey
	loc, _, err := orgClock(ctx, q, c.OrgID)
	if err != nil {
		return nil, err
	}
	f, err := parseFilters(ctx, r, q, c, loc)
	if err != nil {
		return nil, err
	}
	var body exportRequest
	if err := httpx.DecodeJSONLimit(w, r, &body, exportBodyLimit); err != nil {
		return nil, err
	}
	run := &exportRun{holder: c, sv: sv, loc: loc, cfg: &ExportConfig{}}
	switch {
	case body.RecipeID != nil && body.Config != nil:
		return nil, httpx.BadRequest("invalid_recipe", "recipe_id or config, not both")
	case body.RecipeID != nil:
		rec, err := q.GetSurveyRecipe(ctx, dbq.GetSurveyRecipeParams{ID: *body.RecipeID, SurveyID: sv.ID, OrgID: sv.OrgID})
		if err != nil {
			return nil, noRows(err)
		}
		if run.cfg, err = decodeConfig(rec.Recipe); err != nil {
			return nil, err
		}
		run.recipe = &rec.ID
	case body.Config != nil:
		run.cfg = body.Config
	}
	cf, err := loadForm(ctx, q, c.OrgID, sv.ID)
	if err != nil {
		return nil, err
	}
	if err := normalizeConfig(run.cfg); err != nil {
		return nil, err
	}
	run.cat = catalogOf(cf, sv.Anonymous, run.cfg)
	plan, err := compilePlan(run.cfg, run.cat)
	if err != nil {
		return nil, err
	}
	if run.counts, err = f.counts(ctx, q, sv); err != nil {
		return nil, err
	}
	if run.counts.Responses > MaxExportResponses {
		return nil, httpx.Conflict("too_many_responses",
			fmt.Sprintf("%d responses: an export holds at most %d, narrow it with the filters", run.counts.Responses, MaxExportResponses))
	}
	d, err := readExport(ctx, q, c, sv, f, run.cat, plan)
	if err != nil {
		return nil, err
	}
	t, err := materialize(run.cat, plan, d, loc)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 32)
	_, _ = rand.Read(salt)
	rn := &runner{deadline: s.now().Add(exportBudget), now: s.now, salt: salt, sep: run.cfg.Separator, loc: loc}
	if run.out, err = runPlan(rn, plan, t); err != nil {
		return nil, err
	}
	return run, nil
}

// readExport reads the filtered responses (at most MaxExportResponses,
// the anonymous ones only when they show), the answers of the questions
// the plan reads (one statement) and, for identity columns, the members.
func readExport(ctx context.Context, q *dbq.Queries, c holder, sv dbq.Survey, f filter, cat *catalog, p *exportPlan) (*exportData, error) {
	rows, err := q.SurveyResponsesPage(ctx, dbq.SurveyResponsesPageParams{SurveyID: sv.ID, OrgID: sv.OrgID, Source: f.Source,
		FromAt: f.from, ToAt: f.to, GroupID: f.Group, Anon: f.anon, Lim: MaxExportResponses, Off: 0})
	if err != nil {
		return nil, err
	}
	slices.Reverse(rows) // oldest first
	d := &exportData{rows: rows, answers: map[uuid.UUID]map[uuid.UUID][]dbq.SurveyExportAnswersRow{},
		members: map[uuid.UUID]dbq.SurveyExportMembersRow{}}
	if len(rows) == 0 {
		return d, nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i, x := range rows {
		ids[i] = x.ID
	}
	// The questions read and the most answer rows a response has for them.
	var qids []uuid.UUID
	per := 0
	addQ := func(cq *cquestion) {
		if slices.Contains(qids, cq.id) {
			return
		}
		qids = append(qids, cq.id)
		per += max(len(cq.q.Rows), 1)
	}
	if cat.long {
		for _, cq := range cat.qs {
			addQ(cq)
		}
	}
	identity := false
	for _, cp := range p.cols {
		if cp.src.q != nil {
			addQ(cp.src.q)
		}
		identity = identity || cp.src.Identity
	}
	for _, s := range p.extra {
		if s.q != nil {
			addQ(s.q)
		}
		identity = identity || s.Identity
	}
	if len(qids) > 0 {
		lim := len(rows) * per
		if lim > maxExportCells {
			return nil, tooLarge()
		}
		as, err := q.SurveyExportAnswers(ctx, dbq.SurveyExportAnswersParams{ResponseIds: ids, QuestionIds: qids, SurveyID: sv.ID, OrgID: sv.OrgID,
			Lim: int32(lim)})
		if err != nil {
			return nil, err
		}
		for _, a := range as {
			if d.answers[a.ResponseID] == nil {
				d.answers[a.ResponseID] = map[uuid.UUID][]dbq.SurveyExportAnswersRow{}
			}
			d.answers[a.ResponseID][a.QuestionID] = append(d.answers[a.ResponseID][a.QuestionID], a)
		}
	}
	if identity && !sv.Anonymous && !c.global() {
		var ms []uuid.UUID
		for _, x := range rows {
			if x.MemberID != nil && !slices.Contains(ms, *x.MemberID) {
				ms = append(ms, *x.MemberID)
			}
		}
		if len(ms) > 0 {
			xs, err := q.SurveyExportMembers(ctx, dbq.SurveyExportMembersParams{MemberIds: ms, ClassID: *c.ClassID, OrgID: c.OrgID})
			if err != nil {
				return nil, err
			}
			for _, m := range xs {
				d.members[m.MemberID] = m
			}
		}
	}
	return d, nil
}

// exportPreview answers POST …/{sid}/export/preview?filters: the first 20
// rows, the columns, the data dictionary, the cleaning log, the counts and
// the available columns. Body {config} or {recipe_id}.
func (s *Service) exportPreview(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	run, err := s.prepare(w, r, a, q, ow)
	if err != nil {
		return err
	}
	o := run.out
	type col struct {
		Name   string `json:"name"`
		Source string `json:"source"`
		Type   string `json:"type"`
	}
	cols := make([]col, len(o.cols))
	for i, c := range o.cols {
		cols[i] = col{c.name, c.id, c.typ}
	}
	rows := make([][]any, 0, min(o.rows, PreviewRows))
	for i := range min(o.rows, PreviewRows) {
		line := make([]any, len(o.cols))
		for j, c := range o.row(i) {
			line[j] = c.jsonValue()
		}
		rows = append(rows, line)
	}
	avail := make([]Available, len(run.cat.list))
	for i, x := range run.cat.list {
		avail[i] = x.Available
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"preview": map[string]any{
		"columns": cols, "rows": rows, "total_rows": o.rows, "dictionary": o.dictionary, "log": o.log,
		"counts": run.counts, "min_anonymous": minAnonymous(run.sv), "available": avail, "config": run.cfg,
	}})
}

// export answers POST …/{sid}/export?filters: the file, generated in the
// request from the stored responses and not kept. Audited with ids and
// counts only; a write, so refused under impersonation.
func (s *Service) export(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	run, err := s.prepare(w, r, a, q, ow)
	if err != nil {
		return err
	}
	ctx := r.Context()
	buf := &capped{max: maxExportBytes}
	if err := run.out.write(buf, run.cfg.Format); err != nil {
		if errors.Is(err, errTooLarge) {
			return tooLarge()
		}
		return err
	}
	meta := run.holder.meta(map[string]any{"format": run.cfg.Format.Type, "layout": run.cfg.Layout, "rows": run.out.rows,
		"columns": len(run.out.cols), "withheld": run.counts.Withheld, "recipe": run.recipe})
	if err := audit.Org(ctx, q, a, run.holder.OrgID, "survey.exported", "survey", run.sv.ID, meta); err != nil {
		return err
	}
	// The file is named after the class and its semester; a global
	// survey's after its title ({title}_enquete_{time}).
	var disposition func(ext string) string
	if c := run.holder.class; c != nil {
		info, err := classes.LoadExportInfo(ctx, q, *c)
		if err != nil {
			return err
		}
		disposition = func(ext string) string {
			return httpx.ExportDisposition("enquete", c.Title, info.Semester, ext, s.now(), run.loc)
		}
	} else {
		disposition = func(ext string) string {
			return httpx.TitledExportDisposition("enquete", run.sv.Title, ext, s.now(), run.loc)
		}
	}
	ext, ctype := "csv", "text/csv; charset=utf-8"
	switch run.cfg.Format.Type {
	case FormatXLSX:
		ext, ctype = "xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case FormatJSON:
		ext, ctype = "json", "application/json"
		if run.cfg.Format.Lines {
			ext, ctype = "jsonl", "application/x-ndjson"
		}
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", disposition(ext))
	w.Header().Set("Content-Length", strconv.Itoa(buf.buf.Len()))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.buf.Bytes())
	return nil
}
