package mcp

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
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
