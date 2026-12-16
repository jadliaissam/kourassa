package ai

// The request pipeline (M9-T02b, M9 decision 6, docs/specs/ai.md "Request
// pipeline"). A route writes an ai_requests row and its job in one
// transaction and answers 202 {id}. The worker takes the row, opens the key
// in memory, calls the provider outside any transaction, settles the row
// (done or failed with a stable code, token counts) and emits
// ai.request_done {id} on user:{owner}; the web refetches. The sweeper
// fails a request left running for 5 minutes, or queued for 10.
//
// The first kind is the key test; question generation and grading
// suggestions (M9-T04, T05) add theirs.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/ai/provider"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// KindRequest is the job running one AI request.
	KindRequest = "ai.request"
	// EventRequestDone tells the owner a request is settled (ids only).
	EventRequestDone = "ai.request_done"
	// SweepEvery is the stale-request sweeper's interval.
	SweepEvery = time.Minute

	// Request kinds.
	KindKeyTest = "key_test"

	// Key sources.
	sourceProfessor = "professor"
	sourceOrg       = "org"

	// Error codes of the pipeline (the provider's are in package provider).
	CodeNoKey         = "ai_no_key"         // no usable key, or it went meanwhile
	CodeKeyUnreadable = "ai_key_unreadable" // the keyring cannot open the stored key
	CodeTimeout       = "ai_timeout"        // the sweeper: running 5 min, or queued 10
	CodeUnsupported   = "ai_unsupported"    // a provider or kind this server cannot run yet

	// maxOpenRequests bounds an owner's (a professor's, or the platform
	// admin's for an org-key test) queued and running requests
	// (the monthly cap and per-minute limit: usage.go).
	maxOpenRequests = 3
	// requestAttempts: a request that keeps failing its job is not worth an
	// hour of retries; the sweeper fails it after 10 minutes anyway.
	requestAttempts = 3
	staleBatch      = 100
	// WorkerConcurrency is the AI worker's parallel calls (its own worker,
	// apart from mail and files). A generation may hold a slot for two
	// 120 s calls, so a few professors generating at once must not hold
	// every slot (M9-T04a review); each slot waits on the network, and a
	// database connection is taken only around the calls.
	WorkerConcurrency = 8
)

// requestPayload is the job's payload: ids only (never the key or a text).
// OrgID is set when the org's key serves the request (the worker's scope).
type requestPayload struct {
	RequestID uuid.UUID  `json:"request_id"`
	OwnerID   uuid.UUID  `json:"owner_id"`
	OrgID     *uuid.UUID `json:"org_id,omitempty"`
}

// keyRef is the key that serves a request (decision 3).
type keyRef struct {
	source  string
	id      uuid.UUID
	orgID   *uuid.UUID // the org's key only
	classID *uuid.UUID // the class it serves (the org's key only)
	model   string
}

// resolveKey picks the key for a professor's request (decision 3): their own
// key for the provider; otherwise the org's key for the provider, only for a
// class the professor owns in the transaction's org where the admin turned
// the org key on. None: 409 ai_no_key. q runs in the professor's scope.
func resolveKey(ctx context.Context, q *dbq.Queries, owner, org uuid.UUID, classID *uuid.UUID, prov string) (keyRef, error) {
	k, err := q.GetProfessorAIKey(ctx, dbq.GetProfessorAIKeyParams{OwnerID: owner, Provider: prov})
	if err == nil {
		return keyRef{source: sourceProfessor, id: k.ID, model: k.Model}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return keyRef{}, err
	}
	noKey := httpx.Conflict(CodeNoKey, "no AI key can serve this request")
	if classID == nil || org == uuid.Nil {
		return keyRef{}, noKey
	}
	ok, err := q.ClassAllowsOrgKey(ctx, dbq.ClassAllowsOrgKeyParams{ClassID: *classID, OrgID: org, OwnerID: owner})
	if err != nil {
		return keyRef{}, err
	}
	if !ok {
		return keyRef{}, noKey
	}
	orgKey, err := q.GetOrgAIKey(ctx, dbq.GetOrgAIKeyParams{OrgID: org, Provider: prov})
	if errors.Is(err, pgx.ErrNoRows) {
		return keyRef{}, noKey
	}
	if err != nil {
		return keyRef{}, err
	}
	o, c := org, *classID
	return keyRef{source: sourceOrg, id: orgKey.ID, orgID: &o, classID: &c, model: orgKey.Model}, nil
}

// newRequest describes a request to create.
type newRequest struct {
	kind     string
	provider string
	key      keyRef
	courseID *uuid.UUID
	// orgID is the org the worker runs in (a suggestion reads the class's
	// org data); left nil, the org key's org, if any.
	orgID *uuid.UUID
	// noBudget skips the org's token budget (the admin's org-key test: the
	// admin sets the budget and may test a key before setting one). The
	// per-owner bounds still hold.
	noBudget bool
}

// createRequest writes the request and its job in tx (the caller's request
// transaction, in the owner's scope: a professor, or the platform admin for
// an org-key test). An owner with maxOpenRequests requests still open gets
// 429 ai_busy; past a cap (usage.go), 429
// ai_rate_limited, ai_cap_reached or ai_budget_reached.
func (s *Service) createRequest(ctx context.Context, tx pgx.Tx, owner uuid.UUID, n newRequest) (dbq.AiRequest, error) {
	q := dbq.New(tx)
	// One owner's requests are created one at a time, so parallel
	// calls cannot each count below the bound and all insert.
	if err := q.LockAIRequestsOfOwner(ctx, "ai_requests:"+owner.String()); err != nil {
		return dbq.AiRequest{}, err
	}
	open, err := q.CountOpenAIRequests(ctx, owner)
	if err != nil {
		return dbq.AiRequest{}, err
	}
	if open >= maxOpenRequests {
		return dbq.AiRequest{}, &httpx.Error{Status: http.StatusTooManyRequests, Code: "ai_busy", Message: "wait for your AI requests in progress to finish"}
	}
	if err := s.checkCaps(ctx, q, owner, n.key, !n.noBudget); err != nil {
		return dbq.AiRequest{}, err
	}
	req, err := q.InsertAIRequest(ctx, dbq.InsertAIRequestParams{
		ID: db.NewID(), OwnerID: owner, KeyOrgID: n.key.orgID, ClassID: n.key.classID, CourseID: n.courseID,
		Kind: n.kind, KeySource: n.key.source, KeyID: n.key.id, Provider: n.provider, Model: n.key.model,
	})
	if err != nil {
		return dbq.AiRequest{}, err
	}
	org := n.key.orgID
	if n.orgID != nil {
		org = n.orgID
	}
	if _, err := jobs.Enqueue(ctx, tx, KindRequest, requestPayload{RequestID: req.ID, OwnerID: owner, OrgID: org}, jobs.MaxAttempts(requestAttempts)); err != nil {
		return dbq.AiRequest{}, err
	}
	return req, nil
}

// supported reports whether this server has an adapter for prov (Anthropic
// and Gemini come with M9-T03).
func supported(prov string) bool { return prov == "openai" || prov == "anthropic" || prov == "gemini" }

// testKey answers POST /app/ai/keys/{provider}/test: a tiny request with the
// professor's own key for that provider, 202 {id, status}. No key: 404.
func (s *Service) testKey(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	prov, err := pathProvider(r)
	if err != nil {
		return err
	}
	k, err := dbq.New(tx).GetProfessorAIKey(ctx, dbq.GetProfessorAIKeyParams{OwnerID: a.AccountID, Provider: prov})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	if err != nil {
		return err
	}
	if !supported(prov) {
		return httpx.Conflict(CodeUnsupported, "this provider is not available yet")
	}
	req, err := s.createRequest(ctx, tx, a.AccountID, newRequest{kind: KindKeyTest, provider: prov,
		key: keyRef{source: sourceProfessor, id: k.ID, model: k.Model}})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusAccepted, map[string]any{"id": req.ID, "status": req.Status})
}

// testOrgKey answers POST /app/admin/orgs/{orgId}/ai/keys/{provider}/test
// (AI-T01): the same tiny request with the org's key, owned by the admin
// (read on GET /app/admin/ai/requests/{id}, ai.request_done on the admin's
// user: topic), 202 {id, status}. No key for that provider: 404. No class:
// the org's budget is not checked (the admin sets it); the per-owner bounds
// are the admin's own.
func (s *Service) testOrgKey(w http.ResponseWriter, x adminReq) error {
	ctx := x.r.Context()
	prov, err := pathProvider(x.r)
	if err != nil {
		return err
	}
	k, err := x.q.GetOrgAIKey(ctx, dbq.GetOrgAIKeyParams{OrgID: x.org, Provider: prov})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	if err != nil {
		return err
	}
	if !supported(prov) {
		return httpx.Conflict(CodeUnsupported, "this provider is not available yet")
	}
	org := x.org
	req, err := s.createRequest(ctx, x.tx, x.actor.AccountID, newRequest{kind: KindKeyTest, provider: prov,
		key: keyRef{source: sourceOrg, id: k.ID, orgID: &org, model: k.Model}, noBudget: true})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusAccepted, map[string]any{"id": req.ID, "status": req.Status})
}

// RequestView is a request as its owner sees it.
type RequestView struct {
	ID           uuid.UUID  `json:"id"`
	Kind         string     `json:"kind"`
	Provider     string     `json:"provider"`
	Model        string     `json:"model"`
	Status       string     `json:"status"`
	ErrorCode    *string    `json:"error_code"`
	ProviderCode *string    `json:"provider_code"`
	TokensIn     int32      `json:"tokens_in"`
	TokensOut    int32      `json:"tokens_out"`
	CreatedAt    time.Time  `json:"created_at"`
	FinishedAt   *time.Time `json:"finished_at"`
	// Markdown is a done page generation's text while it is kept (1 hour;
	// AI-T02s); left out for every other request.
	Markdown *string `json:"markdown,omitempty"`
	// Students are a done roster photo's rows while they are kept (1 hour;
	// RP-T01); left out for every other request.
	Students []RosterPhotoRow `json:"students,omitempty"`
}

// getRequest answers GET /app/ai/requests/{id}: the professor's own request
// (another's, or an unknown id: 404); a done page generation carries its
// text (markdown) for an hour.
func (s *Service) getRequest(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	x, err := q.GetAIRequest(r.Context(), dbq.GetAIRequestParams{ID: id, OwnerID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	if err != nil {
		return err
	}
	v := RequestView{
		ID: x.ID, Kind: x.Kind, Provider: x.Provider, Model: x.Model, Status: x.Status,
		ErrorCode: x.ErrorCode, ProviderCode: x.ProviderCode, TokensIn: x.TokensIn, TokensOut: x.TokensOut,
		CreatedAt: x.CreatedAt, FinishedAt: x.FinishedAt,
	}
	if x.Kind == KindPage && x.Status == "done" {
		md, err := q.GetAIPageResult(r.Context(), dbq.GetAIPageResultParams{RequestID: x.ID, OwnerID: a.AccountID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		v.Markdown = md
	}
	if x.Kind == KindRoster && x.Status == "done" {
		if v.Students, err = rosterPhotoRows(r.Context(), q, x.ID, a.AccountID); err != nil {
			return err
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, v)
}

// ---- the worker ------------------------------------------------------------

// keyTestSchema is the key test's answer: {"ok": true}.
var keyTestSchema = json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"],"additionalProperties":false}`)

// call is what a request sends and how its answer is checked; store, when
// set, keeps a done request's result (a generation's drafts, a
// suggestion) in the settling transaction.
type call struct {
	req      provider.Request
	validate func(json.RawMessage) error
	store    storeFunc
	// images, when set, reads the request's images just before the call,
	// outside any transaction (a roster photo); fail set: the request
	// fails with that code, with no call.
	images func(ctx context.Context) (imgs []provider.Image, fail string, err error)
}

// storeFunc keeps a done request's result (q in the professor's scope, in
// a savepoint of the settling transaction). A goneErr fails the request
// with its code, its tokens kept.
type storeFunc func(ctx context.Context, q *dbq.Queries, content json.RawMessage) error

// callFor builds a request's provider call, in the professor's scope (org:
// the payload's, nil for none). fail is set (err nil) when the request
// cannot run: a kind this server does not know, a generation whose course
// went, a suggestion whose work went.
func callFor(ctx context.Context, q *dbq.Queries, req dbq.AiRequest, org *uuid.UUID) (c call, fail string, err error) {
	switch req.Kind {
	case KindSuggest:
		if org == nil {
			return call{}, CodeTargetGone, nil
		}
		return suggestCall(ctx, q, req, *org)
	case KindGenerate:
		c, err = generateCall(ctx, q, req)
		if errors.Is(err, pgx.ErrNoRows) {
			return call{}, CodeCourseGone, nil
		}
		return c, "", err
	case KindSection:
		return sectionCall(ctx, q, req)
	case KindPage:
		return pageCall(ctx, q, req)
	case KindKeyTest:
		return call{
			// MaxTokens is left to the provider: a reasoning model may spend a
			// small limit before writing anything, and the answer is tiny.
			req: provider.Request{
				System:     `You check that an API key works. Answer only with the JSON object {"ok": true}.`,
				User:       "ping",
				SchemaName: "key_test",
				Schema:     keyTestSchema,
			},
			validate: func(raw json.RawMessage) error {
				var v struct {
					OK *bool `json:"ok"`
				}
				if err := json.Unmarshal(raw, &v); err != nil || v.OK == nil {
					return errors.New("not {ok}")
				}
				return nil
			},
		}, "", nil
	}
	return call{}, CodeUnsupported, nil
}

// newProvider returns the adapter for a stored key (key already opened).
func (s *Service) newProvider(prov, key, model string, baseURL *string) (provider.Provider, bool) {
	if s.client == nil || !supported(prov) {
		return nil, false
	}
	switch prov {
	case "anthropic":
		return provider.NewAnthropic(key, model, s.anthropicURL, s.client), true
	case "gemini":
		return provider.NewGemini(key, model, s.geminiURL, s.client), true
	}
	u := ""
	if baseURL != nil {
		u = *baseURL
	}
	return provider.NewOpenAI(key, model, u, s.client), true
}

// RequestHandler is the worker's handler for KindRequest. It is registered
// only when AI is set up.
func (s *Service) RequestHandler() jobs.Handler { return s.runRequest }

// outcome is how a request ends; content is a done request's JSON.
type outcome struct {
	status, code, providerCode string
	model                      string
	usage                      provider.Usage
	content                    json.RawMessage
}

func failed(code, model string) outcome { return outcome{status: "failed", code: code, model: model} }

// prepared is what the first transaction hands the provider call.
type prepared struct {
	req     dbq.AiRequest
	key     []byte
	model   string
	baseURL *string
	call    call
}

func (s *Service) runRequest(ctx context.Context, j jobs.Job) error {
	var p requestPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil || p.RequestID == uuid.Nil || p.OwnerID == uuid.Nil {
		return jobs.Permanent(errors.New("ai: request: bad payload"))
	}
	if s.ring == nil {
		// Not reached: the handler is registered only with a keyring.
		return jobs.Permanent(errors.New("ai: request: AI is not set up"))
	}
	// RoleProfessor even when the owner is the platform admin (an org-key
	// test): this works through owner RLS on ai_requests and org RLS on
	// org_ai_keys; it would break if those policies became role-based.
	scope := db.Scope{AccountID: p.OwnerID, Role: db.RoleProfessor}
	if p.OrgID != nil {
		scope.OrgID = *p.OrgID
	}

	// 1. Take the request and open its key; a request that cannot run is
	// settled in the same transaction.
	var pr *prepared
	err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		req, err := q.StartAIRequest(ctx, dbq.StartAIRequestParams{ID: p.RequestID, OwnerID: p.OwnerID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // settled already (the sweeper, or an earlier run)
		}
		if err != nil {
			return err
		}
		x, fail, err := s.openKey(ctx, q, req, p)
		if err != nil {
			return err
		}
		if fail != "" {
			return settle(ctx, tx, req, failed(fail, req.Model), nil)
		}
		if req.Kind == KindRoster {
			x.call, fail, err = s.rosterCall(ctx, q, req, p.OrgID)
		} else {
			x.call, fail, err = callFor(ctx, q, req, p.OrgID)
		}
		if err != nil {
			clear(x.key)
			return err
		}
		if fail != "" {
			clear(x.key)
			return settle(ctx, tx, req, failed(fail, req.Model), nil)
		}
		pr = &x
		return nil
	})
	if err != nil || pr == nil {
		return err
	}

	// 2. The provider call, outside any transaction.
	out := s.call(ctx, pr)
	if out.status == "" {
		// The job's context ended (shutdown, lease): the job is released or
		// retried and the request runs again; it stays running meanwhile.
		return ctx.Err()
	}

	// 3. Settle and tell the owner. A context that ended now still
	// settles: the provider was called and billed.
	sctx := context.WithoutCancel(ctx)
	sctx, cancel := context.WithTimeout(sctx, 10*time.Second)
	defer cancel()
	return db.InTx(sctx, s.pool, scope, func(tx pgx.Tx) error { return settle(sctx, tx, pr.req, out, pr.call.store) })
}

// openKey reads and opens the request's key. fail is set (err nil) when the
// request cannot run: the key went, the org key no longer serves the class,
// or the keyring cannot open it.
func (s *Service) openKey(ctx context.Context, q *dbq.Queries, req dbq.AiRequest, p requestPayload) (prepared, string, error) {
	x := prepared{req: req}
	switch req.KeySource {
	case sourceProfessor:
		k, err := q.GetProfessorAIKeyByID(ctx, dbq.GetProfessorAIKeyByIDParams{ID: req.KeyID, OwnerID: req.OwnerID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && k.Provider != req.Provider) {
			return x, CodeNoKey, nil
		}
		if err != nil {
			return x, "", err
		}
		key, err := s.openProfessorKey(k)
		if err != nil {
			return x, CodeKeyUnreadable, nil
		}
		x.key, x.model, x.baseURL = key, k.Model, k.BaseUrl
	case sourceOrg:
		// The admin's switch and the class's owner are checked again: either
		// may have changed since the request was made.
		if req.KeyOrgID == nil || p.OrgID == nil || *p.OrgID != *req.KeyOrgID {
			return x, CodeNoKey, nil
		}
		var ok bool
		var err error
		if req.ClassID == nil {
			// No class: only the platform admin's key test (AI-T01), and
			// only while the owner is still an active platform admin.
			ok, err = s.ownerIsAdmin(ctx, q, req)
		} else {
			ok, err = q.ClassAllowsOrgKey(ctx, dbq.ClassAllowsOrgKeyParams{ClassID: *req.ClassID, OrgID: *req.KeyOrgID, OwnerID: req.OwnerID})
		}
		if err != nil {
			return x, "", err
		}
		if !ok {
			return x, CodeNoKey, nil
		}
		k, err := q.GetOrgAIKeyByID(ctx, dbq.GetOrgAIKeyByIDParams{ID: req.KeyID, OrgID: *req.KeyOrgID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && k.Provider != req.Provider) {
			return x, CodeNoKey, nil
		}
		if err != nil {
			return x, "", err
		}
		key, err := s.openOrgKey(k)
		if err != nil {
			return x, CodeKeyUnreadable, nil
		}
		x.key, x.model, x.baseURL = key, k.Model, k.BaseUrl
	default:
		return x, CodeUnsupported, nil
	}
	return x, "", nil
}

// ownerIsAdmin reports whether req, an org-key request with no class, is a
// key test whose owner is still an active platform admin.
func (s *Service) ownerIsAdmin(ctx context.Context, q *dbq.Queries, req dbq.AiRequest) (bool, error) {
	if req.Kind != KindKeyTest {
		return false, nil
	}
	acc, err := q.GetAccount(ctx, req.OwnerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return acc.Kind == db.RolePlatformAdmin && acc.Status == "active", nil
}

// call runs the provider call. An empty status means ctx ended before an
// answer: the caller lets the job run again.
func (s *Service) call(ctx context.Context, pr *prepared) outcome {
	// The opened key lives only for this call. (The adapter keeps a string
	// copy, which Go cannot clear; it is dropped with the adapter.)
	defer clear(pr.key)
	c := pr.call
	p, ok := s.newProvider(pr.req.Provider, string(pr.key), pr.model, pr.baseURL)
	if !ok {
		return failed(CodeUnsupported, pr.model)
	}
	if c.images != nil {
		imgs, fail, err := c.images(ctx)
		switch {
		case err != nil && ctx.Err() != nil:
			return outcome{}
		case err != nil:
			// The bucket failed: the professor may try again.
			return failed(CodePhotoUnreadable, pr.model)
		case fail != "":
			return failed(fail, pr.model)
		}
		c.req.Images = imgs
	}
	resp, err := provider.CompleteJSON(ctx, p, c.req, c.validate)
	if err != nil && ctx.Err() != nil {
		return outcome{}
	}
	out := outcome{status: "done", model: pr.model, usage: resp.Usage, content: resp.JSON}
	if err != nil {
		out.status, out.code = "failed", provider.CodeOf(err)
		var pe *provider.Error
		if errors.As(err, &pe) {
			out.providerCode = pe.ProviderCode
		}
	}
	return out
}

// settle records a request's outcome, if it is still running, keeps a done
// request's result (store), and emits ai.request_done on its owner's
// topic.
func settle(ctx context.Context, tx pgx.Tx, req dbq.AiRequest, out outcome, store storeFunc) error {
	q := dbq.New(tx)
	n, err := q.FinishAIRequest(ctx, dbq.FinishAIRequestParams{
		Status: out.status, ErrorCode: optional(out.code), ProviderCode: optional(provider.SanitizeCode(out.providerCode)),
		Model: out.model, TokensIn: tokens(out.usage.TokensIn), TokensOut: tokens(out.usage.TokensOut),
		ID: req.ID, OwnerID: req.OwnerID,
	})
	if err != nil {
		return err
	}
	if req.Kind == KindPage {
		// The page's instructions live only until the run settles (a done
		// request's store clears them too, in its savepoint).
		if err := q.ClearAIPagePrompt(ctx, dbq.ClearAIPagePromptParams{RequestID: req.ID, OwnerID: req.OwnerID}); err != nil {
			return err
		}
	}
	if n == 0 {
		// The sweeper failed it meanwhile, or the professor canceled it: a
		// canceled request keeps the tokens its run used, and stores nothing.
		_, err := q.RecordCanceledAIUsage(ctx, dbq.RecordCanceledAIUsageParams{Model: out.model, TokensIn: tokens(out.usage.TokensIn), TokensOut: tokens(out.usage.TokensOut),
			ID: req.ID, OwnerID: req.OwnerID})
		return err
	}
	if store != nil && out.status == "done" {
		// In a savepoint: what the result belongs to going during the call (a
		// generation's course, a suggestion's work) fails the request with its
		// tokens kept, rather than rolling the settle back and calling (and
		// billing) the provider again.
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		if err := store(ctx, dbq.New(sp), out.content); err != nil {
			_ = sp.Rollback(ctx)
			var gone goneErr
			if !errors.As(err, &gone) {
				return err
			}
			if err := q.FailDoneAIRequest(ctx, dbq.FailDoneAIRequestParams{ErrorCode: optional(gone.code), ID: req.ID, OwnerID: req.OwnerID}); err != nil {
				return err
			}
		} else if err := sp.Commit(ctx); err != nil {
			return err
		}
	}
	_, err = realtime.Emit(ctx, tx, "user:"+req.OwnerID.String(), EventRequestDone, map[string]uuid.UUID{"id": req.ID})
	return err
}

// isForeignKey reports a foreign key violation (a row's parent went).
func isForeignKey(err error) bool {
	var pe interface{ SQLState() string }
	return errors.As(err, &pe) && pe.SQLState() == "23503"
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// tokens clamps a provider's count into the column.
func tokens(n int) int32 {
	switch {
	case n < 0:
		return 0
	case n > 1<<31-1:
		return 1<<31 - 1
	}
	return int32(n)
}

// FailStale is the sweeper task: a request running for 5 minutes, or queued
// for 10, fails with ai_timeout and its owner is told.
func (s *Service) FailStale(ctx context.Context) error {
	now := time.Now()
	var due []dbq.StaleAIRequestsRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		due, err = dbq.New(tx).StaleAIRequests(ctx, dbq.StaleAIRequestsParams{Now: now, Lim: staleBatch})
		return err
	}); err != nil {
		return err
	}
	var first error
	for _, d := range due {
		err := db.InTx(ctx, s.pool, db.Scope{AccountID: d.OwnerID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			n, err := q.FailStaleAIRequest(ctx, dbq.FailStaleAIRequestParams{ID: d.ID, OwnerID: d.OwnerID, Now: now})
			if err != nil || n == 0 {
				return err
			}
			// A page request's instructions go with its run (none for other kinds).
			if err := q.ClearAIPagePrompt(ctx, dbq.ClearAIPagePromptParams{RequestID: d.ID, OwnerID: d.OwnerID}); err != nil {
				return err
			}
			_, err = realtime.Emit(ctx, tx, "user:"+d.OwnerID.String(), EventRequestDone, map[string]uuid.UUID{"id": d.ID})
			return err
		})
		if err != nil {
			slog.ErrorContext(ctx, "ai: failing a stale request failed", "request", d.ID, "err", err)
			if first == nil {
				first = fmt.Errorf("ai: stale request %s: %w", d.ID, err)
			}
		}
	}
	return first
}
