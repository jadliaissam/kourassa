// Package roster imports a class's official list from a CSV or XLSX file
// (M1-T08): upload through the files service, parse on the server within
// caps, map columns, preview with errors, commit. Spec: docs/specs/roster.md.
package roster

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"strconv"
	"strings"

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
)

// PageSize is the roster list's page.
const PageSize = 50

// Service serves the roster routes on the request pool.
type Service struct {
	pool  *pgxpool.Pool
	files *files.Service
}

// New returns the service; fs reads the uploaded files.
func New(pool *pgxpool.Pool, fs *files.Service) *Service { return &Service{pool: pool, files: fs} }

// Routes registers the professor's roster routes under a class.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("POST /app/classes/{id}/roster-imports", authz.Professor, s.create)
	reg.Handle("POST /app/classes/{id}/roster-imports/{importId}/preview", authz.Professor, s.run(authz.Read, s.preview))
	reg.Handle("POST /app/classes/{id}/roster-imports/{importId}/commit", authz.Professor, s.run(authz.Update, s.commit))
	reg.Handle("POST /app/classes/{id}/roster-imports/{importId}/discard", authz.Professor, s.run(authz.Update, s.discard))
	reg.Handle("GET /app/classes/{id}/roster", authz.Professor, s.run(authz.Read, s.list))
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
	Mapping  Mapping    `json:"mapping"` // suggested from the headers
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
		imp, err = q.CreateRosterImport(ctx, dbq.CreateRosterImportParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, FileID: f.ID,
			CreatedBy: a.AccountID, Headers: headers, Rows: rows})
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]ImportView{"import": {
		ID: imp.ID, FileName: f.Name, Headers: t.Headers, RowCount: len(t.Rows), Sample: t.Rows[:min(5, len(t.Rows))], Mapping: Suggest(t.Headers),
	}})
}

// GroupRef is a group a preview needs: Exists false means the commit
// creates it (on confirmation).
type GroupRef struct {
	Kind   string     `json:"kind"`
	Name   string     `json:"name"`
	ID     *uuid.UUID `json:"id,omitempty"`
	Exists bool       `json:"exists"`
}

// Preview is a mapping applied to a draft import.
type Preview struct {
	Rows          []Row          `json:"rows"`
	Counts        map[string]int `json:"counts"` // new, update, error
	UnknownGroups []GroupRef     `json:"unknown_groups"`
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

// evaluate applies m to the import: row statuses against the class's
// entries, and the groups the rows name.
func evaluate(ctx context.Context, q *dbq.Queries, c dbq.Class, t Table, m Mapping) (Preview, map[int]dbq.ListRosterKeysRow, error) {
	if err := m.check(len(t.Headers)); err != nil {
		return Preview{}, nil, err
	}
	rows := read(t, m)
	keys, err := q.ListRosterKeys(ctx, dbq.ListRosterKeysParams{OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return Preview{}, nil, err
	}
	byID, byEmail := map[string]int{}, map[string]int{}
	for i, k := range keys {
		if k.InstitutionalID != nil {
			byID[strings.ToUpper(*k.InstitutionalID)] = i
		}
		if k.Email != nil {
			byEmail[strings.ToLower(*k.Email)] = i
		}
	}
	existing := map[int]dbq.ListRosterKeysRow{}
	// An entry is updated by one row at most: a second row reaching it
	// (by ID or by email) would silently overwrite the first.
	taken := map[int]bool{}
	p := Preview{Rows: rows, Counts: map[string]int{"new": 0, "update": 0, "error": 0}, UnknownGroups: []GroupRef{}}
	for i := range rows {
		row := &rows[i]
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
			default:
				row.Status = "new"
			}
		}
		p.Counts[row.Status]++
	}
	groups, err := q.ListClassGroups(ctx, dbq.ListClassGroupsParams{OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return p, nil, err
	}
	known := map[string]bool{}
	for _, g := range groups {
		known[g.Kind+"\x00"+strings.ToLower(g.Name)] = true
	}
	for _, row := range rows {
		if row.Status == "error" {
			continue
		}
		for _, kind := range classes.GroupKinds {
			name, ok := row.Groups[kind]
			k := kind + "\x00" + strings.ToLower(name)
			if ok && !known[k] {
				known[k] = true
				p.UnknownGroups = append(p.UnknownGroups, GroupRef{Kind: kind, Name: name})
			}
		}
	}
	return p, existing, nil
}

func decodeMapping(w http.ResponseWriter, r *http.Request) (Mapping, bool, error) {
	var in struct {
		Mapping      Mapping `json:"mapping"`
		CreateGroups bool    `json:"create_groups"`
	}
	err := httpx.DecodeJSON(w, r, &in)
	return in.Mapping, in.CreateGroups, err
}

// preview answers POST …/roster-imports/{importId}/preview {mapping}: every
// row with its status and errors, and the groups the commit would create.
func (s *Service) preview(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	m, _, err := decodeMapping(w, r)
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
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]Preview{"preview": p})
}

// Summary is what a commit did.
type Summary struct {
	Created       int `json:"created"`
	Updated       int `json:"updated"`
	Skipped       int `json:"skipped"`
	GroupsCreated int `json:"groups_created"`
}

// commit answers POST …/roster-imports/{importId}/commit {mapping,
// create_groups}: the rows without errors become (or update) roster entries;
// rows with errors are skipped. Groups the file names that the class lacks
// are created only with create_groups (409 unknown_groups otherwise).
func (s *Service) commit(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	m, createGroups, err := decodeMapping(w, r)
	if err != nil {
		return err
	}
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
	if len(p.UnknownGroups) > 0 && !createGroups {
		return httpx.Conflict("unknown_groups", "the file names groups the class does not have: confirm to create them")
	}
	sum := Summary{Skipped: p.Counts["error"]}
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
				InstitutionalID: instID, Name: row.Name, Email: email, GroupIds: ids})
			sum.Updated++
		} else {
			err = q.CreateRosterEntry(ctx, dbq.CreateRosterEntryParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, ImportID: &imp.ID,
				InstitutionalID: instID, Name: row.Name, Email: email, GroupIds: ids})
			sum.Created++
		}
		if err != nil {
			return err
		}
	}
	mapping, _ := json.Marshal(m)
	summary, _ := json.Marshal(sum)
	if err := q.CommitRosterImport(ctx, dbq.CommitRosterImportParams{ID: imp.ID, OrgID: c.OrgID, ClassID: c.ID, Mapping: mapping, Summary: summary}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "class.roster_imported", "class", c.ID, map[string]any{
		"import": imp.ID, "created": sum.Created, "updated": sum.Updated, "skipped": sum.Skipped, "groups_created": sum.GroupsCreated,
	}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Summary{"summary": sum})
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
	if _, err := q.AddOrgFileRef(ctx, dbq.AddOrgFileRefParams{ID: imp.FileID, OrgID: &c.OrgID, Delta: -1}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Entry is a roster entry as the Students tab lists it.
type Entry struct {
	ID              uuid.UUID             `json:"id"`
	InstitutionalID *string               `json:"institutional_id"`
	Name            string                `json:"name"`
	Email           *string               `json:"email"`
	Claimed         bool                  `json:"claimed"`
	Groups          []classes.MemberGroup `json:"groups"`
}

// list answers GET /app/classes/{id}/roster?cursor=&limit=: the class's
// entries by name, with totals.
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
	if cur := qs.Get("cursor"); cur != "" {
		b, err := base64.RawURLEncoding.DecodeString(cur)
		if err != nil || len(b) < 36 {
			return httpx.BadRequest("bad_cursor", "invalid cursor")
		}
		id, err := uuid.Parse(string(b[:36]))
		if err != nil {
			return httpx.BadRequest("bad_cursor", "invalid cursor")
		}
		name := string(b[36:])
		p.AfterID, p.AfterName = &id, &name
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
			out.Next = base64.RawURLEncoding.EncodeToString([]byte(prev.ID.String() + prev.SortName))
			break
		}
		var groups []classes.MemberGroup
		if err := json.Unmarshal(e.Groups, &groups); err != nil {
			return err
		}
		out.Entries = append(out.Entries, Entry{e.ID, e.InstitutionalID, e.Name, e.Email, e.ClaimedBy != nil, groups})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}
