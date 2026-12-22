package authz_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// Invoke's own refusals, before any handler runs: a route that mutates
// without AllowWrite, a Self route outside SelfInvocable; and an answer over
// the byte limit is ErrTooLarge even when the handler returns the write's
// error.
func TestInvokeRefusals(t *testing.T) {
	_, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	reg := authz.NewRegistry(http.NewServeMux(), svc)
	ran := map[string]int{}
	handler := func(name string) httpx.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			ran[name]++
			return ok(w, r)
		}
	}
	reg.Handle("POST /app/t/write", authz.Professor, handler("write"))
	reg.Handle("POST /app/t/echo", authz.Professor, func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Title string `json:"title"`
		}
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]string{"title": in.Title})
	})
	reg.Handle("GET /app/t/prefs", authz.Self, handler("prefs"))
	reg.Handle("GET /app/me", authz.Self, handler("me"))
	reg.Handle("GET /app/t/read", authz.Professor, handler("read"))
	reg.Handle("GET /app/t/big", authz.Professor, func(w http.ResponseWriter, r *http.Request) error {
		// The write's error is returned as is, like httpx.JSON would.
		_, err := w.Write([]byte(strings.Repeat("x", 100)))
		return err
	})
	a := auth.Actor{AccountID: db.NewID(), Kind: db.RoleProfessor, ActiveOrgID: db.NewID()}
	ctx := context.Background()

	if _, err := reg.Invoke(ctx, a, authz.Invocation{Pattern: "POST /app/t/write"}); !errors.Is(err, authz.ErrNotInvocable) {
		t.Errorf("write without AllowWrite: %v", err)
	}
	if _, err := reg.Invoke(ctx, a, authz.Invocation{Pattern: "POST /app/t/write", AllowWrite: true}); err != nil {
		t.Errorf("write with AllowWrite: %v", err)
	}
	if _, err := reg.Invoke(ctx, a, authz.Invocation{Pattern: "GET /app/t/prefs"}); !errors.Is(err, authz.ErrNotInvocable) {
		t.Errorf("Self route outside the allow-list: %v", err)
	}
	if _, err := reg.Invoke(ctx, a, authz.Invocation{Pattern: "GET /app/me"}); err != nil {
		t.Errorf("GET /app/me: %v", err)
	}
	if _, err := reg.Invoke(ctx, a, authz.Invocation{Pattern: "GET /app/t/read"}); err != nil {
		t.Errorf("read: %v", err)
	}
	// A write's JSON body reaches the handler as a web request's would.
	if ans, err := reg.Invoke(ctx, a, authz.Invocation{Pattern: "POST /app/t/echo", AllowWrite: true, Body: []byte(`{"title":"Été"}`)}); err != nil ||
		ans.Status != http.StatusOK || !strings.Contains(string(ans.Body), `"title":"Été"`) {
		t.Errorf("body: %v %s", err, ans.Body)
	}
	if ans, err := reg.Invoke(ctx, a, authz.Invocation{Pattern: "POST /app/t/echo", AllowWrite: true, Body: []byte(`{"title":"x","other":1}`)}); err == nil && ans.Status == http.StatusOK {
		t.Errorf("unknown field accepted: %s", ans.Body)
	}
	if ran["write"] != 1 || ran["prefs"] != 0 || ran["me"] != 1 || ran["read"] != 1 {
		t.Errorf("handlers run: %v", ran)
	}
	_, err := reg.Invoke(ctx, a, authz.Invocation{Pattern: "GET /app/t/big", MaxBytes: 10})
	var he *httpx.Error
	if !errors.Is(err, authz.ErrTooLarge) || errors.As(err, &he) {
		t.Errorf("too large: %v", err)
	}
	if ans, err := reg.Invoke(ctx, a, authz.Invocation{Pattern: "GET /app/t/big", MaxBytes: 200}); err != nil || len(ans.Body) != 100 {
		t.Errorf("within the limit: %v %d", err, len(ans.Body))
	}
}

// A ReadOnly invocation runs a route that mutates by its method (a dry
// run): every transaction its handler opens is READ ONLY, so a write it
// would make is refused by Postgres (25006); without the flag the same
// route needs AllowWrite.
func TestInvokeReadOnly(t *testing.T) {
	_, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	reg := authz.NewRegistry(http.NewServeMux(), svc)
	var readOnly string
	reg.Handle("POST /app/t/check", authz.Professor, func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		return db.InTx(r.Context(), api, a.Scope(), func(tx pgx.Tx) error {
			if err := tx.QueryRow(r.Context(), `SHOW transaction_read_only`).Scan(&readOnly); err != nil {
				return err
			}
			_, err := tx.Exec(r.Context(), `CREATE TEMP TABLE t_dry (x int)`)
			return err
		})
	})
	a := auth.Actor{AccountID: db.NewID(), Kind: db.RoleProfessor, ActiveOrgID: db.NewID()}
	ctx := context.Background()
	if _, err := reg.Invoke(ctx, a, authz.Invocation{Pattern: "POST /app/t/check"}); !errors.Is(err, authz.ErrNotInvocable) {
		t.Errorf("no flag: %v", err)
	}
	_, err := reg.Invoke(ctx, a, authz.Invocation{Pattern: "POST /app/t/check", ReadOnly: true})
	if readOnly != "on" || !httpx.IsReadOnlyTx(err) {
		t.Errorf("read-only invocation: %q, %v", readOnly, err)
	}
	if _, err := reg.Invoke(ctx, a, authz.Invocation{Pattern: "POST /app/t/check", AllowWrite: true}); err != nil || readOnly != "off" {
		t.Errorf("write invocation: %q, %v", readOnly, err)
	}
}
