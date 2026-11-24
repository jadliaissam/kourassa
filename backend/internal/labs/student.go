package labs

// The student's side of labs (M4-T02a, M4-T03): a class's normal labs once
// open (and after their opening) and its live labs once their session has
// opened, with their instructions, materials and exercises (a live lab's
// once released); closed ones stay readable. The answers are M4-T02b. The
// sweeper closes a normal lab at its due date; a live lab closes with its
// session. A student's reopen (M4-T06) shows as extension_until.

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// CloseEvery is the due-date sweeper's interval: a lab closes at most this
// long after its due date.
const CloseEvery = 30 * time.Second

const closeBatch = 500

// StudentRoutes registers the student's lab routes.
func (s *Service) StudentRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/me/classes/{id}/labs", authz.Student, s.run(authz.Read, s.myLabs))
	reg.Handle("GET /app/me/classes/{id}/labs/{lid}", authz.Student, s.run(authz.Read, s.myLab))
	// Help requests (UX10-T02s).
	reg.Handle("POST /app/me/classes/{id}/labs/{lid}/help", authz.Student, s.run(authz.Create, s.askHelp))
	reg.Handle("DELETE /app/me/classes/{id}/labs/{lid}/help", authz.Student, s.run(authz.Update, s.withdrawHelp))
}

// MyLabSummary is a lab in a student's class list.
type MyLabSummary struct {
	ID        uuid.UUID  `json:"id"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	State     string     `json:"state"`
	OpensAt   *time.Time `json:"opens_at"`
	ClosesAt  *time.Time `json:"closes_at"`
	Exercises int32      `json:"exercises"`
	// ExtensionUntil is the student's reopen (M4-T06) while it runs: they
	// answer until then although the lab is closed (null: none).
	ExtensionUntil *time.Time `json:"extension_until"`
}

// MyExercise is an exercise as a student reads it, with their answer
// (M4-T02b; null before the first save).
type MyExercise struct {
	ID       uuid.UUID `json:"id"`
	Position int32     `json:"position"`
	Title    string    `json:"title"`
	BodyMD   string    `json:"body_md"`
	File     *File     `json:"file"`
	Answer   *Answer   `json:"answer"`
}

// MyLab is a lab as a student reads it.
type MyLab struct {
	ID    uuid.UUID `json:"id"`
	Kind  string    `json:"kind"`
	Title string    `json:"title"`
	// Present is, for a live lab, whether the student is checked in or
	// marked present (or late) in its session: only then they answer. Null
	// for a normal lab.
	Present   *bool        `json:"present"`
	BodyMD    string       `json:"body_md"`
	State     string       `json:"state"`
	OpensAt   *time.Time   `json:"opens_at"`
	ClosesAt  *time.Time   `json:"closes_at"`
	Files     []File       `json:"files"`
	Exercises []MyExercise `json:"exercises"`
	// ExtensionUntil is the student's reopen (M4-T06) while it runs: they
	// answer until then, closed or past due, present or not (null: none).
	ExtensionUntil *time.Time `json:"extension_until"`
	ServerTime     time.Time  `json:"server_time"`
	// Help is the student's pending help request in a live lab (UX10-T02s;
	// null: none, always for a normal lab).
	Help *MyHelp `json:"help"`
	// RoomMessage is the live lab's latest message to the room while it
	// holds (UX10-T02s; null: none).
	RoomMessage *RoomMessage `json:"room_message"`
}

// myLabs answers GET /app/me/classes/{id}/labs: {labs}, the class's normal
// labs the student sees (an active member; anyone else an empty list),
// due first.
func (s *Service) myLabs(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	rows, err := q.MyLabs(r.Context(), dbq.MyLabsParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID, Now: s.now()})
	if err != nil {
		return err
	}
	out := make([]MyLabSummary, 0, len(rows))
	for _, x := range rows {
		out = append(out, MyLabSummary{x.ID, x.Kind, x.Title, x.State, x.OpensAt, x.ClosesAt, x.Exercises, x.ExtensionUntil})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"labs": out})
}

// myLab answers GET /app/me/classes/{id}/labs/{lid}: {lab}, 404 for a lab
// the student does not see (a draft, a live lab, before its opening,
// another class's, not an active member).
func (s *Service) myLab(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	id, err := pathID(r, "lid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	now := s.now()
	x, err := q.MyLab(ctx, dbq.MyLabParams{ID: id, ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	ex, err := q.ListLabExercises(ctx, dbq.ListLabExercisesParams{LabID: id, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	mine, err := answers(r, q, a.ActiveOrgID, id, x.MemberID)
	if err != nil {
		return err
	}
	var (
		present *bool
		help    *MyHelp
		message *RoomMessage
	)
	if x.Kind == Live && x.SessionID != nil {
		p, err := isPresent(ctx, q, a.ActiveOrgID, *x.SessionID, x.MemberID)
		if err != nil {
			return err
		}
		present = &p
		if help, err = myPendingHelp(ctx, q, a.ActiveOrgID, x.ID, x.MemberID); err != nil {
			return err
		}
		message = s.rooms.get(x.ID, now)
	}
	exercises := make([]MyExercise, 0, len(ex))
	for _, e := range ex {
		// A live lab's exercise is never sent before its release.
		if x.Kind == Live && e.ReleasedAt == nil {
			continue
		}
		item := MyExercise{ID: e.ID, Position: e.Position, Title: e.Title, BodyMD: e.BodyMd, Answer: mine[e.ID]}
		if e.FileID != nil && e.FileName != nil {
			f := fileView(*e.FileID, *e.FileName, *e.FileMime, *e.FileSize)
			item.File = &f
		}
		exercises = append(exercises, item)
	}
	fs, err := q.ListLabFiles(ctx, dbq.ListLabFilesParams{LabID: id, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	materials := make([]File, 0, len(fs))
	for _, f := range fs {
		materials = append(materials, fileView(f.ID, f.Name, f.Mime, f.Size))
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]MyLab{"lab": {x.ID, x.Kind, x.Title, present, x.BodyMd, x.State, x.OpensAt, x.ClosesAt, materials, exercises, x.ExtensionUntil, now, help, message}})
}

// CloseDue is the sweeper task: the open normal labs past their due date
// close, each in its org's scope and its own transaction (audited, no
// actor). It returns the first error after trying every lab.
func (s *Service) CloseDue(ctx context.Context) error {
	now := s.now()
	var due []dbq.DueLabsRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		due, err = dbq.New(tx).DueLabs(ctx, dbq.DueLabsParams{Now: now, Lim: closeBatch})
		return err
	}); err != nil {
		return err
	}
	var first error
	for _, d := range due {
		closed := false
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: d.OrgID}, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			n, err := q.CloseDueLab(ctx, dbq.CloseDueLabParams{ID: d.ID, OrgID: d.OrgID, Now: now})
			if err != nil || n == 0 {
				return err
			}
			closed = true
			if err := audit.OrgSystem(ctx, q, d.OrgID, "lab.closed", "lab", d.ID, map[string]any{"reason": "due"}); err != nil {
				return err
			}
			return announce(ctx, q, d.ClassID, d.ID, Closed)
		})
		if err == nil && closed {
			// The owner's grid follows (M4-T04).
			s.publish(d.ID, StateChanged, State{LabID: d.ID, State: Closed})
		}
		if err != nil {
			slog.ErrorContext(ctx, "labs: closing a due lab failed", "lab", d.ID, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	return first
}

// isPresent reports whether the member is checked in, marked present or
// late in the session (a live lab's rule to answer).
func isPresent(ctx context.Context, q *dbq.Queries, org, session, member uuid.UUID) (bool, error) {
	st, err := q.MyPresence(ctx, dbq.MyPresenceParams{SessionID: session, MemberID: member, OrgID: org})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return st == "present" || st == "late", nil
}
