package materials

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// studentRoutes registers the student reader's routes (M2-T07).
func (s *Service) studentRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/me/classes/{id}/materials", authz.Student, s.run(authz.Read, s.myMaterials))
	reg.Handle("GET /app/me/classes/{id}/items/{iid}", authz.Student, s.run(authz.Read, s.myItem))
	reg.Handle("PUT /app/me/classes/{id}/items/{iid}/done", authz.Student, s.run(authz.Update, s.setDone))
}

// StudentFile is a file item's file as a student reads it.
type StudentFile struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Mime string    `json:"mime"`
	Size int64     `json:"size"`
	URL  string    `json:"url"`
}

// StudentItem is an item of a released section; Done says whether the
// student marked it done; Unlocks that marking it done opens more of the
// course (it is a prerequisite of an after_item release, M10-T06a; what it
// opens is not said). BodyMD is on one item's answer only.
type StudentItem struct {
	ID      uuid.UUID    `json:"id"`
	Kind    string       `json:"kind"`
	Title   string       `json:"title"`
	URL     *string      `json:"url"`
	File    *StudentFile `json:"file"`
	Done    bool         `json:"done"`
	Unlocks bool         `json:"unlocks,omitempty"`
	BodyMD  *string      `json:"body_md,omitempty"`
	Section *string      `json:"section,omitempty"`
}

// StudentSection is a released section or chapter with its items; a
// section lists its released chapters.
type StudentSection struct {
	ID       uuid.UUID         `json:"id"`
	Title    string            `json:"title"`
	Items    []StudentItem     `json:"items"`
	Chapters *[]StudentSection `json:"chapters,omitempty"`
}

func studentFile(id *uuid.UUID, name, mime *string, size *int64) *StudentFile {
	if id == nil || name == nil || mime == nil || size == nil {
		return nil
	}
	return &StudentFile{ID: *id, Name: *name, Mime: *mime, Size: *size, URL: "/app/files/" + id.String()}
}

// progress is the set of items the student marked done in the class.
func progress(r *http.Request, q *dbq.Queries, a auth.Actor, class uuid.UUID) (map[uuid.UUID]bool, error) {
	rows, err := q.MyProgress(r.Context(), dbq.MyProgressParams{ClassID: class, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if err != nil {
		return nil, err
	}
	done := make(map[uuid.UUID]bool, len(rows))
	for _, x := range rows {
		done[x.ItemID] = true
	}
	return done, nil
}

// prerequisites is the set of the class's after_item prerequisites.
func prerequisites(r *http.Request, q *dbq.Queries, a auth.Actor, class uuid.UUID) (map[uuid.UUID]bool, error) {
	ids, err := q.ClassPrerequisites(r.Context(), dbq.ClassPrerequisitesParams{ClassID: class, OrgID: a.ActiveOrgID})
	if err != nil {
		return nil, err
	}
	set := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set, nil
}

// myMaterials answers GET /app/me/classes/{id}/materials: {sections}, the
// released sections and chapters of the class's course with their items
// (titles, kinds, files; no page bodies) and what the student marked done.
// An active member only (404 otherwise); a read-only class reads too.
func (s *Service) myMaterials(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	// The membership first: a non-member (or a pending one) is 404, not an
	// empty list.
	if _, err := q.ClassSyllabus(ctx, dbq.ClassSyllabusParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		}
		return err
	}
	rows, err := tx.Query(ctx, `SELECT section_id, parent_id, section_title, item_id, kind, item_title, url, file_id, file_name, file_mime, file_size, item_position
		FROM app_student_materials($1, $2, $3, $4)`, cid, a.ActiveOrgID, a.AccountID, s.now())
	if err != nil {
		return err
	}
	type row struct {
		sectionID uuid.UUID
		parentID  *uuid.UUID
		title     string
		itemID    *uuid.UUID
		kind      *string
		itemTitle *string
		url       *string
		fileID    *uuid.UUID
		fileName  *string
		fileMime  *string
		fileSize  *int64
		position  *int32
	}
	var all []row
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.sectionID, &x.parentID, &x.title, &x.itemID, &x.kind, &x.itemTitle, &x.url, &x.fileID, &x.fileName, &x.fileMime, &x.fileSize, &x.position); err != nil {
			rows.Close()
			return err
		}
		all = append(all, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	done, err := progress(r, q, a, cid)
	if err != nil {
		return err
	}
	unlocks, err := prerequisites(r, q, a, cid)
	if err != nil {
		return err
	}
	// Rows come sections first, then chapters, each with its items in order.
	out := []StudentSection{}
	sections := map[uuid.UUID]int{}
	chapters := map[uuid.UUID][2]int{}
	at := func(x row) *StudentSection {
		if i, ok := sections[x.sectionID]; ok {
			return &out[i]
		}
		if c, ok := chapters[x.sectionID]; ok {
			return &(*out[c[0]].Chapters)[c[1]]
		}
		n := StudentSection{ID: x.sectionID, Title: x.title, Items: []StudentItem{}}
		if x.parentID == nil {
			n.Chapters = &[]StudentSection{}
			sections[x.sectionID] = len(out)
			out = append(out, n)
			return &out[len(out)-1]
		}
		p, ok := sections[*x.parentID]
		if !ok {
			return nil // a chapter whose section is not visible: never (the rule), but skip it
		}
		*out[p].Chapters = append(*out[p].Chapters, n)
		chapters[x.sectionID] = [2]int{p, len(*out[p].Chapters) - 1}
		return &(*out[p].Chapters)[len(*out[p].Chapters)-1]
	}
	for _, x := range all {
		sec := at(x)
		if sec == nil || x.itemID == nil || x.kind == nil || x.itemTitle == nil {
			continue
		}
		sec.Items = append(sec.Items, StudentItem{ID: *x.itemID, Kind: *x.kind, Title: *x.itemTitle, URL: x.url,
			File: studentFile(x.fileID, x.fileName, x.fileMime, x.fileSize), Done: done[*x.itemID], Unlocks: unlocks[*x.itemID]})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]StudentSection{"sections": out})
}

// itemOf reads one item of a released section for the student (404
// otherwise): with the member id, for progress.
func (s *Service) itemOf(r *http.Request, a auth.Actor, tx pgx.Tx, class, item uuid.UUID) (StudentItem, uuid.UUID, error) {
	var (
		it                 StudentItem
		member             uuid.UUID
		section, body      string
		fileID             *uuid.UUID
		fileName, fileMime *string
		fileSize           *int64
	)
	err := tx.QueryRow(r.Context(), `SELECT item_id, section_title, kind, title, body_md, url, file_id, file_name, file_mime, file_size, member_id
		FROM app_student_item($1, $2, $3, $4, $5)`, class, a.ActiveOrgID, a.AccountID, item, s.now()).
		Scan(&it.ID, &section, &it.Kind, &it.Title, &body, &it.URL, &fileID, &fileName, &fileMime, &fileSize, &member)
	if errors.Is(err, pgx.ErrNoRows) {
		return it, member, httpx.NotFound("not_found")
	} else if err != nil {
		return it, member, err
	}
	it.File = studentFile(fileID, fileName, fileMime, fileSize)
	it.Section = &section
	if it.Kind == "page" {
		it.BodyMD = &body
	}
	return it, member, nil
}

// myItem answers GET /app/me/classes/{id}/items/{iid}: {item}, a page with
// its body, and whether the student marked it done; 404 for an item of a
// hidden section (or not of the class's course, or not a member).
func (s *Service) myItem(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	iid, err := pathID(r, "iid")
	if err != nil {
		return err
	}
	it, _, err := s.itemOf(r, a, tx, cid, iid)
	if err != nil {
		return err
	}
	q := dbq.New(tx)
	done, err := progress(r, q, a, cid)
	if err != nil {
		return err
	}
	unlocks, err := prerequisites(r, q, a, cid)
	if err != nil {
		return err
	}
	it.Done, it.Unlocks = done[it.ID], unlocks[it.ID]
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]StudentItem{"item": it})
}

// setDone answers PUT /app/me/classes/{id}/items/{iid}/done {done}: marks
// an item of a released section done (or not), idempotent. 200 {done,
// done_at}. A read-only class refuses (409 class_read_only), as every
// student write; a hidden item is 404.
func (s *Service) setDone(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		Done bool `json:"done"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	iid, err := pathID(r, "iid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	_, member, err := s.itemOf(r, a, tx, cid, iid)
	if err != nil {
		return err
	}
	ro, err := q.ClassReadOnlyForMember(ctx, dbq.ClassReadOnlyForMemberParams{ClassID: cid, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	if reason := classes.ReadOnlyReason(dbq.Class{ArchivedAt: ro.ClassArchivedAt}, dbq.Org{ArchivedAt: ro.OrgArchivedAt}, ro.OwnerStatus); reason != "" {
		return classes.ErrReadOnly(reason)
	}
	now := s.now()
	// M10-T06a: the sections that open after this item, and whether this
	// student sees each before the change.
	deps := dbq.PrerequisiteDependentsParams{ClassID: cid, OrgID: a.ActiveOrgID, ItemID: &iid, MemberID: member, Now: now}
	before, err := q.PrerequisiteDependents(ctx, deps)
	if err != nil {
		return err
	}
	var changed int64
	if in.Done {
		changed, err = q.MarkItemDone(ctx, dbq.MarkItemDoneParams{MemberID: member, ItemID: iid, ClassID: cid, OrgID: a.ActiveOrgID})
	} else {
		changed, err = q.UnmarkItemDone(ctx, dbq.UnmarkItemDoneParams{MemberID: member, ItemID: iid, ClassID: cid, OrgID: a.ActiveOrgID})
	}
	if err != nil {
		return err
	}
	if changed > 0 && len(before) > 0 {
		if err := s.tellUnlock(r, tx, q, a, before, deps); err != nil {
			return err
		}
	}
	var at *time.Time
	if in.Done {
		at = &now
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"done": in.Done, "done_at": at})
}

// tellUnlock emits, on the student's own topic (never the class topic:
// classmates see nothing new), content.released {class, section} for each
// section the change opened for them and content.hidden {class, section} for each it
// closed (an unmarked prerequisite).
func (s *Service) tellUnlock(r *http.Request, tx pgx.Tx, q *dbq.Queries, a auth.Actor, before []dbq.PrerequisiteDependentsRow, deps dbq.PrerequisiteDependentsParams) error {
	ctx := r.Context()
	after, err := q.PrerequisiteDependents(ctx, deps)
	if err != nil {
		return err
	}
	was := make(map[uuid.UUID]bool, len(before))
	for _, x := range before {
		was[x.SectionID] = x.Visible
	}
	topic := realtime.UserTopic(a.AccountID)
	for _, x := range after {
		typ := ""
		switch {
		case x.Visible && !was[x.SectionID]:
			typ = ContentReleased
		case !x.Visible && was[x.SectionID]:
			typ = ContentHidden
		default:
			continue
		}
		if _, err := realtime.Emit(ctx, tx, topic, typ, map[string]any{"class": deps.ClassID, "section": x.SectionID}); err != nil {
			return err
		}
	}
	return nil
}
