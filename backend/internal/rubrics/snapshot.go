package rubrics

// Attaching a rubric (M5-T03b): an assignment or an essay or code question
// keeps a snapshot of one of its professor's rubrics, a copy taken at that
// moment, so editing or deleting the library rubric later changes nothing
// attached. The packages that own the items (assignments, courses) store
// the snapshot and decide when it is used; this file takes, compares and
// describes it. Spec: docs/specs/rubrics.md (Attaching a rubric).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Snapshot is a rubric as attached: its content when it was attached, the
// library rubric it came from (which may change or go since) and its
// revision then.
type Snapshot struct {
	SourceID    uuid.UUID   `json:"source_id"`
	SourceRev   int32       `json:"source_rev"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Criteria    []Criterion `json:"criteria"`
	TotalPoints float64     `json:"total_points"`
	AttachedAt  time.Time   `json:"attached_at"`
}

// The library rubric a snapshot came from, as the professor's read says it.
const (
	SourceSame    = "same"    // still there, with the same content
	SourceChanged = "changed" // edited since (attaching it again takes the new version)
	SourceDeleted = "deleted" // gone from the library
)

// Attached is a snapshot as the professor's reads return it, with what
// became of its source.
type Attached struct {
	Snapshot
	Source string `json:"source"`
}

// errInUse refuses to detach or replace the rubric of a graded item.
func errInUse() error {
	return httpx.Conflict("rubric_in_use", "this item is graded: its rubric is kept")
}

// AttachInput is the body of an attach: {rubric_id}.
type AttachInput struct {
	RubricID *uuid.UUID `json:"rubric_id"`
}

// Decode reads a stored snapshot (nil: none).
func Decode(raw []byte) (*Snapshot, error) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	var s Snapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("rubric snapshot: %w", err)
	}
	return &s, nil
}

// take copies a library rubric into a new snapshot.
func take(x dbq.Rubric, now time.Time) (Snapshot, error) {
	cs, err := decodeCriteria(x.Criteria)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{SourceID: x.ID, SourceRev: x.Rev, Title: x.Title, Description: x.Description, Criteria: cs, TotalPoints: Total(cs),
		AttachedAt: now.UTC().Truncate(time.Millisecond)}, nil // the millisecond: a JavaScript Date carries it back whole
}

// sameContent says whether the snapshot holds the library rubric's content
// as it is now (title, description, criteria with their ids and points).
func sameContent(s Snapshot, x dbq.Rubric) (bool, error) {
	if s.Title != x.Title || s.Description != x.Description {
		return false, nil
	}
	cs, err := decodeCriteria(x.Criteria)
	if err != nil {
		return false, err
	}
	a, err := json.Marshal(s.Criteria)
	if err != nil {
		return false, err
	}
	b, err := json.Marshal(cs)
	if err != nil {
		return false, err
	}
	return bytes.Equal(a, b), nil
}

// Describe reads a stored snapshot for its professor (owner): nil when none,
// else with what became of its library rubric.
func Describe(ctx context.Context, q *dbq.Queries, owner uuid.UUID, raw []byte) (*Attached, error) {
	s, err := Decode(raw)
	if err != nil || s == nil {
		return nil, err
	}
	out := &Attached{Snapshot: *s, Source: SourceDeleted}
	x, err := q.GetRubric(ctx, dbq.GetRubricParams{ID: s.SourceID, OwnerID: owner})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	} else if err != nil {
		return nil, err
	}
	same, err := sameContent(*s, x)
	if err != nil {
		return nil, err
	}
	out.Source = SourceChanged
	if same {
		out.Source = SourceSame
	}
	return out, nil
}

// Change is what an attach or a detach decided.
type Change struct {
	// Stored is the snapshot to store (nil: none); Changed false: nothing to write.
	Stored  []byte
	Changed bool
	// Previous is the source of the snapshot it replaces or removes (nil: none).
	Previous *uuid.UUID
	// Rubric is the source of the new snapshot (nil: detached).
	Rubric *uuid.UUID
}

// Attach decides an attach of the owner's rubric (id) over the item's
// stored snapshot (cur): 404 rubric_not_found for a rubric that is not the
// owner's; the same rubric with the same content: nothing changes; another
// one, or a new version, replaces the snapshot unless the item is graded
// (used: 409 rubric_in_use). The caller holds the item's row lock.
func Attach(ctx context.Context, q *dbq.Queries, owner uuid.UUID, in AttachInput, cur []byte, now time.Time, used func() (bool, error)) (Change, error) {
	if in.RubricID == nil || *in.RubricID == uuid.Nil {
		return Change{}, httpx.BadRequest("bad_request", "rubric_id is required")
	}
	x, err := q.GetRubric(ctx, dbq.GetRubricParams{ID: *in.RubricID, OwnerID: owner})
	if errors.Is(err, pgx.ErrNoRows) {
		return Change{}, httpx.NotFound("rubric_not_found")
	} else if err != nil {
		return Change{}, err
	}
	prev, err := Decode(cur)
	if err != nil {
		return Change{}, err
	}
	out := Change{Rubric: &x.ID}
	if prev != nil {
		out.Previous = &prev.SourceID
		if prev.SourceID == x.ID {
			same, err := sameContent(*prev, x)
			if err != nil {
				return Change{}, err
			}
			if same {
				out.Stored = cur
				return out, nil
			}
		}
		if u, err := used(); err != nil {
			return Change{}, err
		} else if u {
			return Change{}, errInUse()
		}
	}
	s, err := take(x, now)
	if err != nil {
		return Change{}, err
	}
	if out.Stored, err = json.Marshal(s); err != nil {
		return Change{}, err
	}
	out.Changed = true
	return out, nil
}

// Detach decides a detach: none attached, nothing changes; a graded item
// keeps it (409 rubric_in_use).
func Detach(cur []byte, used func() (bool, error)) (Change, error) {
	prev, err := Decode(cur)
	if err != nil || prev == nil {
		return Change{}, err
	}
	if u, err := used(); err != nil {
		return Change{}, err
	} else if u {
		return Change{}, errInUse()
	}
	return Change{Changed: true, Previous: &prev.SourceID}, nil
}

// Meta is the audit meta of a change: ids only.
func (c Change) Meta(extra map[string]any) map[string]any {
	m := map[string]any{}
	for k, v := range extra {
		m[k] = v
	}
	if c.Rubric != nil {
		m["rubric"] = *c.Rubric
		if c.Previous != nil {
			m["previous"] = *c.Previous
		}
	} else if c.Previous != nil {
		m["rubric"] = *c.Previous
	}
	return m
}

// Answer writes {rubric, item_points, graded}: the item's snapshot as its
// professor reads it, the item's points (the warning when the rubric's
// total differs) and whether it is graded (detach and replace refused).
func Answer(w http.ResponseWriter, r *http.Request, q *dbq.Queries, owner uuid.UUID, stored []byte, points float64, graded bool) error {
	v, err := Describe(r.Context(), q, owner, stored)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"rubric": v, "item_points": points, "graded": graded})
}
