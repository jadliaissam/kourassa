package db_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// seedGlobalSurvey is a global survey of b (owned by its professor), a
// draft with its public link.
func seedGlobalSurvey(ctx context.Context, q *dbq.Queries, b testdb.Tenant) (uuid.UUID, error) {
	id, cp := db.NewID(), int32(500)
	token := strings.ReplaceAll(uuid.NewString(), "-", "")
	return id, q.CreateSurvey(ctx, dbq.CreateSurveyParams{ID: id, OrgID: b.Org.ID, OwnerID: &b.Professor.ID, Title: "Recherche",
		Anonymous: true, MaxResponses: 1, GroupIds: []uuid.UUID{}, Access: "public", PublicToken: &token, PublicCap: &cp, PublicPow: true})
}

// TestSurveysGlobalMigration (SG-T01s, migration 00174): a class survey
// written before stays valid (scope class, no owner); the CHECKs refuse a
// global survey that is not public and identity-free, or open without a
// validity date, and a scope that disagrees with class_id or owner_id; a
// global survey's children (class_id NULL) stay in its org and go with it;
// app_public_survey and app_due_surveys read a global survey; down removes
// the global surveys and keeps the class ones, up again restores 00174.
func TestSurveysGlobalMigration(t *testing.T) {
	ctx := context.Background()
	url := testdb.URL(t)
	pool := testdb.Pool(t, url)
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB := stdlib.OpenDB(*cfg)
	defer sqlDB.Close()
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, db.Migrations())
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) error {
		_, err := pool.Exec(ctx, sql, args...)
		return err
	}
	must := func(sql string, args ...any) {
		t.Helper()
		if err := exec(sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return n
	}
	refused := func(constraint, sql string, args ...any) {
		t.Helper()
		err := exec(sql, args...)
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.ConstraintName != constraint {
			t.Errorf("want %s, got %v", constraint, err)
		}
	}

	tn := testdb.NewTenant(t, pool, "sg174")
	q := dbq.New(pool)
	c, err := seedClass(ctx, q, tn)
	if err != nil {
		t.Fatal(err)
	}

	// A class survey written before 00174, with a page.
	if _, err := p.DownTo(ctx, 173); err != nil {
		t.Fatalf("down to 173: %v", err)
	}
	old := db.NewID()
	must(`INSERT INTO surveys (id, org_id, class_id, title) VALUES ($1, $2, $3, 'Avant')`, old, tn.Org.ID, c.ID)
	must(`INSERT INTO survey_pages (id, survey_id, org_id, class_id, position) VALUES ($1, $2, $3, $4, 0)`, db.NewID(), old, tn.Org.ID, c.ID)
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if n := count(`SELECT count(*) FROM surveys WHERE id = $1 AND scope = 'class' AND owner_id IS NULL AND class_id = $2`, old, c.ID); n != 1 {
		t.Fatalf("the class survey after up: %d", n)
	}

	// The CHECKs.
	const ins = `INSERT INTO surveys (id, org_id, class_id, scope, owner_id, title, status, closes_at, anonymous, allow_draft, access,
		public_token, public_cap, group_ids) VALUES ($1, $2, $3, $4, $5, 'x', $6, $7, $8, $9, $10, $11, $12, $13)`
	tok := func() *string { s := strings.ReplaceAll(uuid.NewString(), "-", ""); return &s }
	cp := int32(500)
	later := time.Now().Add(24 * time.Hour)
	prof := tn.Professor.ID
	none := []uuid.UUID{}
	refused("surveys_global_shape_check", ins, db.NewID(), tn.Org.ID, nil, "global", prof, "draft", nil, true, false, "signin", nil, nil, none)
	refused("surveys_global_shape_check", ins, db.NewID(), tn.Org.ID, nil, "global", prof, "draft", nil, true, false, "both", tok(), cp, none)
	refused("surveys_global_shape_check", ins, db.NewID(), tn.Org.ID, nil, "global", prof, "draft", nil, false, false, "public", tok(), cp, none)
	refused("surveys_global_shape_check", ins, db.NewID(), tn.Org.ID, nil, "global", prof, "draft", nil, true, true, "public", tok(), cp, none)
	refused("surveys_global_shape_check", ins, db.NewID(), tn.Org.ID, nil, "global", prof, "draft", nil, true, false, "public", tok(), cp,
		[]uuid.UUID{db.NewID()})
	refused("surveys_global_validity_check", ins, db.NewID(), tn.Org.ID, nil, "global", prof, "open", nil, true, false, "public", tok(), cp, none)
	refused("surveys_scope_class_check", ins, db.NewID(), tn.Org.ID, c.ID, "global", prof, "draft", nil, true, false, "public", tok(), cp, none)
	refused("surveys_scope_class_check", ins, db.NewID(), tn.Org.ID, nil, "class", nil, "draft", nil, false, true, "signin", nil, nil, none)
	refused("surveys_scope_owner_check", ins, db.NewID(), tn.Org.ID, c.ID, "class", prof, "draft", nil, false, true, "signin", nil, nil, none)
	refused("surveys_scope_owner_check", ins, db.NewID(), tn.Org.ID, nil, "global", nil, "draft", nil, true, false, "public", tok(), cp, none)
	refused("surveys_scope_value_check", ins, db.NewID(), tn.Org.ID, nil, "other", nil, "draft", nil, true, false, "public", tok(), cp, none)
	open := db.NewID()
	token := tok()
	must(ins, open, tn.Org.ID, nil, "global", prof, "open", later, true, false, "public", token, cp, none)
	refused("surveys_global_shape_check", `UPDATE surveys SET reminder_hours = 24 WHERE id = $1`, open)
	refused("surveys_global_validity_check", `UPDATE surveys SET closes_at = NULL WHERE id = $1`, open)

	// The children of a global survey: class_id NULL, in the survey's org
	// only, gone with it.
	page, question, response := db.NewID(), db.NewID(), db.NewID()
	must(`INSERT INTO survey_pages (id, survey_id, org_id, position) VALUES ($1, $2, $3, 0)`, page, open, tn.Org.ID)
	must(`INSERT INTO survey_questions (id, survey_id, page_id, org_id, position, key, type, label) VALUES ($1, $2, $3, $4, 0, 'q', 'yes_no', 'Q')`,
		question, open, page, tn.Org.ID)
	must(`INSERT INTO survey_options (id, question_id, survey_id, org_id, position, value, label) VALUES ($1, $2, $3, $4, 0, 'a', 'A')`,
		db.NewID(), question, open, tn.Org.ID)
	must(`INSERT INTO survey_logic (id, survey_id, org_id, page_id, action, condition) VALUES ($1, $2, $3, $4, 'show', '{}')`,
		db.NewID(), open, tn.Org.ID, page)
	must(`INSERT INTO survey_responses (id, survey_id, org_id, source) VALUES ($1, $2, $3, 'public')`, response, open, tn.Org.ID)
	must(`INSERT INTO survey_answers (response_id, question_id, survey_id, org_id, value_bool) VALUES ($1, $2, $3, $4, true)`,
		response, question, open, tn.Org.ID)
	must(`INSERT INTO survey_public_devices (survey_id, device_hash, org_id) VALUES ($1, decode(repeat('ab', 32), 'hex'), $2)`, open, tn.Org.ID)
	must(`INSERT INTO survey_recipes (id, survey_id, org_id, name, recipe) VALUES ($1, $2, $3, 'r', '{}')`, db.NewID(), open, tn.Org.ID)
	other := testdb.NewTenant(t, pool, "sg174b")
	refused("survey_pages_survey_org_fkey", `INSERT INTO survey_pages (id, survey_id, org_id, position) VALUES ($1, $2, $3, 1)`,
		db.NewID(), open, other.Org.ID)
	refused("survey_responses_survey_org_fkey", `INSERT INTO survey_responses (id, survey_id, org_id, source) VALUES ($1, $2, $3, 'public')`,
		db.NewID(), db.NewID(), tn.Org.ID)
	// survey_respondents (and survey_drafts) keep class_id NOT NULL.
	err = exec(`INSERT INTO survey_respondents (survey_id, member_id, org_id, submitted_count) VALUES ($1, $2, $3, 1)`, open, db.NewID(), tn.Org.ID)
	if pe := (*pgconn.PgError)(nil); !errors.As(err, &pe) || pe.Code != "23502" {
		t.Errorf("a respondent without a class: %v", err)
	}

	// The definers: the link answers with no class; the sweeper closes it.
	must(`UPDATE orgs SET public_surveys_enabled = true WHERE id = $1`, tn.Org.ID)
	var cls *uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT class_id FROM app_public_survey($1)`, *token).Scan(&cls); err != nil || cls != nil {
		t.Fatalf("app_public_survey: %v %v", cls, err)
	}
	must(`UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`, tn.Org.ID, prof)
	if n := count(`SELECT count(*) FROM app_public_survey($1)`, *token); n != 0 {
		t.Errorf("app_public_survey with the owner's membership disabled: %d", n)
	}
	must(`UPDATE org_memberships SET status = 'active' WHERE org_id = $1 AND professor_id = $2`, tn.Org.ID, prof)
	must(`UPDATE orgs SET archived_at = now() WHERE id = $1`, tn.Org.ID)
	if n := count(`SELECT count(*) FROM app_public_survey($1)`, *token); n != 0 {
		t.Errorf("app_public_survey with the org archived: %d", n)
	}
	must(`UPDATE orgs SET archived_at = NULL WHERE id = $1`, tn.Org.ID)
	if n := count(`SELECT count(*) FROM app_due_surveys(now(), 100) WHERE id = $1`, open); n != 0 {
		t.Errorf("app_due_surveys: an opening or reminder step for a global survey: %d", n)
	}
	must(`UPDATE surveys SET closes_at = now() - interval '1 minute' WHERE id = $1`, open)
	if n := count(`SELECT count(*) FROM app_due_surveys(now(), 100) WHERE id = $1 AND kind = 'close' AND class_id IS NULL`, open); n != 1 {
		t.Errorf("app_due_surveys close: %d", n)
	}

	children := `SELECT (SELECT count(*) FROM survey_pages WHERE survey_id = $1) + (SELECT count(*) FROM survey_questions WHERE survey_id = $1)
		+ (SELECT count(*) FROM survey_options WHERE survey_id = $1) + (SELECT count(*) FROM survey_logic WHERE survey_id = $1)
		+ (SELECT count(*) FROM survey_responses WHERE survey_id = $1) + (SELECT count(*) FROM survey_answers WHERE survey_id = $1)
		+ (SELECT count(*) FROM survey_public_devices WHERE survey_id = $1) + (SELECT count(*) FROM survey_recipes WHERE survey_id = $1)`
	if n := count(children, open); n != 8 {
		t.Fatalf("global survey children: %d", n)
	}
	must(`DELETE FROM surveys WHERE id = $1`, open)
	if n := count(children, open); n != 0 {
		t.Errorf("%d children left after the global survey's delete", n)
	}

	// Down removes the global surveys; the class one stays; up again.
	kept, err := seedGlobalSurvey(ctx, q, tn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 173); err != nil {
		t.Fatalf("down to 173: %v", err)
	}
	if n := count(`SELECT count(*) FROM surveys WHERE id = ANY ($1)`, []uuid.UUID{old, kept}); n != 1 {
		t.Errorf("surveys after down: %d", n)
	}
	if n := count(`SELECT count(*) FROM information_schema.columns WHERE table_name = 'surveys' AND column_name IN ('scope', 'owner_id')`); n != 0 {
		t.Errorf("00174's columns after down: %d", n)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if n := count(`SELECT count(*) FROM pg_constraint WHERE conname LIKE 'survey%_survey_org_fkey'`); n != 8 {
		t.Errorf("child FKs after up: %d", n)
	}
}
