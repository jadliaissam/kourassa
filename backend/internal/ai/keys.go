// Package ai serves the AI assist (M9, docs/specs/ai.md). This file: the
// keys (M9-T01a). A professor keeps one key per provider; the platform admin
// keeps one org key per provider and turns the org key on per class. Keys
// are sealed with internal/ai/keyring and never leave the server: responses
// show the provider, label, model, base URL and the last four characters.
package ai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/ai/keyring"
	"github.com/jadliaissam/kourassa/backend/internal/ai/netguard"
	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Providers are the supported providers (M9 decision 4), in display order.
var Providers = []string{"openai", "anthropic", "gemini"}

const (
	maxKeyLen     = 512
	minKeyLen     = 8
	maxLabelLen   = 60
	maxModelLen   = 100
	maxBaseURLLen = 300
	maxBody       = 8 << 10
	// classPage bounds the admin's class list page.
	classPage = 100
)

var modelRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@-]*$`)

// Service serves the AI routes on the request pool. ring is nil when
// AI_KEYRING is not set: every AI route then answers 503 ai_unavailable.
type Service struct {
	pool *pgxpool.Pool
	ring *keyring.Keyring
	// client is the netguard client every provider call goes through
	// (WithClient); nil fails each call with ai_provider_error.
	client *http.Client
	// insecureLocal (AI_ALLOW_INSECURE_LOCAL) lets a saved base URL be plain
	// http to a loopback host, the only plain http the client then calls.
	insecureLocal bool
	// anthropicURL and geminiURL replace the providers' fixed hosts (empty:
	// the real APIs); set only for the local fake (WithProviderURLs).
	anthropicURL, geminiURL string
	// limits bound each professor's requests (WithLimits; M9-T06a).
	limits Limits
	// files reads a roster photo (WithFiles; RP-T01); nil: none is read.
	files *files.Service
}

// WithProviderURLs points the Anthropic and Gemini adapters at other origins
// (AI_ANTHROPIC_BASE_URL, AI_GEMINI_BASE_URL: the local fake, accepted by
// config only with AI_ALLOW_INSECURE_LOCAL) and returns s. Empty keeps the
// real API.
func (s *Service) WithProviderURLs(anthropic, gemini string) *Service {
	s.anthropicURL, s.geminiURL = anthropic, gemini
	return s
}

// WithClient sets the outbound client (a netguard client built with the
// server's AI_ALLOW_INSECURE_LOCAL) and returns s.
func (s *Service) WithClient(c *http.Client) *Service {
	s.client = c
	return s
}

// WithInsecureLocal accepts a plain-http loopback base URL on save (the
// local fake provider; AI_ALLOW_INSECURE_LOCAL) and returns s.
func (s *Service) WithInsecureLocal(on bool) *Service {
	s.insecureLocal = on
	return s
}

// Enabled reports whether AI is set up (AI_KEYRING).
func (s *Service) Enabled() bool { return s.ring != nil }

// New returns a Service; ring may be nil (AI off).
func New(pool *pgxpool.Pool, ring *keyring.Keyring) *Service {
	return &Service{pool: pool, ring: ring, limits: DefaultLimits}
}

// errUnavailable answers every AI route while AI_KEYRING is unset.
var errUnavailable = &httpx.Error{Status: http.StatusServiceUnavailable, Code: "ai_unavailable", Message: "AI is not set up on this server"}

// Routes registers the professor's and the admin's key routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/ai/keys", authz.Professor, s.own(authz.Read, s.listOwn))
	reg.Handle("PUT /app/ai/keys/{provider}", authz.Professor, s.own(authz.Update, s.putOwn))
	reg.Handle("DELETE /app/ai/keys/{provider}", authz.Professor, s.own(authz.Delete, s.deleteOwn))
	// The request pipeline (M9-T02b, requests.go).
	reg.Handle("POST /app/ai/keys/{provider}/test", authz.Professor, s.ownTx(authz.Create, s.testKey))
	reg.Handle("GET /app/ai/requests/{id}", authz.Professor, s.own(authz.Read, s.getRequest))
	// Caps and usage (M9-T06a, usage.go).
	reg.Handle("GET /app/ai/usage", authz.Professor, s.own(authz.Read, s.ownUsage))
	// Question generation (M9-T04a, generate.go); the drafts' routes are the bank's (internal/courses).
	reg.Handle("POST /app/courses/{id}/ai/generate", authz.Professor, s.ownTx(authz.Create, s.generate))
	reg.Handle("POST /app/courses/{id}/ai/drafts/{did}/regenerate", authz.Professor, s.ownTx(authz.Create, s.regenerate))
	reg.Handle("GET /app/courses/{id}/ai/generations", authz.Professor, s.own(authz.Read, s.generations))
	reg.Handle("POST /app/courses/{id}/ai/generations/{gid}/cancel", authz.Professor, s.ownTx(authz.Update, s.cancelGeneration))
	// Grading suggestions (M9-T05a, suggest.go).
	reg.Handle("POST /app/classes/{id}/assignments/{aid}/grades/{memberId}/ai/suggest", authz.Professor, s.ownTx(authz.Create, s.suggestAssignment))
	reg.Handle("GET /app/classes/{id}/assignments/{aid}/ai/suggestions", authz.Professor, s.own(authz.Read, s.assignmentSuggestions))
	reg.Handle("POST /app/classes/{id}/quizzes/{qid}/attempts/{aid}/grades/{questionId}/ai/suggest", authz.Professor, s.ownTx(authz.Create, s.suggestAnswer))
	reg.Handle("GET /app/classes/{id}/quizzes/{qid}/questions/{questionId}/ai/suggestions", authz.Professor, s.own(authz.Read, s.answerSuggestions))

	// The professor's layers and section generation (M9-T09s, prompts.go, section.go).
	reg.Handle("GET /app/ai/prompt", authz.Professor, s.own(authz.Read, s.getProfessorPrompt))
	reg.Handle("PUT /app/ai/prompt", authz.Professor, s.own(authz.Update, s.putProfessorPrompt))
	reg.Handle("GET /app/classes/{id}/ai/prompt", authz.Professor, s.own(authz.Read, s.getClassPrompt))
	reg.Handle("PUT /app/classes/{id}/ai/prompt", authz.Professor, s.own(authz.Update, s.putClassPrompt))
	reg.Handle("GET /app/courses/{id}/sections/{sid}/ai/prompt", authz.Professor, s.own(authz.Read, s.getSectionPrompt))
	reg.Handle("PUT /app/courses/{id}/sections/{sid}/ai/prompt", authz.Professor, s.own(authz.Update, s.putSectionPrompt))
	reg.Handle("POST /app/courses/{id}/sections/{sid}/ai/generate", authz.Professor, s.ownTx(authz.Create, s.generateSection))
	reg.Handle("GET /app/courses/{id}/sections/{sid}/ai/drafts", authz.Professor, s.own(authz.Read, s.sectionDrafts))
	// Page content generation (AI-T02s, page.go); its result is the request's GET, its cancel the generations' cancel.
	reg.Handle("POST /app/courses/{id}/items/{iid}/ai/generate", authz.Professor, s.ownTx(authz.Create, s.generatePage))
	// A class list read from a photo (RP-T01, roster.go); its result is the request's GET.
	reg.Handle("POST /app/classes/{id}/ai/roster-photo", authz.Professor, s.ownTx(authz.Create, s.rosterPhoto))

	const org = "/app/admin/orgs/{orgId}/ai"
	reg.Handle("GET "+org+"/keys", authz.Platform, s.admin(authz.Read, s.listOrg))
	reg.Handle("PUT "+org+"/keys/{provider}", authz.Platform, s.admin(authz.Update, s.putOrg))
	reg.Handle("DELETE "+org+"/keys/{provider}", authz.Platform, s.admin(authz.Delete, s.deleteOrg))
	// The admin's org-key test (AI-T01): the request is the admin's own,
	// read on the admin's request route (not org-scoped).
	reg.Handle("POST "+org+"/keys/{provider}/test", authz.Platform, s.admin(authz.Create, s.testOrgKey))
	reg.Handle("GET /app/admin/ai/requests/{id}", authz.Platform, s.adminOwn(s.getRequest))
	reg.Handle("GET "+org+"/classes", authz.Platform, s.admin(authz.Read, s.listClasses))
	reg.Handle("PUT "+org+"/classes/{classId}", authz.Platform, s.admin(authz.Update, s.setClass))
	reg.Handle("GET "+org+"/usage", authz.Platform, s.admin(authz.Read, s.orgUsage))
	reg.Handle("PUT "+org+"/budget", authz.Platform, s.admin(authz.Update, s.setBudget))
}

// KeyView is a key as the API shows it: never the key itself.
type KeyView struct {
	Provider  string    `json:"provider"`
	Label     string    `json:"label"`
	Model     string    `json:"model"`
	BaseURL   *string   `json:"base_url"`
	Last4     string    `json:"last4"`
	UpdatedAt time.Time `json:"updated_at"`
	// Optional prices per million tokens (USD) for the usage estimate.
	PriceInPerMtok  *float64 `json:"price_in_per_mtok"`
	PriceOutPerMtok *float64 `json:"price_out_per_mtok"`
}

// keyIn is the body of a PUT. Key may be left out to keep the stored key
// while changing the label or model, but not the base URL (a changed
// destination needs the key typed again: a stolen session must not be able
// to send a stored key to another server).
type keyIn struct {
	Key     *string `json:"key"`
	Label   string  `json:"label"`
	Model   string  `json:"model"`
	BaseURL *string `json:"base_url"`
	// Prices per million tokens (USD), optional: left out keeps the stored
	// price (like the key), null clears it.
	PriceIn  optPrice `json:"price_in_per_mtok"`
	PriceOut optPrice `json:"price_out_per_mtok"`
}

// parsedKey is a validated keyIn.
type parsedKey struct {
	key               string // "" = keep the stored key
	label             string
	model             string
	baseURL           *string
	priceIn, priceOut pgtype.Numeric
	// keepIn, keepOut: the price was left out, keep the stored one.
	keepIn, keepOut bool
}

func pathProvider(r *http.Request) (string, error) {
	p := r.PathValue("provider")
	for _, x := range Providers {
		if p == x {
			return p, nil
		}
	}
	return "", httpx.NotFound("not_found")
}

func (in keyIn) parse(prov string, insecureLocal bool) (parsedKey, error) {
	var p parsedKey
	if in.Key != nil {
		k := strings.TrimSpace(*in.Key)
		if n := len(k); n < minKeyLen || n > maxKeyLen || strings.ContainsFunc(k, func(r rune) bool { return r < 0x21 || r > 0x7e }) {
			return p, httpx.BadRequest("invalid_key", "the key is 8 to 512 printable characters")
		}
		p.key = k
	}
	p.label = strings.TrimSpace(in.Label)
	if utf8.RuneCountInString(p.label) > maxLabelLen || strings.ContainsFunc(p.label, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return p, httpx.BadRequest("invalid_label", "the label is at most 60 characters on one line")
	}
	p.model = strings.TrimSpace(in.Model)
	if len(p.model) > maxModelLen || !modelRe.MatchString(p.model) {
		return p, httpx.BadRequest("invalid_model", "the model is 1 to 100 letters, digits or . _ : / @ -")
	}
	if in.BaseURL != nil && strings.TrimSpace(*in.BaseURL) != "" {
		if prov != "openai" {
			return p, httpx.BadRequest("invalid_base_url", "only an OpenAI-compatible key takes a base URL")
		}
		u, err := cleanBaseURL(*in.BaseURL, insecureLocal)
		if err != nil {
			return p, err
		}
		p.baseURL = &u
	}
	var err error
	p.keepIn, p.keepOut = !in.PriceIn.set, !in.PriceOut.set
	if p.priceIn, err = parsePrice(in.PriceIn.v, "price_in_per_mtok"); err != nil {
		return p, err
	}
	if p.priceOut, err = parsePrice(in.PriceOut.v, "price_out_per_mtok"); err != nil {
		return p, err
	}
	return p, nil
}

// cleanBaseURL checks the shape of an OpenAI-compatible base URL: https (or,
// with insecureLocal, http to a loopback host), a host, no user info, query
// or fragment. Where it may point is checked at every call (M9-T02, the SSRF
// guard), not here.
func cleanBaseURL(raw string, insecureLocal bool) (string, error) {
	bad := httpx.BadRequest("invalid_base_url", "the base URL is an https address without user, query or fragment")
	raw = strings.TrimSpace(raw)
	if len(raw) > maxBaseURLLen {
		return "", bad
	}
	u, err := url.Parse(raw)
	scheme := err == nil && (u.Scheme == "https" || (insecureLocal && u.Scheme == "http" && netguard.IsLoopbackHost(u.Hostname())))
	if !scheme || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.ForceQuery {
		return "", bad
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return "", bad
		}
	}
	// The stored form (escaped) is what the database bounds.
	out := strings.TrimRight(u.String(), "/")
	if len(out) < 9 || len(out) > maxBaseURLLen {
		return "", bad
	}
	return out, nil
}

func last4(k string) string { return k[len(k)-4:] }

func sameURL(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// AAD binds a sealed key to its table, row, owner and provider.
func AAD(table string, id, owner uuid.UUID, prov string) []byte {
	return []byte("ai_key|" + table + "|" + id.String() + "|" + owner.String() + "|" + prov)
}

const (
	tableProfessor = "professor_ai_keys"
	tableOrg       = "org_ai_keys"
)

// sealed is what a write stores.
type sealed struct {
	ct, nonce []byte
	version   int32
	last4     string
}

// seal seals p.key for its row; with p.key empty it keeps the old row's
// values (the caller checked a row exists and its base URL is unchanged).
func (s *Service) seal(table string, id, owner uuid.UUID, prov string, p parsedKey, old *sealed) (sealed, error) {
	if p.key == "" {
		return *old, nil
	}
	x, err := s.ring.Seal([]byte(p.key), AAD(table, id, owner, prov))
	if err != nil {
		return sealed{}, err
	}
	return sealed{ct: x.Ciphertext, nonce: x.Nonce, version: int32(x.Version), last4: last4(p.key)}, nil
}

// ---- professor -------------------------------------------------------------

type ownHandler func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error

// own runs h for the professor on their own keys (owner RLS). An
// impersonating admin sees no key, not even its label (M9 decision 11):
// authz refuses the writes, the reads answer 404.
func (s *Service) own(act authz.Action, h ownHandler) httpx.HandlerFunc {
	return s.ownTx(act, func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
		return h(w, r, a, dbq.New(tx))
	})
}

// ownTxHandler is an ownHandler given the transaction itself (a handler
// that enqueues a job in it).
type ownTxHandler func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error

// ownTx is own with the transaction passed through.
func (s *Service) ownTx(act authz.Action, h ownTxHandler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OwnedData, OwnerID: a.AccountID}, act); err != nil {
			return err
		}
		if a.Impersonating() {
			// Writes were refused above (read-only); a read finds nothing.
			return httpx.NotFound("not_found")
		}
		if s.ring == nil {
			return errUnavailable
		}
		scope := a.Scope()
		scope.ReadOnly = !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, tx) })
	}
}

func professorView(k dbq.ProfessorAiKey) KeyView {
	return KeyView{Provider: k.Provider, Label: k.Label, Model: k.Model, BaseURL: k.BaseUrl, Last4: k.Last4, UpdatedAt: k.UpdatedAt,
		PriceInPerMtok: priceOf(k.PriceInPerMtok), PriceOutPerMtok: priceOf(k.PriceOutPerMtok)}
}

func (s *Service) listOwn(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	rows, err := q.ListProfessorAIKeys(r.Context(), a.AccountID)
	if err != nil {
		return err
	}
	out := make([]KeyView, 0, len(rows))
	for _, k := range rows {
		out = append(out, professorView(k))
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]KeyView{"keys": out})
}

func (s *Service) putOwn(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	ctx := r.Context()
	prov, err := pathProvider(r)
	if err != nil {
		return err
	}
	var in keyIn
	if err := httpx.DecodeJSONLimit(w, r, &in, maxBody); err != nil {
		return err
	}
	p, err := in.parse(prov, s.insecureLocal)
	if err != nil {
		return err
	}
	id := db.NewID()
	var old *sealed
	cur, err := q.GetProfessorAIKeyForUpdate(ctx, dbq.GetProfessorAIKeyForUpdateParams{OwnerID: a.AccountID, Provider: prov})
	switch {
	case err == nil:
		id = cur.ID
		old = &sealed{ct: cur.Ciphertext, nonce: cur.Nonce, version: cur.KeyVersion, last4: cur.Last4}
		if p.key == "" && !sameURL(cur.BaseUrl, p.baseURL) {
			return httpx.BadRequest("key_required", "type the key again to change the base URL")
		}
		p.keepPrices(cur.PriceInPerMtok, cur.PriceOutPerMtok)
	case errors.Is(err, pgx.ErrNoRows):
		if p.key == "" {
			return httpx.BadRequest("key_required", "the key is required")
		}
	default:
		return err
	}
	x, err := s.seal(tableProfessor, id, a.AccountID, prov, p, old)
	if err != nil {
		return err
	}
	k, err := q.UpsertProfessorAIKey(ctx, dbq.UpsertProfessorAIKeyParams{
		ID: id, OwnerID: a.AccountID, Provider: prov, Label: p.label, BaseUrl: p.baseURL, Model: p.model,
		Ciphertext: x.ct, Nonce: x.nonce, KeyVersion: x.version, Last4: x.last4,
		PriceInPerMtok: p.priceIn, PriceOutPerMtok: p.priceOut,
	})
	if errors.Is(err, pgx.ErrNoRows) || isUnique(err) {
		// A concurrent first save of the same provider won: try again.
		return httpx.Conflict("conflict", "the key changed meanwhile, try again")
	}
	if err != nil {
		return err
	}
	if err := audit.Platform(ctx, q, a, "ai.key_set", "account", a.AccountID, map[string]any{"scope": "professor", "provider": prov, "key_replaced": p.key != ""}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, professorView(k))
}

func (s *Service) deleteOwn(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	prov, err := pathProvider(r)
	if err != nil {
		return err
	}
	n, err := q.DeleteProfessorAIKey(r.Context(), dbq.DeleteProfessorAIKeyParams{OwnerID: a.AccountID, Provider: prov})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := audit.Platform(r.Context(), q, a, "ai.key_deleted", "account", a.AccountID, map[string]any{"scope": "professor", "provider": prov}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- platform admin --------------------------------------------------------

type adminReq struct {
	r     *http.Request
	actor auth.Actor
	org   uuid.UUID
	q     *dbq.Queries
	tx    pgx.Tx // the transaction q runs in (a handler that enqueues a job)
}

type adminHandler func(w http.ResponseWriter, x adminReq) error

// admin runs h in a transaction scoped to the org in the URL (as the
// academic years do): the admin manages one org at a time, under org RLS.
func (s *Service) admin(act authz.Action, h adminHandler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, act); err != nil {
			return err
		}
		if s.ring == nil {
			return errUnavailable
		}
		org, err := uuid.Parse(r.PathValue("orgId"))
		if err != nil {
			return httpx.NotFound("not_found")
		}
		scope := db.Scope{OrgID: org, AccountID: a.AccountID, Role: db.RolePlatformAdmin, ReadOnly: !act.IsWrite()}
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			if _, err := q.GetOrg(r.Context(), org); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return httpx.NotFound("not_found")
				}
				return err
			}
			return h(w, adminReq{r: r, actor: a, org: org, q: q, tx: tx})
		})
	}
}

// adminOwn runs h for the platform admin on their own rows (owner RLS, no
// org): the requests the admin made (an org-key test). Read only.
func (s *Service) adminOwn(h ownHandler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, authz.Read); err != nil {
			return err
		}
		if s.ring == nil {
			return errUnavailable
		}
		scope := db.Scope{AccountID: a.AccountID, Role: db.RolePlatformAdmin, ReadOnly: true}
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, dbq.New(tx)) })
	}
}

func orgView(k dbq.OrgAiKey) KeyView {
	return KeyView{Provider: k.Provider, Label: k.Label, Model: k.Model, BaseURL: k.BaseUrl, Last4: k.Last4, UpdatedAt: k.UpdatedAt,
		PriceInPerMtok: priceOf(k.PriceInPerMtok), PriceOutPerMtok: priceOf(k.PriceOutPerMtok)}
}

func (s *Service) listOrg(w http.ResponseWriter, x adminReq) error {
	rows, err := x.q.ListOrgAIKeys(x.r.Context(), x.org)
	if err != nil {
		return err
	}
	out := make([]KeyView, 0, len(rows))
	for _, k := range rows {
		out = append(out, orgView(k))
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]KeyView{"keys": out})
}

func (s *Service) putOrg(w http.ResponseWriter, x adminReq) error {
	ctx := x.r.Context()
	prov, err := pathProvider(x.r)
	if err != nil {
		return err
	}
	var in keyIn
	if err := httpx.DecodeJSONLimit(w, x.r, &in, maxBody); err != nil {
		return err
	}
	p, err := in.parse(prov, s.insecureLocal)
	if err != nil {
		return err
	}
	id := db.NewID()
	var old *sealed
	cur, err := x.q.GetOrgAIKeyForUpdate(ctx, dbq.GetOrgAIKeyForUpdateParams{OrgID: x.org, Provider: prov})
	switch {
	case err == nil:
		id = cur.ID
		old = &sealed{ct: cur.Ciphertext, nonce: cur.Nonce, version: cur.KeyVersion, last4: cur.Last4}
		if p.key == "" && !sameURL(cur.BaseUrl, p.baseURL) {
			return httpx.BadRequest("key_required", "type the key again to change the base URL")
		}
		p.keepPrices(cur.PriceInPerMtok, cur.PriceOutPerMtok)
	case errors.Is(err, pgx.ErrNoRows):
		if p.key == "" {
			return httpx.BadRequest("key_required", "the key is required")
		}
	default:
		return err
	}
	sx, err := s.seal(tableOrg, id, x.org, prov, p, old)
	if err != nil {
		return err
	}
	by := x.actor.AccountID
	k, err := x.q.UpsertOrgAIKey(ctx, dbq.UpsertOrgAIKeyParams{
		ID: id, OrgID: x.org, Provider: prov, Label: p.label, BaseUrl: p.baseURL, Model: p.model,
		Ciphertext: sx.ct, Nonce: sx.nonce, KeyVersion: sx.version, Last4: sx.last4, CreatedBy: &by,
		PriceInPerMtok: p.priceIn, PriceOutPerMtok: p.priceOut,
	})
	if errors.Is(err, pgx.ErrNoRows) || isUnique(err) {
		return httpx.Conflict("conflict", "the key changed meanwhile, try again")
	}
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, x.q, x.actor, x.org, "ai.key_set", "org", x.org, map[string]any{"scope": "org", "provider": prov, "key_replaced": p.key != ""}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, orgView(k))
}

func (s *Service) deleteOrg(w http.ResponseWriter, x adminReq) error {
	prov, err := pathProvider(x.r)
	if err != nil {
		return err
	}
	n, err := x.q.DeleteOrgAIKey(x.r.Context(), dbq.DeleteOrgAIKeyParams{OrgID: x.org, Provider: prov})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := audit.Org(x.r.Context(), x.q, x.actor, x.org, "ai.key_deleted", "org", x.org, map[string]any{"scope": "org", "provider": prov}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ClassView is one class in the admin's org-key list.
type ClassView struct {
	ID            uuid.UUID `json:"id"`
	Title         string    `json:"title"`
	OwnerName     string    `json:"owner_name"`
	Archived      bool      `json:"archived"`
	OrgKeyEnabled bool      `json:"org_key_enabled"`
}

// listClasses answers the org's classes by title, keyset (?after_title=&after_id=),
// classPage per page; next is set when more follow.
func (s *Service) listClasses(w http.ResponseWriter, x adminReq) error {
	qs := x.r.URL.Query()
	arg := dbq.ListOrgClassesForAIParams{OrgID: x.org, Lim: classPage + 1}
	if t, idStr := qs.Get("after_title"), qs.Get("after_id"); t != "" || idStr != "" {
		id, err := uuid.Parse(idStr)
		if err != nil || t == "" || len(t) > 1000 {
			return httpx.BadRequest("invalid_cursor", "after_title and after_id go together")
		}
		arg.AfterTitle, arg.AfterID = &t, &id
	}
	rows, err := x.q.ListOrgClassesForAI(x.r.Context(), arg)
	if err != nil {
		return err
	}
	type next struct {
		AfterTitle string    `json:"after_title"`
		AfterID    uuid.UUID `json:"after_id"`
	}
	var nx *next
	if len(rows) > classPage {
		rows = rows[:classPage]
		last := rows[len(rows)-1]
		nx = &next{AfterTitle: last.Title, AfterID: last.ID}
	}
	out := make([]ClassView, 0, len(rows))
	for _, c := range rows {
		out = append(out, ClassView{ID: c.ID, Title: c.Title, OwnerName: c.OwnerName, Archived: c.ArchivedAt != nil, OrgKeyEnabled: c.AiOrgKeyEnabled})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"classes": out, "next": nx})
}

// setClass answers PUT …/classes/{classId} {org_key_enabled}: the admin's
// switch letting the org key serve that class. Audited when it changes.
func (s *Service) setClass(w http.ResponseWriter, x adminReq) error {
	ctx := x.r.Context()
	cid, err := uuid.Parse(x.r.PathValue("classId"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	var in struct {
		OrgKeyEnabled *bool `json:"org_key_enabled"`
	}
	if err := httpx.DecodeJSONLimit(w, x.r, &in, maxBody); err != nil {
		return err
	}
	if in.OrgKeyEnabled == nil {
		return httpx.BadRequest("invalid_body", "org_key_enabled is required")
	}
	cur, err := x.q.GetClassAIOrgKey(ctx, dbq.GetClassAIOrgKeyParams{ID: cid, OrgID: x.org})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	if err != nil {
		return err
	}
	if cur.AiOrgKeyEnabled != *in.OrgKeyEnabled {
		if _, err := x.q.SetClassAIOrgKey(ctx, dbq.SetClassAIOrgKeyParams{ID: cid, OrgID: x.org, Enabled: *in.OrgKeyEnabled}); err != nil {
			return err
		}
		if err := audit.Org(ctx, x.q, x.actor, x.org, "class.ai_org_key_changed", "class", cid, map[string]any{"enabled": *in.OrgKeyEnabled}); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"id": cid, "org_key_enabled": *in.OrgKeyEnabled})
}

// isUnique reports a unique violation (a concurrent first save).
func isUnique(err error) bool {
	var pe interface{ SQLState() string }
	return errors.As(err, &pe) && pe.SQLState() == "23505"
}

// Rekey re-seals every key under the keyring's current version, in batches
// on pool (the owner pool: it crosses owners and orgs). It returns how many
// rows it re-sealed. A row sealed with a version the keyring lacks stops it
// with keyring.ErrUnknownVersion (nothing is lost: the row is untouched).
func Rekey(ctx context.Context, pool *pgxpool.Pool, ring *keyring.Keyring) (int, error) {
	q := dbq.New(pool)
	// Forced RLS hides every row from a role that does not bypass it: the
	// command would then report 0 and an operator could drop a version still
	// in use. Refuse instead.
	var all bool
	if err := pool.QueryRow(ctx, `SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&all); err != nil || !all {
		if err == nil {
			err = errors.New("ai-rekey: the DATABASE_URL role must be a superuser or bypass RLS")
		}
		return 0, err
	}
	cur := int32(ring.Current())
	n := 0
	for {
		rows, err := q.ListProfessorAIKeysToRekey(ctx, cur)
		if err != nil {
			return n, err
		}
		if len(rows) == 0 {
			break
		}
		for _, k := range rows {
			aad := AAD(tableProfessor, k.ID, k.OwnerID, k.Provider)
			x, err := reseal(ring, keyring.Sealed{Version: int(k.KeyVersion), Nonce: k.Nonce, Ciphertext: k.Ciphertext}, aad)
			if err != nil {
				return n, fmt.Errorf("%s row %s: %w", tableProfessor, k.ID, err)
			}
			c, err := q.RekeyProfessorAIKey(ctx, dbq.RekeyProfessorAIKeyParams{ID: k.ID, Ciphertext: x.Ciphertext, Nonce: x.Nonce, KeyVersion: cur, OldVersion: k.KeyVersion})
			if err != nil {
				return n, err
			}
			n += int(c)
		}
	}
	for {
		rows, err := q.ListOrgAIKeysToRekey(ctx, cur)
		if err != nil {
			return n, err
		}
		if len(rows) == 0 {
			break
		}
		for _, k := range rows {
			aad := AAD(tableOrg, k.ID, k.OrgID, k.Provider)
			x, err := reseal(ring, keyring.Sealed{Version: int(k.KeyVersion), Nonce: k.Nonce, Ciphertext: k.Ciphertext}, aad)
			if err != nil {
				return n, fmt.Errorf("%s row %s: %w", tableOrg, k.ID, err)
			}
			c, err := q.RekeyOrgAIKey(ctx, dbq.RekeyOrgAIKeyParams{ID: k.ID, Ciphertext: x.Ciphertext, Nonce: x.Nonce, KeyVersion: cur, OldVersion: k.KeyVersion})
			if err != nil {
				return n, err
			}
			n += int(c)
		}
	}
	return n, nil
}

func reseal(ring *keyring.Keyring, s keyring.Sealed, aad []byte) (keyring.Sealed, error) {
	plain, err := ring.Open(s, aad)
	if err != nil {
		return keyring.Sealed{}, err
	}
	defer clear(plain)
	return ring.Seal(plain, aad)
}

// openProfessorKey decrypts a professor's stored key (for a provider call,
// M9-T02). The caller clears the result after use.
func (s *Service) openProfessorKey(k dbq.ProfessorAiKey) ([]byte, error) {
	return s.ring.Open(keyring.Sealed{Version: int(k.KeyVersion), Nonce: k.Nonce, Ciphertext: k.Ciphertext}, AAD(tableProfessor, k.ID, k.OwnerID, k.Provider))
}

// openOrgKey decrypts an org's stored key.
func (s *Service) openOrgKey(k dbq.OrgAiKey) ([]byte, error) {
	return s.ring.Open(keyring.Sealed{Version: int(k.KeyVersion), Nonce: k.Nonce, Ciphertext: k.Ciphertext}, AAD(tableOrg, k.ID, k.OrgID, k.Provider))
}
