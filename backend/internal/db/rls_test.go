package db_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

var ctx = context.Background()

func inTx(t *testing.T, pool *pgxpool.Pool, s db.Scope, fn func(q *dbq.Queries, tx pgx.Tx) error) error {
	t.Helper()
	return db.InTx(ctx, pool, s, func(tx pgx.Tx) error { return fn(dbq.New(tx), tx) })
}

func mustInTx(t *testing.T, pool *pgxpool.Pool, s db.Scope, fn func(q *dbq.Queries, tx pgx.Tx) error) {
	t.Helper()
	if err := inTx(t, pool, s, fn); err != nil {
		t.Fatal(err)
	}
}

func TestInTxSetsRoleAndScope(t *testing.T) {
	pool := testdb.New(t)
	s := db.Scope{OrgID: db.NewID(), AccountID: db.NewID(), Role: db.RoleProfessor}
	mustInTx(t, pool, s, func(_ *dbq.Queries, tx pgx.Tx) error {
		var user, role string
		var org, acct *uuid.UUID
		if err := tx.QueryRow(ctx, "SELECT current_user, app_org_id(), app_account_id(), app_role()").
			Scan(&user, &org, &acct, &role); err != nil {
			return err
		}
		if user != db.AppRole || org == nil || *org != s.OrgID || acct == nil || *acct != s.AccountID || role != s.Role {
			t.Errorf("in tx: user %s org %v account %v role %s", user, org, acct, role)
		}
		return nil
	})
}

// The settings are transaction-local: the next user of the same pooled
// connection is back to the owner role with no scope.
func TestInTxDoesNotLeakToPooledConnection(t *testing.T) {
	pool, err := pgxpool.New(ctx, testdb.URL(t)+"&pool_max_conns=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var owner string
	if err := pool.QueryRow(ctx, "SELECT current_user").Scan(&owner); err != nil {
		t.Fatal(err)
	}
	mustInTx(t, pool, db.Scope{OrgID: db.NewID(), AccountID: db.NewID(), Role: db.RoleStudent}, func(*dbq.Queries, pgx.Tx) error { return nil })
	_ = inTx(t, pool, db.Scope{OrgID: db.NewID()}, func(*dbq.Queries, pgx.Tx) error { return errors.New("rolled back") })
	var user string
	var org, acct *uuid.UUID
	var role *string
	if err := pool.QueryRow(ctx, "SELECT current_user, app_org_id(), app_account_id(), app_role()").
		Scan(&user, &org, &acct, &role); err != nil {
		t.Fatal(err)
	}
	if user != owner || org != nil || acct != nil || role != nil {
		t.Fatalf("after tx: user %s (owner %s) org %v account %v role %v", user, owner, org, acct, role)
	}
}

func seedAudit(q *dbq.Queries, org *uuid.UUID, action string) (dbq.AuditLog, error) {
	a := dbq.AuditLog{ID: db.NewID(), OrgID: org, Action: action}
	return a, q.InsertAudit(ctx, dbq.InsertAuditParams{ID: a.ID, OrgID: org, Action: action, Meta: []byte(`{"n":1}`)})
}

// The cross-tenant suite for the M0 org-scoped tables. Each later org-scoped
// table adds a case here (see testdb.CrossTenantCase).
func TestCrossTenant(t *testing.T) {
	type membership struct{ org, prof uuid.UUID }
	testdb.RunCrossTenant(t, []testdb.CrossTenantCase{
		{
			Name: "org_memberships",
			// A second professor of B, so A's professor's own-membership rule
			// does not apply.
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				p, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "other@b.test", DisplayName: "Other"})
				if err != nil {
					return nil, err
				}
				_, err = q.AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: b.Org.ID, ProfessorID: p.ID})
				return membership{b.Org.ID, p.ID}, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				m := h.(membership)
				rows, err := dbq.New(tx).ListOrgMemberships(ctx, m.org)
				return slices.ContainsFunc(rows, func(r dbq.OrgMembership) bool { return r.ProfessorID == m.prof }), err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				p, err := dbq.New(tx).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "new@b.test", DisplayName: "New"})
				if err != nil {
					return err
				}
				_, err = dbq.New(tx).AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: b.Org.ID, ProfessorID: p.ID})
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				m := h.(membership)
				return dbq.New(tx).SetOrgMembershipStatus(ctx, dbq.SetOrgMembershipStatusParams{Status: "disabled", OrgID: m.org, ProfessorID: m.prof})
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				m := h.(membership)
				return dbq.New(tx).DeleteOrgMembership(ctx, dbq.DeleteOrgMembershipParams{OrgID: m.org, ProfessorID: m.prof})
			},
		},
		{
			// Student accounts are org-scoped personal data. The org_id IS NULL
			// branch of the policy (professors, admins) is covered by
			// TestAccountsGlobalRowsReadableWithoutScope.
			Name: "accounts",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				return q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &b.Org.ID, Email: "student@b.test", DisplayName: "Student B"})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				_, err := dbq.New(tx).GetAccount(ctx, h.(dbq.Account).ID)
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				return err == nil, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := dbq.New(tx).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &b.Org.ID, Email: "forged@b.test", DisplayName: "Forged"})
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE accounts SET display_name = 'x' WHERE id = $1", h.(dbq.Account).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM accounts WHERE id = $1", h.(dbq.Account).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "audit_log",
			Seed: func(_ context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				return seedAudit(q, &b.Org.ID, "test.seed")
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				a := h.(dbq.AuditLog)
				rows, err := dbq.New(tx).ListOrgAudit(ctx, dbq.ListOrgAuditParams{OrgID: a.OrgID, Lim: 100})
				return slices.ContainsFunc(rows, func(r dbq.AuditLog) bool { return r.ID == a.ID }), err
			},
			Insert: func(_ context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := seedAudit(dbq.New(tx), &b.Org.ID, "test.forged")
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE audit_log SET action = 'x' WHERE id = $1", h.(dbq.AuditLog).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM audit_log WHERE id = $1", h.(dbq.AuditLog).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "invites",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				return seedInvite(ctx, q, b, "victim@b.test")
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				i := h.(dbq.Invite)
				rows, err := dbq.New(tx).ListInvites(ctx, dbq.ListInvitesParams{OrgID: i.OrgID})
				return slices.ContainsFunc(rows, func(r dbq.Invite) bool { return r.ID == i.ID }), err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := seedInvite(ctx, dbq.New(tx), b, "forged@b.test")
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE invites SET email = 'hijack@a.test' WHERE id = $1", h.(dbq.Invite).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM invites WHERE id = $1", h.(dbq.Invite).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "academic_years",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				return seedYear(ctx, q, b.Org.ID)
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				y := h.(dbq.AcademicYear)
				rows, err := dbq.New(tx).ListAcademicYears(ctx, y.OrgID)
				return slices.ContainsFunc(rows, func(r dbq.AcademicYear) bool { return r.ID == y.ID }), err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := seedYear(ctx, dbq.New(tx), b.Org.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE academic_years SET label = 'hijack' WHERE id = $1", h.(dbq.AcademicYear).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				return dbq.New(tx).DeleteAcademicYear(ctx, dbq.DeleteAcademicYearParams{ID: h.(dbq.AcademicYear).ID, OrgID: h.(dbq.AcademicYear).OrgID})
			},
		},
		{
			Name: "semesters",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				y, err := seedYear(ctx, q, b.Org.ID)
				if err != nil {
					return nil, err
				}
				return q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: b.Org.ID, YearID: y.ID, Label: "S1",
					StartsOn: date(2025, 9, 15), EndsOn: date(2026, 1, 31)})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				sem := h.(dbq.Semester)
				rows, err := dbq.New(tx).ListSemesters(ctx, sem.OrgID)
				return slices.ContainsFunc(rows, func(r dbq.Semester) bool { return r.ID == sem.ID }), err
			},
			// Under A's scope, a semester with B's org_id: the row-level
			// WITH CHECK refuses it before any foreign key is looked at.
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO semesters (id, org_id, year_id, label, starts_on, ends_on)
					VALUES ($1, $2, $3, 'Forged', '2025-10-01', '2025-10-31')`, db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE semesters SET label = 'hijack' WHERE id = $1", h.(dbq.Semester).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				sem := h.(dbq.Semester)
				return dbq.New(tx).DeleteSemester(ctx, dbq.DeleteSemesterParams{ID: sem.ID, OrgID: sem.OrgID, YearID: sem.YearID})
			},
		},
		{
			Name: "classes",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				return seedClass(ctx, q, b)
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				c := h.(dbq.Class)
				_, err := dbq.New(tx).GetClass(ctx, dbq.GetClassParams{ID: c.ID, OrgID: c.OrgID, OwnerID: c.OwnerID})
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				return err == nil, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				// The class row itself, into the victim's org: refused by RLS
				// (WITH CHECK runs before the foreign keys).
				_, err := tx.Exec(ctx, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code)
					VALUES ($1, $2, $3, $4, $5, 'x', $6)`, db.NewID(), b.Org.ID, db.NewID(), db.NewID(), b.Professor.ID, joinCode())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE classes SET title = 'hijack' WHERE id = $1", h.(dbq.Class).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM classes WHERE id = $1", h.(dbq.Class).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			// Notifications (M7-T01a): seeded for B's professor in B; the
			// own-account rule inside an org is in internal/notify.
			Name: "notifications",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				id := db.NewID()
				return id, q.InsertNotifications(ctx, dbq.InsertNotificationsParams{Ids: []uuid.UUID{id}, AccountIds: []uuid.UUID{b.Professor.ID},
					OrgID: b.Org.ID, Kind: "join.requested", Payload: []byte(`{}`)})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM notifications WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				return dbq.New(tx).InsertNotifications(ctx, dbq.InsertNotificationsParams{Ids: []uuid.UUID{db.NewID()}, AccountIds: []uuid.UUID{b.Professor.ID},
					OrgID: b.Org.ID, Kind: "join.requested", Payload: []byte(`{}`)})
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE notifications SET read_at = now() WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM notifications WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// Announcements (M7-T02a): org RLS; the owner and member filters
			// are in internal/announcements.
			Name: "announcements",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				c, err := seedClass(ctx, q, b)
				if err != nil {
					return nil, err
				}
				id := db.NewID()
				return id, q.CreateAnnouncement(ctx, dbq.CreateAnnouncementParams{ID: id, OrgID: b.Org.ID, ClassID: c.ID, AuthorID: b.Professor.ID,
					Title: "Annonce", PublishAt: time.Now()})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM announcements WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO announcements (id, org_id, class_id, author_id, title, publish_at) VALUES ($1, $2, $3, $4, 'Forged', now())`,
					db.NewID(), b.Org.ID, db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE announcements SET title = 'hijack' WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM announcements WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// Timetable slots (M7-T06a): org RLS; the owner filter is in
			// internal/attendance (timetable_skips has the same policy).
			Name: "timetable_slots",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				c, err := seedClass(ctx, q, b)
				if err != nil {
					return nil, err
				}
				x, err := q.CreateTimetableSlot(ctx, dbq.CreateTimetableSlotParams{ID: db.NewID(), OrgID: b.Org.ID, ClassID: c.ID, Weekday: 1,
					StartsLocal: pgtype.Time{Microseconds: 8 * 3600 * 1e6, Valid: true}, Minutes: 90, ActiveFrom: time.Now()})
				return x.ID, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM timetable_slots WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO timetable_slots (id, org_id, class_id, weekday, starts_local, minutes, active_from) VALUES ($1, $2, $3, 1, '08:00', 90, current_date)`,
					db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE timetable_slots SET room = 'hijack' WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM timetable_slots WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// Timetable skips (M7-T06a): org RLS like their slots.
			Name: "timetable_skips",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				c, err := seedClass(ctx, q, b)
				if err != nil {
					return nil, err
				}
				x, err := q.CreateTimetableSlot(ctx, dbq.CreateTimetableSlotParams{ID: db.NewID(), OrgID: b.Org.ID, ClassID: c.ID, Weekday: 1,
					StartsLocal: pgtype.Time{Microseconds: 8 * 3600 * 1e6, Valid: true}, Minutes: 90, ActiveFrom: time.Now()})
				if err != nil {
					return nil, err
				}
				return x, q.SkipTimetableOccurrence(ctx, dbq.SkipTimetableOccurrenceParams{SlotID: x.ID, OccursOn: time.Now(), OrgID: b.Org.ID, ClassID: c.ID})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM timetable_skips WHERE slot_id = $1", h.(dbq.TimetableSlot).ID).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				// Into the victim's org (refused by WITH CHECK before the foreign key).
				_, err := tx.Exec(ctx, `INSERT INTO timetable_skips (slot_id, occurs_on, org_id, class_id) VALUES ($1, current_date, $2, $3)`,
					db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE timetable_skips SET occurs_on = occurs_on + 1 WHERE slot_id = $1", h.(dbq.TimetableSlot).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM timetable_skips WHERE slot_id = $1", h.(dbq.TimetableSlot).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			// Absence alerts (M7-T07a): org RLS; the owner and member filters
			// are in the queries (internal/absence, attendance's mine).
			Name: "absence_alerts",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				m, _, err := seedMember(ctx, q, b)
				if err != nil {
					return nil, err
				}
				_, err = q.FireAbsenceAlerts(ctx, dbq.FireAbsenceAlertsParams{MemberIds: []uuid.UUID{m.ID}, Levels: []string{"limit"}, OrgID: m.OrgID,
					ClassID: m.ClassID, AccountIds: []uuid.UUID{m.AccountID}})
				return m, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				m := h.(dbq.ClassMember)
				rows, err := dbq.New(tx).ListAbsenceAlerts(ctx, dbq.ListAbsenceAlertsParams{ClassID: m.ClassID, OrgID: m.OrgID})
				return len(rows) == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				// Into the victim's org (refused by WITH CHECK before the foreign keys).
				_, err := tx.Exec(ctx, `INSERT INTO absence_alerts (member_id, level, org_id, class_id, account_id) VALUES ($1, 'limit', $2, $3, $4)`,
					db.NewID(), b.Org.ID, db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE absence_alerts SET at = now() WHERE member_id = $1", h.(dbq.ClassMember).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				m := h.(dbq.ClassMember)
				return dbq.New(tx).DeleteClassAbsenceAlerts(ctx, dbq.DeleteClassAbsenceAlertsParams{ClassID: m.ClassID, OrgID: m.OrgID})
			},
		},
		{
			// Office hours (UX12-T02s): org RLS, owner-only writes
			// (restrictive policies; TestOfficeHoursRLS in internal/calendar
			// covers the same org). The handle is the office hour's id.
			Name: "office_hours",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				id := db.NewID()
				err := q.CreateOfficeHour(ctx, dbq.CreateOfficeHourParams{ID: id, OrgID: b.Org.ID, OwnerID: b.Professor.ID, Room: "B12",
					FirstOn: date(2027, 1, 4), StartMinute: 600, EndMinute: 660})
				return id, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM office_hours WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				return dbq.New(tx).CreateOfficeHour(ctx, dbq.CreateOfficeHourParams{ID: db.NewID(), OrgID: b.Org.ID, OwnerID: b.Professor.ID, Room: "B12",
					FirstOn: date(2027, 1, 4), StartMinute: 600, EndMinute: 660})
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE office_hours SET room = 'X' WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM office_hours WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// Student presentations (PR-T01s): org RLS. The handle is the
			// presentation's id.
			Name: "presentations",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				c, err := seedClass(ctx, q, b)
				if err != nil {
					return nil, err
				}
				id := db.NewID()
				return id, q.CreatePresentation(ctx, dbq.CreatePresentationParams{ID: id, OrgID: b.Org.ID, ClassID: c.ID, Title: "Exposé"})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM presentations WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, "INSERT INTO presentations (id, org_id, class_id, title) VALUES ($1, $2, $3, 'x')", db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE presentations SET title = 'hijack' WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM presentations WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// Surveys (SV-T01s): org RLS, forced. The handle is the survey's id.
			Name: "surveys",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				c, err := seedClass(ctx, q, b)
				if err != nil {
					return nil, err
				}
				id := db.NewID()
				return id, q.CreateSurvey(ctx, dbq.CreateSurveyParams{ID: id, OrgID: b.Org.ID, ClassID: &c.ID, Title: "Avis", MaxResponses: 1,
					GroupIds: []uuid.UUID{}, Access: "signin", PublicPow: true})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM surveys WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, "INSERT INTO surveys (id, org_id, class_id, title) VALUES ($1, $2, $3, 'x')", db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE surveys SET title = 'hijack' WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM surveys WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// A survey's responses (SV-T01s): org RLS, forced. The handle is
			// the response's id.
			Name: "survey_responses",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				m, _, err := seedMember(ctx, q, b)
				if err != nil {
					return nil, err
				}
				sid, rid := db.NewID(), db.NewID()
				if err := q.CreateSurvey(ctx, dbq.CreateSurveyParams{ID: sid, OrgID: b.Org.ID, ClassID: &m.ClassID, Title: "Avis", MaxResponses: 1,
					GroupIds: []uuid.UUID{}, Access: "signin", PublicPow: true}); err != nil {
					return nil, err
				}
				return rid, q.CreateSurveyResponse(ctx, dbq.CreateSurveyResponseParams{ID: rid, SurveyID: sid, OrgID: b.Org.ID,
					Source: "class", MemberID: &m.ID})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM survey_responses WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, "INSERT INTO survey_responses (id, survey_id, org_id, class_id, source) VALUES ($1, $2, $3, $4, 'public')",
					db.NewID(), db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE survey_responses SET updated_at = now() WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM survey_responses WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// A survey's export recipes (SV-T05s): org RLS, forced. The
			// handle is the recipe's id.
			Name: "survey_recipes",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				m, _, err := seedMember(ctx, q, b)
				if err != nil {
					return nil, err
				}
				sid := db.NewID()
				if err := q.CreateSurvey(ctx, dbq.CreateSurveyParams{ID: sid, OrgID: b.Org.ID, ClassID: &m.ClassID, Title: "Avis", MaxResponses: 1,
					GroupIds: []uuid.UUID{}, Access: "signin", PublicPow: true}); err != nil {
					return nil, err
				}
				x, err := q.CreateSurveyRecipe(ctx, dbq.CreateSurveyRecipeParams{ID: db.NewID(), SurveyID: sid, OrgID: b.Org.ID,
					Name: "r", Recipe: []byte(`{}`)})
				return x.ID, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM survey_recipes WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, "INSERT INTO survey_recipes (id, survey_id, org_id, class_id, name, recipe) VALUES ($1, $2, $3, $4, 'x', '{}')",
					db.NewID(), db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE survey_recipes SET name = 'hijack' WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM survey_recipes WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// A global survey (SG-T01s): no class, owned by B's professor;
			// org RLS, forced. The handle is the survey's id.
			Name: "surveys (global)",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				return seedGlobalSurvey(ctx, q, b)
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM surveys WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO surveys (id, org_id, scope, owner_id, title, access, public_token, public_cap, anonymous, allow_draft)
					VALUES ($1, $2, 'global', $3, 'x', 'public', $4, 500, true, false)`, db.NewID(), b.Org.ID, b.Professor.ID, "crossTenantGlobalSurveyToken_0123456789")
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE surveys SET title = 'hijack' WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM surveys WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// A global survey's public response (SG-T01s): class_id NULL;
			// org RLS, forced. The handle is the response's id.
			Name: "survey_responses (global)",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				sid, err := seedGlobalSurvey(ctx, q, b)
				if err != nil {
					return nil, err
				}
				rid := db.NewID()
				return rid, q.CreateSurveyResponse(ctx, dbq.CreateSurveyResponseParams{ID: rid, SurveyID: sid, OrgID: b.Org.ID, Source: "public", DayOnly: true})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM survey_responses WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, "INSERT INTO survey_responses (id, survey_id, org_id, source) VALUES ($1, $2, $3, 'public')",
					db.NewID(), db.NewID(), b.Org.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE survey_responses SET updated_at = now() WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM survey_responses WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// A presentation's marks (PR-T01s): org RLS. The handle is the
			// marked member.
			Name: "presentation_marks",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				m, _, err := seedMember(ctx, q, b)
				if err != nil {
					return nil, err
				}
				pid, cid := db.NewID(), db.NewID()
				if err := q.CreatePresentation(ctx, dbq.CreatePresentationParams{ID: pid, OrgID: b.Org.ID, ClassID: m.ClassID, Title: "Exposé"}); err != nil {
					return nil, err
				}
				if _, err := q.AddPresentationAssignees(ctx, dbq.AddPresentationAssigneesParams{PresentationID: pid, ClassID: m.ClassID, OrgID: b.Org.ID,
					MemberIds: []uuid.UUID{m.ID}}); err != nil {
					return nil, err
				}
				if err := q.CreatePresentationCategory(ctx, dbq.CreatePresentationCategoryParams{ID: cid, PresentationID: pid, OrgID: b.Org.ID, ClassID: m.ClassID,
					Name: "Fond", MaxPoints: 10}); err != nil {
					return nil, err
				}
				if _, err := q.SetPresentationMark(ctx, dbq.SetPresentationMarkParams{Value: 7, MemberID: m.ID, CategoryID: cid, PresentationID: pid, OrgID: b.Org.ID}); err != nil {
					return nil, err
				}
				return m, nil
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM presentation_marks WHERE member_id = $1", h.(dbq.ClassMember).ID).Scan(&n)
				return n > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, "INSERT INTO presentation_marks (category_id, member_id, presentation_id, org_id, class_id, value) VALUES ($1, $2, $3, $4, $5, 1)",
					db.NewID(), db.NewID(), db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE presentation_marks SET value = 0 WHERE member_id = $1", h.(dbq.ClassMember).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM presentation_marks WHERE member_id = $1", h.(dbq.ClassMember).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			// Engagement settings (M11-T01a): org RLS, owner-only writes
			// (restrictive policies; TestDatabaseRefusesOthersWrites in
			// internal/engagement covers the same org).
			Name: "class_engagement",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				c, err := seedClass(ctx, q, b)
				if err != nil {
					return nil, err
				}
				return q.SaveClassEngagement(ctx, dbq.SaveClassEngagementParams{Enabled: true, Leaderboard: false, Rules: []byte(`{}`),
					UpdatedBy: b.Professor.ID, ClassID: c.ID, OrgID: c.OrgID})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				e := h.(dbq.ClassEngagement)
				_, err := dbq.New(tx).GetClassEngagement(ctx, dbq.GetClassEngagementParams{ClassID: e.ClassID, OrgID: e.OrgID})
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				return err == nil, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO class_engagement (class_id, org_id, rules, updated_by) VALUES ($1, $2, '{}', $3)`,
					db.NewID(), b.Org.ID, b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE class_engagement SET enabled = false WHERE class_id = $1", h.(dbq.ClassEngagement).ClassID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				// kourassa_app has no DELETE on class_engagement: 0 rows or a refusal.
				tag, err := tx.Exec(ctx, "DELETE FROM class_engagement WHERE class_id = $1", h.(dbq.ClassEngagement).ClassID)
				return tag.RowsAffected(), err
			},
		},
		{
			// Badges (M11-T02a): org RLS, a student's own only, inserted by
			// the sweep's scope only, deleted by the class's owner only, never
			// updated (TestBadgeDatabaseRules in internal/engagement covers
			// the same org).
			Name: "member_badges",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				m, _, err := seedMember(ctx, q, b)
				if err != nil {
					return nil, err
				}
				if _, err := q.SaveClassEngagement(ctx, dbq.SaveClassEngagementParams{Enabled: true, Rules: []byte(`{}`),
					UpdatedBy: b.Professor.ID, ClassID: m.ClassID, OrgID: m.OrgID}); err != nil {
					return nil, err
				}
				got, err := q.AwardBadges(ctx, dbq.AwardBadgesParams{Now: time.Now(), Badges: []string{"reader"}, MemberID: m.ID, ClassID: m.ClassID, OrgID: m.OrgID})
				if err == nil && len(got) != 1 {
					err = errors.New("the badge was not seeded")
				}
				return m, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				m := h.(dbq.ClassMember)
				rows, err := dbq.New(tx).ClassBadges(ctx, dbq.ClassBadgesParams{ClassID: m.ClassID, OrgID: m.OrgID})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO member_badges (member_id, class_id, org_id, badge) VALUES ($1, $2, $3, 'reader')`,
					db.NewID(), db.NewID(), b.Org.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				// kourassa_app has no UPDATE on member_badges: 0 rows or a refusal.
				tag, err := tx.Exec(ctx, "UPDATE member_badges SET earned_at = now() WHERE member_id = $1", h.(dbq.ClassMember).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM member_badges WHERE member_id = $1", h.(dbq.ClassMember).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			// Risk settings (M11-T03a): org RLS, owner-only reads and writes
			// (restrictive policies; TestRiskDatabaseRules in internal/risk
			// covers the same org).
			Name: "class_risk",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				c, err := seedClass(ctx, q, b)
				if err != nil {
					return nil, err
				}
				return q.SaveClassRisk(ctx, dbq.SaveClassRiskParams{Enabled: true, Rules: []byte(`{}`), UpdatedBy: b.Professor.ID, ClassID: c.ID, OrgID: c.OrgID})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				x := h.(dbq.ClassRisk)
				_, err := dbq.New(tx).GetClassRisk(ctx, dbq.GetClassRiskParams{ClassID: x.ClassID, OrgID: x.OrgID})
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				return err == nil, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO class_risk (class_id, org_id, rules, updated_by) VALUES ($1, $2, '{}', $3)`,
					db.NewID(), b.Org.ID, b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE class_risk SET enabled = false WHERE class_id = $1", h.(dbq.ClassRisk).ClassID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				// kourassa_app has no DELETE on class_risk: 0 rows or a refusal.
				tag, err := tx.Exec(ctx, "DELETE FROM class_risk WHERE class_id = $1", h.(dbq.ClassRisk).ClassID)
				return tag.RowsAffected(), err
			},
		},
		{
			// Risk snoozes (M11-T03a): org RLS, the class's owner only for
			// every command (TestRiskDatabaseRules covers the same org).
			Name: "member_flag_snoozes",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				m, _, err := seedMember(ctx, q, b)
				if err != nil {
					return nil, err
				}
				_, err = q.SaveRiskSnooze(ctx, dbq.SaveRiskSnoozeParams{Rule: "absences", Until: time.Now().Add(time.Hour), SnoozedBy: b.Professor.ID,
					MemberID: m.ID, ClassID: m.ClassID, OrgID: m.OrgID})
				return m, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				m := h.(dbq.ClassMember)
				rows, err := dbq.New(tx).ClassRiskSnoozes(ctx, dbq.ClassRiskSnoozesParams{ClassID: m.ClassID, OrgID: m.OrgID, Now: time.Now()})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO member_flag_snoozes (member_id, class_id, org_id, rule, until, snoozed_by) VALUES ($1, $2, $3, 'grades', now(), $4)`,
					db.NewID(), db.NewID(), b.Org.ID, b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE member_flag_snoozes SET until = now() WHERE member_id = $1", h.(dbq.ClassMember).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM member_flag_snoozes WHERE member_id = $1", h.(dbq.ClassMember).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			// Chat channels (M8-T01a): org RLS; the owner and member filters
			// are in internal/chat's queries.
			Name: "chat_channels",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				c, err := seedClass(ctx, q, b)
				if err != nil {
					return nil, err
				}
				id := db.NewID()
				return id, q.EnsureClassChannel(ctx, dbq.EnsureClassChannelParams{ID: id, OrgID: b.Org.ID, ClassID: &c.ID})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM chat_channels WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO chat_channels (id, org_id, class_id, kind) VALUES ($1, $2, $3, 'class')`, db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE chat_channels SET last_message_id = id WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM chat_channels WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// Chat messages (M8-T01a): org RLS like their channels.
			Name: "chat_messages",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				c, err := seedClass(ctx, q, b)
				if err != nil {
					return nil, err
				}
				ch := db.NewID()
				if err := q.EnsureClassChannel(ctx, dbq.EnsureClassChannelParams{ID: ch, OrgID: b.Org.ID, ClassID: &c.ID}); err != nil {
					return nil, err
				}
				id := db.NewID()
				_, err = q.InsertChatMessage(ctx, dbq.InsertChatMessageParams{ID: id, OrgID: b.Org.ID, ClassID: &c.ID, ChannelID: ch,
					SenderID: &b.Professor.ID, ClientID: "seed", Body: "Bonjour"})
				return id, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM chat_messages WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				// Into the victim's org (refused by WITH CHECK before the foreign keys).
				_, err := tx.Exec(ctx, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body) VALUES ($1, $2, $3, $4, $5, 'forged', 'Forged')`,
					db.NewID(), b.Org.ID, db.NewID(), db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE chat_messages SET body = 'hijack' WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM chat_messages WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// Chat reports (M8-T04a): org RLS; the owner and reporter
			// filters are in internal/chat's queries.
			Name: "chat_reports",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				c, err := seedClass(ctx, q, b)
				if err != nil {
					return nil, err
				}
				ch := db.NewID()
				if err := q.EnsureClassChannel(ctx, dbq.EnsureClassChannelParams{ID: ch, OrgID: b.Org.ID, ClassID: &c.ID}); err != nil {
					return nil, err
				}
				m := db.NewID()
				if _, err := q.InsertChatMessage(ctx, dbq.InsertChatMessageParams{ID: m, OrgID: b.Org.ID, ClassID: &c.ID, ChannelID: ch,
					SenderID: &b.Professor.ID, ClientID: "seed", Body: "Bonjour"}); err != nil {
					return nil, err
				}
				id := db.NewID()
				_, err = q.InsertChatReport(ctx, dbq.InsertChatReportParams{ID: id, OrgID: b.Org.ID, ClassID: c.ID, MessageID: m, ReporterID: b.Professor.ID})
				return id, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM chat_reports WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				// Into the victim's org (refused by WITH CHECK before the foreign keys).
				_, err := tx.Exec(ctx, `INSERT INTO chat_reports (id, org_id, class_id, message_id, reporter_id) VALUES ($1, $2, $3, $4, $5)`,
					db.NewID(), b.Org.ID, db.NewID(), db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE chat_reports SET handled_at = now() WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM chat_reports WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// Chat reactions (UX3-T01s): org RLS; the reactor's own row is the handler's.
			Name: "chat_reactions",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				c, err := seedClass(ctx, q, b)
				if err != nil {
					return nil, err
				}
				ch := db.NewID()
				if err := q.EnsureClassChannel(ctx, dbq.EnsureClassChannelParams{ID: ch, OrgID: b.Org.ID, ClassID: &c.ID}); err != nil {
					return nil, err
				}
				m := db.NewID()
				if _, err := q.InsertChatMessage(ctx, dbq.InsertChatMessageParams{ID: m, OrgID: b.Org.ID, ClassID: &c.ID, ChannelID: ch,
					SenderID: &b.Professor.ID, ClientID: "seed", Body: "Bonjour"}); err != nil {
					return nil, err
				}
				_, err = q.AddChatReaction(ctx, dbq.AddChatReactionParams{MessageID: m, AccountID: b.Professor.ID, Emoji: "👍", OrgID: b.Org.ID})
				return m, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM chat_reactions WHERE message_id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				// Into the victim's org (refused by WITH CHECK before the foreign keys).
				_, err := tx.Exec(ctx, `INSERT INTO chat_reactions (message_id, account_id, emoji, org_id, class_id, channel_id) VALUES ($1, $2, '👍', $3, $4, $5)`,
					db.NewID(), b.Professor.ID, b.Org.ID, db.NewID(), db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				// No column is granted for UPDATE: refused outright, or no row visible.
				tag, err := tx.Exec(ctx, "UPDATE chat_reactions SET emoji = 'x' WHERE message_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM chat_reactions WHERE message_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// Chat pins (UX3-T01s): org RLS; the owner check is the handler's.
			Name: "chat_pins",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				c, err := seedClass(ctx, q, b)
				if err != nil {
					return nil, err
				}
				ch := db.NewID()
				if err := q.EnsureClassChannel(ctx, dbq.EnsureClassChannelParams{ID: ch, OrgID: b.Org.ID, ClassID: &c.ID}); err != nil {
					return nil, err
				}
				m := db.NewID()
				if _, err := q.InsertChatMessage(ctx, dbq.InsertChatMessageParams{ID: m, OrgID: b.Org.ID, ClassID: &c.ID, ChannelID: ch,
					SenderID: &b.Professor.ID, ClientID: "seed", Body: "Bonjour"}); err != nil {
					return nil, err
				}
				_, err = q.AddChatPin(ctx, dbq.AddChatPinParams{MessageID: m, OrgID: b.Org.ID, ClassID: c.ID, ChannelID: ch, PinnedBy: &b.Professor.ID})
				return m, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM chat_pins WHERE message_id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				// Into the victim's org (refused by WITH CHECK before the foreign keys).
				_, err := tx.Exec(ctx, `INSERT INTO chat_pins (message_id, org_id, class_id, channel_id, pinned_by) VALUES ($1, $2, $3, $4, $5)`,
					db.NewID(), b.Org.ID, db.NewID(), db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE chat_pins SET pinned_at = now() WHERE message_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM chat_pins WHERE message_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// Chat answers (UX3-T01s): org RLS; the owner check is the handler's.
			Name: "chat_answers",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				c, err := seedClass(ctx, q, b)
				if err != nil {
					return nil, err
				}
				ch := db.NewID()
				if err := q.EnsureClassChannel(ctx, dbq.EnsureClassChannelParams{ID: ch, OrgID: b.Org.ID, ClassID: &c.ID}); err != nil {
					return nil, err
				}
				m := db.NewID()
				if _, err := q.InsertChatMessage(ctx, dbq.InsertChatMessageParams{ID: m, OrgID: b.Org.ID, ClassID: &c.ID, ChannelID: ch,
					SenderID: &b.Professor.ID, ClientID: "seed", Body: "Bonjour"}); err != nil {
					return nil, err
				}
				r := db.NewID()
				if _, err := q.InsertChatMessage(ctx, dbq.InsertChatMessageParams{ID: r, OrgID: b.Org.ID, ClassID: &c.ID, ChannelID: ch,
					SenderID: &b.Professor.ID, ClientID: "seed-reply", Body: "Reponse", ReplyToID: &m}); err != nil {
					return nil, err
				}
				err = q.AddChatAnswer(ctx, dbq.AddChatAnswerParams{QuestionID: m, MessageID: r, OrgID: b.Org.ID, ClassID: c.ID, ChannelID: ch, MarkedBy: &b.Professor.ID})
				return m, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM chat_answers WHERE question_id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				// Into the victim's org (refused by WITH CHECK before the foreign keys).
				_, err := tx.Exec(ctx, `INSERT INTO chat_answers (question_id, message_id, org_id, class_id, channel_id, marked_by) VALUES ($1, $2, $3, $4, $5, $6)`,
					db.NewID(), db.NewID(), b.Org.ID, db.NewID(), db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE chat_answers SET marked_at = now() WHERE question_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM chat_answers WHERE question_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// Chat read marks (M8-T05a): org RLS; the reader filter is in
			// internal/chat's queries.
			Name: "chat_reads",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				c, err := seedClass(ctx, q, b)
				if err != nil {
					return nil, err
				}
				ch := db.NewID()
				if err := q.EnsureClassChannel(ctx, dbq.EnsureClassChannelParams{ID: ch, OrgID: b.Org.ID, ClassID: &c.ID}); err != nil {
					return nil, err
				}
				m := db.NewID()
				if _, err := q.InsertChatMessage(ctx, dbq.InsertChatMessageParams{ID: m, OrgID: b.Org.ID, ClassID: &c.ID, ChannelID: ch,
					SenderID: &b.Professor.ID, ClientID: "seed", Body: "Bonjour"}); err != nil {
					return nil, err
				}
				_, err = q.AdvanceChatRead(ctx, dbq.AdvanceChatReadParams{ChannelID: ch, AccountID: b.Professor.ID, OrgID: b.Org.ID, ClassID: &c.ID, LastReadID: m})
				return ch, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM chat_reads WHERE channel_id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				// Into the victim's org (refused by WITH CHECK before the foreign keys).
				_, err := tx.Exec(ctx, `INSERT INTO chat_reads (channel_id, account_id, org_id, class_id, last_read_id) VALUES ($1, $2, $3, $4, $5)`,
					db.NewID(), b.Professor.ID, b.Org.ID, db.NewID(), db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE chat_reads SET updated_at = now() WHERE channel_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM chat_reads WHERE channel_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// AI org keys (M9-T01a): org RLS; written by the platform admin
			// in the org's scope.
			Name: "org_ai_keys",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				k, err := q.UpsertOrgAIKey(ctx, dbq.UpsertOrgAIKeyParams{ID: db.NewID(), OrgID: b.Org.ID, Provider: "openai", Model: "m",
					Ciphertext: make([]byte, 32), Nonce: make([]byte, 12), KeyVersion: 1, Last4: "abcd"})
				return k.ID, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM org_ai_keys WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO org_ai_keys (id, org_id, provider, model, ciphertext, nonce, key_version, last4)
					VALUES ($1, $2, 'gemini', 'm', $3, $4, 1, 'abcd')`, db.NewID(), b.Org.ID, make([]byte, 32), make([]byte, 12))
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE org_ai_keys SET label = 'x' WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM org_ai_keys WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "class_groups",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				return seedGroup(ctx, q, b)
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				g := h.(dbq.ClassGroup)
				rows, err := dbq.New(tx).ListClassGroups(ctx, dbq.ListClassGroupsParams{OrgID: g.OrgID, ClassID: g.ClassID})
				return slices.ContainsFunc(rows, func(r dbq.ListClassGroupsRow) bool { return r.ID == g.ID }), err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $2, $3, 'td', 'Forged')`,
					db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE class_groups SET name = 'hijack' WHERE id = $1", h.(dbq.ClassGroup).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM class_groups WHERE id = $1", h.(dbq.ClassGroup).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "class_members",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				m, _, err := seedMember(ctx, q, b)
				return m, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				m := h.(dbq.ClassMember)
				rows, err := dbq.New(tx).ListClassMembers(ctx, dbq.ListClassMembersParams{OrgID: m.OrgID, ClassID: m.ClassID, Status: m.Status, Lim: 100})
				return slices.ContainsFunc(rows, func(r dbq.ListClassMembersRow) bool { return r.ID == m.ID }), err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id) VALUES ($1, $2, $3, $4)`,
					db.NewID(), b.Org.ID, db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE class_members SET status = 'removed' WHERE id = $1", h.(dbq.ClassMember).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				// kourassa_app has no DELETE on class_members: 0 rows or a refusal.
				tag, err := tx.Exec(ctx, "DELETE FROM class_members WHERE id = $1", h.(dbq.ClassMember).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "student_profiles",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				st, err := seedStudent(ctx, q, b, "profile@b.test")
				if err != nil {
					return nil, err
				}
				return st, q.EnsureStudentProfile(ctx, dbq.EnsureStudentProfileParams{AccountID: st.ID, OrgID: b.Org.ID})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM student_profiles WHERE account_id = $1", h.(dbq.Account).ID).Scan(&n)
				return n > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, "INSERT INTO student_profiles (account_id, org_id) VALUES ($1, $2)", db.NewID(), b.Org.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE student_profiles SET institutional_id = 'X1' WHERE account_id = $1", h.(dbq.Account).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM student_profiles WHERE account_id = $1", h.(dbq.Account).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "identity_reviews",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				st, err := seedStudent(ctx, q, b, "review@b.test")
				if err != nil {
					return nil, err
				}
				id := "B2"
				return q.UpsertIdentityReview(ctx, dbq.UpsertIdentityReviewParams{ID: db.NewID(), OrgID: b.Org.ID, AccountID: st.ID, OldInstitutionalID: "B1", NewInstitutionalID: &id})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM identity_reviews WHERE id = $1", h.(dbq.IdentityReview).ID).Scan(&n)
				return n > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, "INSERT INTO identity_reviews (id, org_id, account_id, old_institutional_id) VALUES ($1, $2, $3, 'A1')", db.NewID(), b.Org.ID, b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE identity_reviews SET status = 'rejected' WHERE id = $1", h.(dbq.IdentityReview).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM identity_reviews WHERE id = $1", h.(dbq.IdentityReview).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "institutional_email_codes",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				st, err := seedStudent(ctx, q, b, "code@b.test")
				if err != nil {
					return nil, err
				}
				return st, q.CreateInstitutionalEmailCode(ctx, dbq.CreateInstitutionalEmailCodeParams{ID: db.NewID(), OrgID: b.Org.ID, AccountID: st.ID,
					Email: "x@uni.test", CodeHash: []byte{1}, ExpiresAt: time.Now().Add(time.Hour)})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM institutional_email_codes WHERE account_id = $1", h.(dbq.Account).ID).Scan(&n)
				return n > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, "INSERT INTO institutional_email_codes (id, org_id, account_id, email, code_hash, expires_at) VALUES ($1, $2, $3, 'x@b.test', '\\x01', now())",
					db.NewID(), b.Org.ID, b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE institutional_email_codes SET attempts = 9 WHERE account_id = $1", h.(dbq.Account).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM institutional_email_codes WHERE account_id = $1", h.(dbq.Account).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "member_groups",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				m, g, err := seedMember(ctx, q, b)
				if err != nil {
					return nil, err
				}
				_, err = q.MoveMembersToGroup(ctx, dbq.MoveMembersToGroupParams{GroupID: g.ID, Kind: g.Kind, OrgID: m.OrgID, ClassID: m.ClassID, Ids: []uuid.UUID{m.ID}})
				return m, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM member_groups WHERE member_id = $1", h.(dbq.ClassMember).ID).Scan(&n)
				return n > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $3, $4, 'td')`,
					db.NewID(), db.NewID(), db.NewID(), b.Org.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE member_groups SET group_id = group_id WHERE member_id = $1", h.(dbq.ClassMember).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM member_groups WHERE member_id = $1", h.(dbq.ClassMember).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "roster_imports",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				return seedRosterImport(ctx, q, b)
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				i := h.(dbq.RosterImport)
				_, err := dbq.New(tx).GetRosterImport(ctx, dbq.GetRosterImportParams{ID: i.ID, OrgID: i.OrgID, ClassID: i.ClassID})
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				return err == nil, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO roster_imports (id, org_id, class_id, file_id, created_by, headers, rows)
					VALUES ($1, $2, $3, $4, $5, '[]', '[]')`, db.NewID(), b.Org.ID, db.NewID(), db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE roster_imports SET state = 'discarded' WHERE id = $1", h.(dbq.RosterImport).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM roster_imports WHERE id = $1", h.(dbq.RosterImport).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "roster_entries",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				g, err := seedGroup(ctx, q, b)
				if err != nil {
					return nil, err
				}
				id, name := "R"+g.ID.String()[:8], "Victim Entry"
				if err := q.CreateRosterEntry(ctx, dbq.CreateRosterEntryParams{ID: db.NewID(), OrgID: b.Org.ID, ClassID: g.ClassID, InstitutionalID: &id, Name: name, GroupIds: []uuid.UUID{g.ID}}); err != nil {
					return nil, err
				}
				return g, nil
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				g := h.(dbq.ClassGroup)
				rows, err := dbq.New(tx).ListRosterEntries(ctx, dbq.ListRosterEntriesParams{OrgID: g.OrgID, ClassID: g.ClassID, Lim: 10})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO roster_entries (id, org_id, class_id, institutional_id, name) VALUES ($1, $2, $3, 'X1', 'Forged')`,
					db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE roster_entries SET name = 'hijack' WHERE class_id = $1", h.(dbq.ClassGroup).ClassID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM roster_entries WHERE class_id = $1", h.(dbq.ClassGroup).ClassID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "attendance_sessions",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				x, _, err := seedAttendance(ctx, q, b)
				return x, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				x := h.(dbq.AttendanceSession)
				rows, err := dbq.New(tx).ListCurrentAttendanceSessions(ctx, dbq.ListCurrentAttendanceSessionsParams{OrgID: x.OrgID, ClassID: x.ClassID, StaleBefore: time.Now().Add(-24 * time.Hour)})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by)
					VALUES ($1, $2, $3, 'open', now(), now() + interval '1 hour', 10, decode(repeat('00', 32), 'hex'), $4)`, db.NewID(), b.Org.ID, db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE attendance_sessions SET ends_at = ends_at + interval '1 hour' WHERE id = $1", h.(dbq.AttendanceSession).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM attendance_sessions WHERE id = $1", h.(dbq.AttendanceSession).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "attendance_records",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				x, _, err := seedAttendance(ctx, q, b)
				if err != nil {
					return nil, err
				}
				// Closing writes the member's absent record.
				_, err = q.CloseAttendanceSession(ctx, dbq.CloseAttendanceSessionParams{Now: time.Now(), ID: x.ID, OrgID: x.OrgID})
				if err != nil {
					return nil, err
				}
				_, err = q.WriteAbsentRecords(ctx, dbq.WriteAbsentRecordsParams{SessionID: x.ID, OrgID: x.OrgID, ClassID: x.ClassID, GroupID: x.GroupID})
				return x, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				x := h.(dbq.AttendanceSession)
				rows, err := dbq.New(tx).CountAttendanceRecords(ctx, dbq.CountAttendanceRecordsParams{OrgID: x.OrgID, SessionID: x.ID})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source) VALUES ($1, $2, $3, $4, 'present', 'manual')`,
					db.NewID(), db.NewID(), db.NewID(), b.Org.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE attendance_records SET status = 'present' WHERE session_id = $1", h.(dbq.AttendanceSession).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				// kourassa_app has no DELETE on attendance_records: 0 rows or a refusal.
				tag, err := tx.Exec(ctx, "DELETE FROM attendance_records WHERE session_id = $1", h.(dbq.AttendanceSession).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "participation_marks",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				x, m, err := seedAttendance(ctx, q, b)
				if err != nil {
					return nil, err
				}
				return q.CreateParticipationMark(ctx, dbq.CreateParticipationMarkParams{ID: db.NewID(), OrgID: m.OrgID, ClassID: m.ClassID, MemberID: m.ID,
					SessionID: &x.ID, Value: 1, CreatedBy: b.Professor.ID})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				m := h.(dbq.ParticipationMark)
				rows, err := dbq.New(tx).ParticipationTotals(ctx, dbq.ParticipationTotalsParams{OrgID: m.OrgID, ClassID: m.ClassID})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO participation_marks (id, org_id, class_id, member_id, value, created_by) VALUES ($1, $2, $3, $4, 1, $5)`,
					db.NewID(), b.Org.ID, db.NewID(), db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				// kourassa_app has no UPDATE on participation_marks: 0 rows or a refusal.
				tag, err := tx.Exec(ctx, "UPDATE participation_marks SET value = -1 WHERE id = $1", h.(dbq.ParticipationMark).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM participation_marks WHERE id = $1", h.(dbq.ParticipationMark).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "member_notes",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				m, _, err := seedMember(ctx, q, b)
				if err != nil {
					return nil, err
				}
				return q.UpsertMemberNote(ctx, dbq.UpsertMemberNoteParams{MemberID: m.ID, OrgID: m.OrgID, ClassID: m.ClassID, Body: "note", UpdatedBy: b.Professor.ID})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				n := h.(dbq.MemberNote)
				_, err := dbq.New(tx).GetMemberNote(ctx, dbq.GetMemberNoteParams{MemberID: n.MemberID, OrgID: n.OrgID, ClassID: n.ClassID})
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				return err == nil, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO member_notes (member_id, org_id, class_id, body, updated_by) VALUES ($1, $2, $3, 'x', $4)`,
					db.NewID(), b.Org.ID, db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE member_notes SET body = 'y' WHERE member_id = $1", h.(dbq.MemberNote).MemberID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM member_notes WHERE member_id = $1", h.(dbq.MemberNote).MemberID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "absence_justifications",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				x, m, err := seedAttendance(ctx, q, b)
				if err != nil {
					return nil, err
				}
				if _, err := q.CheckIn(ctx, dbq.CheckInParams{SessionID: x.ID, MemberID: m.ID, ClassID: m.ClassID, OrgID: m.OrgID, Status: "late", Source: "manual"}); err != nil {
					return nil, err
				}
				note := "x"
				return q.CreateJustification(ctx, dbq.CreateJustificationParams{ID: db.NewID(), OrgID: m.OrgID, ClassID: m.ClassID, SessionID: x.ID, MemberID: m.ID, Note: &note})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				j := h.(dbq.AbsenceJustification)
				rows, err := dbq.New(tx).ListJustifications(ctx, dbq.ListJustificationsParams{OrgID: j.OrgID, ClassID: j.ClassID})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO absence_justifications (id, org_id, class_id, session_id, member_id, note) VALUES ($1, $2, $3, $4, $5, 'x')`,
					db.NewID(), b.Org.ID, db.NewID(), db.NewID(), db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE absence_justifications SET status = 'rejected', decided_at = now() WHERE id = $1", h.(dbq.AbsenceJustification).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				// kourassa_app has no DELETE on absence_justifications: 0 rows or a refusal.
				tag, err := tx.Exec(ctx, "DELETE FROM absence_justifications WHERE id = $1", h.(dbq.AbsenceJustification).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "feedback",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				return q.CreateFeedback(ctx, dbq.CreateFeedbackParams{ID: db.NewID(), OrgID: b.Org.ID, AccountID: b.Professor.ID, Page: "/p", Body: "x"})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM feedback WHERE id = $1", h.(dbq.Feedback).ID).Scan(&n)
				return n > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := dbq.New(tx).CreateFeedback(ctx, dbq.CreateFeedbackParams{ID: db.NewID(), OrgID: b.Org.ID, AccountID: b.Professor.ID, Page: "/p", Body: "x"})
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE feedback SET handled_at = now(), handled_by = account_id WHERE id = $1", h.(dbq.Feedback).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				// kourassa_app has no DELETE on feedback: 0 rows or a refusal.
				tag, err := tx.Exec(ctx, "DELETE FROM feedback WHERE id = $1", h.(dbq.Feedback).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "files (org)",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				return seedOrgFile(ctx, q, b)
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				f := h.(dbq.File)
				_, err := dbq.New(tx).GetOrgFile(ctx, dbq.GetOrgFileParams{ID: f.ID, OrgID: f.OrgID})
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				return err == nil, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := seedOrgFile(ctx, dbq.New(tx), b)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE files SET ref_count = ref_count + 1 WHERE id = $1", h.(dbq.File).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM files WHERE id = $1", h.(dbq.File).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "projects",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				return q.CreateProject(ctx, dbq.CreateProjectParams{
					ID: db.NewID(), OrgID: b.Org.ID, SupervisorID: b.Professor.ID, Title: "PFE", Kind: "pfe",
				})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				p := h.(dbq.Project)
				_, err := dbq.New(tx).GetProject(ctx, dbq.GetProjectParams{ID: p.ID, OrgID: p.OrgID, SupervisorID: p.SupervisorID})
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				return err == nil, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO projects (id, org_id, supervisor_id, title, kind) VALUES ($1, $2, $3, 'x', 'pfe')`,
					db.NewID(), b.Org.ID, b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE projects SET title = 'hijack' WHERE id = $1", h.(dbq.Project).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM projects WHERE id = $1", h.(dbq.Project).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "project_students",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				p, err := q.CreateProject(ctx, dbq.CreateProjectParams{
					ID: db.NewID(), OrgID: b.Org.ID, SupervisorID: b.Professor.ID, Title: "Stage", Kind: "internship",
				})
				if err != nil {
					return nil, err
				}
				st, err := seedStudent(ctx, q, b, "proj-"+p.ID.String()+"@test")
				if err != nil {
					return nil, err
				}
				return q.LinkProjectStudent(ctx, dbq.LinkProjectStudentParams{ProjectID: p.ID, OrgID: b.Org.ID, AccountID: st.ID})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				ps := h.(dbq.ProjectStudent)
				return dbq.New(tx).IsStudentLinkedToProject(ctx, dbq.IsStudentLinkedToProjectParams{
					ProjectID: ps.ProjectID, OrgID: ps.OrgID, AccountID: ps.AccountID,
				})
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO project_students (project_id, org_id, account_id) VALUES ($1, $2, $3)`,
					db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				ps := h.(dbq.ProjectStudent)
				tag, err := tx.Exec(ctx, "DELETE FROM project_students WHERE project_id = $1 AND account_id = $2", ps.ProjectID, ps.AccountID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "project_milestones",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				p, err := q.CreateProject(ctx, dbq.CreateProjectParams{
					ID: db.NewID(), OrgID: b.Org.ID, SupervisorID: b.Professor.ID, Title: "Milestone Proj", Kind: "pfe",
				})
				if err != nil {
					return nil, err
				}
				return q.CreateProjectMilestone(ctx, dbq.CreateProjectMilestoneParams{
					ID: db.NewID(), OrgID: b.Org.ID, ProjectID: p.ID, Title: "M1", Position: 0, CreatedBy: b.Professor.ID,
				})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				m := h.(dbq.ProjectMilestone)
				rows, err := dbq.New(tx).ListProjectMilestones(ctx, dbq.ListProjectMilestonesParams{
					ProjectID: m.ProjectID, OrgID: m.OrgID, Lim: 100,
				})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO project_milestones (id, org_id, project_id, title, position, created_by) VALUES ($1, $2, $3, 'x', 0, $4)`,
					db.NewID(), b.Org.ID, db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE project_milestones SET title = 'hijack' WHERE id = $1", h.(dbq.ProjectMilestone).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM project_milestones WHERE id = $1", h.(dbq.ProjectMilestone).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "project_meetings",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				p, err := q.CreateProject(ctx, dbq.CreateProjectParams{
					ID: db.NewID(), OrgID: b.Org.ID, SupervisorID: b.Professor.ID, Title: "Meeting Proj", Kind: "pfe",
				})
				if err != nil {
					return nil, err
				}
				return q.CreateProjectMeeting(ctx, dbq.CreateProjectMeetingParams{
					ID: db.NewID(), OrgID: b.Org.ID, ProjectID: p.ID, Title: "Kickoff", ScheduledAt: time.Now().UTC(), CreatedBy: b.Professor.ID,
				})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				m := h.(dbq.ProjectMeeting)
				rows, err := dbq.New(tx).ListProjectMeetings(ctx, dbq.ListProjectMeetingsParams{
					ProjectID: m.ProjectID, OrgID: m.OrgID, Lim: 200,
				})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO project_meetings (id, org_id, project_id, title, scheduled_at, created_by) VALUES ($1, $2, $3, 'x', now(), $4)`,
					db.NewID(), b.Org.ID, db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE project_meetings SET title = 'hijack' WHERE id = $1", h.(dbq.ProjectMeeting).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM project_meetings WHERE id = $1", h.(dbq.ProjectMeeting).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "project_reports",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				p, err := q.CreateProject(ctx, dbq.CreateProjectParams{
					ID: db.NewID(), OrgID: b.Org.ID, SupervisorID: b.Professor.ID, Title: "Report Proj", Kind: "pfe",
				})
				if err != nil {
					return nil, err
				}
				return q.CreateProjectReport(ctx, dbq.CreateProjectReportParams{
					ID: db.NewID(), OrgID: b.Org.ID, ProjectID: p.ID, Rev: 1, NoteMd: "v1", SubmittedBy: b.Professor.ID,
				})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				r := h.(dbq.ProjectReport)
				rows, err := dbq.New(tx).ListProjectReports(ctx, dbq.ListProjectReportsParams{
					ProjectID: r.ProjectID, OrgID: r.OrgID, Lim: 50,
				})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO project_reports (id, org_id, project_id, rev, submitted_by) VALUES ($1, $2, $3, 1, $4)`,
					db.NewID(), b.Org.ID, db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				return 0, nil
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				return 0, nil
			},
		},
		{
			Name: "project_report_files",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				p, err := q.CreateProject(ctx, dbq.CreateProjectParams{
					ID: db.NewID(), OrgID: b.Org.ID, SupervisorID: b.Professor.ID, Title: "Report File Proj", Kind: "pfe",
				})
				if err != nil {
					return nil, err
				}
				rep, err := q.CreateProjectReport(ctx, dbq.CreateProjectReportParams{
					ID: db.NewID(), OrgID: b.Org.ID, ProjectID: p.ID, Rev: 1, NoteMd: "v1", SubmittedBy: b.Professor.ID,
				})
				if err != nil {
					return nil, err
				}
				f, err := seedOrgFile(ctx, q, b)
				if err != nil {
					return nil, err
				}
				if err := q.AddProjectReportFile(ctx, dbq.AddProjectReportFileParams{
					ReportID: rep.ID, FileID: f.ID, OrgID: b.Org.ID, ProjectID: p.ID, Position: 0,
				}); err != nil {
					return nil, err
				}
				return rep, nil
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				r := h.(dbq.ProjectReport)
				rows, err := dbq.New(tx).ListProjectReportFilesBatch(ctx, dbq.ListProjectReportFilesBatchParams{
					OrgID: r.OrgID, ReportIds: []uuid.UUID{r.ID},
				})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO project_report_files (report_id, file_id, org_id, project_id, position) VALUES ($1, $2, $3, $4, 0)`,
					db.NewID(), db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				return 0, nil
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				return 0, nil
			},
		},
		{
			Name: "project_report_feedback",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				p, err := q.CreateProject(ctx, dbq.CreateProjectParams{
					ID: db.NewID(), OrgID: b.Org.ID, SupervisorID: b.Professor.ID, Title: "Report Feedback Proj", Kind: "pfe",
				})
				if err != nil {
					return nil, err
				}
				rep, err := q.CreateProjectReport(ctx, dbq.CreateProjectReportParams{
					ID: db.NewID(), OrgID: b.Org.ID, ProjectID: p.ID, Rev: 1, NoteMd: "v1", SubmittedBy: b.Professor.ID,
				})
				if err != nil {
					return nil, err
				}
				return q.CreateProjectReportFeedback(ctx, dbq.CreateProjectReportFeedbackParams{
					ID: db.NewID(), OrgID: b.Org.ID, ProjectID: p.ID, ReportID: rep.ID, AuthorID: b.Professor.ID, Status: "commented", CommentMd: "Looks good",
				})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				fb := h.(dbq.ProjectReportFeedback)
				rows, err := dbq.New(tx).ListProjectReportFeedbackBatch(ctx, dbq.ListProjectReportFeedbackBatchParams{
					OrgID: fb.OrgID, ReportIds: []uuid.UUID{fb.ReportID},
				})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO project_report_feedback (id, org_id, project_id, report_id, author_id, status, comment_md) VALUES ($1, $2, $3, $4, $5, 'commented', 'x')`,
					db.NewID(), b.Org.ID, db.NewID(), db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				return 0, nil
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				return 0, nil
			},
		},
		{
			Name: "phd_records",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				st, err := seedStudent(ctx, q, b, "phd-"+b.Org.ID.String()+"@test")
				if err != nil {
					return nil, err
				}
				return q.CreatePhdRecord(ctx, dbq.CreatePhdRecordParams{
					ID: db.NewID(), OrgID: b.Org.ID, SupervisorID: b.Professor.ID, StudentID: st.ID,
					Title: "Thesis", EnrollmentYear: 2025,
				})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				p := h.(dbq.PhdRecord)
				_, err := dbq.New(tx).GetPhdRecordForProfessor(ctx, dbq.GetPhdRecordForProfessorParams{
					ID: p.ID, OrgID: p.OrgID, ProfessorID: p.SupervisorID,
				})
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				return err == nil, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO phd_records (id, org_id, supervisor_id, student_id, title, enrollment_year) VALUES ($1, $2, $3, $4, 'x', 2025)`,
					db.NewID(), b.Org.ID, b.Professor.ID, b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE phd_records SET title = 'hijack' WHERE id = $1", h.(dbq.PhdRecord).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM phd_records WHERE id = $1", h.(dbq.PhdRecord).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "phd_cosupervisors",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				st, err := seedStudent(ctx, q, b, "phd-co-"+b.Org.ID.String()+"@test")
				if err != nil {
					return nil, err
				}
				rec, err := q.CreatePhdRecord(ctx, dbq.CreatePhdRecordParams{
					ID: db.NewID(), OrgID: b.Org.ID, SupervisorID: b.Professor.ID, StudentID: st.ID,
					Title: "Thesis Co", EnrollmentYear: 2025,
				})
				if err != nil {
					return nil, err
				}
				co, err := q.CreateAccount(ctx, dbq.CreateAccountParams{
					ID: db.NewID(), Kind: "professor", Email: "co-" + rec.ID.String() + "@test", DisplayName: "Co",
				})
				if err != nil {
					return nil, err
				}
				if _, err := q.AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: b.Org.ID, ProfessorID: co.ID}); err != nil {
					return nil, err
				}
				return q.AddPhdCosupervisor(ctx, dbq.AddPhdCosupervisorParams{
					PhdID: rec.ID, OrgID: b.Org.ID, ProfessorID: co.ID,
				})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				pc := h.(dbq.PhdCosupervisor)
				return dbq.New(tx).IsPhdCosupervisor(ctx, dbq.IsPhdCosupervisorParams{
					PhdID: pc.PhdID, OrgID: pc.OrgID, ProfessorID: pc.ProfessorID,
				})
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO phd_cosupervisors (phd_id, org_id, professor_id) VALUES ($1, $2, $3)`,
					db.NewID(), b.Org.ID, b.Professor.ID)
				return err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				pc := h.(dbq.PhdCosupervisor)
				tag, err := tx.Exec(ctx, "DELETE FROM phd_cosupervisors WHERE phd_id = $1 AND professor_id = $2", pc.PhdID, pc.ProfessorID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "phd_comments",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				st, err := seedStudent(ctx, q, b, "phd-cm-"+b.Org.ID.String()+"@test")
				if err != nil {
					return nil, err
				}
				rec, err := q.CreatePhdRecord(ctx, dbq.CreatePhdRecordParams{
					ID: db.NewID(), OrgID: b.Org.ID, SupervisorID: b.Professor.ID, StudentID: st.ID,
					Title: "Thesis Cm", EnrollmentYear: 2025,
				})
				if err != nil {
					return nil, err
				}
				return q.CreatePhdComment(ctx, dbq.CreatePhdCommentParams{
					ID: db.NewID(), OrgID: b.Org.ID, PhdID: rec.ID, AuthorID: b.Professor.ID, TargetKind: "record", BodyMd: "Note",
				})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				c := h.(dbq.PhdComment)
				rows, err := dbq.New(tx).ListPhdComments(ctx, dbq.ListPhdCommentsParams{
					PhdID: c.PhdID, OrgID: c.OrgID, Lim: 50,
				})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO phd_comments (id, org_id, phd_id, author_id, body_md) VALUES ($1, $2, $3, $4, 'x')`,
					db.NewID(), b.Org.ID, db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				return 0, nil
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				return 0, nil
			},
		},
		{
			Name: "phd_stages",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				st, err := seedStudent(ctx, q, b, "phd-st-"+b.Org.ID.String()+"@test")
				if err != nil {
					return nil, err
				}
				rec, err := q.CreatePhdRecord(ctx, dbq.CreatePhdRecordParams{
					ID: db.NewID(), OrgID: b.Org.ID, SupervisorID: b.Professor.ID, StudentID: st.ID,
					Title: "Thesis St", EnrollmentYear: 2025,
				})
				if err != nil {
					return nil, err
				}
				return q.CreatePhdStage(ctx, dbq.CreatePhdStageParams{
					ID: db.NewID(), OrgID: b.Org.ID, PhdID: rec.ID, Title: "S1", Position: 0, CreatedBy: b.Professor.ID,
				})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				s := h.(dbq.PhdStage)
				rows, err := dbq.New(tx).ListPhdStages(ctx, dbq.ListPhdStagesParams{
					PhdID: s.PhdID, OrgID: s.OrgID, Lim: 100,
				})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO phd_stages (id, org_id, phd_id, title, position, created_by) VALUES ($1, $2, $3, 'x', 0, $4)`,
					db.NewID(), b.Org.ID, db.NewID(), b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE phd_stages SET title = 'hijack' WHERE id = $1", h.(dbq.PhdStage).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM phd_stages WHERE id = $1", h.(dbq.PhdStage).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "phd_yearly_reports",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				st, err := seedStudent(ctx, q, b, "phd-yr-"+b.Org.ID.String()+"@test")
				if err != nil {
					return nil, err
				}
				rec, err := q.CreatePhdRecord(ctx, dbq.CreatePhdRecordParams{
					ID: db.NewID(), OrgID: b.Org.ID, SupervisorID: b.Professor.ID, StudentID: st.ID,
					Title: "Thesis Yr", EnrollmentYear: 2025,
				})
				if err != nil {
					return nil, err
				}
				return q.CreatePhdYearlyReport(ctx, dbq.CreatePhdYearlyReportParams{
					ID: db.NewID(), OrgID: b.Org.ID, PhdID: rec.ID, YearLabel: "2025-2026", SummaryMd: "progress",
				})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				r := h.(dbq.PhdYearlyReport)
				rows, err := dbq.New(tx).ListPhdYearlyReports(ctx, dbq.ListPhdYearlyReportsParams{
					PhdID: r.PhdID, OrgID: r.OrgID, Lim: 20,
				})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO phd_yearly_reports (id, org_id, phd_id, year_label, summary_md) VALUES ($1, $2, $3, '2025-2026', 'x')`,
					db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE phd_yearly_reports SET summary_md = 'hijack' WHERE id = $1", h.(dbq.PhdYearlyReport).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				// No DELETE grant for kourassa_app: reports go with their PhD record.
				return 0, nil
			},
		},
		{
			Name: "phd_yearly_report_files",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				st, err := seedStudent(ctx, q, b, "phd-yrf-"+b.Org.ID.String()+"@test")
				if err != nil {
					return nil, err
				}
				rec, err := q.CreatePhdRecord(ctx, dbq.CreatePhdRecordParams{
					ID: db.NewID(), OrgID: b.Org.ID, SupervisorID: b.Professor.ID, StudentID: st.ID,
					Title: "Thesis Yrf", EnrollmentYear: 2025,
				})
				if err != nil {
					return nil, err
				}
				rep, err := q.CreatePhdYearlyReport(ctx, dbq.CreatePhdYearlyReportParams{
					ID: db.NewID(), OrgID: b.Org.ID, PhdID: rec.ID, YearLabel: "2025-2026", SummaryMd: "progress",
				})
				if err != nil {
					return nil, err
				}
				f, err := seedOrgFile(ctx, q, b)
				if err != nil {
					return nil, err
				}
				if err := q.AddPhdYearlyReportFile(ctx, dbq.AddPhdYearlyReportFileParams{
					ReportID: rep.ID, FileID: f.ID, OrgID: b.Org.ID, PhdID: rec.ID, Position: 0,
				}); err != nil {
					return nil, err
				}
				return rep, nil
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				r := h.(dbq.PhdYearlyReport)
				rows, err := dbq.New(tx).ListPhdYearlyReportFilesBatch(ctx, dbq.ListPhdYearlyReportFilesBatchParams{
					OrgID: r.OrgID, ReportIds: []uuid.UUID{r.ID},
				})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO phd_yearly_report_files (report_id, file_id, org_id, phd_id, position) VALUES ($1, $2, $3, $4, 0)`,
					db.NewID(), db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				// No UPDATE grant: a revision deletes and re-adds the links.
				return 0, nil
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM phd_yearly_report_files WHERE report_id = $1", h.(dbq.PhdYearlyReport).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			// DR-T01s, kept in the schema though withdrawn (DR-T03s): B's
			// professor asked; A's professor neither sees it nor writes one in
			// B (the restrictive policy also keeps a professor to their own
			// rows inside an org).
			Name: "student_data_requests",
			SeedRaw: func(ctx context.Context, owner dbq.DBTX, b testdb.Tenant) (any, error) {
				st, err := seedStudent(ctx, dbq.New(owner), b, "dr-"+b.Org.ID.String()+"@test")
				if err != nil {
					return nil, err
				}
				id := db.NewID()
				_, err = owner.Exec(ctx, `INSERT INTO student_data_requests (id, org_id, student_id, requested_by, kind, reason) VALUES ($1, $2, $3, $4, 'export', 'r')`,
					id, b.Org.ID, st.ID, b.Professor.ID)
				return id, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM student_data_requests WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				st, err := seedStudent(ctx, dbq.New(tx), b, "dr-x-"+b.Org.ID.String()+"@test")
				if err != nil {
					return err
				}
				_, err = tx.Exec(ctx, `INSERT INTO student_data_requests (id, org_id, student_id, requested_by, kind, reason) VALUES ($1, $2, $3, $4, 'export', 'r')`,
					db.NewID(), b.Org.ID, st.ID, b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE student_data_requests SET updated_at = now() WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "phd_deliverables",
			Seed: func(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (any, error) {
				st, err := seedStudent(ctx, q, b, "phd-dl-"+b.Org.ID.String()+"@test")
				if err != nil {
					return nil, err
				}
				rec, err := q.CreatePhdRecord(ctx, dbq.CreatePhdRecordParams{
					ID: db.NewID(), OrgID: b.Org.ID, SupervisorID: b.Professor.ID, StudentID: st.ID,
					Title: "Thesis Dl", EnrollmentYear: 2025,
				})
				if err != nil {
					return nil, err
				}
				return q.CreatePhdDeliverable(ctx, dbq.CreatePhdDeliverableParams{
					ID: db.NewID(), OrgID: b.Org.ID, PhdID: rec.ID, Kind: "journal", Title: "Paper",
					Status: "draft", CreatedByRole: "supervisor",
				})
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				d := h.(dbq.PhdDeliverable)
				rows, err := dbq.New(tx).ListPhdDeliverables(ctx, dbq.ListPhdDeliverablesParams{
					PhdID: d.PhdID, OrgID: d.OrgID, Lim: 100,
				})
				return len(rows) > 0, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO phd_deliverables (id, org_id, phd_id, kind, title, created_by_role) VALUES ($1, $2, $3, 'journal', 'x', 'student')`,
					db.NewID(), b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE phd_deliverables SET title = 'hijack' WHERE id = $1", h.(dbq.PhdDeliverable).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM phd_deliverables WHERE id = $1", h.(dbq.PhdDeliverable).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			// MCP-T01: grants are the professor's own (account_id), not the
			// org's: A's professor neither sees nor writes B's professor's.
			Name: "mcp_grants",
			SeedRaw: func(ctx context.Context, owner dbq.DBTX, b testdb.Tenant) (any, error) {
				return seedMcpGrant(ctx, owner, b)
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				g := h.(dbq.McpGrant)
				rows, err := dbq.New(tx).ListMyMcpGrants(ctx, g.AccountID)
				return slices.ContainsFunc(rows, func(r dbq.ListMyMcpGrantsRow) bool { return r.ID == g.ID }), err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := seedMcpGrant(ctx, tx, b)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE mcp_grants SET scopes = ARRAY['kourassa.read','kourassa.write'] WHERE id = $1", h.(dbq.McpGrant).ID)
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM mcp_grants WHERE id = $1", h.(dbq.McpGrant).ID)
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "mcp_limit_overrides",
			SeedRaw: func(ctx context.Context, owner dbq.DBTX, b testdb.Tenant) (any, error) {
				_, err := owner.Exec(ctx, "INSERT INTO mcp_limit_overrides (account_id, calls_per_day) VALUES ($1, 5)", b.Professor.ID)
				return b.Professor.ID, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				_, err := dbq.New(tx).GetMcpLimitOverride(ctx, h.(uuid.UUID))
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				return err == nil, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, "INSERT INTO mcp_limit_overrides (account_id, calls_per_day) VALUES ($1, 1000000)", b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE mcp_limit_overrides SET calls_per_day = 1000000 WHERE account_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM mcp_limit_overrides WHERE account_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "mcp_usage",
			SeedRaw: func(ctx context.Context, owner dbq.DBTX, b testdb.Tenant) (any, error) {
				_, err := owner.Exec(ctx, "INSERT INTO mcp_usage (account_id, bucket, window_start, count) VALUES ($1, 'day', '2026-01-01', 3)", b.Professor.ID)
				return b.Professor.ID, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM mcp_usage WHERE account_id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, "INSERT INTO mcp_usage (account_id, bucket, window_start, count) VALUES ($1, 'minute', '2026-01-01', 999)", b.Professor.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE mcp_usage SET count = 0 WHERE account_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM mcp_usage WHERE account_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			Name: "mcp_usage_daily",
			SeedRaw: func(ctx context.Context, owner dbq.DBTX, b testdb.Tenant) (any, error) {
				_, err := owner.Exec(ctx, "INSERT INTO mcp_usage_daily (account_id, org_id, day, provider_id, tool, calls) VALUES ($1, $2, '2026-01-01', $3, 'list_classes', 3)",
					b.Professor.ID, b.Org.ID, db.NewID())
				return b.Professor.ID, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM mcp_usage_daily WHERE account_id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, "INSERT INTO mcp_usage_daily (account_id, org_id, day, provider_id, tool) VALUES ($1, $2, '2026-01-02', $3, 'x')",
					b.Professor.ID, b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE mcp_usage_daily SET calls = 0 WHERE account_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM mcp_usage_daily WHERE account_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// MCP-T03: the hourly usage of the admin's load chart.
			Name: "mcp_usage_hourly",
			SeedRaw: func(ctx context.Context, owner dbq.DBTX, b testdb.Tenant) (any, error) {
				_, err := owner.Exec(ctx, "INSERT INTO mcp_usage_hourly (account_id, org_id, provider_id, hour, calls) VALUES ($1, $2, $3, '2026-01-01 10:00Z', 3)",
					b.Professor.ID, b.Org.ID, db.NewID())
				return b.Professor.ID, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM mcp_usage_hourly WHERE account_id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, "INSERT INTO mcp_usage_hourly (account_id, org_id, provider_id, hour) VALUES ($1, $2, $3, '2026-01-02 10:00Z')",
					b.Professor.ID, b.Org.ID, db.NewID())
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE mcp_usage_hourly SET calls = 0 WHERE account_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM mcp_usage_hourly WHERE account_id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// MCP-T02: an export's file is its professor's own (account_id).
			Name: "mcp_files",
			SeedRaw: func(ctx context.Context, owner dbq.DBTX, b testdb.Tenant) (any, error) {
				g, err := seedMcpGrant(ctx, owner, b)
				if err != nil {
					return nil, err
				}
				id := db.NewID()
				_, err = owner.Exec(ctx, `INSERT INTO mcp_files (id, token_hash, grant_id, account_id, org_id, tool, filename, content_type, body, expires_at)
					VALUES ($1::uuid, sha256(convert_to($1::uuid::text, 'UTF8')), $2, $3, $4, 'export_gradebook', 'notes.xlsx', 'application/octet-stream', '\x00', now() + interval '10 minutes')`,
					id, g.ID, b.Professor.ID, b.Org.ID)
				return id, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM mcp_files WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				id := db.NewID()
				_, err := tx.Exec(ctx, `INSERT INTO mcp_files (id, token_hash, grant_id, account_id, org_id, tool, filename, content_type, body, expires_at)
					VALUES ($1::uuid, sha256(convert_to($1::uuid::text, 'UTF8')), $1::uuid, $2, $3, 'x', 'x', 'x', '\x00', now())`, id, b.Professor.ID, b.Org.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE mcp_files SET used_at = now() WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM mcp_files WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// MCP-T05: a write's confirmation is its professor's own
			// (account_id).
			Name: "mcp_confirmations",
			SeedRaw: func(ctx context.Context, owner dbq.DBTX, b testdb.Tenant) (any, error) {
				g, err := seedMcpGrant(ctx, owner, b)
				if err != nil {
					return nil, err
				}
				id := db.NewID()
				_, err = owner.Exec(ctx, `INSERT INTO mcp_confirmations (id, token_hash, grant_id, account_id, org_id, tool, args_sha256, channel, preview, expires_at)
					VALUES ($1::uuid, sha256(convert_to($1::uuid::text, 'UTF8')), $2, $3, $4, 'class_archive', sha256('x'), 'token', '{}', now() + interval '5 minutes')`,
					id, g.ID, b.Professor.ID, b.Org.ID)
				return id, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM mcp_confirmations WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				id := db.NewID()
				_, err := tx.Exec(ctx, `INSERT INTO mcp_confirmations (id, token_hash, grant_id, account_id, org_id, tool, args_sha256, channel, preview, expires_at)
					VALUES ($1::uuid, sha256(convert_to($1::uuid::text, 'UTF8')), $1::uuid, $2, $3, 'x', sha256('x'), 'token', '{}', now())`, id, b.Professor.ID, b.Org.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE mcp_confirmations SET used_at = now() WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM mcp_confirmations WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
		{
			// MCP-T07: a task is its professor's own (account_id).
			Name: "mcp_tasks",
			SeedRaw: func(ctx context.Context, owner dbq.DBTX, b testdb.Tenant) (any, error) {
				g, err := seedMcpGrant(ctx, owner, b)
				if err != nil {
					return nil, err
				}
				id := db.NewID()
				_, err = owner.Exec(ctx, `INSERT INTO mcp_tasks (id, grant_id, account_id, org_id, client_id, protocol_version, tool, args, args_sha256, locale, ttl_ms, expires_at)
					VALUES ($1, $2, $3, $4, 'kc_rls_client', '2026-07-28', 'export_gradebook', '{}', sha256('x'), 'fr', 3600000, now() + interval '1 hour')`,
					id, g.ID, b.Professor.ID, b.Org.ID)
				return id, err
			},
			Read: func(ctx context.Context, tx pgx.Tx, h any) (bool, error) {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM mcp_tasks WHERE id = $1", h.(uuid.UUID)).Scan(&n)
				return n == 1, err
			},
			Insert: func(ctx context.Context, tx pgx.Tx, b testdb.Tenant) error {
				_, err := tx.Exec(ctx, `INSERT INTO mcp_tasks (id, grant_id, account_id, org_id, client_id, protocol_version, tool, args, args_sha256, locale, ttl_ms, expires_at)
					VALUES ($1, $1, $2, $3, 'x', '2026-07-28', 'x', '{}', sha256('x'), 'fr', 3600000, now())`, db.NewID(), b.Professor.ID, b.Org.ID)
				return err
			},
			Update: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "UPDATE mcp_tasks SET status = 'cancelled' WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
			Delete: func(ctx context.Context, tx pgx.Tx, h any) (int64, error) {
				tag, err := tx.Exec(ctx, "DELETE FROM mcp_tasks WHERE id = $1", h.(uuid.UUID))
				return tag.RowsAffected(), err
			},
		},
	})
}

// seedMcpGrant gives tn's professor a grant to a new DCR client of the
// seeded Claude provider.
func seedMcpGrant(ctx context.Context, q dbq.DBTX, tn testdb.Tenant) (dbq.McpGrant, error) {
	claude := uuid.MustParse("01940000-0000-7000-8000-000000000001")
	if _, err := q.Exec(ctx, `INSERT INTO oauth_clients (client_id, kind, name, redirect_uris, application_type, provider_id)
		VALUES ('kc_rls_client', 'dcr', 'RLS', ARRAY['https://claude.ai/cb'], 'web', $1) ON CONFLICT DO NOTHING`, claude); err != nil {
		return dbq.McpGrant{}, err
	}
	return dbq.New(q).CreateMcpGrant(ctx, dbq.CreateMcpGrantParams{ID: db.NewID(), AccountID: tn.Professor.ID, OrgID: tn.Org.ID,
		ClientID: "kc_rls_client", ProviderID: claude, Scopes: []string{"kourassa.read"}})
}

// The alerts are the platform admin's: a professor's call may insert its
// own (or a global) alert but reads, changes and deletes none.
func TestMcpAlertsPolicies(t *testing.T) {
	pool := testdb.New(t)
	a, b := testdb.NewTenant(t, pool, "alerts-a"), testdb.NewTenant(t, pool, "alerts-b")
	ctx := context.Background()
	insert := func(tx pgx.Tx, acct *uuid.UUID, kind string) error {
		_, err := tx.Exec(ctx, `INSERT INTO mcp_alerts (id, account_id, kind, limit_name, limit_value, window_start) VALUES ($1, $2, $3, 'day', 10, '2026-01-01')`,
			db.NewID(), acct, kind)
		return err
	}
	mustInTx(t, pool, a.Scope(), func(_ *dbq.Queries, tx pgx.Tx) error {
		if err := insert(tx, &a.Professor.ID, "reached"); err != nil {
			return err
		}
		return insert(tx, nil, "global_capacity")
	})
	if err := inTx(t, pool, a.Scope(), func(_ *dbq.Queries, tx pgx.Tx) error { return insert(tx, &b.Professor.ID, "reached") }); !testdb.IsPermissionDenied(err) {
		t.Errorf("A's professor inserts B's alert: %v", err)
	}
	mustInTx(t, pool, a.Scope(), func(_ *dbq.Queries, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM mcp_alerts").Scan(&n); err != nil || n != 0 {
			t.Errorf("a professor reads %d alerts (%v)", n, err)
		}
		tag, err := tx.Exec(ctx, "UPDATE mcp_alerts SET read_at = now()")
		if err != nil || tag.RowsAffected() != 0 {
			t.Errorf("a professor marks %d alerts read (%v)", tag.RowsAffected(), err)
		}
		return nil
	})
	mustInTx(t, pool, db.Scope{AccountID: db.NewID(), Role: db.RolePlatformAdmin}, func(_ *dbq.Queries, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM mcp_alerts").Scan(&n); err != nil || n != 2 {
			t.Errorf("the admin reads %d alerts (%v)", n, err)
		}
		return nil
	})
}

// The MCP providers, their matches and the settings: every scope reads
// them (the OAuth endpoints run with none); only the platform admin writes.
func TestMcpPlatformConfigPolicies(t *testing.T) {
	pool := testdb.New(t)
	tn := testdb.NewTenant(t, pool, "mcp-config")
	ctx := context.Background()
	claude := "01940000-0000-7000-8000-000000000001"
	for _, s := range []db.Scope{{}, tn.Scope(), {AccountID: tn.Professor.ID, Role: db.RoleProfessor}, {AccountID: db.NewID(), Role: db.RoleStudent}} {
		mustInTx(t, pool, s, func(_ *dbq.Queries, tx pgx.Tx) error {
			for _, tbl := range []string{"mcp_providers", "mcp_provider_matches", "mcp_settings"} {
				var n int
				if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+tbl).Scan(&n); err != nil || n == 0 {
					t.Errorf("scope %+v reads %d %s rows (%v)", s, n, tbl, err)
				}
			}
			for name, sql := range map[string]string{
				"update provider": "UPDATE mcp_providers SET enabled = false",
				"delete match":    "DELETE FROM mcp_provider_matches",
				"update settings": "UPDATE mcp_settings SET enabled = false",
			} {
				if tag, err := tx.Exec(ctx, sql); err != nil || tag.RowsAffected() != 0 {
					t.Errorf("scope %+v %s: %d rows (%v)", s, name, tag.RowsAffected(), err)
				}
			}
			return nil
		})
		for name, sql := range map[string]string{
			"insert provider": "INSERT INTO mcp_providers (id, name, enabled) VALUES (gen_random_uuid(), 'Rogue', true)",
			"insert match":    "INSERT INTO mcp_provider_matches (provider_id, match_kind, match_value) VALUES ('" + claude + "', 'cimd_host', 'rogue.example')",
		} {
			if err := inTx(t, pool, s, func(_ *dbq.Queries, tx pgx.Tx) error { _, err := tx.Exec(ctx, sql); return err }); !testdb.IsPermissionDenied(err) {
				t.Errorf("scope %+v %s: %v", s, name, err)
			}
		}
	}
	mustInTx(t, pool, db.Scope{AccountID: db.NewID(), Role: db.RolePlatformAdmin}, func(_ *dbq.Queries, tx pgx.Tx) error {
		id := db.NewID()
		for _, sql := range []string{
			"INSERT INTO mcp_providers (id, name, enabled) VALUES ('" + id.String() + "', 'Admin made', false)",
			"INSERT INTO mcp_provider_matches (provider_id, match_kind, match_value) VALUES ('" + id.String() + "', 'cimd_host', 'admin.example')",
			"UPDATE mcp_providers SET enabled = true WHERE id = '" + id.String() + "'",
			"UPDATE mcp_settings SET enabled = false",
			"DELETE FROM mcp_provider_matches WHERE provider_id = '" + id.String() + "'",
			"DELETE FROM mcp_providers WHERE id = '" + id.String() + "'",
		} {
			if tag, err := tx.Exec(ctx, sql); err != nil || tag.RowsAffected() != 1 {
				t.Errorf("admin %q: %d rows (%v)", sql, tag.RowsAffected(), err)
			}
		}
		return nil
	})
}

func seedOrgFile(ctx context.Context, q *dbq.Queries, tn testdb.Tenant) (dbq.File, error) {
	id := db.NewID()
	return q.CreateFile(ctx, dbq.CreateFileParams{ID: id, OwnerKind: "org", OrgID: &tn.Org.ID, OwnerID: tn.Professor.ID,
		Purpose: "org_logo", ObjectKey: "orgs/" + tn.Org.ID.String() + "/" + id.String(), Name: "logo.png", Mime: "image/png", Size: 10})
}

func seedProfessorFile(ctx context.Context, q *dbq.Queries, prof uuid.UUID) (dbq.File, error) {
	id := db.NewID()
	return q.CreateFile(ctx, dbq.CreateFileParams{ID: id, OwnerKind: "professor", OwnerID: prof,
		Purpose: "course_item", ObjectKey: "professors/" + prof.String() + "/" + id.String(), Name: "notes.pdf", Mime: "application/pdf", Size: 10})
}

// Professor files (org_id NULL) are the owner's only, in any org scope; the
// platform admin reads every file (usage) but writes only in an org scope.
// Only ref_count and uploaded_at can change.
func TestFilesPolicies(t *testing.T) {
	pool := testdb.New(t)
	a, b := testdb.NewTenant(t, pool, "files-a"), testdb.NewTenant(t, pool, "files-b")
	owner := dbq.New(pool)
	pf, err := seedProfessorFile(ctx, owner, a.Professor.ID)
	if err != nil {
		t.Fatal(err)
	}
	of, err := seedOrgFile(ctx, owner, b)
	if err != nil {
		t.Fatal(err)
	}
	visible := func(s db.Scope, id uuid.UUID) bool {
		t.Helper()
		var n int
		mustInTx(t, pool, s, func(_ *dbq.Queries, tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM files WHERE id = $1", id).Scan(&n)
		})
		return n == 1
	}
	if !visible(a.Scope(), pf.ID) || !visible(db.Scope{AccountID: a.Professor.ID, Role: db.RoleProfessor}, pf.ID) {
		t.Error("the owner does not see their file")
	}
	if visible(b.Scope(), pf.ID) || visible(db.Scope{OrgID: a.Org.ID, AccountID: db.NewID(), Role: db.RoleStudent}, pf.ID) {
		t.Error("another account sees a professor's file")
	}
	admin := db.Scope{AccountID: db.NewID(), Role: db.RolePlatformAdmin}
	if !visible(admin, pf.ID) || !visible(admin, of.ID) {
		t.Error("the platform admin does not see every file")
	}
	// The admin read clause grants no writes: without the org scope, no row.
	err = inTx(t, pool, admin, func(q *dbq.Queries, tx pgx.Tx) error {
		_, err := seedOrgFile(ctx, q, b)
		return err
	})
	if !testdb.IsPermissionDenied(err) {
		t.Errorf("admin insert without org scope: %v", err)
	}
	mustInTx(t, pool, admin, func(_ *dbq.Queries, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE files SET ref_count = 1 WHERE id = $1", of.ID)
		if err == nil && tag.RowsAffected() != 0 {
			t.Error("admin updated a file outside an org scope")
		}
		return err
	})
	err = inTx(t, pool, b.Scope(), func(_ *dbq.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE files SET object_key = 'x' WHERE id = $1", of.ID)
		return err
	})
	if !testdb.IsPermissionDenied(err) {
		t.Errorf("update of object_key: %v, want a permission error", err)
	}
}

func seedInvite(ctx context.Context, q *dbq.Queries, tn testdb.Tenant, email string) (dbq.Invite, error) {
	return q.CreateInvite(ctx, dbq.CreateInviteParams{ID: db.NewID(), OrgID: tn.Org.ID, Email: email, Locale: "fr",
		TokenHash: []byte(db.NewID().String()), ExpiresAt: time.Now().Add(time.Hour), InvitedBy: tn.Professor.ID})
}

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func seedYear(ctx context.Context, q *dbq.Queries, org uuid.UUID) (dbq.AcademicYear, error) {
	return q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "2025-2026",
		StartsOn: date(2025, 9, 1), EndsOn: date(2026, 8, 31)})
}

// RLS on/off parity: queries that carry their own org filter return the same
// rows as the owner (RLS bypassed) and as the request role in that org's
// scope, and the request role without the filter sees exactly the same set.
func TestRLSParity(t *testing.T) {
	pool := testdb.New(t)
	a, b := testdb.NewTenant(t, pool, "parity-a"), testdb.NewTenant(t, pool, "parity-b")
	owner := dbq.New(pool)
	for _, tn := range []testdb.Tenant{a, b} {
		for _, act := range []string{"x.one", "x.two"} {
			if _, err := seedAudit(owner, &tn.Org.ID, act); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := seedAudit(owner, nil, "platform.event"); err != nil {
		t.Fatal(err)
	}
	yearOf := map[uuid.UUID]uuid.UUID{}
	for _, tn := range []testdb.Tenant{a, b} {
		y, err := seedYear(ctx, owner, tn.Org.ID)
		if err != nil {
			t.Fatal(err)
		}
		yearOf[tn.Org.ID] = y.ID
		if _, err := seedInvite(ctx, owner, tn, "parity@"+tn.Org.Slug+".test"); err != nil {
			t.Fatal(err)
		}
		if _, err := owner.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: tn.Org.ID, YearID: y.ID, Label: "S1",
			StartsOn: date(2025, 9, 15), EndsOn: date(2026, 1, 31)}); err != nil {
			t.Fatal(err)
		}
		if _, err := seedMcpGrant(ctx, pool, tn); err != nil {
			t.Fatal(err)
		}
	}

	type query struct {
		name string
		run  func(q dbq.DBTX) ([]string, error)
	}
	ids := func(q dbq.DBTX, sql string, args ...any) ([]string, error) {
		rows, err := q.Query(ctx, sql, args...)
		if err != nil {
			return nil, err
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		slices.Sort(got)
		return got, err
	}
	for _, tn := range []testdb.Tenant{a, b} {
		queries := []query{
			{"memberships (sqlc)", func(q dbq.DBTX) ([]string, error) {
				rows, err := dbq.New(q).ListOrgMemberships(ctx, tn.Org.ID)
				var out []string
				for _, r := range rows {
					out = append(out, r.OrgID.String()+"/"+r.ProfessorID.String())
				}
				return out, err
			}},
			{"audit (sqlc)", func(q dbq.DBTX) ([]string, error) {
				rows, err := dbq.New(q).ListOrgAudit(ctx, dbq.ListOrgAuditParams{OrgID: &tn.Org.ID, Lim: 100})
				var out []string
				for _, r := range rows {
					out = append(out, r.ID.String())
				}
				slices.Sort(out)
				return out, err
			}},
			{"audit (filtered)", func(q dbq.DBTX) ([]string, error) {
				return ids(q, "SELECT id::text FROM audit_log WHERE org_id = $1", tn.Org.ID)
			}},
			{"invites (sqlc)", func(q dbq.DBTX) ([]string, error) {
				rows, err := dbq.New(q).ListInvites(ctx, dbq.ListInvitesParams{OrgID: tn.Org.ID})
				var out []string
				for _, r := range rows {
					out = append(out, r.ID.String())
				}
				return out, err
			}},
			{"academic years (sqlc)", func(q dbq.DBTX) ([]string, error) {
				rows, err := dbq.New(q).ListAcademicYears(ctx, tn.Org.ID)
				var out []string
				for _, r := range rows {
					out = append(out, r.ID.String())
				}
				return out, err
			}},
			{"semesters (sqlc)", func(q dbq.DBTX) ([]string, error) {
				rows, err := dbq.New(q).ListSemesters(ctx, tn.Org.ID)
				var out []string
				for _, r := range rows {
					out = append(out, r.ID.String())
				}
				return out, err
			}},
			{"MCP grants (sqlc)", func(q dbq.DBTX) ([]string, error) {
				rows, err := dbq.New(q).ListMyMcpGrants(ctx, tn.Professor.ID)
				var out []string
				for _, r := range rows {
					out = append(out, r.ID.String())
				}
				return out, err
			}},
			{"semesters of a year (sqlc)", func(q dbq.DBTX) ([]string, error) {
				rows, err := dbq.New(q).ListSemestersOfYear(ctx, dbq.ListSemestersOfYearParams{OrgID: tn.Org.ID, YearID: yearOf[tn.Org.ID]})
				var out []string
				for _, r := range rows {
					out = append(out, r.ID.String())
				}
				return out, err
			}},
		}
		for _, qq := range queries {
			off, err := qq.run(pool)
			if err != nil {
				t.Fatal(err)
			}
			if len(off) == 0 {
				t.Fatalf("%s: no rows for %s; the parity check would be vacuous", qq.name, tn.Org.Slug)
			}
			mustInTx(t, pool, tn.Scope(), func(_ *dbq.Queries, tx pgx.Tx) error {
				on, err := qq.run(tx)
				if err != nil {
					return err
				}
				if !slices.Equal(on, off) {
					t.Errorf("%s %s: RLS on %v, off %v", tn.Org.Slug, qq.name, on, off)
				}
				return nil
			})
		}
		// Unfiltered under RLS = filtered by hand without RLS.
		off, err := ids(pool, "SELECT id::text FROM audit_log WHERE org_id = $1", tn.Org.ID)
		if err != nil {
			t.Fatal(err)
		}
		mustInTx(t, pool, tn.Scope(), func(_ *dbq.Queries, tx pgx.Tx) error {
			on, err := ids(tx, "SELECT id::text FROM audit_log")
			if !slices.Equal(on, off) {
				t.Errorf("%s unfiltered audit: RLS %v, owner filtered %v", tn.Org.Slug, on, off)
			}
			return err
		})
	}
}

// Without app.org_id no tenant row is returned, whatever the query.
func TestNoScopeSeesNoTenantRows(t *testing.T) {
	pool := testdb.New(t)
	tn := testdb.NewTenant(t, pool, "no-scope")
	if _, err := seedAudit(dbq.New(pool), &tn.Org.ID, "x.y"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []db.Scope{{}, {Role: db.RoleProfessor}, {AccountID: db.NewID(), Role: db.RoleStudent}} {
		mustInTx(t, pool, s, func(_ *dbq.Queries, tx pgx.Tx) error {
			for _, tbl := range []string{"org_memberships", "audit_log"} {
				var n int
				if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+tbl).Scan(&n); err != nil {
					return err
				}
				if n != 0 {
					t.Errorf("scope %+v: %d %s rows visible", s, n, tbl)
				}
			}
			return nil
		})
	}
}

func TestMembershipPolicies(t *testing.T) {
	pool := testdb.New(t)
	a, b := testdb.NewTenant(t, pool, "m-a"), testdb.NewTenant(t, pool, "m-b")
	// A's professor also joins B: the org switcher must list both orgs.
	if _, err := dbq.New(pool).AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: b.Org.ID, ProfessorID: a.Professor.ID}); err != nil {
		t.Fatal(err)
	}
	mustInTx(t, pool, a.Scope(), func(q *dbq.Queries, _ pgx.Tx) error {
		own, err := q.ListMembershipsOfProfessor(ctx, a.Professor.ID)
		if err != nil {
			return err
		}
		if len(own) != 2 {
			t.Errorf("own memberships across orgs: %d, want 2", len(own))
		}
		// ...but writes stay in the scoped org.
		n, err := q.SetOrgMembershipStatus(ctx, dbq.SetOrgMembershipStatusParams{Status: "disabled", OrgID: b.Org.ID, ProfessorID: a.Professor.ID})
		if n != 0 || err != nil {
			t.Errorf("own membership in another org updated: %d rows, %v", n, err)
		}
		return nil
	})
	// The platform admin manages memberships of every org.
	mustInTx(t, pool, db.Scope{AccountID: db.NewID(), Role: db.RolePlatformAdmin}, func(q *dbq.Queries, _ pgx.Tx) error {
		for _, tn := range []testdb.Tenant{a, b} {
			rows, err := q.ListOrgMemberships(ctx, tn.Org.ID)
			if err != nil || len(rows) == 0 {
				t.Errorf("admin lists %s memberships: %d rows, %v", tn.Org.Slug, len(rows), err)
			}
		}
		return nil
	})
}

func TestAuditLogRules(t *testing.T) {
	pool := testdb.New(t)
	tn := testdb.NewTenant(t, pool, "audit")
	// A platform event (e.g. a failed login) is written without any scope.
	var platform dbq.AuditLog
	mustInTx(t, pool, db.Scope{}, func(q *dbq.Queries, _ pgx.Tx) (err error) {
		platform, err = seedAudit(q, nil, "auth.login_failed")
		return err
	})
	// Only the platform admin reads it back.
	mustInTx(t, pool, tn.Scope(), func(_ *dbq.Queries, tx pgx.Tx) error {
		var n int
		err := tx.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE id = $1", platform.ID).Scan(&n)
		if n != 0 {
			t.Errorf("org scope sees a platform audit row")
		}
		return err
	})
	mustInTx(t, pool, db.Scope{Role: db.RolePlatformAdmin}, func(_ *dbq.Queries, tx pgx.Tx) error {
		var n int
		err := tx.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE id = $1", platform.ID).Scan(&n)
		if n != 1 {
			t.Errorf("admin does not see the platform audit row")
		}
		return err
	})
	// Append-only even for the owner.
	for _, sql := range []string{"UPDATE audit_log SET action = 'x'", "DELETE FROM audit_log", "TRUNCATE audit_log"} {
		if _, err := pool.Exec(ctx, sql); err == nil {
			t.Errorf("owner %q succeeded", sql)
		}
	}
}

// The helpers future migrations call: app_enable_org_rls for org-scoped
// tables and app_enable_owner_rls for professor-owned ones.
func TestRLSHelpers(t *testing.T) {
	pool := testdb.New(t)
	for _, sql := range []string{
		"CREATE TABLE t_org (id int PRIMARY KEY, org_id uuid NOT NULL)",
		"SELECT app_enable_org_rls('t_org')",
		"CREATE TABLE t_owned (id int PRIMARY KEY, owner_id uuid NOT NULL)",
		"SELECT app_enable_owner_rls('t_owned')",
		"GRANT SELECT, INSERT, UPDATE, DELETE ON t_org, t_owned TO kourassa_app",
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	orgA, orgB, profA, profB := db.NewID(), db.NewID(), db.NewID(), db.NewID()
	if _, err := pool.Exec(ctx, "INSERT INTO t_org VALUES (1, $1), (2, $2)", orgA, orgB); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO t_owned VALUES (1, $1), (2, $2)", profA, profB); err != nil {
		t.Fatal(err)
	}
	visible := func(s db.Scope, tbl string) (ids []int) {
		mustInTx(t, pool, s, func(_ *dbq.Queries, tx pgx.Tx) error {
			rows, err := tx.Query(ctx, "SELECT id FROM "+tbl+" ORDER BY id")
			if err != nil {
				return err
			}
			ids, err = pgx.CollectRows(rows, pgx.RowTo[int])
			return err
		})
		return ids
	}
	if got := visible(db.Scope{OrgID: orgA}, "t_org"); !slices.Equal(got, []int{1}) {
		t.Errorf("org rls, scope A: %v", got)
	}
	if got := visible(db.Scope{}, "t_org"); len(got) != 0 {
		t.Errorf("org rls, no scope: %v", got)
	}
	if got := visible(db.Scope{AccountID: profB, Role: db.RoleProfessor}, "t_owned"); !slices.Equal(got, []int{2}) {
		t.Errorf("owner rls, professor B: %v", got)
	}
	if got := visible(db.Scope{OrgID: orgA}, "t_owned"); len(got) != 0 {
		t.Errorf("owner rls, no account: %v", got)
	}
	err := inTx(t, pool, db.Scope{AccountID: profA}, func(_ *dbq.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO t_owned VALUES (3, $1)", profB)
		return err
	})
	if !testdb.IsPermissionDenied(err) {
		t.Errorf("owner rls: insert for another owner: %v", err)
	}
	// FORCE: a non-superuser owner is subject to the policies too.
	var forced bool
	if err := pool.QueryRow(ctx, "SELECT relforcerowsecurity FROM pg_class WHERE relname = 't_owned'").Scan(&forced); err != nil || !forced {
		t.Errorf("t_owned not forced: %v", err)
	}
}

// Orgs are archived, never deleted, by the request role.
func TestOrgsNotDeletable(t *testing.T) {
	pool := testdb.New(t)
	tn := testdb.NewTenant(t, pool, "keep")
	err := inTx(t, pool, tn.Scope(), func(_ *dbq.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "DELETE FROM orgs WHERE id = $1", tn.Org.ID)
		return err
	})
	if !testdb.IsPermissionDenied(err) {
		t.Fatalf("delete org as %s: %v", db.AppRole, err)
	}
}

func TestMain(m *testing.M) { testdb.Main(m) }

// Login looks professors and admins up before any scope exists, so their rows
// (org_id NULL) stay readable without one, while a student is visible only in
// its own org or to itself.
func TestAccountsGlobalRowsReadableWithoutScope(t *testing.T) {
	pool := testdb.New(t)
	tn := testdb.NewTenant(t, pool, "acct-a")
	owner := dbq.New(pool)
	student, err := owner.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &tn.Org.ID, Email: "s@a.test", DisplayName: "S"})
	if err != nil {
		t.Fatal(err)
	}
	mustInTx(t, pool, db.Scope{}, func(q *dbq.Queries, _ pgx.Tx) error {
		if got, err := q.GetGlobalAccountByEmail(ctx, "PROF@acct-a.test"); err != nil || got.ID != tn.Professor.ID {
			t.Errorf("global lookup without scope: %v %v", got.ID, err)
		}
		if _, err := q.GetGlobalAccountByEmail(ctx, "s@a.test"); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("student found by the global lookup: %v", err)
		}
		if _, err := q.GetAccount(ctx, student.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("student visible without scope: %v", err)
		}
		return nil
	})
	// The student sees itself by account id alone, and its org's scope sees it too.
	for _, s := range []db.Scope{{AccountID: student.ID}, {OrgID: tn.Org.ID}} {
		mustInTx(t, pool, s, func(q *dbq.Queries, _ pgx.Tx) error {
			if _, err := q.GetAccount(ctx, student.ID); err != nil {
				t.Errorf("student invisible under %+v: %v", s, err)
			}
			return nil
		})
	}
}

// Writes on accounts (migration 00004): reads stay open for global rows, but a
// scope may only change itself, its org's students, and (platform admin) global
// rows; nobody forges an admin or changes id, kind or org_id.
func TestAccountsWritePolicies(t *testing.T) {
	pool := testdb.New(t)
	a, b := testdb.NewTenant(t, pool, "acctw-a"), testdb.NewTenant(t, pool, "acctw-b")
	admin, err := dbq.New(pool).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RolePlatformAdmin, Email: "root@acctw.test", DisplayName: "Root"})
	if err != nil {
		t.Fatal(err)
	}
	profA := a.Scope()
	exec := func(s db.Scope, sql string, args ...any) (int64, error) {
		var n int64
		err := db.InTx(ctx, pool, s, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, sql, args...)
			n = tag.RowsAffected()
			return err
		})
		return n, err
	}
	insert := func(s db.Scope, kind string, org *uuid.UUID) error {
		_, err := exec(s, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, $2, $3, $4, 'x')`,
			db.NewID(), kind, org, db.NewID().String()+"@acctw.test")
		return err
	}

	// Rows of other accounts are untouchable by a professor.
	for _, sql := range []string{
		`UPDATE accounts SET password_hash = 'x' WHERE id = $1`,
		`UPDATE accounts SET display_name = 'x' WHERE id = $1`,
		`DELETE FROM accounts WHERE id = $1`,
	} {
		for _, victim := range []uuid.UUID{b.Professor.ID, admin.ID} {
			if n, err := exec(profA, sql, victim); n != 0 || (err != nil && !testdb.IsPermissionDenied(err)) {
				t.Errorf("professor A: %q on %s: %d rows, %v", sql, victim, n, err)
			}
		}
	}
	// Its own row: profile columns yes; id, kind, org_id and created_at no.
	if n, err := exec(profA, `UPDATE accounts SET display_name = 'New name', password_hash = 'h' WHERE id = $1`, a.Professor.ID); n != 1 || err != nil {
		t.Errorf("own profile update: %d rows, %v", n, err)
	}
	for _, col := range []string{"kind = 'platform_admin'", "org_id = '" + b.Org.ID.String() + "'", "id = gen_random_uuid()", "created_at = now()"} {
		if _, err := exec(profA, `UPDATE accounts SET `+col+` WHERE id = $1`, a.Professor.ID); !testdb.IsPermissionDenied(err) {
			t.Errorf("own row: SET %s: %v, want a permission error", col, err)
		}
	}
	// A student cannot touch a classmate (same org), a professor of the org can.
	s1, err := dbq.New(pool).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &a.Org.ID, Email: "s1@acctw.test", DisplayName: "S1"})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := dbq.New(pool).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &a.Org.ID, Email: "s2@acctw.test", DisplayName: "S2"})
	if err != nil {
		t.Fatal(err)
	}
	student2 := db.Scope{OrgID: a.Org.ID, AccountID: s2.ID, Role: db.RoleStudent}
	for _, sql := range []string{`UPDATE accounts SET password_hash = 'x' WHERE id = $1`, `DELETE FROM accounts WHERE id = $1`} {
		if n, err := exec(student2, sql, s1.ID); n != 0 || (err != nil && !testdb.IsPermissionDenied(err)) {
			t.Errorf("student vs classmate: %q: %d rows, %v", sql, n, err)
		}
	}
	if n, err := exec(student2, `UPDATE accounts SET display_name = 'mine' WHERE id = $1`, s2.ID); n != 1 || err != nil {
		t.Errorf("student updates itself: %d rows, %v", n, err)
	}
	if n, err := exec(profA, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, s1.ID); n != 1 || err != nil {
		t.Errorf("professor updates a student of the org: %d rows, %v", n, err)
	}
	// Inserts: no admin forgery from a professor or from no scope at all.
	for name, s := range map[string]db.Scope{"professor": profA, "no scope": {}, "student": {OrgID: a.Org.ID, Role: db.RoleStudent}} {
		if err := insert(s, db.RolePlatformAdmin, nil); !testdb.IsPermissionDenied(err) {
			t.Errorf("%s inserts a platform admin: %v", name, err)
		}
	}
	if err := insert(db.Scope{}, db.RoleProfessor, nil); err != nil { // invite acceptance
		t.Errorf("anonymous professor insert (invite acceptance): %v", err)
	}
	if err := insert(profA, db.RoleStudent, &a.Org.ID); err != nil {
		t.Errorf("student in the scoped org: %v", err)
	}
	if err := insert(profA, db.RoleStudent, &b.Org.ID); !testdb.IsPermissionDenied(err) {
		t.Errorf("student in another org: %v", err)
	}
	if err := insert(db.Scope{}, db.RoleStudent, &a.Org.ID); !testdb.IsPermissionDenied(err) {
		t.Errorf("student without a scope: %v", err)
	}
	// The platform admin manages global accounts.
	adminScope := db.Scope{AccountID: admin.ID, Role: db.RolePlatformAdmin}
	if err := insert(adminScope, db.RolePlatformAdmin, nil); err != nil {
		t.Errorf("admin inserts an admin: %v", err)
	}
	if n, err := exec(adminScope, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, b.Professor.ID); n != 1 || err != nil {
		t.Errorf("admin disables a professor: %d rows, %v", n, err)
	}
	if n, _ := exec(adminScope, `UPDATE accounts SET status = 'disabled' WHERE org_id IS NOT NULL`); n != 0 {
		t.Errorf("admin updated %d student rows", n)
	}
}

func TestReadOnlyScope(t *testing.T) {
	pool := testdb.New(t)
	tn := testdb.NewTenant(t, pool, "readonly")
	s := tn.Scope()
	s.ReadOnly = true
	err := db.InTx(ctx, pool, s, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE accounts SET display_name = 'x' WHERE id = $1`, tn.Professor.ID); err == nil {
			t.Error("write succeeded in a read-only scope")
		} else if pe := new(pgconn.PgError); !errors.As(err, &pe) || pe.Code != "25006" {
			t.Errorf("write error %v, want read_only_sql_transaction (25006)", err)
		}
		return nil
	})
	_ = err // the transaction is aborted by the failed statement; only the error code matters
	var n int
	if err := db.InTx(ctx, pool, s, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM org_memberships WHERE org_id = $1`, tn.Org.ID).Scan(&n)
	}); err != nil || n != 1 {
		t.Errorf("read in a read-only scope: %d, %v", n, err)
	}
}

// Courses (M1-T01) are their owner's only: another professor, a student and
// the platform admin outside impersonation see nothing, in any org scope;
// nobody writes a course for another owner, and requests cannot delete one.
func TestCoursesPolicies(t *testing.T) {
	pool := testdb.New(t)
	a, b := testdb.NewTenant(t, pool, "courses-a"), testdb.NewTenant(t, pool, "courses-b")
	c, err := dbq.New(pool).CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: a.Professor.ID, Title: "Algo", Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	visible := func(s db.Scope) bool {
		t.Helper()
		var n int
		mustInTx(t, pool, s, func(_ *dbq.Queries, tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM courses WHERE id = $1", c.ID).Scan(&n)
		})
		return n == 1
	}
	if !visible(a.Scope()) || !visible(db.Scope{AccountID: a.Professor.ID, Role: db.RoleProfessor}) {
		t.Error("the owner does not see their course")
	}
	for name, s := range map[string]db.Scope{
		"other professor":          b.Scope(),
		"other professor, A's org": {OrgID: a.Org.ID, AccountID: b.Professor.ID, Role: db.RoleProfessor},
		"student":                  {OrgID: a.Org.ID, AccountID: db.NewID(), Role: db.RoleStudent},
		"platform admin":           {AccountID: db.NewID(), Role: db.RolePlatformAdmin},
		"admin in A's org":         {OrgID: a.Org.ID, AccountID: db.NewID(), Role: db.RolePlatformAdmin},
		"no scope":                 {},
	} {
		if visible(s) {
			t.Errorf("%s sees A's course", name)
		}
	}
	err = inTx(t, pool, b.Scope(), func(q *dbq.Queries, _ pgx.Tx) error {
		_, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: a.Professor.ID, Title: "x", Language: "fr"})
		return err
	})
	if !testdb.IsPermissionDenied(err) {
		t.Errorf("insert for another owner: %v", err)
	}
	mustInTx(t, pool, b.Scope(), func(_ *dbq.Queries, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE courses SET title = 'x' WHERE id = $1", c.ID)
		if err == nil && tag.RowsAffected() != 0 {
			t.Error("another professor updated A's course")
		}
		return err
	})
	err = inTx(t, pool, a.Scope(), func(_ *dbq.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "DELETE FROM courses WHERE id = $1", c.ID)
		return err
	})
	if !testdb.IsPermissionDenied(err) {
		t.Errorf("delete by the owner: %v", err)
	}
	err = inTx(t, pool, a.Scope(), func(_ *dbq.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE courses SET owner_id = $2 WHERE id = $1", c.ID, b.Professor.ID)
		return err
	})
	if !testdb.IsPermissionDenied(err) {
		t.Errorf("owner change: %v", err)
	}
}

// seedRosterImport is a draft import of a new class of tn, on a roster file.
func seedRosterImport(ctx context.Context, q *dbq.Queries, tn testdb.Tenant) (dbq.RosterImport, error) {
	c, err := seedClass(ctx, q, tn)
	if err != nil {
		return dbq.RosterImport{}, err
	}
	fid := db.NewID()
	if _, err := q.CreateFile(ctx, dbq.CreateFileParams{ID: fid, OwnerKind: "org", OrgID: &tn.Org.ID, OwnerID: tn.Professor.ID, Purpose: "roster",
		ObjectKey: "orgs/" + tn.Org.ID.String() + "/" + fid.String(), Name: "l.csv", Mime: "text/csv", Size: 10}); err != nil {
		return dbq.RosterImport{}, err
	}
	return q.CreateRosterImport(ctx, dbq.CreateRosterImportParams{ID: db.NewID(), OrgID: tn.Org.ID, ClassID: c.ID, FileID: &fid, CreatedBy: tn.Professor.ID,
		Headers: []byte(`["Nom"]`), Rows: []byte(`[["Victim"]]`)})
}

// seedGroup is a TD group of a new class of tn.
func seedGroup(ctx context.Context, q *dbq.Queries, tn testdb.Tenant) (dbq.ClassGroup, error) {
	c, err := seedClass(ctx, q, tn)
	if err != nil {
		return dbq.ClassGroup{}, err
	}
	return q.CreateClassGroup(ctx, dbq.CreateClassGroupParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, Kind: "td", Name: "TD1"})
}

// seedMember is an active student of the tenant's org in a class with a TD group.
func seedMember(ctx context.Context, q *dbq.Queries, tn testdb.Tenant) (dbq.ClassMember, dbq.ClassGroup, error) {
	g, err := seedGroup(ctx, q, tn)
	if err != nil {
		return dbq.ClassMember{}, g, err
	}
	s, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &tn.Org.ID,
		Email: "student-" + g.ID.String() + "@test", DisplayName: "Student"})
	if err != nil {
		return dbq.ClassMember{}, g, err
	}
	m, err := q.CreateClassMember(ctx, dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: tn.Org.ID, ClassID: g.ClassID, AccountID: s.ID, Status: "active"})
	return m, g, err
}

// seedAttendance is an open session of a member's TD group, as the owner.
func seedAttendance(ctx context.Context, q *dbq.Queries, tn testdb.Tenant) (dbq.AttendanceSession, dbq.ClassMember, error) {
	m, g, err := seedMember(ctx, q, tn)
	if err != nil {
		return dbq.AttendanceSession{}, m, err
	}
	if _, err := q.MoveMembersToGroup(ctx, dbq.MoveMembersToGroupParams{GroupID: g.ID, Kind: g.Kind, OrgID: m.OrgID, ClassID: m.ClassID, Ids: []uuid.UUID{m.ID}}); err != nil {
		return dbq.AttendanceSession{}, m, err
	}
	now := time.Now()
	x, err := q.CreateAttendanceSession(ctx, dbq.CreateAttendanceSessionParams{ID: db.NewID(), OrgID: m.OrgID, ClassID: m.ClassID, GroupID: &g.ID,
		Status: "open", OpenedAt: &now, EndsAt: now.Add(time.Hour), LateAfterMinutes: 10, Secret: make([]byte, 32), CreatedBy: tn.Professor.ID})
	return x, m, err
}

// seedClass creates a class of tn's professor in tn's org, with its course,
// year and semester, as the owner (RLS bypassed).
func seedClass(ctx context.Context, owner *dbq.Queries, tn testdb.Tenant) (dbq.Class, error) {
	course, err := owner.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: tn.Professor.ID, Title: "Algo", Language: "fr"})
	if err != nil {
		return dbq.Class{}, err
	}
	y, err := seedYear(ctx, owner, tn.Org.ID)
	if err != nil {
		return dbq.Class{}, err
	}
	sem, err := owner.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: tn.Org.ID, YearID: y.ID, Label: "S1",
		StartsOn: y.StartsOn, EndsOn: y.StartsOn.AddDate(0, 3, 0)})
	if err != nil {
		return dbq.Class{}, err
	}
	return owner.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: tn.Org.ID, CourseID: course.ID, SemesterID: sem.ID,
		OwnerID: tn.Professor.ID, Title: "L3 Info", JoinCode: joinCode(), JoinEnabled: true, ProjectorShowNames: true,
		DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
}

func joinCode() string {
	c, err := classes.NewJoinCode()
	if err != nil {
		panic(err)
	}
	return c
}

// seedStudent is a student account of b.
func seedStudent(ctx context.Context, q *dbq.Queries, b testdb.Tenant, email string) (dbq.Account, error) {
	return q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &b.Org.ID, Email: email, DisplayName: "Student"})
}
