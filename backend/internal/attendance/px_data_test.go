package attendance_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// pxSeed is a project with its chat channel (M12-T06a), linked to the
// given students, supervised by the org's professor.
func pxSeed(t *testing.T, f fixture, title string, students ...uuid.UUID) (project, channel uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	w := f.world
	project, channel = uuid.New(), uuid.New()
	if _, err := f.owner.Exec(ctx, `INSERT INTO projects (id, org_id, supervisor_id, title, kind, state) VALUES ($1, $2, $3, $4, 'pfe', 'active')`,
		project, w.A.Org.ID, w.A.Professor.ID, title); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO chat_channels (id, org_id, project_id, kind) VALUES ($1, $2, $3, 'project')`, channel, w.A.Org.ID, project); err != nil {
		t.Fatal(err)
	}
	for _, s := range students {
		if _, err := f.owner.Exec(ctx, `INSERT INTO project_students (project_id, org_id, account_id) VALUES ($1, $2, $3)`, project, w.A.Org.ID, s); err != nil {
			t.Fatal(err)
		}
	}
	return project, channel
}

// TestStudentExportProjectChat (PX-T01s): the export holds the student's
// own project chat messages (channel "project", the project's title, the
// class empty) in chat_messages.csv and data.json beside her class
// messages, oldest first: the body, the attached file's name, a deleted one
// (by her, by the supervisor) cleared with who deleted it as a kind; one in
// a project she was unlinked from since is still hers. Never a teammate's
// or the supervisor's message, file or name, nor an id. Her linked
// projects' milestones are in project_milestones.csv (1-based position,
// status, deadline, completion; never created_by), an unlinked project's
// are not. CSV text neutralized; counted in the audit row.
func TestStudentExportProjectChat(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	amina, aminaM := f.namedStudent(t, class, td1, "active", "Amina")
	_, peerM := f.namedStudent(t, class, td1, "active", "PEER-SECRET-NAME")
	_, badrM := f.namedStudent(t, class, td1, "active", "Badr")
	aminaID, peerID, badrID := f.accountOf(t, aminaM), f.accountOf(t, peerM), f.accountOf(t, badrM)
	var classTitle, profName string
	if err := f.owner.QueryRow(ctx, `SELECT c.title, p.display_name FROM classes c, accounts p WHERE c.id = $1 AND p.id = $2`,
		class, w.A.Professor.ID).Scan(&classTitle, &profName); err != nil {
		t.Fatal(err)
	}
	proj, projCh := pxSeed(t, f, "=PFE Chat", aminaID, peerID)
	_, leftCh := pxSeed(t, f, "Ancien projet", aminaID)
	badrProj, badrCh := pxSeed(t, f, "BADR-PROJECT", badrID)
	classCh := uuid.New()
	herFile, gone, peerFile, profFile := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, x := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO chat_channels (id, org_id, class_id, kind) VALUES ($1, $2, $3, 'class')`, []any{classCh, w.A.Org.ID, class}},
		{`INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, ref_count, uploaded_at)
		  SELECT x.id, 'org', $1, x.owner, 'chat_attachment', 'orgs/x/' || x.id::text, x.name, 'application/pdf', 10, 1, now()
		  FROM (VALUES ($2::uuid, $3::uuid, '=plan-amina.pdf'), ($4, $3, 'GONE-FILE.pdf'), ($5, $6, 'PEER-FILE.pdf'), ($7, $8, 'PROF-FILE.pdf')) AS x (id, owner, name)`,
			[]any{w.A.Org.ID, herFile, aminaID, gone, peerFile, peerID, profFile, w.A.Professor.ID}},
		// class_id NULL on a project channel's message (00144).
		{`INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, file_id, created_at, deleted_at, deleted_by)
		  SELECT app_uuid_v7(), $1, x.cls, x.ch, x.sender, x.cid, x.body, x.file, now() + x.n * interval '1 minute', x.del, x.by FROM (VALUES
		    (1, $2::uuid, $3::uuid, $4::uuid, 'c-1', 'En classe', NULL::uuid, NULL::timestamptz, NULL::uuid),
		    (2, NULL, $5, $4, 'p-1', '=Mon avancement', NULL, NULL, NULL),
		    (3, NULL, $5, $6, 'p-peer', 'PEER-MSG', $11, NULL, NULL),
		    (4, NULL, $5, $7, 'p-prof', 'PROF-MSG', $12, NULL, NULL),
		    (5, NULL, $5, $4, 'p-2', '', $10, NULL, NULL),
		    (6, NULL, $5, $4, 'p-3', 'Effacé', $13, NULL, NULL),
		    (7, NULL, $5, $4, 'p-4', '', NULL, now(), $7),
		    (8, NULL, $8, $4, 'p-left', 'Avant le retrait', NULL, NULL, NULL),
		    (9, NULL, $9, $14, 'p-badr', 'BADR-MSG', NULL, NULL, NULL)) AS x (n, cls, ch, sender, cid, body, file, del, by)`,
			[]any{w.A.Org.ID, class, classCh, aminaID, projCh, peerID, w.A.Professor.ID, leftCh, badrCh, herFile, peerFile, profFile, gone, badrID}},
		// She deletes p-3, which carried a file (the own delete's tombstone).
		{`UPDATE chat_messages SET body = '', file_id = NULL, deleted_at = now(), deleted_by = sender_id WHERE client_id = 'p-3' AND sender_id = $1`, []any{aminaID}},
		// Unlinked since from "Ancien projet": her message there stays hers.
		{`DELETE FROM project_students WHERE account_id = $1 AND project_id <> $2`, []any{aminaID, proj}},
		{`INSERT INTO project_milestones (id, org_id, project_id, title, description_md, due_at, position, status, completed_at, created_by)
		  SELECT gen_random_uuid(), $1, x.p, x.title, x.d, x.due, x.pos, x.st, x.done, $4 FROM (VALUES
		    ($2::uuid, 'Chapitre 2', 'Rédaction', '2026-05-01T12:00:00Z'::timestamptz, 1, 'in_progress', NULL::timestamptz),
		    ($2, '=Cadrage', '=Objectifs', NULL, 0, 'done', '2026-03-02T09:00:00Z'),
		    ($3, 'BADR-MILESTONE', '', NULL, 0, 'todo', NULL)) AS x (p, title, d, due, pos, st, done)`,
			[]any{w.A.Org.ID, proj, badrProj, w.A.Professor.ID}},
	} {
		if _, err := f.owner.Exec(ctx, x.q, x.args...); err != nil {
			t.Fatalf("%v\n%s", err, x.q)
		}
	}

	files, e := exportFiles(t, f, amina)
	type want struct {
		class, project, channel, body, file, by string
		deleted                                 bool
	}
	wants := []want{
		{classTitle, "", "class", "En classe", "", "", false},
		{"", "=PFE Chat", "project", "=Mon avancement", "", "", false},
		{"", "=PFE Chat", "project", "", "=plan-amina.pdf", "", false},
		{"", "=PFE Chat", "project", "", "", "author", true},
		{"", "=PFE Chat", "project", "", "", "professor", true},
		{"", "Ancien projet", "project", "Avant le retrait", "", "", false},
	}
	if len(e.ChatMessages) != len(wants) {
		t.Fatalf("chat messages: %+v", e.ChatMessages)
	}
	for i, x := range wants {
		m := e.ChatMessages[i]
		if m.Class != x.class || m.Project != x.project || m.Channel != x.channel || m.Body != x.body || m.File != x.file ||
			m.DeletedBy != x.by || (m.DeletedAt != nil) != x.deleted || m.SentAt.IsZero() {
			t.Errorf("message %d: %+v, want %+v", i, m, x)
		}
	}
	csv := files["chat_messages.csv"]
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(csv, "\xef\xbb\xbf")), "\n")
	if len(lines) != 7 || lines[0] != "class,project,channel,sent_at,body,file,deleted_at,deleted_by" {
		t.Fatalf("chat_messages.csv: %q", csv)
	}
	for i, x := range []struct{ prefix, suffix string }{
		{classTitle + ",,class,", ",En classe,,,"},
		{",'=PFE Chat,project,", ",'=Mon avancement,,,"},
		{",'=PFE Chat,project,", ",,'=plan-amina.pdf,,"},
		{",'=PFE Chat,project,", ",author"},
		{",'=PFE Chat,project,", ",professor"},
		{",Ancien projet,project,", ",Avant le retrait,,,"},
	} {
		if l := lines[i+1]; !strings.HasPrefix(l, x.prefix) || !strings.HasSuffix(l, x.suffix) {
			t.Errorf("chat_messages.csv line %d: %q, want %q…%q", i+1, l, x.prefix, x.suffix)
		}
	}
	if rc := files["chat_reactions.csv"]; !strings.HasPrefix(strings.TrimPrefix(rc, "\xef\xbb\xbf"), "class,project,channel,emoji,reacted_at") {
		t.Errorf("chat_reactions.csv: %q", rc)
	}

	// Milestones: her linked project's, in the plan's order, 1-based.
	if len(e.ProjectMilestones) != 2 {
		t.Fatalf("project milestones: %+v", e.ProjectMilestones)
	}
	m0, m1 := e.ProjectMilestones[0], e.ProjectMilestones[1]
	if m0.Project != "=PFE Chat" || m0.Position != 1 || m0.Title != "=Cadrage" || m0.Description != "=Objectifs" || m0.Status != "done" ||
		m0.DueAt != nil || m0.CompletedAt == nil || m1.Position != 2 || m1.Title != "Chapitre 2" || m1.Status != "in_progress" ||
		m1.DueAt == nil || m1.CompletedAt != nil {
		t.Errorf("project milestones: %+v", e.ProjectMilestones)
	}
	mcsv, ok := files["project_milestones.csv"]
	mlines := strings.Split(strings.TrimSpace(strings.TrimPrefix(mcsv, "\xef\xbb\xbf")), "\n")
	if !ok || len(mlines) != 3 || mlines[0] != "project,position,title,description,status,due_at,completed_at" ||
		mlines[1] != "'=PFE Chat,1,'=Cadrage,'=Objectifs,done,,2026-03-02T09:00:00Z" ||
		mlines[2] != "'=PFE Chat,2,Chapitre 2,Rédaction,in_progress,2026-05-01T12:00:00Z," {
		t.Errorf("project_milestones.csv: %q", mcsv)
	}
	if !strings.Contains(files["README.txt"], "jalons") {
		t.Error("README does not name the milestones")
	}

	// Never another person's message, file or name, nor an id.
	var all strings.Builder
	for _, b := range files {
		all.WriteString(b)
	}
	for _, leak := range []string{"PEER-MSG", "PROF-MSG", "BADR-MSG", "PEER-FILE", "PROF-FILE", "GONE-FILE", "Effacé", "BADR-PROJECT", "BADR-MILESTONE",
		projCh.String(), leftCh.String(), proj.String(), herFile.String(), aminaID.String(), w.A.Professor.ID.String()} {
		if strings.Contains(all.String(), leak) {
			t.Errorf("the export holds %q", leak)
		}
	}
	js, _ := json.Marshal(map[string]any{"m": e.ChatMessages, "ms": e.ProjectMilestones})
	for _, leak := range []string{"PEER-SECRET-NAME", "Badr", profName, "Amina"} {
		if strings.Contains(csv, leak) || strings.Contains(mcsv, leak) || strings.Contains(string(js), leak) {
			t.Errorf("the chat messages or milestones hold the name %q", leak)
		}
	}
	var meta string
	if err := f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'student.data_exported' ORDER BY at DESC, id DESC LIMIT 1`).Scan(&meta); err != nil ||
		!strings.Contains(meta, `"chat_messages": 6`) || !strings.Contains(meta, `"project_milestones": 2`) {
		t.Errorf("audit meta: %s %v", meta, err)
	}
}

// TestStudentDeletionProjectChat (PX-T01s, survey of the purge for
// channels without a class): app_purge_student tombstones her project
// messages (body and file gone, deleted_by NULL) and removes her file,
// whatever the channel's kind; the project's channel, a teammate's message
// and the milestones stay.
func TestStudentDeletionProjectChat(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	_, aminaM := f.namedStudent(t, class, td1, "active", "Amina-Purged")
	_, peerM := f.namedStudent(t, class, td1, "active", "Peer")
	aminaID, peerID := f.accountOf(t, aminaM), f.accountOf(t, peerM)
	proj, ch := pxSeed(t, f, "Projet", aminaID, peerID)
	file := uuid.New()
	for _, x := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, ref_count, uploaded_at)
		  VALUES ($1, 'org', $2, $3, 'chat_attachment', $4, 'mine.pdf', 'application/pdf', 10, 1, now())`, []any{file, w.A.Org.ID, aminaID, "orgs/x/" + file.String()}},
		{`INSERT INTO chat_messages (id, org_id, channel_id, sender_id, client_id, body, file_id)
		  VALUES (app_uuid_v7(), $1, $2, $3, 'a-1', 'SECRET-AMINA', $4), (app_uuid_v7(), $1, $2, $5, 'p-1', 'Peer text', NULL)`,
			[]any{w.A.Org.ID, ch, aminaID, file, peerID}},
		{`INSERT INTO project_milestones (id, org_id, project_id, title, position, created_by) VALUES (gen_random_uuid(), $1, $2, 'M1', 0, $3)`,
			[]any{w.A.Org.ID, proj, w.A.Professor.ID}},
		{`UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '8 days' WHERE id = $1`, []any{aminaID}},
	} {
		if _, err := f.owner.Exec(ctx, x.q, x.args...); err != nil {
			t.Fatalf("%v\n%s", err, x.q)
		}
	}
	var tomb uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT app_purge_student($1)`, aminaID).Scan(&tomb); err != nil || tomb == uuid.Nil {
		t.Fatalf("purge: %s %v", tomb, err)
	}
	var secret, files, channels, peer, milestones, live int
	if err := f.owner.QueryRow(ctx, `SELECT
		  (SELECT count(*) FROM chat_messages WHERE body LIKE '%SECRET-AMINA%' OR file_id = $2),
		  (SELECT count(*) FROM files WHERE id = $2),
		  (SELECT count(*) FROM chat_channels WHERE id = $1),
		  (SELECT count(*) FROM chat_messages WHERE channel_id = $1 AND client_id = 'p-1' AND body = 'Peer text'),
		  (SELECT count(*) FROM project_milestones WHERE project_id = $3),
		  (SELECT count(*) FROM chat_messages WHERE channel_id = $1 AND client_id = 'a-1' AND deleted_at IS NULL)`, ch, file, proj).
		Scan(&secret, &files, &channels, &peer, &milestones, &live); err != nil {
		t.Fatal(err)
	}
	if secret != 0 || files != 0 || channels != 1 || peer != 1 || milestones != 1 || live != 0 {
		t.Errorf("after the purge: her text/file %d, file %d, channel %d, peer message %d, milestones %d, her live messages %d",
			secret, files, channels, peer, milestones, live)
	}
}
