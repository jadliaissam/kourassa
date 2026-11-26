package attendance_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestStudentExportM8 (M8-T06a, decision 11): the export holds the
// student's own chat messages (class channel and her DM, oldest first: the
// class's title, the channel's kind, when sent, the body, the attached
// file's name), a deleted one (by her, one that carried a file; by the
// professor, also one whose account is gone since) with its body and file
// cleared and who deleted it as a kind; never a classmate's or the
// professor's message, file or name, nor an id; a formula neutralized; the
// count in the audit row.
func TestStudentExportM8(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	w := f.world
	class, td1, _ := f.class(t, 0, 0)
	amina, aminaID := f.namedStudent(t, class, td1, "active", "Amina")
	_, badrID := f.namedStudent(t, class, td1, "active", "Badr")
	var title, profName string
	var acct, badrAcct uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT c.title, a.account_id, b.account_id, p.display_name FROM classes c, class_members a, class_members b, accounts p
		WHERE c.id = $1 AND a.id = $2 AND b.id = $3 AND p.id = $4`, class, aminaID, badrID, w.A.Professor.ID).Scan(&title, &acct, &badrAcct, &profName); err != nil {
		t.Fatal(err)
	}

	chatClass, herDM, badrDM := uuid.New(), uuid.New(), uuid.New()
	herFile, herGoneFile, profFile, badrFile := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, x := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO chat_channels (id, org_id, class_id, kind, member_id) VALUES ($1, $4, $5, 'class', NULL), ($2, $4, $5, 'dm', $6), ($3, $4, $5, 'dm', $7)`,
			[]any{chatClass, herDM, badrDM, w.A.Org.ID, class, aminaID, badrID}},
		// Chat attachments (M8-T03a): hers (one sent, one whose message she
		// then deleted: released), the professor's in her DM, Badr's.
		{`INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, ref_count, uploaded_at)
		  SELECT x.id, 'org', $1, x.owner, 'chat_attachment', 'orgs/x/' || x.id::text, x.name, 'application/pdf', 10, x.refs, now()
		  FROM (VALUES ($2::uuid, $3::uuid, 'rapport-amina.pdf', 1), ($4, $3, 'GONE-FILE.pdf', 1), ($5, $6, 'PROF-FILE.pdf', 1), ($7, $8, 'BADR-FILE.pdf', 1)) AS x (id, owner, name, refs)`,
			[]any{w.A.Org.ID, herFile, acct, herGoneFile, profFile, w.A.Professor.ID, badrFile, badrAcct}},
		{`INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, file_id, created_at, deleted_at, deleted_by)
		  SELECT app_uuid_v7(), $1, $2, x.ch, x.sender, x.cid, x.body, x.file, now() + x.n * interval '1 minute', x.del, x.by FROM (VALUES
		    (1, $3::uuid, $5::uuid, 'her-1', 'Bonjour la classe', NULL::uuid, NULL::timestamptz, NULL::uuid),
		    (2, $3, $6, 'badr-1', 'BADR-MSG', $9, NULL, NULL),
		    (3, $3, $7, 'prof-1', 'PROF-MSG', NULL, NULL, NULL),
		    (4, $3, $5, 'her-2', '=1+1 formule', NULL, NULL, NULL),
		    (5, $3, $5, 'her-3', '', $8, NULL, NULL),
		    (6, $3, $5, 'her-4', 'Effacé', $12, NULL, NULL),
		    (7, $3, $5, 'her-5', '', NULL, now(), $7),
		    (8, $4, $7, 'prof-dm', 'PROF-DM', $10, NULL, NULL),
		    (9, $4, $5, 'her-dm', 'Question privée', NULL, NULL, NULL),
		    (10, $11, $6, 'badr-dm', 'BADR-DM', NULL, NULL, NULL),
		    (11, $3, $5, 'her-6', '', NULL, now(), NULL)) AS x (n, ch, sender, cid, body, file, del, by)`,
			[]any{w.A.Org.ID, class, chatClass, herDM, acct, badrAcct, w.A.Professor.ID, herFile, badrFile, profFile, badrDM, herGoneFile}},
		// She deletes her-4, which carried a file: the own delete's
		// tombstone (TombstoneChatMessage) clears the body and the file;
		// the file's name must not come back in the export.
		{`UPDATE chat_messages SET body = '', file_id = NULL, deleted_at = now(), deleted_by = sender_id WHERE client_id = 'her-4' AND sender_id = $1`, []any{acct}},
		// her-6 was deleted by a professor whose account is gone since
		// (deleted_by SET NULL): still "professor".
	} {
		if _, err := f.owner.Exec(ctx, x.q, x.args...); err != nil {
			t.Fatalf("%v\n%s", err, x.q)
		}
	}
	var goneRefs int
	if err := f.owner.QueryRow(ctx, `SELECT ref_count FROM files WHERE id = $1`, herGoneFile).Scan(&goneRefs); err != nil || goneRefs != 0 {
		t.Fatalf("her deleted message's file not released: %d %v", goneRefs, err)
	}

	// Reactions (UX3-T01s): hers on a class message and in her DM are
	// exported (class, channel, emoji, date; never the message); a
	// classmate's is not.
	for _, x := range []struct {
		ch  uuid.UUID
		acc uuid.UUID
	}{{chatClass, acct}, {herDM, acct}, {chatClass, badrAcct}} {
		if _, err := f.owner.Exec(ctx, `INSERT INTO chat_reactions (message_id, account_id, emoji, org_id, class_id, channel_id)
			SELECT id, $2, '👍', $3, $4, $1 FROM chat_messages WHERE channel_id = $1 ORDER BY id LIMIT 1`, x.ch, x.acc, w.A.Org.ID, class); err != nil {
			t.Fatal(err)
		}
	}
	files, e := exportFiles(t, f, amina)
	csv, ok := files["chat_messages.csv"]
	if !ok {
		t.Fatal("missing chat_messages.csv")
	}
	if rc, ok := files["chat_reactions.csv"]; !ok || len(e.ChatReactions) != 2 || e.ChatReactions[0].Class != title || e.ChatReactions[0].Emoji != "👍" ||
		e.ChatReactions[0].Channel != "class" || e.ChatReactions[1].Channel != "dm" || strings.Count(rc, "\n") != 3 {
		t.Errorf("reactions export: %+v %q", e.ChatReactions, rc)
	}
	type want struct {
		channel, body, file, by string
		deleted                 bool
	}
	wants := []want{
		{"class", "Bonjour la classe", "", "", false},
		{"class", "=1+1 formule", "", "", false},
		{"class", "", "rapport-amina.pdf", "", false},
		{"class", "", "", "author", true},
		{"class", "", "", "professor", true},
		{"dm", "Question privée", "", "", false},
		{"class", "", "", "professor", true},
	}
	if len(e.ChatMessages) != len(wants) {
		t.Fatalf("chat messages: %+v", e.ChatMessages)
	}
	for i, x := range wants {
		m := e.ChatMessages[i]
		if m.Class != title || m.Project != "" || m.Channel != x.channel || m.Body != x.body || m.File != x.file || m.DeletedBy != x.by || (m.DeletedAt != nil) != x.deleted || m.SentAt.IsZero() {
			t.Errorf("message %d: %+v, want %+v", i, m, x)
		}
		if i > 0 && !m.SentAt.After(e.ChatMessages[i-1].SentAt) {
			t.Errorf("message %d not after the previous one: %v", i, m.SentAt)
		}
	}
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(csv, "\xef\xbb\xbf")), "\n")
	if len(lines) != 8 || lines[0] != "class,project,channel,sent_at,body,file,deleted_at,deleted_by" {
		t.Fatalf("chat_messages.csv: %q", csv)
	}
	for i, x := range []struct{ prefix, suffix string }{
		{title + ",,class,", ",Bonjour la classe,,,"},
		{title + ",,class,", ",'=1+1 formule,,,"},
		{title + ",,class,", ",,rapport-amina.pdf,,"},
		{title + ",,class,", ",author"},
		{title + ",,class,", ",professor"},
		{title + ",,dm,", ",Question privée,,,"},
		{title + ",,class,", ",professor"},
	} {
		if l := lines[i+1]; !strings.HasPrefix(l, x.prefix) || !strings.HasSuffix(l, x.suffix) {
			t.Errorf("chat_messages.csv line %d: %q, want %q…%q", i+1, l, x.prefix, x.suffix)
		}
	}
	// Never another person's message, file or name, nor an id; the names
	// checked in the chat's own lists (classes.csv names the professor).
	js, _ := json.Marshal(e.ChatMessages)
	var all strings.Builder
	for _, b := range files {
		all.WriteString(b)
	}
	for _, leak := range []string{"BADR-MSG", "PROF-MSG", "PROF-DM", "BADR-DM", "PROF-FILE", "BADR-FILE", "GONE-FILE", "Effacé",
		chatClass.String(), herDM.String(), badrDM.String(), herFile.String(), profFile.String(), acct.String(), w.A.Professor.ID.String(), aminaID.String()} {
		if strings.Contains(all.String(), leak) {
			t.Errorf("the export holds %q", leak)
		}
	}
	for _, leak := range []string{"Badr", profName, "Amina"} {
		if strings.Contains(csv, leak) || strings.Contains(string(js), leak) {
			t.Errorf("the chat messages hold the name %q", leak)
		}
	}
	var meta string
	if err := f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'student.data_exported' ORDER BY at DESC, id DESC LIMIT 1`).Scan(&meta); err != nil ||
		!strings.Contains(meta, `"chat_messages": 7`) {
		t.Errorf("audit meta: %s %v", meta, err)
	}
}
