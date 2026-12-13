package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/oauth"
)

// Tasks (docs/specs/mcp.md "As built (MCP-T07)"): a call of a long tool
// (the exports, roster_import, questions_generate) may run as a task, on
// the job queue, instead of within the HTTP request. 2026-07-28 clients ask
// for it by declaring the io.modelcontextprotocol/tasks extension in the
// request's client capabilities (the server then answers a task for every
// task-capable tool) and poll with tasks/get, tasks/update and
// tasks/cancel; 2025-11-25 clients add params.task to tools/call and use
// tasks/get, tasks/result, tasks/list and tasks/cancel. A task is a row of
// mcp_tasks bound to its grant: another grant's id is not found. A call
// that asks for no task runs synchronously, within syncLimit.
const (
	// ExtTasks is the 2026-07-28 tasks extension's identifier.
	ExtTasks = "io.modelcontextprotocol/tasks"
	// KindTask is the job that runs a task, on a worker of its own of
	// WorkerConcurrency.
	KindTask          = "mcp.task"
	WorkerConcurrency = 4
	// MaxRunningTasks bounds a professor's working tasks, every grant
	// together: one more is refused with too_many_tasks.
	MaxRunningTasks = 3
	// MaxStartedTasks bounds a professor's tasks running at once: another
	// waits (its job is queued again taskDeferDelay later), so one
	// professor never holds every worker slot.
	MaxStartedTasks = 2
	taskDeferDelay  = 5 * time.Second
	// maxWaitsPerGrant bounds a grant's tasks/result calls waiting at once:
	// one more is answered codeTaskPending at once.
	maxWaitsPerGrant = 2
	// TaskRunLimit bounds one run of a task; TaskLease, the job's lease,
	// is a little longer; a task that started and is still working
	// taskStaleAfter after its last update failed (the run was lost), and a
	// task never started taskUnstartedAfter after its creation: the sweeper
	// fails both.
	TaskRunLimit       = 10 * time.Minute
	TaskLease          = 12 * time.Minute
	taskStaleAfter     = 15 * time.Minute
	taskUnstartedAfter = time.Hour
	// TaskTTL is how long a task is kept after its creation (the default,
	// and 2026-07-28's); a 2025-11-25 client's ttl is clamped to
	// [minTaskTTL, maxTaskTTL].
	TaskTTL    = time.Hour
	minTaskTTL = 5 * time.Minute
	maxTaskTTL = 24 * time.Hour
	// taskPollInterval is the polling interval suggested to clients.
	taskPollInterval = 2 * time.Second
	// syncLimit bounds a task-capable tool's synchronous call and a
	// tasks/result's wait: under the server's 30 s write timeout.
	syncLimit = 25 * time.Second
	// maxTaskResult bounds a stored result (the column's check).
	maxTaskResult = 4 << 20
	// tasksPageSize is the page of tasks/list.
	tasksPageSize = 50
	// metaRelatedTask ties a 2025-11-25 tasks/result to its task.
	metaRelatedTask = "io.modelcontextprotocol/related-task"
	// codeTaskPending: tasks/result waited syncLimit and the task still
	// works (implementation-defined range).
	codeTaskPending = -32030
)

// Task statuses (mcp_tasks.status).
const (
	taskWorking   = "working"
	taskCompleted = "completed"
	taskFailed    = "failed"
	taskCancelled = "cancelled"
)

// errTaskCancelled: the task was cancelled while it ran; it stops and its
// state stays cancelled.
var errTaskCancelled = errors.New("mcp: the task was cancelled")

// taskJob is the job's payload: ids only.
type taskJob struct {
	TaskID    uuid.UUID `json:"task_id"`
	AccountID uuid.UUID `json:"account_id"`
	OrgID     uuid.UUID `json:"org_id"`
}

// taskCtl is a running task as its tool sees it (Call.task).
type taskCtl struct {
	s        *Service
	id       uuid.UUID
	grant    uuid.UUID
	scope    db.Scope
	progress map[string]any
	// refused is why the grant stopped acting when the run checked it
	// right before its irreversible write (oauth.GrantRefusal).
	refused string
}

// progressConfirmed is the key of progress that holds the confirmed
// preview's Bind (set at the task's creation).
const progressConfirmed = "confirmed"

func (k *taskCtl) tx(ctx context.Context, fn func(*dbq.Queries) (int64, error)) (int64, error) {
	var n int64
	err := db.InTx(ctx, k.s.pool, k.scope, func(tx pgx.Tx) (err error) {
		n, err = fn(dbq.New(tx))
		return err
	})
	return n, err
}

// resumed is what an earlier run of the task saved (nil outside a task, or
// on its first run).
func (c *Call) resumed() map[string]any {
	if c.task == nil {
		return nil
	}
	return c.task.progress
}

// saveProgress keeps m, merged into what the task holds, for a later run
// of the task (no-op outside one); errTaskCancelled when it was cancelled.
func (c *Call) saveProgress(ctx context.Context, m map[string]any) error {
	if c.task == nil {
		return nil
	}
	merged := map[string]any{}
	for k, v := range c.task.progress {
		merged[k] = v
	}
	for k, v := range m {
		merged[k] = v
	}
	m = merged
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	k := c.task
	n, err := k.tx(ctx, func(q *dbq.Queries) (int64, error) {
		return q.SetMcpTaskProgress(ctx, dbq.SetMcpTaskProgressParams{Progress: raw, ID: k.id, AccountID: k.scope.AccountID, OrgID: k.scope.OrgID})
	})
	if err == nil && n == 0 {
		return errTaskCancelled
	}
	k.progress = m
	return err
}

// errGrantRefused: the task's grant stopped acting while it ran
// (taskCtl.refused says why); the task fails.
var errGrantRefused = errors.New("mcp: the task's connection no longer acts")

// seal marks the task as past cancelling, right before its irreversible
// write, once its grant still acts (errGrantRefused otherwise);
// errTaskCancelled when it was cancelled first (no-op outside a task).
func (c *Call) seal(ctx context.Context) error {
	if c.task == nil {
		return nil
	}
	k := c.task
	k.s.at("seal")
	reason, err := k.s.oauth.GrantRefusal(ctx, k.grant, k.scope.AccountID)
	if err != nil {
		return err
	}
	if reason != "" {
		k.refused = reason
		return errGrantRefused
	}
	n, err := k.tx(ctx, func(q *dbq.Queries) (int64, error) {
		return q.SealMcpTask(ctx, dbq.SealMcpTaskParams{ID: k.id, AccountID: k.scope.AccountID, OrgID: k.scope.OrgID})
	})
	if err == nil && n == 0 {
		return errTaskCancelled
	}
	return err
}

// cancelled reports whether the running task was cancelled (false outside
// a task).
func (c *Call) cancelled(ctx context.Context) (bool, error) {
	if c.task == nil {
		return false, nil
	}
	k := c.task
	var st string
	err := db.InTx(ctx, k.s.pool, k.scope, func(tx pgx.Tx) (err error) {
		st, err = dbq.New(tx).McpTaskStatus(ctx, dbq.McpTaskStatusParams{ID: k.id, AccountID: k.scope.AccountID, OrgID: k.scope.OrgID})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	return st != taskWorking, err
}

// clientTasks reports whether the 2026-07-28 request declares the tasks
// extension.
func (q *request) clientTasks() bool {
	meta, _ := q.params["_meta"].(map[string]any)
	caps, _ := meta[metaClientCaps].(map[string]any)
	ext, _ := caps["extensions"].(map[string]any)
	_, ok := ext[ExtTasks].(map[string]any)
	return ok
}

// tasksServed reports whether this request's protocol has tasks.
func (q *request) tasksServed() bool { return q.modern || q.version == VersionLegacy }

// taskWanted reports whether this tools/call of t runs as a task, and the
// task's ttl. 2026-07-28: the client declared the extension and t is
// task-capable (the server's choice); 2025-11-25: params.task is given (a
// tool that is not task-capable is -32601); 2025-06-18 has no tasks.
func (q *request) taskWanted(t *Tool) (bool, time.Duration, error) {
	if q.modern {
		return t.task && q.clientTasks(), TaskTTL, nil
	}
	raw, ok := q.params["task"]
	if q.version != VersionLegacy || !ok || raw == nil {
		return false, 0, nil
	}
	tm, ok := raw.(map[string]any)
	if !ok {
		return false, 0, newErr(codeInvalidParams, "task must be an object")
	}
	if !t.task {
		return false, 0, newErr(codeMethodNotFound, "Tool does not support task-augmented execution: "+t.Name)
	}
	ttl := TaskTTL
	if ms, ok := tm["ttl"].(float64); ok {
		ttl = min(max(time.Duration(ms)*time.Millisecond, minTaskTTL), maxTaskTTL)
	}
	return true, ttl, nil
}

// newTask is a valid call's task, or the tool error refusing it (also as
// the result).
func (q *request) newTask(ctx context.Context, t *Tool, args map[string]any, ttl time.Duration) (map[string]any, *ToolError, error) {
	if err := validate(t.Input, args); err != nil {
		te := toolErr("invalid_argument", err.Error())
		return errorResult(te), te, nil
	}
	res, te, err := q.createTask(ctx, t, args, ttl, q.confirmed)
	if te != nil {
		return errorResult(te), te, nil
	}
	return res, nil, err
}

// tooManyTasks is the refusal of a task past MaxRunningTasks.
func tooManyTasks() *ToolError {
	return &ToolError{Code: "too_many_tasks",
		Message: fmt.Sprintf("the professor already has %d tasks running, the most allowed: wait for one to finish (tasks/get) or cancel one, then call again", MaxRunningTasks),
		Extra:   map[string]any{"limit": MaxRunningTasks}}
}

// tasksFull reports whether the professor already has MaxRunningTasks
// working: checked before a task's call is counted or its confirmation
// spent (createTask checks again under the professor's lock).
func (q *request) tasksFull(ctx context.Context) (bool, error) {
	var n int32
	err := db.InTx(ctx, q.s.pool, scope(q.p), func(tx pgx.Tx) (err error) {
		n, err = dbq.New(tx).CountWorkingMcpTasks(ctx, q.p.AccountID)
		return err
	})
	return n >= MaxRunningTasks, err
}

// createTask stores the call as a task and queues its run, within the
// professor's MaxRunningTasks: the answer is the task (CreateTaskResult),
// or the tool error too_many_tasks. bound is the confirmed preview's Bind
// (nil: none), kept in the task's progress for its run.
func (q *request) createTask(ctx context.Context, t *Tool, args map[string]any, ttl time.Duration, bound map[string]any) (map[string]any, *ToolError, error) {
	a, err := q.actorOf(ctx)
	if err != nil {
		return nil, asToolError(ctx, t.Name, err), nil
	}
	stored := make(map[string]any, len(args))
	for k, v := range args {
		if k != ArgConfirmationToken {
			stored[k] = v
		}
	}
	raw, err := json.Marshal(stored)
	if err != nil {
		return nil, nil, err
	}
	sum, err := argsHash(args)
	if err != nil {
		return nil, nil, err
	}
	progress := []byte("{}")
	if bound != nil {
		if progress, err = json.Marshal(map[string]any{progressConfirmed: bound}); err != nil {
			return nil, nil, err
		}
	}
	p := q.p
	var row dbq.McpTask
	full := false
	err = db.InTx(ctx, q.s.pool, scope(p), func(tx pgx.Tx) error {
		qq := dbq.New(tx)
		if err := qq.LockMcpTasks(ctx, p.AccountID); err != nil {
			return err
		}
		n, err := qq.CountWorkingMcpTasks(ctx, p.AccountID)
		if err != nil {
			return err
		}
		if n >= MaxRunningTasks {
			full = true
			return nil
		}
		row, err = qq.CreateMcpTask(ctx, dbq.CreateMcpTaskParams{ID: uuid.New(), GrantID: p.GrantID, AccountID: p.AccountID, OrgID: p.OrgID,
			ClientID: p.ClientID, ProtocolVersion: q.version, Tool: t.Name, Args: raw, ArgsSha256: sum, Locale: a.ViewLocale,
			Progress: progress, TtlMs: int32(ttl / time.Millisecond)})
		if err != nil {
			return err
		}
		_, err = jobs.Enqueue(ctx, tx, KindTask, taskJob{TaskID: row.ID, AccountID: p.AccountID, OrgID: p.OrgID}, jobs.MaxAttempts(1))
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	if full {
		return nil, tooManyTasks(), nil
	}
	view := q.taskView(row)
	if q.modern {
		view["resultType"] = "task"
		return view, nil, nil
	}
	return map[string]any{"task": view}, nil, nil
}

// taskStatus is the task's status as this client reads it: 2025-11-25
// calls a tool result with isError a failed task.
func (q *request) taskStatus(row dbq.McpTask) string {
	if !q.modern && row.Status == taskCompleted && isErrorResult(row.Result) {
		return taskFailed
	}
	return row.Status
}

func isErrorResult(raw []byte) bool {
	var r struct {
		IsError bool `json:"isError"`
	}
	return json.Unmarshal(raw, &r) == nil && r.IsError
}

// taskView is the task as the protocol names it.
func (q *request) taskView(row dbq.McpTask) map[string]any {
	v := map[string]any{"taskId": row.ID.String(), "status": q.taskStatus(row),
		"createdAt": row.CreatedAt.UTC().Format(time.RFC3339Nano), "lastUpdatedAt": row.UpdatedAt.UTC().Format(time.RFC3339Nano)}
	if row.StatusMessage != nil {
		v["statusMessage"] = *row.StatusMessage
	}
	if q.modern {
		v["ttlMs"], v["pollIntervalMs"] = int(row.TtlMs), taskPollInterval.Milliseconds()
	} else {
		v["ttl"], v["pollInterval"] = int(row.TtlMs), taskPollInterval.Milliseconds()
	}
	return v
}

// taskMethod serves tasks/*; the 2026-07-28 ones need the extension
// declared in the request (-32021 otherwise).
func (q *request) taskMethod(ctx context.Context) (map[string]any, error) {
	m := q.msg.Method
	if !q.tasksServed() || (q.modern && (m == "tasks/list" || m == "tasks/result")) {
		return nil, newErr(codeMethodNotFound, "Method not found")
	}
	if q.modern && !q.clientTasks() {
		return nil, &rpcError{Code: codeMissingCapability, Message: "Client must declare the " + ExtTasks + " extension to use tasks",
			Data: map[string]any{"requiredCapabilities": map[string]any{"extensions": map[string]any{ExtTasks: map[string]any{}}}}, status: http.StatusBadRequest}
	}
	if m == "tasks/list" {
		return q.listTasks(ctx)
	}
	if m == "tasks/update" && q.modern {
		if _, err := q.findTask(ctx); err != nil {
			return nil, err
		}
		// Kourassa's tasks never ask for input: an answer is acknowledged.
		return map[string]any{}, nil
	}
	if m == "tasks/cancel" {
		return q.cancelTask(ctx)
	}
	row, err := q.findTask(ctx)
	if err != nil {
		return nil, err
	}
	switch m {
	case "tasks/get":
		v := q.taskView(row)
		if q.modern {
			switch row.Status {
			case taskCompleted:
				var res map[string]any
				if err := json.Unmarshal(row.Result, &res); err != nil {
					return nil, err
				}
				v["result"] = res
			case taskFailed:
				var e map[string]any
				if err := json.Unmarshal(row.Error, &e); err != nil {
					return nil, err
				}
				v["error"] = e
			}
		}
		return v, nil
	case "tasks/result":
		return q.taskResult(ctx, row)
	}
	return nil, newErr(codeMethodNotFound, "Method not found")
}

// taskID reads params.taskId.
func (q *request) taskID() (uuid.UUID, bool) {
	s, _ := q.params["taskId"].(string)
	id, err := uuid.Parse(s)
	return id, err == nil && len(s) == 36
}

var errTaskNotFound = newErr(codeInvalidParams, "Failed to retrieve task: Task not found")

// findTask reads the grant's task named by params.taskId: another grant's,
// an expired or unknown one is -32602 not found.
func (q *request) findTask(ctx context.Context) (dbq.McpTask, error) {
	id, ok := q.taskID()
	if !ok {
		return dbq.McpTask{}, errTaskNotFound
	}
	p := q.p
	var row dbq.McpTask
	err := db.InTx(ctx, q.s.pool, scope(p), func(tx pgx.Tx) (err error) {
		row, err = dbq.New(tx).GetMcpTask(ctx, dbq.GetMcpTaskParams{ID: id, GrantID: p.GrantID, AccountID: p.AccountID, OrgID: p.OrgID})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, errTaskNotFound
	}
	return row, err
}

// cancelTask serves tasks/cancel: a working task that has not begun its
// irreversible write ends cancelled. 2026-07-28 acknowledges every known
// task (cancelling is cooperative); 2025-11-25 refuses a terminal task
// (-32602) and a task already writing, and answers the cancelled task.
func (q *request) cancelTask(ctx context.Context) (map[string]any, error) {
	id, ok := q.taskID()
	if !ok {
		return nil, errTaskNotFound
	}
	p := q.p
	var row dbq.McpTask
	err := db.InTx(ctx, q.s.pool, scope(p), func(tx pgx.Tx) (err error) {
		row, err = dbq.New(tx).CancelMcpTask(ctx, dbq.CancelMcpTaskParams{ID: id, GrantID: p.GrantID, AccountID: p.AccountID, OrgID: p.OrgID})
		return err
	})
	if err == nil {
		if q.modern {
			return map[string]any{}, nil
		}
		return q.taskView(row), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if row, err = q.findTask(ctx); err != nil {
		return nil, err
	}
	if q.modern {
		return map[string]any{}, nil
	}
	if row.Status == taskWorking {
		return nil, newErr(codeInvalidParams, "Cannot cancel task: it has begun writing and will finish")
	}
	return nil, newErr(codeInvalidParams, "Cannot cancel task: already in terminal status '"+q.taskStatus(row)+"'")
}

// taskResult serves 2025-11-25's tasks/result: it waits for the task to
// end (at most syncLimit, as the server's write timeout allows; then
// -32030, to call again) and answers what tools/call would have: the tool's
// result, or the JSON-RPC error of a failed run.
func (q *request) taskResult(ctx context.Context, row dbq.McpTask) (map[string]any, error) {
	pending := func() error {
		return &rpcError{Code: codeTaskPending, Message: "The task is still working: poll tasks/get, then call tasks/result again",
			Data: map[string]any{"taskId": row.ID.String(), "status": row.Status}}
	}
	if row.Status == taskWorking {
		// At most maxWaitsPerGrant of a grant's calls wait at once.
		if !q.s.waitStart(q.p.GrantID) {
			return nil, pending()
		}
		defer q.s.waitEnd(q.p.GrantID)
	}
	deadline := time.Now().Add(q.s.syncLimit)
	for row.Status == taskWorking {
		if time.Now().After(deadline) {
			return nil, pending()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(q.s.taskWait):
		}
		var err error
		if row, err = q.findTask(ctx); err != nil {
			return nil, err
		}
	}
	related := map[string]any{metaRelatedTask: map[string]any{"taskId": row.ID.String()}}
	switch row.Status {
	case taskCompleted:
		var res map[string]any
		if err := json.Unmarshal(row.Result, &res); err != nil {
			return nil, err
		}
		res["_meta"] = related
		return res, nil
	case taskFailed:
		var e rpcError
		if err := json.Unmarshal(row.Error, &e); err != nil {
			return nil, err
		}
		data, _ := e.Data.(map[string]any)
		if data == nil {
			data = map[string]any{}
		}
		data[metaRelatedTask] = related[metaRelatedTask]
		e.Data = data
		return nil, &e
	}
	return nil, &rpcError{Code: codeInvalidParams, Message: "The task was cancelled: it has no result", Data: related}
}

// listTasks serves 2025-11-25's tasks/list: the grant's live tasks, newest
// first, by pages of tasksPageSize.
func (q *request) listTasks(ctx context.Context) (map[string]any, error) {
	var beforeAt *time.Time
	var beforeID *uuid.UUID
	if c, _ := q.params["cursor"].(string); c != "" {
		at, id, ok := decodeTaskCursor(c)
		if !ok {
			return nil, newErr(codeInvalidParams, "invalid cursor")
		}
		beforeAt, beforeID = &at, &id
	}
	p := q.p
	var rows []dbq.McpTask
	err := db.InTx(ctx, q.s.pool, scope(p), func(tx pgx.Tx) (err error) {
		rows, err = dbq.New(tx).ListMcpTasks(ctx, dbq.ListMcpTasksParams{GrantID: p.GrantID, AccountID: p.AccountID, OrgID: p.OrgID,
			BeforeAt: beforeAt, BeforeID: beforeID, Lim: tasksPageSize + 1})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if len(rows) > tasksPageSize {
		rows = rows[:tasksPageSize]
		last := rows[len(rows)-1]
		out["nextCursor"] = encodeTaskCursor(last.CreatedAt, last.ID)
	}
	tasks := make([]any, len(rows))
	for i, r := range rows {
		tasks[i] = q.taskView(r)
	}
	out["tasks"] = tasks
	return out, nil
}

func encodeTaskCursor(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte("t:" + at.UTC().Format(time.RFC3339Nano) + "|" + id.String()))
}

func decodeTaskCursor(c string) (time.Time, uuid.UUID, bool) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	rest, ok := strings.CutPrefix(string(b), "t:")
	if err != nil || !ok {
		return time.Time{}, uuid.Nil, false
	}
	ts, ids, ok := strings.Cut(rest, "|")
	at, err1 := time.Parse(time.RFC3339Nano, ts)
	id, err2 := uuid.Parse(ids)
	return at, id, ok && err1 == nil && err2 == nil
}

// TaskHandler runs a task's job: the tool, as the grant's professor (the
// grant must still be active), with TaskRunLimit; the result (or the
// refusal) is stored, the run audited (mcp.tool_called, method "task") for
// an audited tool. A run cut by the worker's shutdown is released to run
// again; a second run of a task that had begun its irreversible write
// fails ("interrupted"), the others start over or resume (Call.resumed).
func (s *Service) TaskHandler() jobs.Handler {
	return func(ctx context.Context, j jobs.Job) error {
		var in taskJob
		if err := json.Unmarshal(j.Payload, &in); err != nil || in.TaskID == uuid.Nil {
			return jobs.Permanent(fmt.Errorf("mcp: task payload: %v", err))
		}
		return s.runTask(ctx, in)
	}
}

func (s *Service) runTask(parent context.Context, in taskJob) (err error) {
	sc := db.Scope{OrgID: in.OrgID, AccountID: in.AccountID, Role: db.RoleProfessor}
	var row dbq.McpTask
	waiting := false
	// Under the professor's lock: a task not started yet waits while
	// MaxStartedTasks of theirs run (its job is queued again).
	err = db.InTx(parent, s.pool, sc, func(tx pgx.Tx) (err error) {
		q := dbq.New(tx)
		if err := q.LockMcpTasks(parent, in.AccountID); err != nil {
			return err
		}
		if row, err = q.PeekMcpTask(parent, dbq.PeekMcpTaskParams{ID: in.TaskID, AccountID: in.AccountID, OrgID: in.OrgID}); err != nil {
			return err
		}
		if row.Status != taskWorking {
			return nil
		}
		if row.Runs == 0 {
			n, err := q.CountStartedMcpTasks(parent, dbq.CountStartedMcpTasksParams{AccountID: in.AccountID, ID: in.TaskID})
			if err != nil {
				return err
			}
			if n >= MaxStartedTasks {
				waiting = true
				_, err = jobs.Enqueue(parent, tx, KindTask, in, jobs.MaxAttempts(1), jobs.RunAt(s.now().Add(s.taskDefer)))
				return err
			}
		}
		row, err = q.StartMcpTask(parent, dbq.StartMcpTaskParams{ID: in.TaskID, AccountID: in.AccountID, OrgID: in.OrgID})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Gone (past its ttl), or cancelled meanwhile.
		return nil
	}
	if err != nil {
		return err
	}
	if waiting || row.Status != taskWorking {
		return nil
	}
	// The grant must still act, as a request's token would (the kill
	// switch, the grant, the professor, the org, the provider).
	reason, err := s.oauth.GrantRefusal(parent, row.GrantID, row.AccountID)
	if err != nil {
		return err
	}
	if reason != "" {
		return s.settle(parent, sc, row.ID, nil, grantRefusedError(reason))
	}
	t := s.byName[row.Tool]
	if t == nil {
		return s.settle(parent, sc, row.ID, nil, &rpcError{Code: codeInternal, Message: "The task's tool no longer exists."})
	}
	if row.Runs > 1 && !row.Cancellable {
		return s.settle(parent, sc, row.ID, nil, &rpcError{Code: codeInternal,
			Message: "The task was interrupted while it was writing: check the result in the web app before trying again."})
	}
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(parent, "mcp: task panicked", "tool", row.Tool, "task", row.ID, "panic", r)
			err = s.settle(parent, sc, row.ID, nil, &rpcError{Code: codeInternal, Message: "internal error"})
		}
	}()
	ctx, cancel := context.WithTimeout(parent, s.taskRunLimit)
	defer cancel()
	p := oauth.Principal{AccountID: row.AccountID, OrgID: row.OrgID, GrantID: row.GrantID, ClientID: row.ClientID}
	var args, progress map[string]any
	if err := json.Unmarshal(row.Args, &args); err != nil {
		return s.settle(parent, sc, row.ID, nil, &rpcError{Code: codeInternal, Message: "internal error"})
	}
	if len(row.Progress) > 0 {
		_ = json.Unmarshal(row.Progress, &progress)
	}
	var structured map[string]any
	var summary string
	var te *ToolError
	a, aerr := s.authn.ActorFor(ctx, row.AccountID, row.OrgID, row.GrantID)
	if aerr != nil {
		te = asToolError(ctx, t.Name, aerr)
	} else {
		a.ViewLocale = row.Locale
		confirmed, _ := progress[progressConfirmed].(map[string]any)
		c := &Call{s: s, Actor: a, P: p, tool: t.Name, routes: t.Routes, writes: t.Writes, dryRuns: t.dryRuns, confirmed: confirmed,
			task: &taskCtl{s: s, id: row.ID, grant: row.GrantID, scope: sc, progress: progress}}
		structured, summary, te = s.execAs(ctx, c, t, args)
		if c.task.refused != "" {
			// The grant stopped acting before the write: nothing was written.
			return s.settle(parent, sc, row.ID, nil, grantRefusedError(c.task.refused))
		}
	}
	if parent.Err() != nil && te != nil {
		// The worker is stopping: the job is released and runs again.
		return parent.Err()
	}
	if te != nil && te.Code == "cancelled" {
		return nil
	}
	var res map[string]any
	code := "ok"
	if te != nil {
		res, code = errorResult(te), te.Code
	} else if res, err = okResult(structured, summary); err != nil {
		res, code = errorResult(toolErr("internal", "internal error")), "internal"
	} else if t.link {
		res["content"] = append(res["content"].([]any), resourceLink(structured))
	}
	detached := context.WithoutCancel(parent)
	if t.audited {
		if aerr := s.auditAs(detached, p, t.Name, "task", args, code); aerr != nil {
			if !t.Write() {
				// No audited data leaves unaudited.
				res = errorResult(toolErr("internal", "internal error"))
			} else {
				slog.ErrorContext(parent, "mcp: write audit failed", "alert", true, "tool", t.Name, "grant", p.GrantID, "result", code, "err", aerr)
			}
		}
	}
	return s.settle(parent, sc, row.ID, res, nil)
}

// grantRefusedError is the failure of a task whose grant no longer acts:
// data.code says why (oauth.GrantRefusal's reasons).
func grantRefusedError(reason string) *rpcError {
	msg := "The connection that created the task no longer acts for the professor (" + reason + "): nothing was changed."
	if reason == oauth.RefusedDisabled || reason == oauth.RefusedDisabledForAccount {
		msg = "AI clients are turned off (" + reason + "): the task did not run, nothing was changed."
	}
	return &rpcError{Code: codeInternal, Message: msg, Data: map[string]any{"code": reason}}
}

// waitStart counts a tasks/result call of grant g that waits, within
// maxWaitsPerGrant (false: refused); waitEnd ends it.
func (s *Service) waitStart(g uuid.UUID) bool {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	if s.waits[g] >= maxWaitsPerGrant {
		return false
	}
	s.waits[g]++
	return true
}

func (s *Service) waitEnd(g uuid.UUID) {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	if s.waits[g]--; s.waits[g] <= 0 {
		delete(s.waits, g)
	}
}

// settle stores a task's end: its result (completed) or its JSON-RPC error
// (failed). A task no longer working (cancelled) keeps its state.
func (s *Service) settle(parent context.Context, sc db.Scope, id uuid.UUID, res map[string]any, rerr *rpcError) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 10*time.Second)
	defer cancel()
	arg := dbq.SettleMcpTaskParams{ID: id, AccountID: sc.AccountID, OrgID: sc.OrgID}
	if res != nil {
		raw, err := json.Marshal(res)
		if err != nil {
			return err
		}
		if len(raw) > maxTaskResult {
			if raw, err = json.Marshal(errorResult(toolErr("too_large", "the result is too large; narrow the request"))); err != nil {
				return err
			}
		}
		msg := "The task completed."
		if isErrorResult(raw) {
			msg = "The task completed with a tool error."
		}
		arg.Status, arg.StatusMessage, arg.Result = taskCompleted, &msg, raw
	} else {
		raw, err := json.Marshal(rerr)
		if err != nil {
			return err
		}
		arg.Status, arg.StatusMessage, arg.Error = taskFailed, &rerr.Message, raw
	}
	return db.InTx(ctx, s.pool, sc, func(tx pgx.Tx) error {
		_, err := dbq.New(tx).SettleMcpTask(ctx, arg)
		return err
	})
}

// PruneTasks fails the tasks whose run was lost (started, working
// taskStaleAfter after their last update) and the tasks never started
// (taskUnstartedAfter after their creation), deletes the tasks past their
// ttl, and deletes roster_import's inline drafts left unused an hour, in
// bounded batches (sweeper task mcp.prune).
func PruneTasks(ctx context.Context, pool *pgxpool.Pool) error {
	for range 20 {
		var n int32
		if err := db.InTx(ctx, pool, db.Scope{}, func(tx pgx.Tx) (err error) {
			n, err = dbq.New(tx).PruneMcpTasks(ctx, dbq.PruneMcpTasksParams{Lim: 2000, StaleS: int32(taskStaleAfter / time.Second),
				UnstartedS: int32(taskUnstartedAfter / time.Second)})
			return err
		}); err != nil {
			return err
		}
		if n < 2000 {
			break
		}
	}
	for range 20 {
		var n int32
		if err := db.InTx(ctx, pool, db.Scope{}, func(tx pgx.Tx) (err error) {
			n, err = dbq.New(tx).PruneRosterDrafts(ctx, dbq.PruneRosterDraftsParams{Lim: 2000, AgeS: int32(rosterDraftLife / time.Second)})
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
