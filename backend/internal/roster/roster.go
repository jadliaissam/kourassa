// Package roster imports a class's official list from a CSV or XLSX file
// (M1-T08): upload through the files service, parse on the server within
// caps, map columns, preview with errors, commit. Spec: docs/specs/roster.md.
package roster

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/names"
)

// PageSize is the roster list's page.
const PageSize = 50

const (
	// MaxAbsentListed caps the absent entries a preview lists (the count is
	// always whole).
	MaxAbsentListed = 200
	// MaxInlineDrafts caps a class's open inline drafts made within
	// inlineDraftWindow (POST …/roster-imports/inline): one more is 429
	// too_many_drafts. The MCP connector's roster_import commits or
	// discards its draft at once; mcp.prune deletes those left an hour.
	MaxInlineDrafts   = 5
	inlineDraftWindow = time.Hour
	// MaxInvites caps the invitation emails of one import (rate bound): the
	// file holds 2 000 rows at most; the new students beyond the cap are
	// counted as not invited.
	MaxInvites = 500
	// MaxInvitesPerDay caps one professor's invitations over a rolling 24
	// hours, all classes together.
	MaxInvitesPerDay = 1000
	// MaxAuditIDs caps the ids one audit row lists (the counts are whole).
	MaxAuditIDs = 200
)

// Service serves the roster routes on the request pool.
type Service struct {
	pool  *pgxpool.Pool
	files *files.Service
	// baseURL (PUBLIC_BASE_URL) builds the join link of the invitations.
	baseURL string
}

// New returns the service; fs reads the uploaded files.
func New(pool *pgxpool.Pool, fs *files.Service) *Service { return &Service{pool: pool, files: fs} }

// WithBaseURL sets the public base URL of the join links in the invitations.
func (s *Service) WithBaseURL(u string) *Service { s.baseURL = u; return s }

// Routes registers the professor's roster routes under a class.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("POST /app/classes/{id}/roster-imports", authz.Professor, s.create)
	reg.Handle("POST /app/classes/{id}/roster-imports/inline", authz.Professor, s.createInline)
	reg.Handle("POST /app/classes/{id}/roster-imports/check", authz.Professor, s.run(authz.Read, s.checkInline))
	reg.Handle("POST /app/classes/{id}/roster-imports/{importId}/preview", authz.Professor, s.run(authz.Read, s.preview))
	reg.Handle("POST /app/classes/{id}/roster-imports/{importId}/commit", authz.Professor, s.run(authz.Update, s.commit))
	reg.Handle("POST /app/classes/{id}/roster-imports/{importId}/discard", authz.Professor, s.run(authz.Update, s.discard))
	reg.Handle("GET /app/classes/{id}/roster", authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST /app/classes/{id}/roster/accounts", authz.Professor, s.run(authz.Update, s.prepare))
	s.matchRoutes(reg)
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error

// run authorizes act on the active org's data and runs h in one transaction.
func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, tx) })
	}
}

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	return err
}

// ImportView is a draft import as the mapping step shows it.
type ImportView struct {
	ID       uuid.UUID  `json:"id"`
	FileName string     `json:"file_name"`
	Headers  []string   `json:"headers"`
	RowCount int        `json:"row_count"`
	Sample   [][]string `json:"sample"`
	Mapping  Mapping    `json:"mapping"` // suggested from the headers and the sample
}

// create answers POST /app/classes/{id}/roster-imports {file_id}: the
// uploaded roster file is read from the bucket and parsed (outside any
// transaction), then kept as a draft import. 201 {import}.
func (s *Service) create(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return err
	}
	var in struct {
		FileID uuid.UUID `json:"file_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	var f dbq.File
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if _, err := classes.Owned(ctx, q, a, cid); err != nil {
			return err
		}
		f, err = q.GetOrgFile(ctx, dbq.GetOrgFileParams{ID: in.FileID, OrgID: &a.ActiveOrgID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (f.Purpose != files.PurposeRoster || f.OwnerID != a.AccountID)) {
			return httpx.BadRequest("invalid_file_id", "file_id is not a roster file you uploaded")
		}
		return err
	})
	if err != nil {
		return err
	}
	// A round trip to the bucket, then the parse: at most RosterMaxBytes in.
	rc, err := s.files.Open(ctx, f)
	if err != nil {
		return err
	}
	t, err := Parse(rc, strings.TrimPrefix(strings.ToLower(path.Ext(f.Name)), "."))
	rc.Close()
	if err != nil {
		return err
	}
	headers, _ := json.Marshal(t.Headers)
	rows, _ := json.Marshal(t.Rows)
	var imp dbq.RosterImport
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		c, err := classes.Locked(ctx, q, a, cid)
		if err != nil {
			return err
		}
		if err := q.MarkFileUploaded(ctx, dbq.MarkFileUploadedParams{ID: f.ID, OrgID: &c.OrgID}); err != nil {
			return err
		}
		if _, err := q.AddOrgFileRef(ctx, dbq.AddOrgFileRefParams{ID: f.ID, OrgID: &c.OrgID, Delta: 1}); err != nil {
			return err
		}
		imp, err = q.CreateRosterImport(ctx, dbq.CreateRosterImportParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, FileID: &f.ID,
			CreatedBy: a.AccountID, Headers: headers, Rows: rows})
		return err
	})
	if err != nil {
		return err
	}
	sample := t.Rows[:min(5, len(t.Rows))]
	return httpx.JSON(w, http.StatusCreated, map[string]ImportView{"import": {
		ID: imp.ID, FileName: f.Name, Headers: t.Headers, RowCount: len(t.Rows), Sample: sample, Mapping: Suggest(t.Headers, sample),
	}})
}

// maxInlineBody bounds an inline import's body: the CSV at
// files.RosterMaxBytes, plus its JSON escaping and the file name.
const maxInlineBody = 2*files.RosterMaxBytes + 4096

// createInline answers POST /app/classes/{id}/roster-imports/inline {csv,
// file_name?} (MCP-T07): the same draft as an uploaded file makes, from a
// CSV given in the body (UTF-8, as an uploaded CSV, within
// files.RosterMaxBytes and the parser's caps), with no file behind it;
// 429 too_many_drafts past MaxInlineDrafts open drafts of the class. The
// MCP connector's roster_import runs it, then the preview and the commit.
// 201 {import}.
func (s *Service) createInline(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return err
	}
	var in struct {
		CSV      string `json:"csv"`
		FileName string `json:"file_name"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxInlineBody); err != nil {
		return err
	}
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if len(in.CSV) > files.RosterMaxBytes {
		return httpx.BadRequest("roster_too_large", "the list holds more than 2 MiB")
	}
	name := strings.TrimSpace(in.FileName)
	if name == "" {
		name = "liste.csv"
	}
	if len([]rune(name)) > 200 {
		return httpx.BadRequest("invalid_file_name", "file_name has at most 200 characters")
	}
	t, err := Parse(strings.NewReader(in.CSV), "csv")
	if err != nil {
		return err
	}
	headers, _ := json.Marshal(t.Headers)
	rows, _ := json.Marshal(t.Rows)
	ctx := r.Context()
	var imp dbq.RosterImport
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		c, err := classes.Locked(ctx, q, a, cid)
		if err != nil {
			return err
		}
		// The class's lock serialises the count and the insert.
		n, err := q.CountInlineRosterDrafts(ctx, dbq.CountInlineRosterDraftsParams{OrgID: c.OrgID, ClassID: c.ID, Since: time.Now().Add(-inlineDraftWindow)})
		if err != nil {
			return err
		}
		if n >= MaxInlineDrafts {
			return &httpx.Error{Status: http.StatusTooManyRequests, Code: "too_many_drafts",
				Message: "the class already has its most open imports: import or discard one, or wait an hour"}
		}
		imp, err = q.CreateRosterImport(ctx, dbq.CreateRosterImportParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID,
			CreatedBy: a.AccountID, Headers: headers, Rows: rows})
		return err
	})
	if err != nil {
		return err
	}
	sample := t.Rows[:min(5, len(t.Rows))]
	return httpx.JSON(w, http.StatusCreated, map[string]ImportView{"import": {
		ID: imp.ID, FileName: name, Headers: t.Headers, RowCount: len(t.Rows), Sample: sample, Mapping: Suggest(t.Headers, sample),
	}})
}

// maxCheckRows bounds the rows a check lists: those to check only.
const maxCheckRows = 50

// checkInline answers POST /app/classes/{id}/roster-imports/check {csv,
// mapping?}: the preview of a list given inline, without a draft (a dry
// run, in a READ ONLY transaction): the import's headers, row count and
// mapping (the one given, else the suggested one), and the preview, whose
// rows are only the first maxCheckRows to check (errors and near matches).
// The MCP connector's roster_import shows it before it imports.
func (s *Service) checkInline(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		CSV     string   `json:"csv"`
		Mapping *Mapping `json:"mapping"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxInlineBody); err != nil {
		return err
	}
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if len(in.CSV) > files.RosterMaxBytes {
		return httpx.BadRequest("roster_too_large", "the list holds more than 2 MiB")
	}
	t, err := Parse(strings.NewReader(in.CSV), "csv")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Owned(ctx, q, a, cid)
	if err != nil {
		return err
	}
	m := Suggest(t.Headers, t.Rows[:min(5, len(t.Rows))])
	if in.Mapping != nil {
		m = *in.Mapping
	}
	p, _, err := evaluate(ctx, q, c, t, m)
	if err != nil {
		return err
	}
	allow, err := allowance(ctx, q, a, c.OrgID)
	if err != nil {
		return err
	}
	p.Summary.Invitable = min(len(inviteCandidates(p.Rows)), allow)
	check := []Row{}
	for _, row := range p.Rows {
		if (row.Status == "error" || row.NearMatch) && len(check) < maxCheckRows {
			check = append(check, row)
		}
	}
	p.Rows = check
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{
		"import":  map[string]any{"headers": t.Headers, "row_count": len(t.Rows), "mapping": m},
		"preview": p,
	})
}

// GroupRef is a group a preview needs: Exists false means the commit
type GroupRef struct {
	Kind   string     `json:"kind"`
	Name   string     `json:"name"`
	ID     *uuid.UUID `json:"id,omitempty"`
	Exists bool       `json:"exists"`
	// Students is how many rows to import name the group.
	Students int `json:"students"`
}

// AbsentEntry is someone the file leaves out: an active entry of the class
// that no row reaches (MemberID: the active member who claimed it), or an
// active member of the class that no row matches (EntryID nil). With
// remove_absent the commit removes the entry and the member.
type AbsentEntry struct {
	EntryID         *uuid.UUID `json:"entry_id"`
	MemberID        *uuid.UUID `json:"member_id"`
	InstitutionalID *string    `json:"institutional_id"`
	Name            string     `json:"name"`     // the version shown in the request's language
	AltName         *string    `json:"alt_name"` // the other one, or null (N-T05s)
}

// PreviewSummary is the numbers of the import dialog.
type PreviewSummary struct {
	AlreadyEnrolled int `json:"already_enrolled"` // rows matching an active member of the class
	New             int `json:"new"`              // rows creating an entry, for nobody enrolled
	ToCheck         int `json:"to_check"`         // rows with errors or a near match
	Absent          int `json:"absent"`           // entries and members the file leaves out
	// Invitable: the new rows with an email that invite_new would mail now
	// (at most MaxInvites, and what is left of the professor's day).
	Invitable int `json:"invitable"`
}

// Preview is a mapping applied to a draft import.
type Preview struct {
	Rows          []Row          `json:"rows"`
	Counts        map[string]int `json:"counts"` // new, update, error
	UnknownGroups []GroupRef     `json:"unknown_groups"`
	Summary       PreviewSummary `json:"summary"`
	// Absent lists at most MaxAbsentListed of the Summary.Absent people.
	Absent []AbsentEntry `json:"absent"`
	// AbsentDigest identifies the absent set (entries and members).
	AbsentDigest string `json:"absent_digest"`

	absentEntryIDs  []uuid.UUID // active entries no row reaches
	absentMemberIDs []uuid.UUID // the members to remove: those of the entries, and the unmatched ones
	overlap         int         // rows that matched an entry or a member
}

// draft loads the class and its draft import (409 when already committed or
// discarded), with the parsed table.
func draft(ctx context.Context, q *dbq.Queries, a auth.Actor, r *http.Request, lock bool) (dbq.Class, dbq.RosterImport, Table, error) {
	var c dbq.Class
	var imp dbq.RosterImport
	cid, err := pathID(r, "id")
	if err != nil {
		return c, imp, Table{}, err
	}
	iid, err := pathID(r, "importId")
	if err != nil {
		return c, imp, Table{}, err
	}
	if lock {
		c, err = classes.Locked(ctx, q, a, cid)
	} else {
		c, err = classes.Owned(ctx, q, a, cid)
	}
	if err != nil {
		return c, imp, Table{}, err
	}
	if lock {
		imp, err = q.GetRosterImportForUpdate(ctx, dbq.GetRosterImportForUpdateParams{ID: iid, OrgID: c.OrgID, ClassID: c.ID})
	} else {
		imp, err = q.GetRosterImport(ctx, dbq.GetRosterImportParams{ID: iid, OrgID: c.OrgID, ClassID: c.ID})
	}
	if err != nil {
		return c, imp, Table{}, notFound(err)
	}
	if imp.State != "draft" {
		return c, imp, Table{}, httpx.Conflict("import_closed", "this import was already committed or discarded")
	}
	var t Table
	if err := json.Unmarshal(imp.Headers, &t.Headers); err != nil {
		return c, imp, t, err
	}
	return c, imp, t, json.Unmarshal(imp.Rows, &t.Rows)
}

// maxClassRows bounds the entries (and the unmatched members) an import
// reads for a class; beyond it the import is refused rather than judged on a
// partial set.
const maxClassRows = 20000

func appendIdx(m map[string][]int, k string, i int) { m[k] = append(m[k], i) }

// evaluate applies m to the import: row statuses against the class's
// entries and members, the groups the rows name, and who the file leaves out.
func evaluate(ctx context.Context, q *dbq.Queries, c dbq.Class, t Table, m Mapping) (Preview, map[int]dbq.ListRosterKeysRow, error) {
	if err := m.check(len(t.Headers)); err != nil {
		return Preview{}, nil, err
	}
	rows := read(t, m)
	keys, err := q.ListRosterKeys(ctx, dbq.ListRosterKeysParams{OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return Preview{}, nil, err
	}
	members, err := q.ListUnclaimedMembers(ctx, dbq.ListUnclaimedMembersParams{OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return Preview{}, nil, err
	}
	if len(keys) > maxClassRows || len(members) > maxClassRows {
		return Preview{}, nil, httpx.Conflict("roster_too_large", "the class has too many entries or members for an import")
	}
	byID, byEmail := map[string]int{}, map[string]int{}
	byNorm, byName, byNameAr := map[string][]int{}, map[string][]int{}, map[string][]int{}
	for i, k := range keys {
		if k.InstitutionalID != nil {
			byID[strings.ToUpper(*k.InstitutionalID)] = i
			appendIdx(byNorm, normID(*k.InstitutionalID), i)
		}
		if k.Email != nil {
			byEmail[strings.ToLower(*k.Email)] = i
		}
		if k.State == "active" {
			appendIdx(byName, foldName(k.Name), i)
			if k.NameAr != nil {
				appendIdx(byNameAr, foldName(*k.NameAr), i)
			}
		}
	}
	mByID, mByEmail := map[string][]int{}, map[string][]int{}
	for i, mb := range members {
		if mb.ProfileID != "" {
			appendIdx(mByID, normID(mb.ProfileID), i)
		}
		if mb.ProfileEmail != "" {
			appendIdx(mByEmail, mb.ProfileEmail, i)
		}
	}
	// touched: entries and members some row reaches by ID (up to
	// punctuation and case) or email, a row with errors included: a
	// malformed row, or a change of format, never causes a removal. near:
	// the entries a near match (ID or name) points at, also kept.
	touched, near, matched := map[int]bool{}, map[int]bool{}, map[int]bool{}
	existing := map[int]dbq.ListRosterKeysRow{}
	// An entry is updated by one row at most: a second row reaching it
	// (by ID or by email) would silently overwrite the first.
	taken := map[int]bool{}
	p := Preview{Rows: rows, Counts: map[string]int{"new": 0, "update": 0, "error": 0}, UnknownGroups: []GroupRef{}, Absent: []AbsentEntry{}}
	for i := range rows {
		row := &rows[i]
		norm := normID(row.InstitutionalID)
		reachedMember := false
		if norm != "" {
			for _, h := range byNorm[norm] {
				touched[h] = true
			}
			for _, h := range mByID[norm] {
				matched[h], reachedMember = true, true
			}
		}
		if row.Email != "" {
			if h, ok := byEmail[row.Email]; ok {
				touched[h] = true
			}
			for _, h := range mByEmail[row.Email] {
				matched[h], reachedMember = true, true
			}
		}
		if row.Status != "error" {
			idHit, okID := byID[row.InstitutionalID]
			emHit, okEm := byEmail[row.Email]
			okID = okID && row.InstitutionalID != ""
			okEm = okEm && row.Email != ""
			hit := -1
			switch {
			case okID && okEm && idHit != emHit:
				// The ID is one entry's and the email another's.
				hit = -2
			case okID:
				hit = idHit
			case okEm:
				hit = emHit
			}
			switch {
			case hit == -2 || (hit >= 0 && taken[hit]):
				row.Errors = append(row.Errors, "conflicting_entry")
				row.Status = "error"
			case hit >= 0:
				taken[hit] = true
				existing[i], row.Status = keys[hit], "update"
				if k := keys[hit]; k.ClaimedBy != nil && k.MemberStatus == "active" {
					row.Enrolled = true
				}
			default:
				row.Status = "new"
				for _, h := range byNorm[norm] {
					near[h], row.NearMatch = true, true
				}
				// Each version with the same one: name with name, Arabic
				// name with Arabic name (NAMES.md decision 10).
				for _, h := range byName[foldName(row.Name)] {
					near[h], row.NearMatch = true, true
				}
				if row.NameAr != nil {
					for _, h := range byNameAr[foldName(*row.NameAr)] {
						near[h], row.NearMatch = true, true
					}
				}
			}
			if reachedMember && row.Status != "error" {
				row.Enrolled = true
			}
		}
		p.Counts[row.Status]++
		switch {
		case row.Status == "error":
		case row.Enrolled:
			p.Summary.AlreadyEnrolled++
		case row.Status == "new":
			p.Summary.New++
		}
		if row.Status == "update" || (row.Status == "new" && row.Enrolled) {
			p.overlap++
		}
		if row.Status == "error" || row.NearMatch {
			p.Summary.ToCheck++
		}
	}
	var digest []string
	listed := func(a AbsentEntry) {
		if len(p.Absent) < MaxAbsentListed {
			p.Absent = append(p.Absent, a)
		}
	}
	for i, k := range keys {
		if k.State != "active" || touched[i] || near[i] {
			continue
		}
		a := AbsentEntry{EntryID: &keys[i].ID, InstitutionalID: k.InstitutionalID, Name: k.ShownName, AltName: names.Alt(k.AltName)}
		p.absentEntryIDs = append(p.absentEntryIDs, k.ID)
		digest = append(digest, "e:"+k.ID.String())
		if k.ClaimedBy != nil && k.MemberStatus == "active" {
			a.MemberID = k.ClaimedBy
			p.absentMemberIDs = append(p.absentMemberIDs, *k.ClaimedBy)
			digest = append(digest, "m:"+k.ClaimedBy.String())
		}
		listed(a)
		p.Summary.Absent++
	}
	for i := range members {
		if matched[i] {
			continue
		}
		a := AbsentEntry{MemberID: &members[i].MemberID, Name: members[i].DisplayName, AltName: names.Alt(members[i].AltName)}
		p.absentMemberIDs = append(p.absentMemberIDs, members[i].MemberID)
		digest = append(digest, "m:"+members[i].MemberID.String())
		listed(a)
		p.Summary.Absent++
	}
	sum := sha256.Sum256([]byte(strings.Join(digest, "\n")))
	p.AbsentDigest = hex.EncodeToString(sum[:])
	groups, err := q.ListClassGroups(ctx, dbq.ListClassGroupsParams{OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return p, nil, err
	}
	known := map[string]bool{}
	for _, g := range groups {
		known[g.Kind+"\x00"+strings.ToLower(g.Name)] = true
	}
	pending := map[string]int{} // unknown group key → index in UnknownGroups
	for _, row := range rows {
		if row.Status == "error" {
			continue
		}
		for _, kind := range classes.GroupKinds {
			name, ok := row.Groups[kind]
			k := kind + "\x00" + strings.ToLower(name)
			if ok && !known[k] {
				known[k] = true
				pending[k] = len(p.UnknownGroups)
				p.UnknownGroups = append(p.UnknownGroups, GroupRef{Kind: kind, Name: name})
			}
			if i, ok := pending[k]; ok {
				p.UnknownGroups[i].Students++
			}
		}
	}
	return p, existing, nil
}

// inviteCandidates are the rows invite_new would mail: new, for nobody
// enrolled, with an email.
func inviteCandidates(rows []Row) []int {
	var out []int
	for i, r := range rows {
		if r.Status == "new" && !r.Enrolled && r.Email != "" {
			out = append(out, i)
		}
	}
	return out
}

// allowance is how many invitations the professor may still send now: at
// most MaxInvites for an import, and what is left of MaxInvitesPerDay over
// the last 24 hours (counted from roster_invites).
func allowance(ctx context.Context, q *dbq.Queries, a auth.Actor, orgID uuid.UUID) (int, error) {
	used, err := q.CountRosterInvitesSince(ctx, dbq.CountRosterInvitesSinceParams{OrgID: orgID, SentBy: a.AccountID, Since: time.Now().Add(-24 * time.Hour)})
	if err != nil {
		return 0, err
	}
	return max(0, min(MaxInvites, MaxInvitesPerDay-int(used))), nil
}

func decodeMapping(w http.ResponseWriter, r *http.Request) (Mapping, error) {
	var in struct {
		Mapping Mapping `json:"mapping"`
	}
	err := httpx.DecodeJSON(w, r, &in)
	return in.Mapping, err
}

// preview answers POST …/roster-imports/{importId}/preview {mapping}: every
// row with its status and errors, the numbers of the dialog, the groups the
// commit would create and who the file leaves out. Nothing is written.
func (s *Service) preview(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	m, err := decodeMapping(w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, _, t, err := draft(ctx, q, a, r, false)
	if err != nil {
		return err
	}
	p, _, err := evaluate(ctx, q, c, t, m)
	if err != nil {
		return err
	}
	allow, err := allowance(ctx, q, a, c.OrgID)
	if err != nil {
		return err
	}
	p.Summary.Invitable = min(len(inviteCandidates(p.Rows)), allow)
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]Preview{"preview": p})
}

// Summary is what a commit did.
type Summary struct {
	Created       int `json:"created"`
	Updated       int `json:"updated"`
	Skipped       int `json:"skipped"`
	GroupsCreated int `json:"groups_created"`
	// remove_absent: the entries removed and the members who left the class
	// (those claimed by a removed entry, and the unmatched ones).
	Removed        int `json:"removed"`
	RemovedMembers int `json:"removed_members"`
	// invite_new: the new students with an email who were sent the join
	// link, and the new ones who were not (no email, or past a cap).
	Invited    int `json:"invited"`
	NotInvited int `json:"not_invited"`
	// InviteCapReached: some new students with an email were left out by the
	// import's cap or the professor's daily one.
	InviteCapReached bool `json:"invite_cap_reached"`
}

// commitOptions is the body of a commit.
type commitOptions struct {
	Mapping      Mapping `json:"mapping"`
	CreateGroups bool    `json:"create_groups"`
	InviteNew    bool    `json:"invite_new"`
	RemoveAbsent bool    `json:"remove_absent"`
	// ExpectedAbsent is the preview's summary.absent: required with
	// remove_absent, so a class that changed since the preview is not emptied
	// on a stale count.
	ExpectedAbsent *int `json:"expected_absent"`
	// ExpectedAbsentDigest, optional, is the preview's absent_digest: with
	// remove_absent, the commit removes only the very people the preview
	// listed (the MCP connector's roster_import always gives it).
	ExpectedAbsentDigest *string `json:"expected_absent_digest"`
}

// auditIDs caps the ids an audit row carries.
func auditIDs(ids []uuid.UUID) []uuid.UUID {
	if len(ids) > MaxAuditIDs {
		return ids[:MaxAuditIDs]
	}
	return ids
}

// commit answers POST …/roster-imports/{importId}/commit {mapping,
// create_groups, invite_new, remove_absent, expected_absent}: the rows
// without errors become (or update) roster entries; rows with errors are
// skipped. Groups the file names that the class lacks are created only with
// create_groups (409 unknown_groups otherwise).
//
// remove_absent also removes the entries no row reaches and the members no
// row matches (the bulk removal's path); 409 empty_file_no_removal (no valid
// row), no_overlap (no row matched an entry or a member, but some would be
// removed), absent_changed (expected_absent differs from the absent count
// now, or expected_absent_digest, when given, from the absent set now); 400 expected_absent_required. invite_new mails the join link to the
// new students with an email, within the import's and the day's caps; 409
// join_disabled when there is someone to invite and joining is closed. Both
// are off by default.
func (s *Service) commit(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in commitOptions
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	m := in.Mapping
	ctx := r.Context()
	q := dbq.New(tx)
	c, imp, t, err := draft(ctx, q, a, r, true)
	if err != nil {
		return err
	}
	p, existing, err := evaluate(ctx, q, c, t, m)
	if err != nil {
		return err
	}
	if len(p.UnknownGroups) > 0 && !in.CreateGroups {
		return httpx.Conflict("unknown_groups", "the file names groups the class does not have: confirm to create them")
	}
	if in.RemoveAbsent {
		switch {
		case p.Counts["new"]+p.Counts["update"] == 0:
			// An empty (or all-malformed) file must never empty the class.
			return httpx.Conflict("empty_file_no_removal", "the file has no valid row: nothing is removed")
		case p.overlap == 0 && p.Summary.Absent > 0:
			return httpx.Conflict("no_overlap", "no row matches the class's students: this is probably the wrong file")
		case in.ExpectedAbsent == nil:
			return httpx.BadRequest("expected_absent_required", "remove_absent needs the count the preview showed")
		case *in.ExpectedAbsent != p.Summary.Absent,
			in.ExpectedAbsentDigest != nil && *in.ExpectedAbsentDigest != p.AbsentDigest:
			return httpx.Conflict("absent_changed", "the class changed since the preview: check again")
		}
	}
	// The invitations: who gets one, within the import's cap and the
	// professor's day (the quota is locked, then read, then spent).
	invited := map[int]bool{}
	cands := inviteCandidates(p.Rows)
	if in.InviteNew && len(cands) > 0 {
		if err := q.LockRosterInviteQuota(ctx, a.AccountID.String()); err != nil {
			return err
		}
		allow, err := allowance(ctx, q, a, c.OrgID)
		if err != nil {
			return err
		}
		for _, i := range cands[:min(len(cands), allow)] {
			invited[i] = true
		}
		if len(invited) > 0 && !c.JoinEnabled {
			return httpx.Conflict("join_disabled", "joining is closed for this class: open it to send the invitations")
		}
	}
	sum := Summary{Skipped: p.Counts["error"], InviteCapReached: in.InviteNew && len(invited) < len(cands)}
	for _, g := range p.UnknownGroups {
		if _, err := q.CreateClassGroup(ctx, dbq.CreateClassGroupParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, Kind: g.Kind, Name: g.Name}); err != nil {
			return err
		}
		sum.GroupsCreated++
	}
	groups, err := q.ListClassGroups(ctx, dbq.ListClassGroupsParams{OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return err
	}
	gid, kindOf := map[string]uuid.UUID{}, map[uuid.UUID]string{}
	for _, g := range groups {
		kindOf[g.ID] = g.Kind
		k := g.Kind + "\x00" + strings.ToLower(g.Name)
		if _, dup := gid[k]; !dup {
			gid[k] = g.ID
		}
	}
	var inviteEntries []uuid.UUID
	var inviteTo []string
	for i, row := range p.Rows {
		if row.Status == "error" {
			continue
		}
		ids := []uuid.UUID{}
		for _, kind := range classes.GroupKinds {
			if name, ok := row.Groups[kind]; ok {
				ids = append(ids, gid[kind+"\x00"+strings.ToLower(name)])
			}
		}
		instID, email := optional(row.InstitutionalID), optional(row.Email)
		if e, ok := existing[i]; ok {
			// Keep the entry's groups of the kinds this row leaves empty.
			for _, g := range e.GroupIds {
				if k, ok := kindOf[g]; ok && row.Groups[k] == "" {
					ids = append(ids, g)
				}
			}
			err = q.UpdateRosterEntry(ctx, dbq.UpdateRosterEntryParams{ID: e.ID, OrgID: c.OrgID, ClassID: c.ID, ImportID: &imp.ID,
				InstitutionalID: instID, Name: row.Name, SetNameAr: len(m.NameAr) > 0, NameAr: row.NameAr, Email: email, GroupIds: ids})
			sum.Updated++
		} else {
			id := db.NewID()
			err = q.CreateRosterEntry(ctx, dbq.CreateRosterEntryParams{ID: id, OrgID: c.OrgID, ClassID: c.ID, ImportID: &imp.ID,
				InstitutionalID: instID, Name: row.Name, NameAr: row.NameAr, Email: email, GroupIds: ids})
			sum.Created++
			if invited[i] {
				inviteEntries, inviteTo = append(inviteEntries, id), append(inviteTo, row.Email)
			} else if in.InviteNew && !row.Enrolled {
				sum.NotInvited++
			}
		}
		if err != nil {
			return err
		}
	}
	// The invitations ride the import's transaction: they exist only if it
	// commits; roster_invites keys each by its entry (an entry is invited
	// once), and the draft's lock plus its state change make a retried commit
	// a 409 import_closed.
	if len(inviteTo) > 0 {
		prof, err := q.GetAccount(ctx, a.AccountID)
		if err != nil {
			return err
		}
		if err := q.AddRosterInvites(ctx, dbq.AddRosterInvitesParams{OrgID: c.OrgID, ClassID: c.ID, ImportID: imp.ID, SentBy: a.AccountID, EntryIds: inviteEntries}); err != nil {
			return err
		}
		for _, to := range inviteTo {
			if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: "roster_invite", To: to, Locale: prof.Locale, Data: map[string]string{
				"class": c.Title, "professor": mailer.Name(prof.DisplayName, prof.DisplayNameAr, prof.Locale), "code": c.JoinCode, "url": s.baseURL + "/join?code=" + c.JoinCode,
			}}); err != nil {
				return err
			}
		}
		sum.Invited = len(inviteTo)
	}
	var gone classes.Removed
	if in.RemoveAbsent {
		if len(p.absentMemberIDs) > 0 {
			if gone, err = classes.RemoveMembers(ctx, q, c, p.absentMemberIDs); err != nil {
				return err
			}
		}
		if len(p.absentEntryIDs) > 0 {
			if _, err := q.RemoveRosterEntries(ctx, dbq.RemoveRosterEntriesParams{ImportID: &imp.ID, OrgID: c.OrgID, ClassID: c.ID, Ids: p.absentEntryIDs}); err != nil {
				return err
			}
		}
		sum.Removed, sum.RemovedMembers = len(p.absentEntryIDs), len(gone.IDs)
	}
	mapping, _ := json.Marshal(m)
	summary, _ := json.Marshal(sum)
	if err := q.CommitRosterImport(ctx, dbq.CommitRosterImportParams{ID: imp.ID, OrgID: c.OrgID, ClassID: c.ID, Mapping: mapping, Summary: summary}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "class.roster_imported", "class", c.ID, map[string]any{
		"import": imp.ID, "created": sum.Created, "updated": sum.Updated, "skipped": sum.Skipped, "groups_created": sum.GroupsCreated,
		"invite_new": in.InviteNew, "remove_absent": in.RemoveAbsent, "invited": sum.Invited, "not_invited": sum.NotInvited,
		"removed": sum.Removed, "removed_members": sum.RemovedMembers,
		// The first MaxAuditIDs ids; the counts above are whole.
		"removed_entries_ids": auditIDs(removedEntryIDs(in.RemoveAbsent, p)), "removed_members_ids": auditIDs(gone.IDs),
	}); err != nil {
		return err
	}
	// Last: the removed students' topics are recomputed (realtime).
	if err := gone.Emit(ctx, q, c); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Summary{"summary": sum})
}

func removedEntryIDs(on bool, p Preview) []uuid.UUID {
	if !on {
		return []uuid.UUID{}
	}
	return p.absentEntryIDs
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// discard answers POST …/roster-imports/{importId}/discard: the draft is
// dropped and its file released.
func (s *Service) discard(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	c, imp, _, err := draft(ctx, q, a, r, true)
	if err != nil {
		return err
	}
	if err := q.DiscardRosterImport(ctx, dbq.DiscardRosterImportParams{ID: imp.ID, OrgID: c.OrgID, ClassID: c.ID}); err != nil {
		return err
	}
	// A draft made inline (MCP-T07) has no file.
	if imp.FileID != nil {
		if _, err := q.AddOrgFileRef(ctx, dbq.AddOrgFileRefParams{ID: *imp.FileID, OrgID: &c.OrgID, Delta: -1}); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Entry is a roster entry as the Students tab lists it.
type Entry struct {
	ID              uuid.UUID             `json:"id"`
	InstitutionalID *string               `json:"institutional_id"`
	Name            string                `json:"name"`     // the version shown in the request's language
	AltName         *string               `json:"alt_name"` // the other one, or null (N-T05s)
	Email           *string               `json:"email"`
	Claimed         bool                  `json:"claimed"`
	Groups          []classes.MemberGroup `json:"groups"`
}

// list answers GET /app/classes/{id}/roster?cursor=&limit=: the class's
// entries by the shown name, with totals; the cursor is tagged with the
// request's locale (httpx.NameCursor), as the members list.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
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
	qs := r.URL.Query()
	lim := PageSize
	if l := qs.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > PageSize {
			return httpx.BadRequest("bad_limit", "limit must be between 1 and 50")
		}
		lim = n
	}
	p := dbq.ListRosterEntriesParams{OrgID: c.OrgID, ClassID: c.ID, Lim: int32(lim + 1)}
	locale := db.ScopeLocale(ctx, a.Scope())
	if cur := qs.Get("cursor"); cur != "" {
		if p.AfterID, p.AfterName, err = httpx.ParseNameCursor(cur, locale); err != nil {
			return err
		}
	}
	rows, err := q.ListRosterEntries(ctx, p)
	if err != nil {
		return err
	}
	counts, err := q.CountRosterEntries(ctx, dbq.CountRosterEntriesParams{OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return err
	}
	out := struct {
		Entries []Entry `json:"entries"`
		Next    string  `json:"next"`
		Total   int64   `json:"total"`
		Claimed int64   `json:"claimed"`
	}{Entries: []Entry{}, Total: counts.Entries, Claimed: counts.Claimed}
	for i, e := range rows {
		if i == lim {
			prev := rows[i-1]
			out.Next = httpx.NameCursor(locale, prev.ID, prev.SortName)
			break
		}
		var groups []classes.MemberGroup
		if err := json.Unmarshal(e.Groups, &groups); err != nil {
			return err
		}
		out.Entries = append(out.Entries, Entry{e.ID, e.InstitutionalID, e.Name, names.Alt(e.AltName), e.Email, e.ClaimedBy != nil, groups})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}
