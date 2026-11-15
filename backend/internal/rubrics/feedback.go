package rubrics

// The student's feedback (M5-T05): what a student reads of a rubric grade
// once the item's grades are published and its professor shows the rubric
// ("Montrer la grille"). Built from the stored scores over the item's
// snapshot: each criterion's title, the level chosen, the points it gives
// (an override's, else the level's), the criterion's most and its comment.
// Never the snapshot's source, its other levels' ids, nor who graded.
// Spec: docs/specs/rubrics.md (The student's feedback).

import (
	"math"

	"github.com/google/uuid"
)

// CriterionFeedback is one criterion as its student reads it.
type CriterionFeedback struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	// Level is the level chosen: its title and description.
	Level            string  `json:"level"`
	LevelDescription string  `json:"level_description"`
	Points           float64 `json:"points"`
	MaxPoints        float64 `json:"max_points"`
	Comment          string  `json:"comment"`
}

// RubricFeedback is a rubric grade as its student reads it. Total is the
// criteria's sum (two decimals); Capped says the grade is the item's
// points, under that sum.
type RubricFeedback struct {
	Title    string              `json:"title"`
	Criteria []CriterionFeedback `json:"criteria"`
	Total    float64             `json:"total"`
	Capped   bool                `json:"capped"`
}

// Feedback builds the student's view of stored scores over the item's
// snapshot (itemPoints: the item's points, the grade's cap). Nil when either
// is missing or they no longer match (a criterion or level not found): the
// detail is then not shown, never guessed.
func Feedback(snap *Snapshot, sc *Scores, itemPoints float64) *RubricFeedback {
	if snap == nil || sc == nil || !SameSnapshot(*sc, *snap) || len(sc.Criteria) != len(snap.Criteria) {
		return nil
	}
	byID := make(map[uuid.UUID]CriterionScore, len(sc.Criteria))
	for _, c := range sc.Criteria {
		byID[c.CriterionID] = c
	}
	out := RubricFeedback{Title: snap.Title, Criteria: make([]CriterionFeedback, 0, len(snap.Criteria))}
	sum := 0.0
	for _, c := range snap.Criteria {
		g, ok := byID[c.ID]
		if !ok {
			return nil
		}
		var level *Level
		for i := range c.Levels {
			if c.Levels[i].ID == g.LevelID {
				level = &c.Levels[i]
			}
		}
		if level == nil {
			return nil
		}
		p := level.Points
		if g.Points != nil {
			p = *g.Points
		}
		sum += p
		out.Criteria = append(out.Criteria, CriterionFeedback{Title: c.Title, Description: c.Description, Level: level.Title,
			LevelDescription: level.Description, Points: p, MaxPoints: c.MaxOf(), Comment: g.Comment})
	}
	out.Total = math.Round(sum*100) / 100
	out.Capped = out.Total > itemPoints
	return &out
}
