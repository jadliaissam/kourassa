package mcp

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/ai"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The web app's routes the task tools (MCP-T07) run.
const (
	rRosterCheck   = "POST /app/classes/{id}/roster-imports/check"
	rRosterInline  = "POST /app/classes/{id}/roster-imports/inline"
	rRosterCommit  = "POST /app/classes/{id}/roster-imports/{importId}/commit"
	rRosterDiscard = "POST /app/classes/{id}/roster-imports/{importId}/discard"
	rAIGenerate    = "POST /app/courses/{id}/ai/generate"
	rAIRequest     = "GET /app/ai/requests/{id}"
	rAIDrafts      = "GET /app/courses/{id}/ai/drafts"
	rAICancel      = "POST /app/courses/{id}/ai/generations/{gid}/cancel"
	// maxRosterRows is the roster parser's row cap; maxRosterCSV its size.
	maxRosterRows = 2000
	maxRosterCSV  = 2 << 20
	// aiMargin is kept before a call's deadline to answer in time.
	aiMargin = 3 * time.Second
	// rosterDraftLife: an inline draft left unused this long is pruned.
	rosterDraftLife = time.Hour
)

// rosterColumns are the columns of a roster given as rows, in order.
var rosterColumns = []string{"institutional_id", "name", "name_ar", "email", "cours", "td", "tp"}

// taskWrites are the task tools: roster_import and questions_generate.
func taskWrites() []*Tool {
	cell := func(desc string, max int) Schema {
		return Schema{"type": "string", "maxLength": max, "description": desc}
	}
	rowSchema := Schema{"type": "object", "additionalProperties": false, "properties": Schema{
		"institutional_id": cell("The student's institutional ID (e.g. their student number).", 32),
		"name":             cell("The student's name in Latin script.", 200),
		"name_ar":          cell("The student's name in Arabic script.", 200),
		"email":            cell("The student's email.", 254),
		"cours":            cell("Their lecture group's name.", 100),
		"td":               cell("Their tutorial (TD) group's name.", 100),
		"tp":               cell("Their lab (TP) group's name.", 100),
	}, "required": []string{"name"}}
	col := Schema{"type": "integer", "minimum": 0, "maximum": 19}
	cols := Schema{"type": "array", "items": col, "maxItems": 3}
	mapping := Schema{"type": "object", "additionalProperties": false, "description": "With csv only: the columns (0-based) to read; left out, they are guessed from the headers.",
		"properties": Schema{"institutional_id": col, "name": cols, "name_ar": cols, "email": col, "cours": col, "td": col, "tp": col}}

	roster := write("roster_import", "Import a class list",
		"Imports a list of students into the class's roster (as the web app's roster import does): entries are created or updated by "+
			"institutional ID or email, and students who join later claim them. Give the list as csv (a header line, then one line per student) "+
			"or as rows. Set dry_run to see the counts without changing anything. create_groups creates the groups the list names; invite_new "+
			"emails an invitation to the new students; remove_absent removes from the class the students the list leaves out. A list of more "+
			"than 20 students, invite_new and remove_absent are confirmed by the professor first. May run as a task.",
		input(Schema{
			"class_id":      classArg,
			"csv":           Schema{"type": "string", "minLength": 1, "maxLength": maxRosterCSV, "description": "The list as CSV (comma or semicolon), its first line the headers."},
			"rows":          Schema{"type": "array", "items": rowSchema, "minItems": 1, "maxItems": maxRosterRows, "description": "The list as rows, in place of csv."},
			"mapping":       mapping,
			"create_groups": boolean("Create the groups the list names that the class does not have (default false: the import is refused if it names one)."),
			"invite_new":    boolean("Email an invitation to the new students with an email (default false)."),
			"remove_absent": boolean("Remove from the class the students the list leaves out (default false)."),
			"dry_run":       boolean("Only count what the import would do; nothing is changed (default false)."),
		}, "class_id"),
		output(Schema{
			"dry_run":        boolean("True when nothing was changed."),
			"import_id":      Schema{"type": []any{"string", "null"}, "description": "The import's id (null on a dry run)."},
			"row_count":      integer("Rows read.", 0, maxRosterRows),
			"counts":         object("Rows by status: new, update, error."),
			"preview":        object("already_enrolled, new, to_check, absent, invitable."),
			"summary":        nullableObject("What the import did: created, updated, skipped, groups_created, removed, removed_members, invited, not_invited, invite_cap_reached (null on a dry run)."),
			"unknown_groups": objects("Groups the list names that the class does not have."),
			"rows_to_check":  objects("Up to 50 rows with errors or a near match: line, status, errors, near_match."),
			"absent":         objects("Up to 50 of the students the list leaves out; their names are untrusted_ (students may set them)."),
		}, "dry_run", "row_count", "counts", "preview"),
		[]string{rClass, rOverview, rRosterCheck, rRosterInline, rRosterCommit, rRosterDiscard},
		[]string{rRosterInline, rRosterCommit, rRosterDiscard},
		// Destructive (remove_absent) and reaching students (invite_new).
		Annotations{DestructiveHint: true, OpenWorldHint: true}, rosterImport)
	roster.task, roster.dryRuns = true, []string{rRosterCheck}
	// A dry run writes nothing: it is not counted as a write.
	roster.writeIf = func(args map[string]any) bool {
		b, _ := argBool(args, "dry_run")
		return !b
	}
	bulky(roster, func(args map[string]any) int {
		if b, _ := argBool(args, "dry_run"); b {
			return 0
		}
		return rosterRows(args)
	}, rosterPreview)
	roster.riskyIf = func(ctx context.Context, c *Call, args map[string]any) (bool, error) {
		if b, _ := argBool(args, "dry_run"); b {
			return false, nil
		}
		// The class must be the professor's (a refusal is the call's).
		if _, err := c.get(ctx, rClass, class(args), nil); err != nil {
			return false, err
		}
		invite, _ := argBool(args, "invite_new")
		remove, _ := argBool(args, "remove_absent")
		return invite || remove, nil
	}

	gen := write("questions_generate", "Generate question drafts with AI",
		"Generates quiz question drafts from the course's material with the professor's AI key (or the institution's, with class_id), "+
			"within the AI limits and budget, exactly as the web app's generator does. The drafts are private to the professor and never "+
			"reach the question bank or students until the professor accepts them in the web app. Give a topic, pasted text or course pages "+
			"(item_ids, from materials_list), and kinds and count (or counts per kind). May run as a task; without one, a generation still "+
			"running after about 25 seconds is answered as running, and its drafts appear in the web app.",
		input(Schema{
			"course_id": id("The course's id (from courses_list)."),
			"provider":  enum("The AI provider whose key serves.", ai.Providers...),
			"topic":     Schema{"type": "string", "maxLength": 500, "description": "The questions' topic."},
			"text":      Schema{"type": "string", "maxLength": 30000, "description": "Material to ask about, pasted."},
			"item_ids":  Schema{"type": "array", "items": Schema{"type": "string", "format": "uuid"}, "maxItems": 20, "description": "The course's pages to ask about."},
			"kinds":     Schema{"type": "array", "items": Schema{"type": "string", "enum": ai.GenKinds}, "minItems": 1, "maxItems": len(ai.GenKinds), "description": "The kinds of questions, with count."},
			"count":     integer("How many questions, with kinds (1 to 10).", 1, 10),
			"counts":    object("How many questions per kind (0 to 10 each, 1 to 10 together), in place of kinds and count."),
			"level":     enum("The difficulty (default mixed).", ai.Levels...),
			"language":  enum("The questions' language (default fr).", "fr", "ar", "en"),
			"class_id":  id("A class of this course whose institution's AI key may serve."),
		}, "course_id", "provider"),
		output(Schema{
			"status":        enum("done: the drafts are listed; running: still generating (a failed generation is a tool error ai_failed).", "done", "running"),
			"generation_id": str("The generation's id."),
			"drafts":        objects("The drafts made (done): id, kind, prompt_md, choices, value, number, tolerance, accepted, status (ready, review, duplicate, off_source)."),
		}, "status", "generation_id", "drafts"),
		[]string{rAIGenerate, rAIRequest, rAIDrafts, rAICancel}, []string{rAIGenerate, rAICancel},
		// The drafts reach nobody (OpenWorldHint marks the tools that reach students).
		Annotations{}, questionsGenerate)
	gen.task = true
	return []*Tool{roster, gen}
}

// rosterRows is how many rows the call gives (the csv's lines after the
// header).
func rosterRows(args map[string]any) int {
	if n := length(args, "rows"); n > 0 {
		return n
	}
	s := strings.TrimSpace(argStr(args, "csv"))
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n")
}

// rosterCSV is the call's list as CSV, and the mapping to read it with
// (nil: guessed). Exactly one of csv and rows is given.
func rosterCSV(args map[string]any) (string, map[string]any, error) {
	text, hasCSV := args["csv"].(string)
	rows, _ := args["rows"].([]any)
	m, hasMapping := args["mapping"].(map[string]any)
	switch {
	case hasCSV == (len(rows) > 0):
		return "", nil, toolErr("invalid_argument", "give the list as csv or as rows (one of the two)")
	case hasCSV:
		if !hasMapping {
			m = nil
		}
		return text, m, nil
	case hasMapping:
		return "", nil, toolErr("invalid_argument", "mapping goes with csv only")
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write(rosterColumns)
	used := map[string]bool{}
	for _, r := range rows {
		row, _ := r.(map[string]any)
		line := make([]string, len(rosterColumns))
		for i, k := range rosterColumns {
			if v := strings.TrimSpace(argStr(row, k)); v != "" {
				line[i], used[k] = v, true
			}
		}
		_ = w.Write(line)
	}
	w.Flush()
	m = map[string]any{"name": []int{1}}
	if !used["institutional_id"] && !used["email"] {
		return "", nil, toolErr("invalid_argument", "each row needs an institutional_id or an email")
	}
	for i, k := range rosterColumns {
		if !used[k] || k == "name" {
			continue
		}
		if k == "name_ar" {
			m[k] = []int{i}
		} else {
			m[k] = i
		}
	}
	return b.String(), m, nil
}

// rosterCheck dry-runs the list against the class: the import's headers,
// row count and mapping, and the preview.
func rosterCheck(ctx context.Context, c *Call, args map[string]any) (imp, pv map[string]any, err error) {
	text, m, err := rosterCSV(args)
	if err != nil {
		return nil, nil, err
	}
	body := map[string]any{"csv": text}
	if m != nil {
		body["mapping"] = m
	}
	out, err := c.dryRun(ctx, rRosterCheck, class(args), body)
	if err != nil {
		return nil, nil, err
	}
	imp, _ = out["import"].(map[string]any)
	pv, _ = out["preview"].(map[string]any)
	if imp == nil || pv == nil {
		return nil, nil, errors.New("mcp: roster check: unexpected answer")
	}
	return imp, pv, nil
}

func numOf(m map[string]any, k string) int {
	n, _ := m[k].(float64)
	return int(n)
}

// rosterPreview says, in French, what the import would do: the dry run's
// counts (no student's name: those go in details, untrusted_).
func rosterPreview(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
	title, _, err := classPreview(ctx, c, argStr(args, "class_id"))
	if err != nil {
		return nil, err
	}
	imp, pv, err := rosterCheck(ctx, c, args)
	if err != nil {
		return nil, err
	}
	counts, _ := pv["counts"].(map[string]any)
	sum, _ := pv["summary"].(map[string]any)
	invite, _ := argBool(args, "invite_new")
	remove, _ := argBool(args, "remove_absent")
	create, _ := argBool(args, "create_groups")
	msg := fmt.Sprintf("Importer une liste de %s dans la classe « %s » : %s, %s, %s ; %s déjà inscrit(s).",
		plural(numOf(imp, "row_count"), "ligne", "lignes"), title, plural(numOf(counts, "new"), "nouvelle entrée", "nouvelles entrées"),
		plural(numOf(counts, "update"), "mise à jour", "mises à jour"), plural(numOf(counts, "error"), "ligne en erreur (ignorée)", "lignes en erreur (ignorées)"),
		itoa(numOf(sum, "already_enrolled")))
	absent := numOf(sum, "absent")
	if remove {
		msg += " " + plural(absent, "étudiant absent de la liste sera retiré", "étudiants absents de la liste seront retirés") + " de la classe."
	} else if absent > 0 {
		msg += " " + plural(absent, "étudiant absent de la liste reste", "étudiants absents de la liste restent") + " dans la classe."
	}
	if invite {
		msg += " " + plural(numOf(sum, "invitable"), "invitation sera envoyée", "invitations seront envoyées") + " par e-mail."
	}
	if groups := list(pv, "unknown_groups"); len(groups) > 0 {
		if create {
			msg += " " + plural(len(groups), "groupe sera créé", "groupes seront créés") + "."
		} else {
			msg += " La liste nomme " + plural(len(groups), "groupe inconnu", "groupes inconnus") + " : l'import sera refusé sans create_groups."
		}
	}
	return &Preview{Message: msg, Details: map[string]any{"class_id": argStr(args, "class_id"), "row_count": numOf(imp, "row_count"),
		"counts": counts, "preview": sum, "absent": absentRows(pv)},
		// The run removes only the absent students the professor saw.
		Bind: map[string]any{"absent": absent, "absent_digest": pv["absent_digest"]}}, nil
}

// absentRows are the preview's absent students, their names untrusted.
func absentRows(pv map[string]any) []any {
	out := []any{}
	for i, a := range list(pv, "absent") {
		if i == 50 {
			break
		}
		if m, ok := a.(map[string]any); ok {
			out = append(out, untrusted(keep(m, "entry_id", "member_id", "institutional_id", "name", "alt_name"),
				map[string]string{"name": "untrusted_name", "alt_name": "untrusted_alt_name"}))
		}
	}
	return out
}

// rosterImport runs the web app's import: the dry run, then (unless
// dry_run) a draft of the list, the commit (sealed first when it runs as a
// task: from then on it is not cancelled) with the absent students' count
// and digest of the confirmed preview; a commit refused discards the
// draft.
func rosterImport(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
	imp, pv, err := rosterCheck(ctx, c, args)
	if err != nil {
		return nil, "", err
	}
	rowsToCheck := []any{}
	for _, r := range list(pv, "rows") {
		if m, ok := r.(map[string]any); ok {
			rowsToCheck = append(rowsToCheck, keep(m, "line", "status", "errors", "near_match", "enrolled"))
		}
	}
	sum, _ := pv["summary"].(map[string]any)
	out := map[string]any{"dry_run": true, "import_id": nil, "row_count": numOf(imp, "row_count"), "counts": pv["counts"], "preview": sum,
		"summary": nil, "unknown_groups": list(pv, "unknown_groups"), "rows_to_check": rowsToCheck, "absent": absentRows(pv)}
	if b, _ := argBool(args, "dry_run"); b {
		return out, "Dry run: nothing was changed.", nil
	}
	text, _, err := rosterCSV(args)
	if err != nil {
		return nil, "", err
	}
	created, err := c.send(ctx, rRosterInline, class(args), map[string]any{"csv": text, "file_name": "liste-mcp.csv"})
	if err != nil {
		return nil, "", err
	}
	im, _ := created["import"].(map[string]any)
	importID, _ := im["id"].(string)
	path := map[string]string{"id": argStr(args, "class_id"), "importId": importID}
	discard := func() {
		_, _ = c.send(context.WithoutCancel(ctx), rRosterDiscard, path, nil)
	}
	if err := c.seal(ctx); err != nil {
		discard()
		return nil, "", err
	}
	body := map[string]any{"mapping": imp["mapping"]}
	for _, k := range []string{"create_groups", "invite_new", "remove_absent"} {
		b, _ := argBool(args, k)
		body[k] = b
	}
	if b, _ := argBool(args, "remove_absent"); b {
		// The absent students the confirmed preview showed (remove_absent is
		// always confirmed); the commit refuses (absent_changed) when the
		// class's absent students differ now.
		expected, digest := numOf(sum, "absent"), pv["absent_digest"]
		if c.confirmed != nil {
			expected, digest = numOf(c.confirmed, "absent"), c.confirmed["absent_digest"]
		}
		body["expected_absent"], body["expected_absent_digest"] = expected, digest
	}
	res, err := c.send(ctx, rRosterCommit, path, body)
	if err != nil {
		discard()
		return nil, "", err
	}
	done, _ := res["summary"].(map[string]any)
	out["dry_run"], out["import_id"], out["summary"] = false, importID, done
	return out, fmt.Sprintf("Imported: %d created, %d updated, %d skipped.", numOf(done, "created"), numOf(done, "updated"), numOf(done, "skipped")), nil
}

// generateBody is the web app's generate request of the call.
func generateBody(args map[string]any) map[string]any {
	b := pick(args, "provider", "topic", "text", "item_ids", "kinds", "count", "counts", "level", "class_id")
	b["language"] = "fr"
	if l := argStr(args, "language"); l != "" {
		b["language"] = l
	}
	return b
}

// questionsGenerate starts the web app's generation (its caps and budget
// apply; a refusal is the call's), then waits for the AI request until
// it ends or the call's time is nearly up, and answers the drafts it made.
// As a task, the request's id is kept, so a run that starts over waits for
// the same generation; a cancelled task cancels the generation.
func questionsGenerate(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
	course := map[string]string{"id": argStr(args, "course_id")}
	gid, _ := c.resumed()["generation_id"].(string)
	// cancelGen stops the generation as the web app's cancel does (its
	// budget hold and drafts with it); 409: it had already ended.
	cancelGen := func() error {
		_, err := c.send(context.WithoutCancel(ctx), rAICancel, map[string]string{"id": argStr(args, "course_id"), "gid": gid}, nil)
		var he *httpx.Error
		if err != nil && !(errors.As(err, &he) && he.Status == 409) {
			return err
		}
		return errTaskCancelled
	}
	if gid == "" {
		// A task cancelled before its run starts nothing.
		if gone, err := c.cancelled(ctx); err != nil {
			return nil, "", err
		} else if gone {
			return nil, "", errTaskCancelled
		}
		started, err := c.send(ctx, rAIGenerate, course, generateBody(args))
		if err != nil {
			return nil, "", err
		}
		gid, _ = started["id"].(string)
		c.s.at("generation_started")
		if err := c.saveProgress(ctx, map[string]any{"generation_id": gid}); err != nil {
			if errors.Is(err, errTaskCancelled) {
				// Cancelled while the generation started: it stops too.
				return nil, "", cancelGen()
			}
			return nil, "", err
		}
	}
	until := time.Now().Add(TaskRunLimit)
	if d, ok := ctx.Deadline(); ok {
		until = d.Add(-aiMargin)
	}
	out := map[string]any{"status": "running", "generation_id": gid, "drafts": []any{}}
	for {
		r, err := c.get(ctx, rAIRequest, map[string]string{"id": gid}, nil)
		if err != nil {
			return nil, "", err
		}
		st, _ := r["status"].(string)
		switch st {
		case "done":
			drafts, err := c.get(ctx, rAIDrafts, course, nil)
			if err != nil {
				return nil, "", err
			}
			mine := []any{}
			for _, d := range list(drafts, "drafts") {
				if m, ok := d.(map[string]any); ok && m["request_id"] == gid {
					mine = append(mine, keep(m, "id", "kind", "prompt_md", "choices", "value", "number", "tolerance", "accepted",
						"blanks", "max_words", "language", "points", "source_quote", "status"))
				}
			}
			out["status"], out["drafts"] = "done", mine
			return out, count(len(mine), "draft made; the professor accepts it in the web app", "drafts made; the professor accepts them in the web app"), nil
		case "failed", "canceled":
			code, _ := r["error_code"].(string)
			return nil, "", &ToolError{Code: "ai_failed", APICode: code, Message: "the generation " + st + "; nothing was added",
				Extra: map[string]any{"generation_id": gid}}
		}
		if gone, err := c.cancelled(ctx); err != nil {
			return nil, "", err
		} else if gone {
			return nil, "", cancelGen()
		}
		if !time.Now().Add(c.s.aiPoll).Before(until) {
			return out, "The generation is still running: its drafts will appear in the web app's AI drafts.", nil
		}
		select {
		case <-ctx.Done():
			return nil, "", ctx.Err()
		case <-time.After(c.s.aiPoll):
		}
	}
}
