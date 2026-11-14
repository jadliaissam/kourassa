package rubrics

// Rubric grades (M5-T04a): an assignment's grade or an essay or code
// answer's grade made with the item's rubric. The grader picks a level of
// each criterion, may override its points (0 to the criterion's most) and
// comment it; the server computes the total, the sum of each criterion's
// points rounded to the hundredth, capped at the item's points. The scores
// name the snapshot they were made with (its source and attached_at) and
// the criteria and levels by id: ids are unique only within one snapshot.
// Spec: docs/specs/rubrics.md (Rubric grades and feedback).

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Bounds of a grade's texts.
const (
	// MaxScoreComment bounds one criterion's comment, in characters.
	MaxScoreComment = 1000
	// MaxGradeComment bounds a grade's overall comment, in characters.
	MaxGradeComment = 2000
)

// CriterionScore is the grade of one criterion: the level chosen, an
// optional points override and a comment.
type CriterionScore struct {
	CriterionID uuid.UUID `json:"criterion_id"`
	LevelID     uuid.UUID `json:"level_id"`
	// Points overrides the level's points (null: the level's).
	Points  *float64 `json:"points"`
	Comment string   `json:"comment"`
}

// Scores is a rubric scores document, as sent and as stored: the snapshot
// it was made with and each criterion's score, in the snapshot's order.
type Scores struct {
	SourceID   uuid.UUID        `json:"source_id"`
	AttachedAt time.Time        `json:"attached_at"`
	Criteria   []CriterionScore `json:"criteria"`
}

// DecodeScores reads stored scores (nil: none).
func DecodeScores(raw []byte) (*Scores, error) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	var s Scores
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// CleanComment trims a comment and normalizes its line ends; ok is false
// for one over max characters or holding a control character but a newline
// or a tab.
func CleanComment(s string, max int) (string, bool) {
	s = strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s))
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max ||
		strings.ContainsFunc(s, func(c rune) bool { return unicode.IsControl(c) && c != '\n' && c != '\t' }) {
		return "", false
	}
	return s, true
}

// ErrChanged refuses scores made with another snapshot than the item's
// (the rubric was replaced meanwhile).
func ErrChanged() error {
	return httpx.Conflict("rubric_changed", "the item's rubric changed: read it again")
}

func twoDecimals(v float64) bool { return math.Abs(v*100-math.Round(v*100)) < 1e-6 }

// SameSnapshot says whether scores name the snapshot: its source and its
// attached_at to the millisecond (a client may carry it through a
// JavaScript Date; snapshots are taken at the millisecond since M5-T04a).
func SameSnapshot(s Scores, snap Snapshot) bool {
	return s.SourceID == snap.SourceID && s.AttachedAt.Truncate(time.Millisecond).Equal(snap.AttachedAt.Truncate(time.Millisecond))
}

// Sum computes again the total of stored scores over their snapshot, capped
// at the item's points (its points changed); ok is false when they no
// longer match it.
func Sum(snap *Snapshot, sc *Scores, itemPoints float64) (float64, bool) {
	if snap == nil || sc == nil || !SameSnapshot(*sc, *snap) {
		return 0, false
	}
	byID := make(map[uuid.UUID]CriterionScore, len(sc.Criteria))
	for _, c := range sc.Criteria {
		byID[c.CriterionID] = c
	}
	sum := 0.0
	for _, c := range snap.Criteria {
		g, ok := byID[c.ID]
		if !ok {
			return 0, false
		}
		var level *Level
		for i := range c.Levels {
			if c.Levels[i].ID == g.LevelID {
				level = &c.Levels[i]
			}
		}
		if level == nil {
			return 0, false
		}
		if g.Points != nil {
			sum += *g.Points
		} else {
			sum += level.Points
		}
	}
	return math.Min(math.Round(sum*100)/100, itemPoints), true
}

// Score checks scores against the item's snapshot (nil: no rubric, 400
// no_rubric) and computes the grade: each criterion scored once, in any
// order (400 invalid_rubric_scores: a criterion missing, unknown or twice, a
// level unknown to its criterion); an override 0 to the criterion's most,
// two decimals (400 invalid_rubric_points); a comment of 1,000 characters at
// most (400 invalid_rubric_comment). Scores made with another snapshot: 409
// rubric_changed. It answers the document to store (in the snapshot's order,
// comments trimmed) and the total, capped at the item's points.
func Score(snap *Snapshot, in Scores, itemPoints float64) ([]byte, float64, error) {
	if snap == nil {
		return nil, 0, httpx.BadRequest("no_rubric", "this item has no rubric: grade it with points")
	}
	bad := httpx.BadRequest("invalid_rubric_scores", "score each criterion of the rubric once, with one of its levels")
	if in.SourceID == uuid.Nil || in.AttachedAt.IsZero() {
		return nil, 0, bad
	}
	if !SameSnapshot(in, *snap) {
		return nil, 0, ErrChanged()
	}
	if len(in.Criteria) != len(snap.Criteria) {
		return nil, 0, bad
	}
	given := make(map[uuid.UUID]CriterionScore, len(in.Criteria))
	for _, c := range in.Criteria {
		if _, dup := given[c.CriterionID]; dup {
			return nil, 0, bad
		}
		given[c.CriterionID] = c
	}
	out := Scores{SourceID: snap.SourceID, AttachedAt: snap.AttachedAt, Criteria: make([]CriterionScore, 0, len(snap.Criteria))}
	sum := 0.0
	for _, c := range snap.Criteria {
		g, ok := given[c.ID]
		if !ok {
			return nil, 0, bad
		}
		var level *Level
		for i := range c.Levels {
			if c.Levels[i].ID == g.LevelID {
				level = &c.Levels[i]
			}
		}
		if level == nil {
			return nil, 0, bad
		}
		p := level.Points
		if g.Points != nil {
			v := *g.Points
			if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > c.MaxOf() || !twoDecimals(v) {
				return nil, 0, httpx.BadRequest("invalid_rubric_points", "a criterion's points are 0 to its most, with two decimals at most")
			}
			v = math.Round(v*100) / 100
			if v == 0 {
				v = 0 // not -0
			}
			g.Points, p = &v, v
		}
		comment, ok := CleanComment(g.Comment, MaxScoreComment)
		if !ok {
			return nil, 0, httpx.BadRequest("invalid_rubric_comment", "a criterion's comment has at most 1,000 characters")
		}
		g.Comment = comment
		sum += p
		out.Criteria = append(out.Criteria, g)
	}
	total := math.Min(math.Round(sum*100)/100, itemPoints)
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, 0, err
	}
	return raw, total, nil
}

// SameTotal reports whether points sent beside rubric scores are the total
// the server computed (two decimals).
func SameTotal(points, total float64) bool {
	return math.Abs(points-total) < 0.005
}
