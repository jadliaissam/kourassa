package obs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
)

// requestInfo is what the logs know about the request in flight. The
// middleware puts it in the context before routing; the route and the
// account are filled in later, by the authz registry, on the same value.
type requestInfo struct {
	id string
	mu sync.Mutex
	// route is the matched pattern ("GET /app/classes/{id}").
	route string
	// account and role: the signed-in account, when there is one.
	account, role string
}

type infoKey struct{}

func infoFrom(ctx context.Context) *requestInfo {
	if ctx == nil {
		return nil
	}
	i, _ := ctx.Value(infoKey{}).(*requestInfo)
	return i
}

func withInfo(ctx context.Context, i *requestInfo) context.Context {
	return context.WithValue(ctx, infoKey{}, i)
}

// RequestID is the id of the request ctx belongs to ("" outside a request).
func RequestID(ctx context.Context) string {
	if i := infoFrom(ctx); i != nil {
		return i.id
	}
	return ""
}

// SetRoute records the matched route pattern on ctx's request.
func SetRoute(ctx context.Context, pattern string) {
	if i := infoFrom(ctx); i != nil {
		i.mu.Lock()
		i.route = pattern
		i.mu.Unlock()
	}
}

// SetAccount records the signed-in account on ctx's request, for its log
// lines: the account's id (a random UUID, never its email or name) and its
// kind (professor, student, platform_admin).
func SetAccount(ctx context.Context, accountID, role string) {
	if i := infoFrom(ctx); i != nil {
		i.mu.Lock()
		i.account, i.role = accountID, role
		i.mu.Unlock()
	}
}

// newRequestID returns 16 random hex characters.
func newRequestID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// validRequestID accepts an incoming X-Request-Id (the web nginx sets its
// $request_id, 32 hex characters): 8 to 64 of [A-Za-z0-9_-].
func validRequestID(s string) bool {
	if len(s) < 8 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}
