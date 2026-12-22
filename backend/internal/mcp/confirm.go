package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// Confirmation of risky actions (docs/specs/mcp.md): a destructive tool
// (D), a tool that reaches students (C), and a write that would change more
// than MaxUnconfirmedRows rows run in two steps. The first call checks the
// arguments with the routes' reads (nothing is written) and answers a
// preview in French with a random confirmation, stored as its SHA-256 in
// mcp_confirmations, bound to the grant, the tool and the arguments' hash,
// valid ConfirmTTL and used once. On 2026-07-28 the preview is an
// input_required result (MRTR) with a form elicitation and the confirmation
// as requestState: only the client's answer to the form (inputResponses)
// confirms, never an argument the model writes. On the older versions it is
// a tool error confirmation_required carrying a confirmation_token, which
// the retried call passes as an argument.
const (
	// MaxUnconfirmedRows: a write over this many rows is confirmed.
	MaxUnconfirmedRows = 20
	// ConfirmTTL is how long a confirmation answers.
	ConfirmTTL = 5 * time.Minute
	// ArgConfirmationToken is the older versions' confirmation argument.
	ArgConfirmationToken = "confirmation_token"
	// ElicitationKey is the key of the confirmation form in inputRequests
	// and inputResponses; ElicitationField its one boolean field.
	ElicitationKey   = "confirmation"
	ElicitationField = "confirm"
	// codeMissingCapability: the request needs a client capability it did
	// not declare (2026-07-28, HTTP 400).
	codeMissingCapability = -32021
	// Confirmation channels (mcp_confirmations.channel).
	channelElicitation = "elicitation"
	channelToken       = "token"
	maxTokenLen        = 200
)

// Preview is what a confirmed call would do, as the professor reads it.
// Message reaches the model (beside the confirmation_token on the older
// versions), so it never holds what a student wrote or chose (a name, a
// note): that goes in Details only, under an untrusted_ key.
type Preview struct {
	// Message is one or two sentences in French, without student text.
	Message string `json:"message"`
	// Form, when set, is the 2026-07-28 form's message in place of
	// Message: the client shows it to the professor, so it may name the
	// student.
	Form string `json:"form,omitempty"`
	// Details are the ids and counts behind it.
	Details map[string]any `json:"details,omitempty"`
	// Bind is what the run must still find to go ahead (roster_import:
	// the absent students' count and digest), stored with the
	// confirmation and given to the confirmed run (Call.confirmed); never
	// shown.
	Bind map[string]any `json:"bind,omitempty"`
}

// confirmationArg is the input property of a tool that may be confirmed.
var confirmationArg = Schema{"type": "string", "maxLength": maxTokenLen,
	"description": "Only with protocol versions before 2026-07-28: the confirmation_token of the previous call's confirmation_required answer, once the professor has agreed to its preview. Never invent one."}

// argsHash is the SHA-256 of the canonical arguments: their JSON with the
// keys sorted, without confirmation_token.
func argsHash(args map[string]any) ([]byte, error) {
	c := make(map[string]any, len(args))
	for k, v := range args {
		if k != ArgConfirmationToken {
			c[k] = v
		}
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return sum[:], nil
}

// confirmable reports whether calls of t may need a confirmation.
func (t *Tool) confirmable() bool { return t.risky || t.rows != nil || t.riskyIf != nil }

// needsConfirm reports whether this call of t (valid arguments) is
// confirmed: always, over MaxUnconfirmedRows rows, or when t's riskyIf
// reads, in the database as the professor, that what the call acts on
// makes it risky now. A refusal of that read is the call's.
func (q *request) needsConfirm(ctx context.Context, t *Tool, args map[string]any) (bool, *ToolError) {
	if t.risky || (t.rows != nil && t.rows(args) > MaxUnconfirmedRows) {
		return true, nil
	}
	if t.riskyIf == nil {
		return false, nil
	}
	a, err := q.actorOf(ctx)
	if err != nil {
		return false, asToolError(ctx, t.Name, err)
	}
	risky, err := t.riskyIf(ctx, &Call{s: q.s, Actor: a, P: q.p, tool: t.Name, routes: t.Routes, dryRuns: t.dryRuns}, args)
	if err != nil {
		return false, asToolError(ctx, t.Name, err)
	}
	return risky, nil
}

// elicitForm reports whether the 2026-07-28 client declared form
// elicitation (an empty elicitation object means form).
func (q *request) elicitForm() bool {
	meta, _ := q.params["_meta"].(map[string]any)
	caps, _ := meta[metaClientCaps].(map[string]any)
	e, ok := caps["elicitation"].(map[string]any)
	if !ok {
		return false
	}
	if len(e) == 0 {
		return true
	}
	_, form := e["form"]
	return form
}

// answer reads the client's answer to the confirmation form: whether the
// retry carries one, and whether it accepts.
func (q *request) answer() (present, accepted bool) {
	resp, _ := q.params["inputResponses"].(map[string]any)
	a, ok := resp[ElicitationKey].(map[string]any)
	if !ok {
		return false, false
	}
	content, _ := a["content"].(map[string]any)
	return true, a["action"] == "accept" && content[ElicitationField] == true
}

// callWrite answers tools/call of a write tool: the arguments are checked,
// the call is confirmed when it must be, then counted (a write only when it
// runs), run and audited (mcp.tool_called, every call, the rate-limited
// ones included). A presented confirmation is checked and spent before the
// call is counted, so a confirmation that fails is no write; a confirmed
// call then refused by a limit has spent its confirmation (the professor
// confirms again after the wait). The audit row of a write that runs is
// written after it.
//
// A call that runs as a task (asTask) is confirmed first, synchronously, as
// any other; it is then counted once, as its write, and its run audited
// again when it ends (method "task").
func (q *request) callWrite(ctx context.Context, t *Tool, args map[string]any, asTask bool, ttl time.Duration) (map[string]any, error) {
	verr := validate(t.Input, args)
	var need bool
	var cerr *ToolError
	if verr == nil {
		need, cerr = q.needsConfirm(ctx, t, args)
	}
	_, hasToken := args[ArgConfirmationToken]
	state, _ := q.params["requestState"].(string)
	_, stated := q.params["requestState"]
	answered, accepted := q.answer()
	// What this call does: refuse, preview, take a declined answer, or run.
	const (
		refuse = iota
		preview
		declined
		run
	)
	var te *ToolError
	step := run
	switch {
	case verr != nil:
		step, te = refuse, toolErr("invalid_argument", verr.Error())
	case q.modern && hasToken:
		step, te = refuse, toolErr("confirmation_invalid",
			"confirmation_token is not used with protocol 2026-07-28: the professor confirms in the client's form")
	case cerr != nil:
		step, te = refuse, cerr
	case !need:
	case q.modern && (!stated || !answered):
		// No answer yet (or a retry without it): ask, again if need be.
		step = preview
	case q.modern && !accepted:
		step = declined
	case !q.modern && !hasToken:
		step = preview
	}
	if step == run && asTask {
		// A task refused for the professor's running tasks spends neither
		// a write nor the confirmation.
		full, err := q.tasksFull(ctx)
		if err != nil {
			return nil, err
		}
		if full {
			step, te = refuse, tooManyTasks()
		}
	}
	if step == run && need {
		channel, token := channelToken, argStr(args, ArgConfirmationToken)
		if q.modern {
			channel, token = channelElicitation, state
		}
		if te = q.useConfirmation(ctx, t, args, token, channel); te != nil {
			step = refuse
		}
	}
	write := step == run && (t.writeIf == nil || t.writeIf(args))
	ref, err := q.take(ctx, write)
	if err != nil {
		return nil, err
	}
	if ref != nil {
		q.record(ctx, t.Name, write, false, true)
		if aerr := q.auditCall(ctx, t.Name, "tools/call", args, "rate_limited"); aerr != nil {
			return nil, aerr
		}
		return refusedResult(ref), nil
	}
	var res map[string]any
	var rerr error
	code := "ok"
	switch step {
	case refuse:
	case preview:
		res, te, rerr = q.ask(ctx, t, args)
		code = "confirmation_required"
	case declined:
		if te = q.useConfirmation(ctx, t, args, state, channelElicitation); te == nil {
			te = toolErr("confirmation_declined", "the professor did not confirm: nothing was changed")
		}
	case run:
		if asTask {
			if res, te, rerr = q.newTask(ctx, t, args, ttl); te == nil && rerr == nil {
				code = "task_created"
			}
			break
		}
		var structured map[string]any
		var summary string
		if structured, summary, te = q.execTool(ctx, t, args); te == nil {
			res, rerr = okResult(structured, summary)
		}
	}
	if te != nil {
		res, code = errorResult(te), te.Code
	}
	var rpc *rpcError
	if errors.As(rerr, &rpc) && rpc.Code == codeMissingCapability {
		code = "elicitation_required"
	} else if rerr != nil {
		code = "internal"
	}
	q.record(ctx, t.Name, write, te != nil || rerr != nil, false)
	if aerr := q.auditCall(ctx, t.Name, "tools/call", args, code); aerr != nil {
		if step != run {
			return nil, aerr
		}
		// The route ran (a write, with its domain audit row via mcp, or a
		// refusal that may follow a partial write): its answer is not
		// withheld, so the model does not retry it. The missing
		// mcp.tool_called row is an alert for the operators.
		slog.ErrorContext(ctx, "mcp: write audit failed", "alert", true, "tool", t.Name, "grant", q.p.GrantID, "result", code, "err", aerr)
	}
	return res, rerr
}

// ask checks a call to confirm without writing and answers its preview:
// an input_required result with the form (2026-07-28), or the tool error
// confirmation_required with a confirmation_token (older versions). A
// 2026-07-28 client without form elicitation cannot confirm: -32021.
func (q *request) ask(ctx context.Context, t *Tool, args map[string]any) (map[string]any, *ToolError, error) {
	if q.modern && !q.elicitForm() {
		return nil, nil, &rpcError{Code: codeMissingCapability, Message: "Server requires the elicitation capability for this request",
			Data: map[string]any{"requiredCapabilities": map[string]any{"elicitation": map[string]any{"form": map[string]any{}}}}, status: http.StatusBadRequest}
	}
	a, err := q.actorOf(ctx)
	if err != nil {
		return nil, asToolError(ctx, t.Name, err), nil
	}
	c := &Call{s: q.s, Actor: a, P: q.p, tool: t.Name, routes: t.Routes, dryRuns: t.dryRuns}
	pv, err := t.preview(ctx, c, args)
	if err != nil {
		return nil, asToolError(ctx, t.Name, err), nil
	}
	channel := channelToken
	if q.modern {
		channel = channelElicitation
	}
	token, expires, err := q.s.issueConfirmation(ctx, q, t.Name, args, channel, pv)
	if err != nil {
		return nil, asToolError(ctx, t.Name, err), nil
	}
	if q.modern {
		return map[string]any{
			"resultType": "input_required",
			"inputRequests": map[string]any{ElicitationKey: map[string]any{
				"method": "elicitation/create",
				"params": map[string]any{"mode": "form", "message": pv.form() + "\nConfirmez-vous cette action ?",
					"requestedSchema": map[string]any{"type": "object",
						"properties": map[string]any{ElicitationField: map[string]any{"type": "boolean", "title": "Confirmer",
							"description": "Cochez pour confirmer ; sans cela, rien n'est modifié.", "default": false}},
						"required": []string{ElicitationField}}},
			}},
			"requestState": token,
		}, nil, nil
	}
	return nil, &ToolError{Code: "confirmation_required",
		Message: "This action must be confirmed by the professor: show them the preview, and only once they agree, call the tool again with the same arguments plus confirmation_token (valid 5 minutes, once). Nothing was changed.",
		Extra: map[string]any{"preview": pv.Message, "details": pv.Details, ArgConfirmationToken: token,
			"expires_at": expires.UTC().Format(time.RFC3339)}}, nil
}

// form is the 2026-07-28 form's message.
func (pv *Preview) form() string {
	if pv.Form != "" {
		return pv.Form
	}
	return pv.Message
}

// issueConfirmation stores a new confirmation of the call and returns it.
func (s *Service) issueConfirmation(ctx context.Context, q *request, tool string, args map[string]any, channel string, pv *Preview) (string, time.Time, error) {
	sum, err := argsHash(args)
	if err != nil {
		return "", time.Time{}, err
	}
	preview, err := json.Marshal(pv)
	if err != nil {
		return "", time.Time{}, err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", time.Time{}, err
	}
	token := "kc_" + base64.RawURLEncoding.EncodeToString(b)
	th := sha256.Sum256([]byte(token))
	p := q.p
	var expires time.Time
	err = db.InTx(ctx, s.pool, scope(p), func(tx pgx.Tx) (err error) {
		expires, err = dbq.New(tx).CreateMcpConfirmation(ctx, dbq.CreateMcpConfirmationParams{ID: db.NewID(), TokenHash: th[:],
			GrantID: p.GrantID, AccountID: p.AccountID, OrgID: p.OrgID, Tool: tool, ArgsSha256: sum, Channel: channel,
			Preview: preview, TtlS: int32(ConfirmTTL / time.Second)})
		return err
	})
	return token, expires, err
}

// useConfirmation spends the confirmation token of this call: it must be
// the grant's, unused, live, given for this tool, these arguments and this
// channel. Any token found is spent, whatever is wrong with it. The
// confirmed preview's Bind is kept for the run (q.confirmed).
func (q *request) useConfirmation(ctx context.Context, t *Tool, args map[string]any, token, channel string) *ToolError {
	bad := func(msg string) *ToolError { return toolErr("confirmation_invalid", msg) }
	if token == "" || len(token) > maxTokenLen {
		return bad("unknown or already used confirmation: call the tool again without it to get a new preview")
	}
	sum, err := argsHash(args)
	if err != nil {
		return asToolError(ctx, t.Name, err)
	}
	q.confirmed = nil
	th := sha256.Sum256([]byte(token))
	p := q.p
	var row dbq.UseMcpConfirmationRow
	err = db.InTx(ctx, q.s.pool, scope(p), func(tx pgx.Tx) (err error) {
		row, err = dbq.New(tx).UseMcpConfirmation(ctx, dbq.UseMcpConfirmationParams{TokenHash: th[:], GrantID: p.GrantID,
			AccountID: p.AccountID, OrgID: p.OrgID})
		return err
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return bad("unknown or already used confirmation: call the tool again without it to get a new preview")
	case err != nil:
		return asToolError(ctx, t.Name, err)
	case !row.Live:
		return bad("the confirmation expired (5 minutes): call the tool again without it to get a new preview")
	case row.Tool != t.Name || !bytes.Equal(row.ArgsSha256, sum) || row.Channel != channel:
		return bad("the confirmation was given for another call (tool or arguments): call the tool again without it to get a new preview")
	}
	var pv Preview
	if err := json.Unmarshal(row.Preview, &pv); err != nil {
		return asToolError(ctx, t.Name, err)
	}
	q.confirmed = pv.Bind
	return nil
}

// PruneConfirmations deletes the confirmations an hour past their expiry,
// in bounded batches (sweeper task mcp.prune).
func PruneConfirmations(ctx context.Context, pool *pgxpool.Pool) error {
	for range 20 {
		var n int32
		if err := db.InTx(ctx, pool, db.Scope{}, func(tx pgx.Tx) (err error) {
			n, err = dbq.New(tx).PruneMcpConfirmations(ctx, 2000)
			return err
		}); err != nil {
			return err
		}
		if n < 2000 {
			return nil
		}
	}
	return nil
}
