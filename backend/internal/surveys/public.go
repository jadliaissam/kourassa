package surveys

// The public link: GET /public/surveys/{token} reads the form and
// POST /public/surveys/{token}/responses answers it, with no account. The
// token is the credential (app_public_survey finds the survey; one 404 for
// an unknown, paused, closed, full or switched-off link). The abuse
// controls are in-process and short-lived: rate limits per client IP and
// per link, a signed form token (the minimum fill time and a one-use
// nonce), a proof-of-work, a honeypot and a device cookie. Nothing about
// the respondent is stored with the response: no IP, no agent, no cookie
// (the device's hash is kept apart, unlinked).

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"math/bits"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	// DeviceCookie holds a random device id (the soft one-response rule).
	DeviceCookie = "kourassa_survey_device"
	// formTTL is how long a form token stays good.
	formTTL = 24 * time.Hour
	// maxNonces bounds the used-nonce memory.
	maxNonces = 200000
)

var (
	tokenRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{32,64}$`)
	deviceRe = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)
	powRe    = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)
)

// publicGuard holds the public routes' short-lived state.
type publicGuard struct {
	cfg                  Config
	now                  func() time.Time
	readIP, readLink     *auth.Limiter
	submitIP, submitLink *auth.Limiter
	// submitGlobal: the tighter per-link submit rate of a global survey;
	// missIP: the distinct tokens per client IP that found no live link;
	// missSeen: the (IP, token) pairs already counted in the window.
	submitGlobal, missIP, missSeen *auth.Limiter

	mu     sync.Mutex
	nonces map[string]time.Time // used form nonces, until their token expires
	lastGC time.Time
}

func newPublicGuard(cfg Config) *publicGuard {
	return &publicGuard{cfg: cfg, now: time.Now,
		readIP: auth.NewLimiter(cfg.ReadPerIPMin, time.Minute), readLink: auth.NewLimiter(cfg.ReadPerLinkMin, time.Minute),
		submitIP: auth.NewLimiter(cfg.SubmitPerIPMin, time.Minute), submitLink: auth.NewLimiter(cfg.SubmitPerLinkMin, time.Minute),
		submitGlobal: auth.NewLimiter(cfg.SubmitGlobalPerLinkMin, time.Minute), missIP: auth.NewLimiter(cfg.MissPerIPMin, time.Minute),
		missSeen: auth.NewLimiter(1, time.Minute),
		nonces:   map[string]time.Time{}}
}

func limited(l *auth.Limiter, key string) error {
	if ok, retry := l.Allow(key); !ok {
		return httpx.RateLimited(retry)
	}
	return nil
}

// enter applies, before any database work, the per-IP limit l and the
// refusal of a client IP past its unknown-token budget. The same 429 answers
// whatever the token, so it tells nothing about which tokens exist.
func (g *publicGuard) enter(l *auth.Limiter, ip string) error {
	if blocked, retry := g.missIP.Blocked(ip); blocked {
		return httpx.RateLimited(retry)
	}
	return limited(l, ip)
}

// lookupCounted is Service.lookup that counts a token finding no live link
// against the client IP's budget, once per distinct token in the window: a
// respondent reloading a closed survey spends one, a scan of tokens many.
func (s *Service) lookupCounted(r *http.Request, ip string) (link, error) {
	l, err := s.lookup(r)
	if errors.Is(err, errNoLink) {
		h := sha256.Sum256([]byte(r.PathValue("token")))
		if first, _ := s.public.missSeen.Allow(ip + "|" + base64.RawURLEncoding.EncodeToString(h[:12])); first {
			s.public.missIP.Allow(ip)
		}
	}
	return l, err
}

// linkLimited applies the per-link submit limits: every link's, and the
// tighter one of a global survey.
func (g *publicGuard) linkLimited(l link) error {
	if err := limited(g.submitLink, l.survey.String()); err != nil {
		return err
	}
	if l.class == nil {
		return limited(g.submitGlobal, l.survey.String())
	}
	return nil
}

// formToken signs (survey, issued, nonce): base64url(payload).base64url(mac).
func (g *publicGuard) formToken(survey uuid.UUID) string {
	p := make([]byte, 40)
	copy(p, survey[:])
	binary.BigEndian.PutUint64(p[16:], uint64(g.now().Unix()))
	_, _ = rand.Read(p[24:])
	return base64.RawURLEncoding.EncodeToString(p) + "." + base64.RawURLEncoding.EncodeToString(g.mac(p))
}

func (g *publicGuard) mac(p []byte) []byte {
	m := hmac.New(sha256.New, g.cfg.Secret)
	m.Write([]byte("survey-form\x00"))
	m.Write(p)
	return m.Sum(nil)
}

// form token errors (400).
var (
	errFormToken = httpx.BadRequest("invalid_form_token", "fetch the form again")
	errTooFast   = httpx.BadRequest("too_fast", "take the time to answer, then send again")
	errProof     = httpx.BadRequest("invalid_proof", "the proof-of-work does not match")
	errReused    = httpx.BadRequest("form_token_used", "fetch the form again")
)

// checkForm verifies a form token for survey and takes its nonce: the
// release gives the nonce back when the submit fails.
func (g *publicGuard) checkForm(token string, survey uuid.UUID) (release func(), err error) {
	dot := bytes.IndexByte([]byte(token), '.')
	if dot < 0 || len(token) > 200 {
		return nil, errFormToken
	}
	p, err1 := base64.RawURLEncoding.DecodeString(token[:dot])
	sig, err2 := base64.RawURLEncoding.DecodeString(token[dot+1:])
	if err1 != nil || err2 != nil || len(p) != 40 || !hmac.Equal(sig, g.mac(p)) || !bytes.Equal(p[:16], survey[:]) {
		return nil, errFormToken
	}
	issued := time.Unix(int64(binary.BigEndian.Uint64(p[16:24])), 0)
	age := g.now().Sub(issued)
	if age > formTTL {
		return nil, errFormToken
	}
	if age < g.cfg.MinFill {
		return nil, errTooFast
	}
	key := string(p[24:])
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	if now.Sub(g.lastGC) > time.Minute {
		g.lastGC = now
		for k, exp := range g.nonces {
			if now.After(exp) {
				delete(g.nonces, k)
			}
		}
	}
	if _, used := g.nonces[key]; used {
		return nil, errReused
	}
	if len(g.nonces) >= maxNonces {
		return nil, httpx.RateLimited(time.Minute)
	}
	g.nonces[key] = issued.Add(formTTL)
	return func() {
		g.mu.Lock()
		delete(g.nonces, key)
		g.mu.Unlock()
	}, nil
}

// powOK reports whether SHA-256(token ":" nonce) starts with bits zero bits.
func powOK(token, nonce string, need int) bool {
	if need <= 0 {
		return true
	}
	if !powRe.MatchString(nonce) {
		return false
	}
	sum := sha256.Sum256([]byte(token + ":" + nonce))
	n := 0
	for _, b := range sum {
		if b == 0 {
			n += 8
			continue
		}
		n += bits.LeadingZeros8(b)
		break
	}
	return n >= need
}

// deviceHash is the device's mark for one survey: never the cookie itself.
func deviceHash(survey uuid.UUID, device string) []byte {
	h := sha256.New()
	h.Write(survey[:])
	h.Write([]byte(device))
	return h.Sum(nil)
}

// device reads the device cookie, or makes one (set on the answer).
func (s *Service) device(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(DeviceCookie); err == nil && deviceRe.MatchString(c.Value) {
		return c.Value
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	v := base64.RawURLEncoding.EncodeToString(b)
	http.SetCookie(w, &http.Cookie{Name: DeviceCookie, Value: v, Path: "/public/surveys", MaxAge: 365 * 24 * 3600,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode})
	return v
}

// link is what app_public_survey answers for a token.
// class is nil for a global survey.
type link struct {
	survey, org uuid.UUID
	class       *uuid.UUID
}

var errNoLink = httpx.NotFound("not_found")

// lookup finds a live link (no scope: the definer reads it).
func (s *Service) lookup(r *http.Request) (link, error) {
	token := r.PathValue("token")
	if !tokenRe.MatchString(token) {
		return link{}, errNoLink
	}
	ctx := r.Context()
	var l link
	err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT survey_id, org_id, class_id FROM app_public_survey($1)`, token).Scan(&l.survey, &l.org, &l.class)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return l, errNoLink
	}
	return l, err
}

func (s *Service) ipKey(r *http.Request) string {
	if ip, ok := auth.ClientIP(r, s.cfg.TrustProxyHeaders); ok {
		return auth.LimitKey(ip)
	}
	return "unknown"
}

// publicHeaders: never cached, never indexed, no referrer.
func publicHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

// PublicSurvey is a survey as its public link serves it: the survey only,
// never its class, org or people.
type PublicSurvey struct {
	Title         string `json:"title"`
	Description   string `json:"description"`
	ThanksMessage string `json:"thanks_message"`
	// Anonymous is always true: a public response keeps no identity.
	Anonymous bool `json:"anonymous"`
	Form      Form `json:"form"`
	// FormToken goes back with the answers; PowBits is the proof-of-work's
	// difficulty (0: none); MinFillSeconds the least time to answer.
	FormToken      string `json:"form_token"`
	PowBits        int    `json:"pow_bits"`
	MinFillSeconds int    `json:"min_fill_seconds"`
}

// full reports a public link at its cap.
func full(ctx context.Context, q *dbq.Queries, sv dbq.Survey) (bool, error) {
	if sv.PublicCap == nil {
		return true, nil
	}
	n, err := q.CountSurveyResponses(ctx, dbq.CountSurveyResponsesParams{SurveyID: sv.ID, OrgID: sv.OrgID, Source: SourcePublic})
	return n >= int64(*sv.PublicCap), err
}

// publicRead answers GET /public/surveys/{token}: {survey}. 404 for any
// link that does not answer; 429 past the rate limits.
func (s *Service) publicRead(w http.ResponseWriter, r *http.Request) error {
	publicHeaders(w)
	g := s.public
	ip := s.ipKey(r)
	if err := g.enter(g.readIP, ip); err != nil {
		return err
	}
	l, err := s.lookupCounted(r, ip)
	if err != nil {
		return err
	}
	if err := limited(g.readLink, l.survey.String()); err != nil {
		return err
	}
	ctx := r.Context()
	var out PublicSurvey
	err = db.InTx(ctx, s.pool, db.Scope{OrgID: l.org, ReadOnly: true}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		sv, err := q.PublicSurvey(ctx, dbq.PublicSurveyParams{ID: l.survey, OrgID: l.org})
		if err != nil {
			return noRows(err)
		}
		if isFull, err := full(ctx, q, sv); err != nil {
			return err
		} else if isFull {
			return errNoLink
		}
		cf, err := loadForm(ctx, q, l.org, sv.ID)
		if err != nil {
			return err
		}
		out = PublicSurvey{Title: sv.Title, Description: sv.Description, ThanksMessage: sv.ThanksMessage, Anonymous: true, Form: cf.api(),
			FormToken: g.formToken(sv.ID), MinFillSeconds: int(math.Ceil(g.cfg.MinFill.Seconds()))}
		if sv.PublicPow {
			out.PowBits = g.cfg.PowBits
		}
		return nil
	})
	if err != nil {
		return notFoundOf(err)
	}
	s.device(w, r)
	return httpx.JSON(w, http.StatusOK, map[string]PublicSurvey{"survey": out})
}

// notFoundOf keeps the one 404 of a link that does not answer.
func notFoundOf(err error) error {
	if errors.Is(err, errNoLink) {
		return errNoLink
	}
	return err
}

// publicInput is the body of a public submit. Website is the honeypot (a
// hidden field people leave empty).
type publicInput struct {
	Answers   map[string]json.RawMessage `json:"answers"`
	FormToken string                     `json:"form_token"`
	Pow       string                     `json:"pow"`
	Website   string                     `json:"website"`
}

// publicSubmit answers POST /public/surveys/{token}/responses: 201
// {status: received, thanks_message}. A filled honeypot answers the same
// and stores nothing. 404 for a link that does not answer (full included);
// 400 invalid_form_token, too_fast, form_token_used, invalid_proof,
// invalid_answers; 409 already_answered (this device); 429.
func (s *Service) publicSubmit(w http.ResponseWriter, r *http.Request) error {
	publicHeaders(w)
	g := s.public
	ip := s.ipKey(r)
	if err := g.enter(g.submitIP, ip); err != nil {
		return err
	}
	var in publicInput
	if err := httpx.DecodeJSONLimit(w, r, &in, answersLimit); err != nil {
		return err
	}
	l, err := s.lookupCounted(r, ip)
	if err != nil {
		return err
	}
	if err := g.linkLimited(l); err != nil {
		return err
	}
	ctx := r.Context()
	var thanks string
	received := func() error {
		return httpx.JSON(w, http.StatusCreated, map[string]string{"status": "received", "thanks_message": thanks})
	}
	release, err := g.checkForm(in.FormToken, l.survey)
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			release()
		}
	}()
	dev := s.device(w, r)
	honeypot := in.Website != ""
	err = db.InTx(ctx, s.pool, db.Scope{OrgID: l.org}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		sv, err := q.LockPublicSurvey(ctx, dbq.LockPublicSurveyParams{ID: l.survey, OrgID: l.org})
		if err != nil {
			return noRows(err)
		}
		thanks = sv.ThanksMessage
		if sv.PublicPow && !powOK(in.FormToken, in.Pow, g.cfg.PowBits) {
			return errProof
		}
		if honeypot {
			return nil // answered as received, nothing kept
		}
		if isFull, err := full(ctx, q, sv); err != nil {
			return err
		} else if isFull {
			return errNoLink
		}
		n, err := q.AddSurveyDevice(ctx, dbq.AddSurveyDeviceParams{SurveyID: sv.ID, DeviceHash: deviceHash(sv.ID, dev), OrgID: sv.OrgID})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.Conflict("already_answered", "this device has already answered this survey")
		}
		if in.Answers == nil {
			in.Answers = map[string]json.RawMessage{}
		}
		loc, _, err := orgClock(ctx, q, sv.OrgID)
		if err != nil {
			return err
		}
		cf, err := loadForm(ctx, q, sv.OrgID, sv.ID)
		if err != nil {
			return err
		}
		res := cf.Check(in.Answers, true, s.now(), loc)
		if len(res.Errors) > 0 {
			return &answerErrors{fields: res.Errors}
		}
		return storeResponse(ctx, q, sv, uuid.New(), SourcePublic, nil, res.Values)
	})
	if ae := (*answerErrors)(nil); errors.As(err, &ae) {
		return writeAnswerErrors(w, ae)
	}
	if err != nil {
		return notFoundOf(err)
	}
	done = true
	return received()
}
