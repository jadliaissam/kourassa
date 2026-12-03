package rubrics

// Where the library's rubrics are attached (UX12-T05s): the list counts the
// snapshots that name each rubric and shows the latest few; a rubric's read
// lists them all with what became of the copy. Assignments are the owner's
// classes of the active org (org RLS: a workspace shows its org's classes),
// questions the owner's banks (account-owned, every org). Spec:
// docs/specs/rubrics.md ("Uses, import and templates").

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The kinds of item a rubric is attached to.
const (
	UseAssignment = "assignment"
	UseQuestion   = "question"
	// useTitleMax bounds a question's label (the first line of its prompt).
	useTitleMax = 80
)

// UseLabel names one item a rubric is attached to: an assignment (its
// class) or a question (its course).
type UseLabel struct {
	Kind         string    `json:"kind"`
	ID           uuid.UUID `json:"id"`
	Title        string    `json:"title"`
	ContextID    uuid.UUID `json:"context_id"`
	ContextTitle string    `json:"context_title"`
}

// Uses is the list's aggregate of one rubric: how many items hold a copy,
// and the latest attached of each kind (three at most).
type Uses struct {
	Assignments int        `json:"assignments"`
	Questions   int        `json:"questions"`
	Recent      []UseLabel `json:"recent"`
}

// Use is one item a rubric's read lists: whether its copy still holds the
// library's content (source same or changed) and whether it is graded (its
// rubric then kept).
type Use struct {
	UseLabel
	AttachedAt time.Time `json:"attached_at"`
	Source     string    `json:"source"`
	Graded     bool      `json:"graded"`
	// Archived: an assignment of an archived class; Retired: a retired question.
	Archived bool `json:"archived"`
	Retired  bool `json:"retired"`
}

// promptLabel is a question's label: the first non-empty line of its prompt
// without leading Markdown marks, at most useTitleMax characters.
func promptLabel(md string) string {
	line := ""
	for _, l := range strings.Split(md, "\n") {
		if l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#>*-+ ")); l != "" {
			line = l
			break
		}
	}
	if utf8.RuneCountInString(line) > useTitleMax {
		line = strings.TrimSpace(string([]rune(line)[:useTitleMax-1])) + "…"
	}
	return line
}

// libraryUses reads the uses of the whole library: two statements however
// many rubrics.
func libraryUses(ctx context.Context, q *dbq.Queries, a auth.Actor) (map[uuid.UUID]*Uses, error) {
	out := map[uuid.UUID]*Uses{}
	of := func(id uuid.UUID) *Uses {
		u := out[id]
		if u == nil {
			u = &Uses{Recent: []UseLabel{}}
			out[id] = u
		}
		return u
	}
	if a.ActiveOrgID != uuid.Nil {
		rows, err := q.RubricAssignmentUses(ctx, dbq.RubricAssignmentUsesParams{OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
		if err != nil {
			return nil, err
		}
		for _, x := range rows {
			u := of(x.RubricID)
			u.Assignments = int(x.Uses)
			u.Recent = append(u.Recent, UseLabel{Kind: UseAssignment, ID: x.ID, Title: x.Title, ContextID: x.ClassID, ContextTitle: x.ClassTitle})
		}
	}
	rows, err := q.RubricQuestionUses(ctx, a.AccountID)
	if err != nil {
		return nil, err
	}
	for _, x := range rows {
		u := of(x.RubricID)
		u.Questions = int(x.Uses)
		u.Recent = append(u.Recent, UseLabel{Kind: UseQuestion, ID: x.ID, Title: promptLabel(x.Prompt), ContextID: x.CourseID, ContextTitle: x.CourseTitle})
	}
	return out, nil
}

func sourceOf(same bool) string {
	if same {
		return SourceSame
	}
	return SourceChanged
}

// rubricUses reads every use of one rubric of the actor's (200 of each kind
// at most): two statements.
func rubricUses(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID) ([]Use, error) {
	out := []Use{}
	if a.ActiveOrgID != uuid.Nil {
		rows, err := q.RubricAssignmentUsesOf(ctx, dbq.RubricAssignmentUsesOfParams{OrgID: a.ActiveOrgID, OwnerID: a.AccountID, RubricID: id})
		if err != nil {
			return nil, err
		}
		for _, x := range rows {
			out = append(out, Use{UseLabel: UseLabel{Kind: UseAssignment, ID: x.ID, Title: x.Title, ContextID: x.ClassID, ContextTitle: x.ClassTitle},
				AttachedAt: x.AttachedAt, Source: sourceOf(x.Same), Graded: x.Graded, Archived: x.Archived})
		}
	}
	rows, err := q.RubricQuestionUsesOf(ctx, dbq.RubricQuestionUsesOfParams{OwnerID: a.AccountID, RubricID: id})
	if err != nil {
		return nil, err
	}
	for _, x := range rows {
		out = append(out, Use{UseLabel: UseLabel{Kind: UseQuestion, ID: x.ID, Title: promptLabel(x.Prompt), ContextID: x.CourseID, ContextTitle: x.CourseTitle},
			AttachedAt: x.AttachedAt, Source: sourceOf(x.Same), Graded: x.Graded, Retired: x.Retired})
	}
	return out, nil
}

// get answers GET /app/rubrics/{id}: {rubric, uses}.
func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := rubricID(r)
	if err != nil {
		return err
	}
	x, err := q.GetRubric(r.Context(), dbq.GetRubricParams{ID: id, OwnerID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	v, err := view(x)
	if err != nil {
		return err
	}
	uses, err := rubricUses(r.Context(), q, a, id)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"rubric": v, "uses": uses})
}
