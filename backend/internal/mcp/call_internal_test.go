package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/oauth"
)

// A tool reaches only the routes it declares: any other is refused before
// the registry is asked (c.s is nil here: nothing else may run).
func TestCallRefusesUndeclaredRoute(t *testing.T) {
	c := &Call{tool: "me_get", routes: []string{rMe}}
	_, err := c.invoke(context.Background(), rClasses, nil, nil, 0)
	if !errors.Is(err, errUndeclaredRoute) {
		t.Fatalf("undeclared route: %v", err)
	}
	if te := asToolError(context.Background(), "me_get", err); te.Code != "internal" {
		t.Errorf("as a tool error: %+v", te)
	}
}

// An answer over the invocation's limit is too_large, wrapped or not.
func TestTooLargeIsToolError(t *testing.T) {
	for _, err := range []error{authz.ErrTooLarge, fmt.Errorf("export: %w", authz.ErrTooLarge)} {
		if te := asToolError(context.Background(), "gradebook_get", err); te.Code != "too_large" {
			t.Errorf("%v: %+v", err, te)
		}
	}
}

// A refusal after some of a call's routes saved their part names them
// (class_settings_update); with none saved, the error is unchanged.
func TestPartialRefusal(t *testing.T) {
	ctx := context.Background()
	refused := httpx.BadRequest("invalid_ai_language", "ai_language is fr, ar or en")
	if err := partial(ctx, "class_settings_update", refused, nil); err != refused {
		t.Errorf("nothing saved: %v", err)
	}
	te := asToolError(ctx, "class_settings_update", partial(ctx, "class_settings_update", refused, []string{"email"}))
	applied, _ := te.Extra["applied"].([]string)
	if te.Code != "invalid_argument" || te.APICode != "invalid_ai_language" || len(applied) != 1 || applied[0] != "email" ||
		!strings.Contains(te.Message, "already saved before this refusal: email") {
		t.Errorf("partial: %+v", te)
	}
	// The original tool error is not changed.
	orig := toolErr("conflict", "x")
	if partial(ctx, "class_settings_update", orig, []string{"email"}); orig.Message != "x" || orig.Extra != nil {
		t.Errorf("original changed: %+v", orig)
	}
}

// SetBeforeLayoutWrite sets questions_add's test hook (nil: none), for the
// external tests.
func SetBeforeLayoutWrite(f func()) { beforeLayoutWrite = f }

// A tool's patterns are compiled when it is checked: a bad one fails the
// check (start-up), and a checked one is ready before any call.
func TestPatternsCompiledAtCheck(t *testing.T) {
	tool := func(p string) *Tool {
		return &Tool{Name: "x_get", Scope: oauth.ScopeRead, Routes: []string{rMe}, Annotations: Annotations{ReadOnlyHint: true},
			Input: input(Schema{"items": Schema{"type": "array", "items": Schema{"type": "string", "pattern": p}}})}
	}
	if err := tool(`^(a`).check(); err == nil {
		t.Errorf("a bad pattern passed the check")
	}
	// A pattern of its own each run (the cache outlives a run: -count).
	p := fmt.Sprintf(`^zz%d\d+$`, time.Now().UnixNano())
	if patternOf(p) != nil {
		t.Fatalf("compiled before the check")
	}
	if err := tool(p).check(); err != nil || patternOf(p) == nil {
		t.Errorf("a nested pattern not compiled at the check: %v", err)
	}
}
