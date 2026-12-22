package db_test

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// "Every shown name goes through app_name" (docs/plans/NAMES.md decision 5,
// N-T02s): a query that reads accounts.display_name shows it as
// app_name(x.display_name, x.display_name_ar), which picks the Arabic name in
// the Arabic interface (app.locale). A query that reads the stored names
// themselves is on shownNamesAllowed with its reason: the own account, the
// data export, a whole row whose caller picks with names.Pick, or an output
// to someone other than the requester (decision 7). Matching on the name
// (LIKE, app_fold) is search, not display (N-T03s), and writes are not reads.
var shownNamesAllowed = map[string]string{
	// The whole row: the own account and authentication. A caller that shows
	// another account's name picks with names.Pick (professors.shown).
	"CreateAccount":               "whole row (RETURNING *): the new account",
	"CreatePasswordAccount":       "whole row (RETURNING *): the new account",
	"GetAccount":                  "whole row: own account, or a caller that picks with names.Pick",
	"GetGlobalAccountByEmail":     "whole row: sign-in and invites",
	"GetGlobalAccountByGoogleSub": "whole row: Google sign-in",
	"MarkEmailVerified":           "whole row (RETURNING *): the own account",
	"GetProfessor":                "whole row: the admin's professor page picks with names.Pick (professors.shown)",
	// The own account's profile: both stored names (decision 5).
	"GetStudentProfile": "own profile: both stored names",
	"SetStudentContact": "own profile (RETURNING *): both stored names",
	"SetProfessorNames": "own profile (UX12-T07s): the professor edits both stored names",
	// Both names for the grading-suggestion pseudonymizer (decision 12).
	"SuggestAssignmentTarget": "both names: the pseudonymizer replaces each",
	"SuggestAnswerTarget":     "both names: the pseudonymizer replaces each",
	// The student's data export: the stored names (decision 7).
	"ExportAccount":    "data export: the stored names",
	"ExportClasses":    "data export",
	"ExportProjects":   "data export",
	"ExportPhdRecords": "data export",
	// Outputs to someone other than the requester (decision 7, N-T04s).
	"PublicationContext": "email: both names, mailer.Name picks per recipient's locale",
	"McpProfessorName":   "email to the platform admins (MCP-T03): both names, mailer.Name picks per recipient's locale",
	"ProjectorCheckIns":  "projector: both names, TickerName of each; the room's screen picks",
	// The French order of the org's student look-ups is the index's
	// (accounts_org_active_students_idx, 00139); the Ar variants on the Arabic one (00158).
	"SearchOrgActiveStudents":         "French order: lower(display_name), the index's expression (the Ar variant in Arabic)",
	"SearchOrgActiveStudentsForPhd":   "French order: lower(display_name), the index's expression (the Ar variant in Arabic)",
	"SearchOrgActiveStudentsAr":       "Arabic order: lower(coalesce(display_name_ar, display_name)), app_name in ar and the expression of accounts_org_active_students_ar_idx (00158)",
	"SearchOrgActiveStudentsForPhdAr": "Arabic order: lower(coalesce(display_name_ar, display_name)), app_name in ar and the expression of accounts_org_active_students_ar_idx (00158)",
}

var (
	accountsAlias = regexp.MustCompile(`(?i)\baccounts\b(?:\s+(?:as\s+)?([a-z_]\w*))?`)
	// app_name (or app_alt_name, the other version: 00159) over one row's
	// two names; the aliases are compared in Go.
	appNameCall = regexp.MustCompile(`(?i)\bapp_(?:alt_)?name\(\s*(?:(\w+)\.)?display_name\s*,\s*(?:(\w+)\.)?display_name_ar\s*\)`)
	// Matching (search, N-T03s) and writes do not show a name.
	nameMatch  = regexp.MustCompile(`(?i)(?:\bapp_fold\(\s*(?:\w+\.)?display_name\s*\)|\blower\(\s*(?:\w+\.)?display_name\s*\)\s+like\b|(?:\w+\.)?display_name\s+like\b)`)
	nameWrite  = regexp.MustCompile(`(?i)\bdisplay_name(?:_ar)?\s*=\s*(@|sqlc\.)`)
	insertCols = regexp.MustCompile(`(?is)\binsert\s+into\s+accounts\s*\([^)]*\)`)
	selectStar = regexp.MustCompile(`(?is)\bselect\s+\*\s+from\s+accounts\b|\breturning\s+\*`)
	nameRef    = regexp.MustCompile(`(?i)(\w+\.)?\bdisplay_name\b`)
	// A query that defines its own display_name column (a CTE or a derived
	// table) may name it bare.
	ownNameColumn = regexp.MustCompile(`(?is)\bwith\b.*\bas\s+display_name\b`)
)

var sqlKeywords = map[string]bool{"where": true, "on": true, "set": true, "using": true, "join": true, "left": true,
	"inner": true, "cross": true, "order": true, "group": true, "limit": true, "returning": true, "union": true,
	"values": true, "for": true, "and": true, "or": true, "offset": true, "joined": true, "is": true}

// wholeRow finds a read of an accounts row as a whole through alias a: a.*,
// sqlc.embed(a), (a).*, to_json(a), to_jsonb(a), row_to_json(a), or a bare a
// in a select list.
func wholeRow(body, a string) string {
	q := regexp.QuoteMeta(a)
	re := regexp.MustCompile(`(?is)(?:\b` + q + `\.\*|\(` + q + `\)\.\*|\bsqlc\.embed\(\s*` + q + `\s*\)|\b(?:to_json|to_jsonb|row_to_json)\(\s*` + q + `\s*\)|\bselect\s+(?:distinct\s+)?` + q + `\s*(?:,|\bfrom\b)|,\s*` + q + `\s*(?:,|\bfrom\b))`)
	return re.FindString(body)
}

// rawNameRead returns the first raw read of accounts.display_name in body (a
// comment-free query or function body), "" when it has none.
func rawNameRead(body string) string {
	aliases := map[string]bool{}
	present := false
	for _, m := range accountsAlias.FindAllStringSubmatch(body, -1) {
		present = true
		if a := strings.ToLower(m[1]); a != "" && !sqlKeywords[a] {
			aliases[a] = true
		}
	}
	if !present {
		return ""
	}
	aliases["accounts"] = true // accounts.display_name
	isUpdateOrInsert := regexp.MustCompile(`(?i)^\s*(?:update|insert\s+into)\s+accounts\b`).MatchString(body)
	if m := selectStar.FindString(body); m != "" && (!strings.HasPrefix(strings.ToLower(m), "returning") || isUpdateOrInsert) {
		return m
	}
	for a := range aliases {
		if a == "accounts" {
			continue
		}
		if m := wholeRow(body, a); m != "" {
			return m
		}
	}
	// app_name(x.display_name, x.display_name_ar) shows one row's name; with
	// two different rows it is a raw read of the first.
	rest := appNameCall.ReplaceAllStringFunc(body, func(m string) string {
		g := appNameCall.FindStringSubmatch(m)
		if strings.EqualFold(g[1], g[2]) {
			return " "
		}
		return m
	})
	rest = nameMatch.ReplaceAllString(rest, " ")
	rest = nameWrite.ReplaceAllString(rest, " ${1}")
	rest = insertCols.ReplaceAllString(rest, " ")
	ownColumn := ownNameColumn.MatchString(rest)
	for _, loc := range nameRef.FindAllStringSubmatchIndex(rest, -1) {
		ref := rest[loc[0]:loc[1]]
		if loc[2] >= 0 {
			if aliases[strings.ToLower(strings.TrimSuffix(rest[loc[2]:loc[3]], "."))] {
				return ref
			}
			continue
		}
		// A bare column: not an output alias (AS display_name), a parameter,
		// or the query's own display_name column.
		before := strings.ToLower(strings.TrimRight(rest[:loc[0]], " \t\r\n"))
		if strings.HasSuffix(before, " as") || strings.HasSuffix(before, "@") || strings.HasSuffix(before, "narg(") || strings.HasSuffix(before, "arg(") || ownColumn {
			continue
		}
		return ref
	}
	return ""
}

func TestShownNamesUseAppName(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("queries", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no query files: %v", err)
	}
	seen := map[string]bool{}
	var bad []string
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(src)
		idx := queryHeader.FindAllStringSubmatchIndex(s, -1)
		for i, m := range idx {
			end := len(s)
			if i+1 < len(idx) {
				end = idx[i+1][0]
			}
			name := s[m[2]:m[3]]
			body := sqlBlockComment.ReplaceAllString(s[m[0]:end], " ")
			body = sqlLineComment.ReplaceAllString(body, "")
			raw := rawNameRead(body)
			if raw == "" {
				continue
			}
			seen[name] = true
			if _, ok := shownNamesAllowed[name]; !ok {
				bad = append(bad, filepath.Base(f)+": "+name+" reads "+raw+" without app_name(x.display_name, x.display_name_ar)")
			}
		}
	}
	for name := range shownNamesAllowed {
		if !seen[name] {
			bad = append(bad, name+": on the allow-list but reads no stored name (remove it)")
		}
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Error(b)
	}
}

// The detector itself: each raw read is found, each shown or matching use is not.
func TestRawNameRead(t *testing.T) {
	cases := []struct {
		sql  string
		want bool
	}{
		{"SELECT a.display_name FROM class_members m JOIN accounts a ON a.id = m.account_id", true},
		{"SELECT acc.display_name AS name FROM x JOIN accounts acc ON true ORDER BY lower(acc.display_name)", true},
		{"SELECT x FROM y ORDER BY lower(a.display_name) FROM accounts a", true},
		{"SELECT id, display_name FROM accounts WHERE id = @id", true},
		{"SELECT * FROM accounts WHERE id = @id", true},
		{"UPDATE accounts SET locale = @locale WHERE id = @id RETURNING *", true},
		{"SELECT sqlc.embed(a) FROM accounts a", true},
		{"SELECT app_name(a.display_name, a.display_name_ar) AS display_name FROM accounts a ORDER BY lower(app_name(a.display_name, a.display_name_ar))", false},
		{"SELECT app_name(display_name, display_name_ar) AS display_name FROM accounts WHERE lower(display_name) LIKE @p", false},
		{"SELECT a.id FROM accounts a WHERE app_fold(a.display_name) LIKE @p", false},
		{"SELECT app_name(a.display_name, a.display_name_ar), coalesce(app_alt_name(a.display_name, a.display_name_ar), '') FROM accounts a WHERE app_fold(a.display_name_ar) LIKE @p", false},
		{"SELECT app_alt_name(a.display_name, b.display_name_ar) FROM accounts a JOIN accounts b ON b.id = a.id", true},
		{"INSERT INTO accounts (id, display_name) VALUES (@id, @display_name)", false},
		{"UPDATE accounts SET display_name = @display_name WHERE id = @id", false},
		{"SELECT mb.display_name FROM mb JOIN accounts a ON a.id = mb.id", false},
		// The colleague look-up reads its name inside app_find_colleague,
		// which this detector cannot see from the query;
		// TestFunctionsShowAppName checks the function's body (00159).
		{"SELECT d.display_name FROM app_find_colleague(@e) AS d (id, display_name)", false},
		{"SELECT accounts.display_name FROM accounts WHERE id = @id", true},
		{"SELECT m.id, display_name FROM class_members m JOIN accounts a ON a.id = m.account_id", true},
		{"SELECT to_jsonb(a) FROM accounts a", true},
		{"SELECT row_to_json(a) FROM class_members m JOIN accounts a ON a.id = m.account_id", true},
		{"SELECT a FROM accounts a WHERE a.id = @id", true},
		{"SELECT m.id, a FROM class_members m JOIN accounts a ON a.id = m.account_id", true},
		{"SELECT app_name(a.display_name, b.display_name_ar) FROM accounts a JOIN accounts b ON b.id = a.id", true},
		{"WITH h AS (SELECT app_name(a.display_name, a.display_name_ar) AS display_name FROM accounts a) SELECT display_name FROM h ORDER BY lower(display_name)", false},
		{"SELECT a.id FROM accounts a JOIN classes c ON c.owner_id = a.id", false},
		{"INSERT INTO files (id) VALUES (@id) RETURNING *", false},
	}
	for _, c := range cases {
		if got := rawNameRead(c.sql) != ""; got != c.want {
			t.Errorf("%q: raw read %v, want %v", c.sql, got, c.want)
		}
	}
}

// The SQL functions of the migrations whose latest body reads
// accounts.display_name: each shows it through app_name or is here with its
// reason (docs/plans/NAMES.md decision 5).
var functionNamesAllowed = map[string]string{
	// The weekly MCP suggestion's email to the platform admins (MCP-T03):
	// both names, mailer.Name picks per recipient's locale.
	"app_mcp_alert_repeated": "email: both names, mailer.Name picks per recipient's locale",
}

var (
	fnEvent  = regexp.MustCompile(`(?is)\bdrop\s+function\s+(?:if\s+exists\s+)?(\w+)|\bcreate\s+(?:or\s+replace\s+)?function\s+(\w+)\s*\(`)
	fnBody   = regexp.MustCompile(`(?is)\bas\s+(\$\w*\$)`)
	gooseUp  = regexp.MustCompile(`(?m)^--\s*\+goose\s+Down\b`)
	fnLineCm = regexp.MustCompile(`--[^\n]*`)
)

// latestFunctionBodies is each function's body as the migrations leave it
// (Up sections in order; a dropped function is gone until created again).
func latestFunctionBodies(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("migrations", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations: %v", err)
	}
	sort.Strings(files)
	bodies := map[string]string{}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		up := strings.ReplaceAll(string(src), "\r\n", "\n")
		if loc := gooseUp.FindStringIndex(up); loc != nil {
			up = up[:loc[0]]
		}
		for _, m := range fnEvent.FindAllStringSubmatchIndex(up, -1) {
			if m[2] >= 0 {
				delete(bodies, strings.ToLower(up[m[2]:m[3]]))
				continue
			}
			name := strings.ToLower(up[m[4]:m[5]])
			rest := up[m[1]:]
			q := fnBody.FindStringSubmatchIndex(rest)
			if q == nil {
				t.Fatalf("%s: no body for %s", filepath.Base(f), name)
			}
			tag := rest[q[2]:q[3]]
			body := rest[q[1]:]
			end := strings.Index(body, tag)
			if end < 0 {
				t.Fatalf("%s: unterminated body of %s", filepath.Base(f), name)
			}
			bodies[name] = body[:end]
		}
	}
	return bodies
}

func TestFunctionsShowAppName(t *testing.T) {
	seen := map[string]bool{}
	for name, body := range latestFunctionBodies(t) {
		raw := rawNameRead(fnLineCm.ReplaceAllString(body, ""))
		if raw == "" {
			continue
		}
		seen[name] = true
		if _, ok := functionNamesAllowed[name]; !ok {
			t.Errorf("function %s reads %s without app_name(x.display_name, x.display_name_ar)", name, raw)
		}
	}
	for name := range functionNamesAllowed {
		if !seen[name] {
			t.Errorf("function %s: on the allow-list but reads no stored name (remove it)", name)
		}
	}
}

// "Every shown official-list name goes through app_name" (NAMES.md decisions
// 9 and 10, N-T05s): a query that reads roster_entries.name through an alias
// (or as roster_entries.name, or the whole row) shows it as
// app_name(e.name, e.name_ar) or app_alt_name(e.name, e.name_ar), or is on
// rosterNamesAllowed with its reason. Writes are not reads. A bare "name" is
// not checked: too many tables have one; the roster queries alias the table.
var rosterNamesAllowed = map[string]string{
	"ListRosterKeys":          "near match: compares the stored versions, each with the same one (decision 10); shows app_name",
	"GetRosterEntryForUpdate": "whole row (SELECT *): the confirmation checks the claim and the keys, shows no name",
}

var (
	rosterAlias   = regexp.MustCompile(`(?i)\broster_entries\b(?:\s+(?:as\s+)?([a-z_]\w*))?`)
	rosterAppName = regexp.MustCompile(`(?i)\bapp_(?:alt_)?name\(\s*(\w+)\.name\s*,\s*(\w+)\.name_ar\s*\)`)
	rosterStar    = regexp.MustCompile(`(?is)\bselect\s+\*\s+from\s+roster_entries\b|\breturning\s+\*`)
	rosterWrite   = regexp.MustCompile(`(?i)\bname(?:_ar)?\s*=\s*(@|sqlc\.|case\b)`)
	rosterInsert  = regexp.MustCompile(`(?is)\binsert\s+into\s+roster_entries\s*\([^)]*\)`)
	rosterNameRef = regexp.MustCompile(`(?i)\b(\w+)\.name\b`)
)

// rawRosterNameRead returns the first raw read of roster_entries.name in body,
// "" when it has none.
func rawRosterNameRead(body string) string {
	aliases := map[string]bool{}
	present := false
	for _, m := range rosterAlias.FindAllStringSubmatch(body, -1) {
		present = true
		if a := strings.ToLower(m[1]); a != "" && !sqlKeywords[a] {
			aliases[a] = true
		}
	}
	if !present {
		return ""
	}
	aliases["roster_entries"] = true
	if m := rosterStar.FindString(body); m != "" {
		return m
	}
	for a := range aliases {
		if a == "roster_entries" {
			continue
		}
		if m := wholeRow(body, a); m != "" {
			return m
		}
	}
	rest := rosterAppName.ReplaceAllStringFunc(body, func(m string) string {
		g := rosterAppName.FindStringSubmatch(m)
		if strings.EqualFold(g[1], g[2]) {
			return " "
		}
		return m
	})
	rest = rosterWrite.ReplaceAllString(rest, " ${1}")
	rest = rosterInsert.ReplaceAllString(rest, " ")
	for _, m := range rosterNameRef.FindAllStringSubmatch(rest, -1) {
		if aliases[strings.ToLower(m[1])] {
			return m[0]
		}
	}
	return ""
}

func TestRosterNamesUseAppName(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("queries", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no query files: %v", err)
	}
	seen := map[string]bool{}
	var bad []string
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(src)
		idx := queryHeader.FindAllStringSubmatchIndex(s, -1)
		for i, m := range idx {
			end := len(s)
			if i+1 < len(idx) {
				end = idx[i+1][0]
			}
			name := s[m[2]:m[3]]
			body := sqlBlockComment.ReplaceAllString(s[m[0]:end], " ")
			body = sqlLineComment.ReplaceAllString(body, "")
			raw := rawRosterNameRead(body)
			if raw == "" {
				continue
			}
			seen[name] = true
			if _, ok := rosterNamesAllowed[name]; !ok {
				bad = append(bad, filepath.Base(f)+": "+name+" reads "+raw+" without app_name(e.name, e.name_ar)")
			}
		}
	}
	for name := range rosterNamesAllowed {
		if !seen[name] {
			bad = append(bad, name+": on the allow-list but reads no stored roster name (remove it)")
		}
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Error(b)
	}
}

func TestRawRosterNameRead(t *testing.T) {
	cases := []struct {
		sql  string
		want bool
	}{
		{"SELECT e.name FROM roster_entries e", true},
		{"SELECT x FROM roster_entries e ORDER BY lower(e.name)", true},
		{"SELECT roster_entries.name FROM roster_entries", true},
		{"SELECT * FROM roster_entries WHERE id = @id", true},
		{"SELECT to_jsonb(e) FROM roster_entries e", true},
		{"SELECT app_name(e.name, e.name_ar), coalesce(app_alt_name(e.name, e.name_ar), '') FROM roster_entries e ORDER BY lower(app_name(e.name, e.name_ar))", false},
		{"SELECT app_name(e.name, c.name_ar) FROM roster_entries e JOIN roster_entries c ON true", true},
		{"SELECT g.name FROM roster_entries e JOIN class_groups g ON g.id = ANY(e.group_ids)", false},
		{"INSERT INTO roster_entries (id, name, name_ar) VALUES (@id, @name, sqlc.narg(name_ar))", false},
		{"UPDATE roster_entries SET name = @name, name_ar = CASE WHEN @set THEN @v ELSE name_ar END WHERE id = @id", false},
		{"SELECT 1 FROM roster_entries c WHERE c.claimed_by = @id", false},
	}
	for _, c := range cases {
		if got := rawRosterNameRead(c.sql) != ""; got != c.want {
			t.Errorf("%q: raw read %v, want %v", c.sql, got, c.want)
		}
	}
}
