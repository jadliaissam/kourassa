package classes

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// The join flow (M1-T05): a verified student asks to join a class with its
// code (pending, or active when the class approves automatically); the
// professor approves or rejects pending requests in bulk. A rejected student
// may ask again; a removed one may not. Spec: docs/specs/class-members.md.

// JoinRequested is the stored event on the professor's user: topic when a
// request arrives (the Overview tab's queue refetches).
const JoinRequested = "join.requested"

// MyClass is one of a student's classes.
type MyClass struct {
	MemberID      uuid.UUID `json:"member_id"`
	ClassID       uuid.UUID `json:"class_id"`
	Title         string    `json:"title"`
	ProfessorName string    `json:"professor_name"`
	Status        string    `json:"status"`
	JoinedAt      time.Time `json:"joined_at"`
	// Groups are the student's groups in the class (cours, TD, TP).
	Groups []MemberGroup `json:"groups"`
	// ReadOnly: archived, its org archived or its professor deactivated
	// (M1-T22); the student reads, but no longer justifies or checks in.
	ReadOnly bool `json:"read_only"`
	// OpenQuizzes are the quizzes open now for the student (M3-T10), by
	// closing; the badge on the class list. Empty for a pending request.
	OpenQuizzes []OpenQuiz `json:"open_quizzes"`
	// OpenLabs are the labs in progress for the student (M4-T09b): open
	// and before their due date, or reopened for them; the "TP en cours"
	// badge. ClosesAt: when that ends for them (null: when the professor
	// closes it).
	OpenLabs []OpenLab `json:"open_labs"`
	// Timezone is the IANA zone of the class's org (M7-T09): the web reads
	// and writes the class's dates in it.
	Timezone string `json:"timezone"`
	// Media is the class's logo and banner after the fallback (MD-T01s:
	// class, else course, else none) on GET /app/me/classes[/{id}]; absent
	// on POST /app/join's answer.
	Media *files.Media `json:"media,omitempty"`
}

// OpenLab is a lab in progress for the student.
type OpenLab struct {
	ID       uuid.UUID  `json:"id"`
	ClosesAt *time.Time `json:"closes_at"`
}

// OpenQuiz is a quiz open now: its id and when it closes for the student
// (the close plus their extension).
type OpenQuiz struct {
	ID       uuid.UUID `json:"id"`
	ClosesAt time.Time `json:"closes_at"`
}

// JoinRoutes registers the student's join and classes and the professor's
// decisions.
func (s *Service) joinRoutes(reg *authz.Registry) {
	reg.Handle("POST /app/join", authz.Student, s.run(authz.Create, s.join))
	reg.Handle("GET /app/me/classes", authz.Student, s.run(authz.Read, s.myClasses))
	reg.Handle("GET /app/me/classes/{id}", authz.Student, s.run(authz.Read, s.myClass))
	reg.Handle("GET /app/me/classes/{id}/syllabus", authz.Student, s.run(authz.Read, s.mySyllabus))
	reg.Handle("POST /app/classes/{id}/members/approve", authz.Professor, s.run(authz.Update, s.decide("active")))
	reg.Handle("POST /app/classes/{id}/members/reject", authz.Professor, s.run(authz.Update, s.decide("rejected")))
}

// join answers POST /app/join {code}: 200 {class: MyClass}. The student's
// address must be verified (403 email_not_verified); the code must open a
// class of the student's org whose joining is open (404 invalid_code; another
// org's class: 409 other_org, an account there, with another address, is
// needed); a read-only class refuses (409 class_read_only); a removed member may not come back (409
// member_removed). An active or pending member gets their membership back
// unchanged, except a pending one once the class approves automatically.
func (s *Service) join(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	if !a.EmailVerified {
		return httpx.Forbidden("email_not_verified")
	}
	var in struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	// Lock first, then read in a second statement: a join or decision that
	// held the lock before is visible (two taps at once, a reject meanwhile).
	id, err := q.LockJoinClass(ctx, dbq.LockJoinClassParams{Code: in.Code, OrgID: a.ActiveOrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return notHere(ctx, q, in.Code)
	} else if err != nil {
		return err
	}
	c, err := q.GetJoinClass(ctx, dbq.GetJoinClassParams{AccountID: a.AccountID, ClassID: id, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	if !c.JoinEnabled {
		return httpx.NotFound("invalid_code")
	}
	if reason := ReadOnlyReason(dbq.Class{ArchivedAt: c.ArchivedAt}, dbq.Org{ArchivedAt: c.OrgArchivedAt}, c.OwnerStatus); reason != "" {
		return ErrReadOnly(reason)
	}
	status := "pending"
	if c.JoinAutoApprove {
		status = "active"
	}
	var m dbq.ClassMember
	switch {
	case c.MemberStatus == "active" || (c.MemberStatus == "pending" && status == "pending"):
		return httpx.JSON(w, http.StatusOK, map[string]MyClass{"class": {OpenQuizzes: []OpenQuiz{}, OpenLabs: []OpenLab{}, MemberID: *c.MemberID, ClassID: c.ID, Title: c.Title,
			ProfessorName: c.ProfessorName, Status: c.MemberStatus, JoinedAt: *c.MemberJoinedAt, Groups: []MemberGroup{}, Timezone: c.OrgTimezone}})
	case c.MemberStatus == "removed":
		return httpx.Conflict("member_removed", "the professor removed you from this class")
	case c.MemberStatus == "pending" || c.MemberStatus == "rejected":
		// Asks again; a pending request is let in once auto-approve is on.
		m, err = q.RequestAgain(ctx, dbq.RequestAgainParams{Status: status, ID: *c.MemberID, OrgID: c.OrgID, ClassID: c.ID})
	default:
		m, err = q.CreateClassMember(ctx, dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, AccountID: a.AccountID, Status: status})
	}
	if err != nil {
		return err
	}
	// The code's use counter (UX2-T01s): a new member, or a rejected student
	// asking again. A pending request let in by auto-approval was counted when
	// it was made.
	if c.MemberStatus != "pending" {
		if err := q.BumpJoinCodeUses(ctx, dbq.BumpJoinCodeUsesParams{ID: c.ID, OrgID: c.OrgID}); err != nil {
			return err
		}
	}
	action := "class.join_requested"
	if status == "active" {
		action = "class.joined"
	}
	if err := audit.Org(ctx, q, a, c.OrgID, action, "class", c.ID, map[string]any{"member": m.ID}); err != nil {
		return err
	}
	// A request (not an automatic join) notifies the class's owner, once per
	// request (M7-T01a).
	var told []uuid.UUID
	if status == "pending" {
		if told, err = notify.Account(ctx, q, c.OrgID, &c.ID, c.OwnerID, notify.JoinRequested,
			map[string]any{"class": c.ID, "class_title": c.Title, "member": m.ID}, a.AccountID); err != nil {
			return err
		}
	}
	// Last, in sorted topic order (realtime.Emit): the professor's queue (and
	// their bell), and the student's own topic (their other tabs; when
	// active, the class: topic is subscribed at once).
	topics := []string{realtime.UserTopic(c.OwnerID), realtime.UserTopic(a.AccountID)}
	slices.Sort(topics)
	for _, t := range topics {
		typ, data := JoinRequested, map[string]any{"class": c.ID}
		if t == realtime.UserTopic(a.AccountID) {
			typ, data = MembershipChanged, map[string]any{"class": c.ID, "status": status}
		}
		if _, err := realtime.Emit(ctx, tx, t, typ, data); err != nil {
			return err
		}
		if t == realtime.UserTopic(c.OwnerID) {
			if err := notify.Tell(ctx, q, told, notify.JoinRequested); err != nil {
				return err
			}
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]MyClass{"class": {OpenQuizzes: []OpenQuiz{}, OpenLabs: []OpenLab{}, MemberID: m.ID, ClassID: c.ID, Title: c.Title,
		ProfessorName: c.ProfessorName, Status: status, JoinedAt: m.JoinedAt, Groups: []MemberGroup{}, Timezone: c.OrgTimezone}})
}

// notHere tells a code of another org's class (409 other_org, with its
// name: the student needs an account there, with another address) from an unknown one. It reads
// through the SECURITY DEFINER lookup on the request's own transaction.
func notHere(ctx context.Context, q *dbq.Queries, code string) error {
	c, err := q.ClassByJoinCode(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("invalid_code")
	} else if err != nil {
		return err
	}
	return httpx.Conflict("other_org", "this class belongs to "+c.OrgName+": create an account there with another address")
}

// myClasses answers GET /app/me/classes: the student's pending and active
// classes, newest first, with their groups.
func (s *Service) myClasses(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	out, err := s.listMine(r.Context(), dbq.New(tx), a, nil)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]MyClass{"classes": out})
}

// myClass answers GET /app/me/classes/{id}: one of the student's pending or
// active classes (the student's class page, M1-T06); 404 otherwise.
func (s *Service) myClass(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	out, err := s.listMine(r.Context(), dbq.New(tx), a, &id)
	if err != nil {
		return err
	}
	if len(out) == 0 {
		return httpx.NotFound("not_found")
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]MyClass{"class": out[0]})
}

// Syllabus is a class's course syllabus as a student reads it (M2-T01).
type Syllabus struct {
	CourseTitle string    `json:"course_title"`
	SyllabusMD  string    `json:"syllabus_md"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// mySyllabus answers GET /app/me/classes/{id}/syllabus: the syllabus of the
// class's course, for an active member (always visible, ROADMAP issue 17;
// a read-only class too). 404 otherwise. The course is owner-RLS:
// app_class_syllabus checks the membership.
func (s *Service) mySyllabus(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	row, err := dbq.New(tx).ClassSyllabus(r.Context(), dbq.ClassSyllabusParams{ClassID: id, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]Syllabus{"syllabus": {row.CourseTitle, row.SyllabusMd, row.UpdatedAt}})
}

func (s *Service) listMine(ctx context.Context, q *dbq.Queries, a auth.Actor, classID *uuid.UUID) ([]MyClass, error) {
	rows, err := q.MyClasses(ctx, dbq.MyClassesParams{OrgID: a.ActiveOrgID, AccountID: a.AccountID, ClassID: classID, Now: time.Now()})
	if err != nil {
		return nil, err
	}
	// The courses' media (MD-T01s): one definer call for the whole list,
	// only when a class lacks a slot of its own and storage is on.
	courses := map[uuid.UUID]dbq.MemberClassMediaRow{}
	need := false
	for _, x := range rows {
		need = need || x.ClassLogoFileID == nil || x.ClassBannerFileID == nil
	}
	if need && s.files.MediaEnabled() {
		media, err := q.MemberClassMedia(ctx, dbq.MemberClassMediaParams{OrgID: a.ActiveOrgID, AccountID: a.AccountID})
		if err != nil {
			return nil, err
		}
		for _, m := range media {
			courses[m.ClassID] = m
		}
	}
	out := make([]MyClass, 0, len(rows))
	for _, x := range rows {
		groups := []MemberGroup{}
		if err := json.Unmarshal(x.Groups, &groups); err != nil {
			return nil, err
		}
		open := []OpenQuiz{}
		if err := json.Unmarshal(x.OpenQuizzes, &open); err != nil {
			return nil, err
		}
		labs := []OpenLab{}
		if err := json.Unmarshal(x.OpenLabs, &labs); err != nil {
			return nil, err
		}
		cm := courses[x.ClassID]
		media := s.files.ClassMedia(a.ActiveOrgID, x.ClassLogoFileID, x.ClassBannerFileID,
			cm.CourseOwnerID, files.MediaID(cm.CourseLogoFileID), files.MediaID(cm.CourseBannerFileID))
		out = append(out, MyClass{MemberID: x.MemberID, ClassID: x.ClassID, Title: x.Title, ProfessorName: x.ProfessorName,
			Status: x.Status, JoinedAt: x.JoinedAt, Groups: groups, OpenQuizzes: open, OpenLabs: labs, Timezone: x.OrgTimezone,
			ReadOnly: ReadOnly(dbq.Class{ArchivedAt: x.ClassArchivedAt}, dbq.Org{ArchivedAt: x.OrgArchivedAt}, x.OwnerStatus),
			Media:    &media})
	}
	return out, nil
}

// decide answers POST /app/classes/{id}/members/approve|reject {member_ids}:
// the pending requests among them become active (or rejected), in one
// transaction; the others are left alone. 200 {decided: n}. Each student is
// emailed and their user: topic told (an approved one subscribes to the
// class at once).
func (s *Service) decide(to string) handler {
	return func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
		var in struct {
			MemberIDs []uuid.UUID `json:"member_ids"`
		}
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			return err
		}
		ids := dedupe(in.MemberIDs)
		if len(ids) == 0 || len(ids) > MaxBulk {
			return httpx.BadRequest("invalid_members", "member_ids must hold 1 to 500 members")
		}
		ctx := r.Context()
		q := dbq.New(tx)
		c, err := lockedFrom(ctx, q, a, r)
		if err != nil {
			return err
		}
		done, err := q.DecideJoinRequests(ctx, dbq.DecideJoinRequestsParams{NewStatus: to, OrgID: c.OrgID, ClassID: c.ID, Ids: ids})
		if err != nil {
			return err
		}
		action, template := "class.join_approved", "join_approved"
		if to == "rejected" {
			action, template = "class.join_rejected", "join_rejected"
		}
		prof, err := q.GetAccount(ctx, a.AccountID)
		if err != nil {
			return err
		}
		// One audit row for the decision (like class.members_moved).
		if len(done) > 0 {
			members, accounts := make([]uuid.UUID, len(done)), make([]uuid.UUID, len(done))
			for i, d := range done {
				members[i], accounts[i] = d.ID, d.AccountID
			}
			if err := audit.Org(ctx, q, a, c.OrgID, action, "class", c.ID, map[string]any{"count": len(done), "members": members, "accounts": accounts}); err != nil {
				return err
			}
		}
		// The decision's email only when the class allows it (M7-T01d4)
		// and to the students who turned it on (both off by default; the
		// bell always tells them).
		wanted := map[uuid.UUID]bool{}
		if notify.ClassEmail(c, notify.CatJoinDecisions) {
			decided := make([]uuid.UUID, len(done))
			for i, d := range done {
				decided[i] = d.AccountID
			}
			if wanted, err = notify.EmailWanted(ctx, q, decided, notify.CatJoinDecisions); err != nil {
				return err
			}
		}
		for _, d := range done {
			if !wanted[d.AccountID] {
				continue
			}
			if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: template, To: d.Email, Locale: d.Locale, Data: map[string]string{
				"class": c.Title, "professor": mailer.Name(prof.DisplayName, prof.DisplayNameAr, d.Locale), "url": s.baseURL + "/home",
			}}); err != nil {
				return err
			}
		}
		// Each decided student's bell (M7-T01a), in one statement: active
		// accounts only (as the class-wide fan-out and grade publications).
		kind := notify.JoinApproved
		if to == "rejected" {
			kind = notify.JoinRejected
		}
		accounts := make([]uuid.UUID, 0, len(done))
		for _, d := range done {
			if d.AccountStatus == "active" {
				accounts = append(accounts, d.AccountID)
			}
		}
		told, err := notify.Accounts(ctx, q, c.OrgID, &c.ID, accounts, kind, map[string]any{"class": c.ID, "class_title": c.Title}, a.AccountID)
		if err != nil {
			return err
		}
		// Last, in sorted topic order; the bells' events after, on the same
		// topics (already held, in the same order).
		slices.SortFunc(done, func(x, y dbq.DecideJoinRequestsRow) int {
			return compareStrings(realtime.UserTopic(x.AccountID), realtime.UserTopic(y.AccountID))
		})
		for _, d := range done {
			if _, err := realtime.Emit(ctx, tx, realtime.UserTopic(d.AccountID), MembershipChanged,
				map[string]any{"class": c.ID, "status": to}); err != nil {
				return err
			}
		}
		if err := notify.Tell(ctx, q, told, kind); err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]int{"decided": len(done)})
	}
}

func compareStrings(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
