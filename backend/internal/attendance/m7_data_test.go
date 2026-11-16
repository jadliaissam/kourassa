package attendance_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestStudentExportM7 (M7-T08a): the export holds the student's
// notifications (the class's title, the kind, the item's title the bell
// names, when written and read; never the payload's ids), their email
// switches as stored and the absence alerts they reached; never a
// classmate's, the professor's bell nor another org's notification; a
// formula neutralized; the counts in the audit row.
func TestStudentExportM7(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	w := f.world
	class, td1, _ := f.class(t, 0, 0)
	amina, aminaID := f.namedStudent(t, class, td1, "active", "Amina")
	_, badrID := f.namedStudent(t, class, td1, "active", "Badr")
	var title string
	var acct, badrAcct uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT c.title, a.account_id, b.account_id FROM classes c, class_members a, class_members b WHERE c.id = $1 AND a.id = $2 AND b.id = $3`,
		class, aminaID, badrID).Scan(&title, &acct, &badrAcct); err != nil {
		t.Fatal(err)
	}

	// The real producer: a limit of 1, a session closed with both absent.
	// Each student gets absence.limit and an alert row, the professor one
	// absence.limit_reached per student (the student by member id).
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET absence_limit = 1 WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	s1 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	if rec := f.do("POST", sessionsPath(class)+"/"+s1.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d %s", rec.Code, rec.Body)
	}
	var reached int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE account_id = $1 AND kind = 'absence.limit_reached' AND payload->>'member' = $2`,
		w.A.Professor.ID, aminaID.String()).Scan(&reached); err != nil || reached != 1 {
		t.Fatalf("the professor's absence.limit_reached about Amina: %d %v", reached, err)
	}

	// More of her notifications: a quiz opened, read, whose title starts a
	// formula; one without a class. Badr's, and one of her account in
	// another org (a row the app never makes): not in her export.
	quiz := uuid.New()
	for _, x := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO notifications (id, account_id, org_id, class_id, kind, payload, created_at, read_at)
		  VALUES (app_uuid_v7(), $1, $2, $3, 'quiz.opened', jsonb_build_object('class', $3::uuid, 'class_title', 'OLD-TITLE', 'quiz', $4::uuid, 'quiz_title', '=Quiz formule'),
		          now() + interval '1 minute', now() + interval '2 minutes')`, []any{acct, w.A.Org.ID, class, quiz}},
		{`INSERT INTO notifications (id, account_id, org_id, kind, payload, created_at) VALUES (app_uuid_v7(), $1, $2, 'join.rejected', '{}', now() + interval '3 minutes')`,
			[]any{acct, w.A.Org.ID}},
		{`INSERT INTO notifications (id, account_id, org_id, class_id, kind, payload) VALUES (app_uuid_v7(), $1, $2, $3, 'lab.opened', jsonb_build_object('lab_title', 'BADR-ITEM'))`,
			[]any{badrAcct, w.A.Org.ID, class}},
		{`INSERT INTO notifications (id, account_id, org_id, kind, payload) VALUES (app_uuid_v7(), $1, $2, 'lab.opened', jsonb_build_object('lab_title', 'ORGB-ITEM'))`,
			[]any{acct, w.B.Org.ID}},
		// Her email switches as stored; Badr's.
		{`INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'grades', true), ($1, 'activity', false), ($2, 'announcements', true)`,
			[]any{acct, badrAcct}},
	} {
		if _, err := f.owner.Exec(ctx, x.q, x.args...); err != nil {
			t.Fatalf("%v\n%s", err, x.q)
		}
	}

	files, e := exportFiles(t, f, amina)
	for _, name := range []string{"notifications.csv", "notification_prefs.csv", "absence_alerts.csv"} {
		if _, ok := files[name]; !ok {
			t.Errorf("missing %s", name)
		}
	}
	// Her three notifications, oldest first; the class's current title,
	// not the payload's label.
	if len(e.Notifications) != 3 {
		t.Fatalf("notifications: %+v", e.Notifications)
	}
	if n := e.Notifications[0]; n.Kind != "absence.limit" || n.Class != title || n.Item != "" || n.ReadAt != nil {
		t.Errorf("absence.limit: %+v", n)
	}
	if n := e.Notifications[1]; n.Kind != "quiz.opened" || n.Class != title || n.Item != "=Quiz formule" || n.ReadAt == nil {
		t.Errorf("quiz.opened: %+v", n)
	}
	if n := e.Notifications[2]; n.Kind != "join.rejected" || n.Class != "" || n.Item != "" {
		t.Errorf("without a class: %+v", n)
	}
	if !strings.Contains(files["notifications.csv"], "class,kind,item,created_at,read_at") ||
		!strings.Contains(files["notifications.csv"], title+",quiz.opened,'=Quiz formule,") ||
		!strings.Contains(files["notifications.csv"], "\n,join.rejected,,") {
		t.Errorf("notifications.csv: %q", files["notifications.csv"])
	}
	// Her switches as stored (a category without a row is off, its default).
	if len(e.NotificationPrefs) != 2 || e.NotificationPrefs[0].Category != "activity" || e.NotificationPrefs[0].Email ||
		e.NotificationPrefs[1].Category != "grades" || !e.NotificationPrefs[1].Email {
		t.Errorf("prefs: %+v", e.NotificationPrefs)
	}
	if !strings.Contains(files["notification_prefs.csv"], "category,email,updated_at") || !strings.Contains(files["notification_prefs.csv"], "activity,false,") ||
		!strings.Contains(files["notification_prefs.csv"], "grades,true,") || strings.Contains(files["notification_prefs.csv"], "announcements") {
		t.Errorf("notification_prefs.csv: %q", files["notification_prefs.csv"])
	}
	// The alert she reached (the limit of 1: no warning level).
	if len(e.AbsenceAlerts) != 1 || e.AbsenceAlerts[0].Class != title || e.AbsenceAlerts[0].Level != "limit" || e.AbsenceAlerts[0].At.IsZero() {
		t.Errorf("absence alerts: %+v", e.AbsenceAlerts)
	}
	if !strings.Contains(files["absence_alerts.csv"], "class,level,reached_at") || !strings.Contains(files["absence_alerts.csv"], title+",limit,") {
		t.Errorf("absence_alerts.csv: %q", files["absence_alerts.csv"])
	}
	// Never an id of a payload, the payload's labels as stored, a
	// classmate's or another org's notification, nor the professor's bell.
	var all strings.Builder
	for _, b := range files {
		all.WriteString(b)
	}
	for _, leak := range []string{quiz.String(), class.String(), aminaID.String(), badrID.String(), "OLD-TITLE", "BADR-ITEM", "ORGB-ITEM", "absence.limit_reached", "Badr"} {
		if strings.Contains(all.String(), leak) {
			t.Errorf("the export holds %q", leak)
		}
	}
	var meta string
	if err := f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'student.data_exported' ORDER BY at DESC, id DESC LIMIT 1`).Scan(&meta); err != nil ||
		!strings.Contains(meta, `"notifications": 3`) || !strings.Contains(meta, `"notification_prefs": 2`) || !strings.Contains(meta, `"absence_alerts": 1`) {
		t.Errorf("audit meta: %s %v", meta, err)
	}
}
