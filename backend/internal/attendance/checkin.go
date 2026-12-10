package attendance

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// expiredWindow is how far back a wrong token or code is still
	// recognized, to answer code_expired rather than wrong_code.
	expiredWindow = 10 * time.Minute
	// ticketFailuresPerMin bounds the anonymous ticket requests with a wrong
	// or expired token per client IP. A class shares one campus IP, so only
	// failures count; the token is 96 bits, this only keeps junk away.
	ticketFailuresPerMin = 60
	userAgentMax         = 300
)

// checkInRoutes registers the student's check-in, the pre-login ticket and
// the professor's projector code.
func (s *Service) checkInRoutes(reg *authz.Registry) {
	reg.Handle("POST /app/attendance/check-in", authz.Student, s.checkIn)
	reg.Handle("POST /public/attendance/tickets", authz.Public, s.ticket, authz.Ungated())
	reg.Handle("GET /app/classes/{id}/attendance/sessions/{sessionId}/code", authz.Professor, s.run(authz.Read, s.code))
}

// CheckIn is a student's record as the check-in answers it: what the
// confirmation screen shows.
type CheckIn struct {
	SessionID   uuid.UUID  `json:"session_id"`
	ClassID     uuid.UUID  `json:"class_id"`
	ClassTitle  string     `json:"class_title"`
	GroupName   string     `json:"group_name"`
	Status      string     `json:"status"`
	CheckedInAt *time.Time `json:"checked_in_at"`
	Source      string     `json:"source"`
}

type checkInBody struct {
	SessionID uuid.UUID `json:"session_id"`
	Token     string    `json:"token"`
	Code      string    `json:"code"`
	Ticket    string    `json:"ticket"`
	// Device is the browser's random id (M1-T17 flags): advisory, stored
	// hashed, ignored when malformed.
	Device string `json:"device"`
}

// deviceHash is the stored form of a check-in's device id: the SHA-256 of a
// 16–64 character base64url id, or nil (none, or malformed: never refused).
func deviceHash(id string) []byte {
	if len(id) < 16 || len(id) > 64 {
		return nil
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return nil
		}
	}
	h := sha256.Sum256([]byte(id))
	return h[:]
}

func wrongCode() error { return httpx.BadRequest("wrong_code", "this code is not the session's") }
func codeExpired() error {
	return httpx.BadRequest("code_expired", "this code has expired: scan or type the current one")
}

// recentlyValid reports whether a credential gen made in the last
// expiredWindow is want: a wrong one is then an expired one.
func recentlyValid(gen func([]byte, uuid.UUID, int64) string, secret []byte, session uuid.UUID, stepSeconds int32, now time.Time, want string) bool {
	n := step(now, stepSeconds)
	for k := n - 2; k >= n-int64(expiredWindow/time.Second)/int64(stepSeconds); k-- {
		if gen(secret, session, k) == want {
			return true
		}
	}
	return false
}

// verify checks the body's one credential against the session's secret and
// returns when the student was in the room (the ticket's scan time, or now)
// and the record's source.
func verify(in checkInBody, secret []byte, stepSeconds int32, now time.Time) (time.Time, string, error) {
	switch {
	case in.Token != "":
		if ValidToken(secret, in.SessionID, stepSeconds, now, in.Token) {
			return now, "qr", nil
		}
		if recentlyValid(tokenAt, secret, in.SessionID, stepSeconds, now, in.Token) {
			return now, "", codeExpired()
		}
	case in.Code != "":
		if ValidCode(secret, in.SessionID, stepSeconds, now, in.Code) {
			return now, "code", nil
		}
		if recentlyValid(codeAt, secret, in.SessionID, stepSeconds, now, NormalizeCode(in.Code)) {
			return now, "", codeExpired()
		}
	default:
		issued, ok, expired := ParseTicket(secret, in.SessionID, now, in.Ticket)
		if ok {
			return issued, "qr", nil
		}
		if expired {
			return now, "", httpx.BadRequest("ticket_expired", "this check-in link has expired: scan the QR code again")
		}
		return now, "", httpx.BadRequest("invalid_ticket", "this check-in ticket is not valid")
	}
	return now, "", wrongCode()
}

// isWrong reports whether err is a refused credential (counted by the
// wrong-code throttle).
func isWrong(err error) bool {
	var he *httpx.Error
	if !errors.As(err, &he) {
		return false
	}
	switch he.Code {
	case "wrong_code", "code_expired", "invalid_ticket", "ticket_expired":
		return true
	}
	return false
}

// tooManyAttempts is the socket's throttle refusal; the message carries the
// seconds to wait (an ack has no header).
func tooManyAttempts(wait time.Duration) error {
	return &httpx.Error{Status: http.StatusTooManyRequests, Code: "too_many_attempts",
		Message: strconv.Itoa(int(math.Ceil(wait.Seconds())))}
}

func retryAfter(w http.ResponseWriter, d time.Duration) error {
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(d.Seconds()))))
	return httpx.TooManyRequests()
}

// client is the request's advisory notes: IP and user agent (cut to
// userAgentMax bytes on a character boundary).
func (s *Service) client(r *http.Request) (*netip.Addr, *string) {
	var ip *netip.Addr
	if a, ok := auth.ClientIP(r, s.cfg.TrustProxyHeaders); ok {
		ip = &a
	}
	// Header bytes need not be UTF-8; the column is text.
	ua := strings.ToValidUTF8(r.UserAgent(), "")
	if ua == "" {
		return ip, nil
	}
	if len(ua) > userAgentMax {
		ua = ua[:userAgentMax]
		for !utf8.ValidString(ua) {
			ua = ua[:len(ua)-1]
		}
	}
	return ip, &ua
}

// checkIn answers POST /app/attendance/check-in {session_id, token | code |
// ticket}: an active member of the session's group (of the class when it
// has none) gets a present record, or late past the late window. One
// transaction; a repeat returns the record already written.
func (s *Service) checkIn(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	var in checkInBody
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ip, ua := s.client(r)
	out, wait, err := s.doCheckIn(r.Context(), a, in, ip, ua)
	if wait > 0 {
		return retryAfter(w, wait)
	}
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]CheckIn{"check_in": out})
}

// CheckInMessage is the student's check-in over the socket (M1-T13): the
// same body and answer as the REST route, the advisory notes taken from the
// socket's upgrade request. The throttle answers too_many_attempts (not
// rate_limited, which the socket client resends by itself).
const CheckInMessage = "attendance.check_in"

func (s *Service) socketCheckIn(ctx context.Context, a auth.Actor, data json.RawMessage) (any, error) {
	var in checkInBody
	if err := json.Unmarshal(data, &in); err != nil {
		return nil, httpx.BadRequest("invalid_check_in", "session_id and one of token, code or ticket are required")
	}
	var (
		ip *netip.Addr
		ua *string
	)
	if r := realtime.Request(ctx); r != nil {
		ip, ua = s.client(r)
	}
	out, wait, err := s.doCheckIn(ctx, a, in, ip, ua)
	if wait > 0 {
		return nil, tooManyAttempts(wait)
	}
	if err != nil {
		return nil, err
	}
	return map[string]CheckIn{"check_in": out}, nil
}

// doCheckIn is the check-in of both transports. wait > 0 means the
// student's wrong-code throttle refused it.
func (s *Service) doCheckIn(ctx context.Context, a auth.Actor, in checkInBody, ip *netip.Addr, ua *string) (CheckIn, time.Duration, error) {
	n := 0
	for _, v := range []string{in.Token, in.Code, in.Ticket} {
		if v != "" {
			n++
		}
	}
	if in.SessionID == uuid.Nil || n != 1 {
		return CheckIn{}, 0, httpx.BadRequest("invalid_check_in", "session_id and one of token, code or ticket are required")
	}
	// The attempt takes a slot of the wrong-code limit up front, so parallel
	// requests cannot all pass the check; one that is not refused gives it back.
	key := a.AccountID.String()
	if ok, wait := s.wrong.Allow(key); !ok {
		return CheckIn{}, max(wait, time.Second), nil
	}
	var (
		out  CheckIn
		push *Tick
	)
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		var err error
		out, push, err = s.record(ctx, dbq.New(tx), a, in, ip, ua)
		return err
	})
	if !isWrong(err) {
		s.wrong.Release(key)
	}
	if err != nil {
		return CheckIn{}, 0, err
	}
	if push != nil {
		s.publishCheckIn(out.SessionID, *push)
	}
	return out, 0, nil
}

func (s *Service) record(ctx context.Context, q *dbq.Queries, a auth.Actor, in checkInBody, ip *netip.Addr, ua *string) (CheckIn, *Tick, error) {
	x, err := q.GetCheckInContext(ctx, dbq.GetCheckInContextParams{ID: in.SessionID, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if err != nil {
		return CheckIn{}, nil, notFound(err)
	}
	now := s.now()
	switch {
	case x.Status == "planned":
		return CheckIn{}, nil, httpx.Conflict("session_not_open", "this session has not started")
	case x.Status == "cancelled":
		return CheckIn{}, nil, sessionCancelled()
	case x.Status == "closed" || !x.EndsAt.After(now):
		return CheckIn{}, nil, sessionClosed()
	}
	if reason := classes.ReadOnlyReason(dbq.Class{ArchivedAt: x.ClassArchivedAt}, dbq.Org{ArchivedAt: x.OrgArchivedAt}, x.OwnerStatus); reason != "" {
		return CheckIn{}, nil, classes.ErrReadOnly(reason)
	}
	at, source, err := verify(in, x.Secret, x.QrStepSeconds, now)
	if err != nil {
		return CheckIn{}, nil, err
	}
	switch {
	case x.MemberID == nil || x.MemberStatus == "removed":
		return CheckIn{}, nil, httpx.Forbidden("not_on_roster")
	case x.MemberStatus == "pending":
		return CheckIn{}, nil, httpx.Forbidden("membership_pending")
	case !x.InGroup:
		return CheckIn{}, nil, httpx.Forbidden("not_in_group")
	}
	status := "present"
	if at.After(x.OpenedAt.Add(time.Duration(x.LateAfterMinutes) * time.Minute)) {
		status = "late"
	}
	// Already checked in (or marked by the professor): the record as it is.
	rec, err := q.CheckIn(ctx, dbq.CheckInParams{SessionID: x.ID, MemberID: *x.MemberID, ClassID: x.ClassID, OrgID: a.ActiveOrgID,
		Status: status, CheckedInAt: &at, Source: source, CheckInIp: ip, CheckInUserAgent: ua, CheckInDevice: deviceHash(in.Device)})
	if err != nil {
		return CheckIn{}, nil, err
	}
	// Only a new record reaches the projector (after the commit).
	var push *Tick
	if rec.Inserted {
		push = &Tick{Status: rec.Status, At: at, member: *x.MemberID, source: rec.Source}
		if x.ProjectorShowNames {
			push.Name, push.NameAr = tickerNames(a.DisplayName, a.DisplayNameAr)
		}
	}
	return CheckIn{SessionID: x.ID, ClassID: x.ClassID, ClassTitle: x.ClassTitle, GroupName: x.GroupName, Status: rec.Status,
		CheckedInAt: rec.CheckedInAt, Source: rec.Source}, push, nil
}

// Ticket is a pre-login check-in ticket.
type Ticket struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expires_at"`
}

// ticket answers POST /public/attendance/tickets {session_id, token}: a
// token scanned before login is checked on arrival and becomes a ticket
// that check-in accepts for TicketTTL, so a login longer than the token's
// life does not lose it. The ticket is bound to the session, not to a
// student: anyone holding it checks in for 3 minutes (accepted, Round 66).
func (s *Service) ticket(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		SessionID uuid.UUID `json:"session_id"`
		Token     string    `json:"token"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.SessionID == uuid.Nil || in.Token == "" {
		return httpx.BadRequest("invalid_check_in", "session_id and token are required")
	}
	key := "unknown"
	if ip, ok := auth.ClientIP(r, s.cfg.TrustProxyHeaders); ok {
		key = auth.LimitKey(ip)
	}
	if blocked, wait := s.ticketFails.Blocked(key); blocked {
		return retryAfter(w, wait)
	}
	var x dbq.CheckInSessionRow
	err := db.InTx(r.Context(), s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		x, err = dbq.New(tx).CheckInSession(r.Context(), in.SessionID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		err = httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	now := s.now()
	if err == nil && !x.EndsAt.After(now) {
		err = sessionClosed()
	}
	if err == nil {
		if _, _, err = verify(checkInBody{SessionID: in.SessionID, Token: in.Token}, x.Secret, x.QrStepSeconds, now); err == nil {
			w.Header().Set("Cache-Control", "no-store")
			return httpx.JSON(w, http.StatusOK, Ticket{Ticket: NewTicket(x.Secret, in.SessionID, now), ExpiresAt: now.Add(TicketTTL).Truncate(time.Second)})
		}
	}
	if ok, wait := s.ticketFails.Allow(key); !ok {
		return retryAfter(w, wait)
	}
	return err
}

// code answers GET .../sessions/{sessionId}/code: an open session's current
// token, code and deep link, for the projector (M1-T12 streams them). A
// read-only impersonation sees it too, as every read.
func (s *Service) code(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	sid, err := pathID(r, "sessionId")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Owned(ctx, q, a, cid)
	if err != nil {
		return err
	}
	x, err := q.GetAttendanceSession(ctx, dbq.GetAttendanceSessionParams{ID: sid, OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return notFound(err)
	}
	now := s.now()
	if x.Status != "open" || !x.EndsAt.After(now) {
		return httpx.Conflict("session_not_open", "this session is not open")
	}
	code := CurrentCode(x.Secret, x.ID, x.QrStepSeconds, now)
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"code": code, "url": s.cfg.BaseURL + "/c/" + x.ID.String() + "#t=" + code.Token})
}
