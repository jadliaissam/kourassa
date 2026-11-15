// Package notifytest helps the producers' tests (M7-T01c): students of each
// kind in a class, and what each account was notified, read as the table's
// owner.
package notifytest

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// Student adds a student account of org (accountStatus: active, disabled,
// pending_deletion) to class as a member with status (active, pending,
// rejected, removed). It returns the account and the member.
func Student(t *testing.T, owner *pgxpool.Pool, org, class uuid.UUID, status, accountStatus string) (account, member uuid.UUID) {
	t.Helper()
	account, member = db.NewID(), db.NewID()
	ctx := context.Background()
	if _, err := owner.Exec(ctx, `INSERT INTO accounts (id, kind, org_id, email, display_name, status) VALUES ($1, 'student', $2, $3, 'S', $4)`,
		account, org, account.String()+"@n.test", accountStatus); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, $5)`,
		member, org, class, account, status); err != nil {
		t.Fatal(err)
	}
	return account, member
}

// Group puts members in a new TD group of class and returns it.
func Group(t *testing.T, owner *pgxpool.Pool, org, class uuid.UUID, members ...uuid.UUID) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	g := db.NewID()
	if _, err := owner.Exec(ctx, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $2, $3, 'td', $4)`, g, org, class, "TD"+g.String()[:4]); err != nil {
		t.Fatal(err)
	}
	for _, m := range members {
		if _, err := owner.Exec(ctx, `INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $3, $4, 'td')`, m, g, class, org); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

// Payloads lists the payloads of account's notifications of kind, oldest
// first.
func Payloads(t *testing.T, owner *pgxpool.Pool, account uuid.UUID, kind string) []map[string]any {
	t.Helper()
	rows, err := owner.Query(context.Background(), `SELECT payload::text FROM notifications WHERE account_id = $1 AND kind = $2 ORDER BY created_at, id`, account, kind)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var p map[string]any
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Count is how many notifications of kind exist (anyone's).
func Count(t *testing.T, owner *pgxpool.Pool, kind string) int {
	t.Helper()
	var n int
	if err := owner.QueryRow(context.Background(), `SELECT count(*) FROM notifications WHERE kind = $1`, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Told is how many notification.created events of kind account's user:
// topic holds.
func Told(t *testing.T, owner *pgxpool.Pool, account uuid.UUID, kind string) int {
	t.Helper()
	var n int
	if err := owner.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE topic = $1 AND type = $2 AND payload->>'kind' = $3`,
		"user:"+account.String(), notify.Created, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Keys checks that p holds exactly keys (no free text, score or other field
// slipped in).
func Keys(t *testing.T, p map[string]any, keys ...string) {
	t.Helper()
	if len(p) != len(keys) {
		t.Errorf("payload %v: want exactly %v", p, keys)
		return
	}
	for _, k := range keys {
		if _, ok := p[k]; !ok {
			t.Errorf("payload %v: no %q", p, k)
		}
	}
}

// EmailOn turns the category's email on for each account (every category
// is off by default, M7-T01d3), as the table's owner.
func EmailOn(t *testing.T, owner *pgxpool.Pool, category string, accounts ...uuid.UUID) {
	t.Helper()
	if _, err := owner.Exec(context.Background(), `INSERT INTO notification_prefs (account_id, category, email)
		SELECT unnest($1::uuid[]), $2, true ON CONFLICT (account_id, category) DO UPDATE SET email = true`, accounts, category); err != nil {
		t.Fatal(err)
	}
}

// ClassEmail sets class's switches for categories (the professor's, all
// off by default; M7-T01d4), as the table's owner.
func ClassEmail(t *testing.T, owner *pgxpool.Pool, class uuid.UUID, on bool, categories ...string) {
	t.Helper()
	for _, c := range categories {
		if _, err := owner.Exec(context.Background(), `UPDATE classes SET email_`+pgIdent(c)+` = $2 WHERE id = $1`, class, on); err != nil {
			t.Fatal(err)
		}
	}
}

// pgIdent keeps a category a plain column suffix (the test's own constants).
func pgIdent(c string) string {
	for _, r := range c {
		if (r < 'a' || r > 'z') && r != '_' {
			panic("notifytest: category " + c)
		}
	}
	return c
}
