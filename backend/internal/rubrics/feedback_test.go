package rubrics_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

// TestFeedback (M5-T05): the student's view of stored scores; nothing when
// they no longer match the snapshot (never a guessed detail).
func TestFeedback(t *testing.T) {
	at := time.Date(2026, 4, 6, 8, 0, 0, 123000000, time.UTC)
	lv := func(title string, p float64) rubrics.Level {
		return rubrics.Level{ID: uuid.New(), Title: title, Points: p}
	}
	snap := &rubrics.Snapshot{SourceID: uuid.New(), Title: "Grille", AttachedAt: at, Criteria: []rubrics.Criterion{
		{ID: uuid.New(), Title: "Fond", Levels: []rubrics.Level{lv("Faible", 0), lv("Bien", 4)}},
		{ID: uuid.New(), Title: "Forme", Levels: []rubrics.Level{lv("Faible", 0), lv("Bien", 6)}},
	}}
	over := 2.5
	sc := &rubrics.Scores{SourceID: snap.SourceID, AttachedAt: at.Add(456 * time.Microsecond), Criteria: []rubrics.CriterionScore{
		{CriterionID: snap.Criteria[1].ID, LevelID: snap.Criteria[1].Levels[1].ID, Points: &over, Comment: "Forme"},
		{CriterionID: snap.Criteria[0].ID, LevelID: snap.Criteria[0].Levels[1].ID, Comment: "Fond"},
	}}
	f := rubrics.Feedback(snap, sc, 10)
	if f == nil || f.Title != "Grille" || len(f.Criteria) != 2 || f.Total != 6.5 || f.Capped ||
		f.Criteria[0].Title != "Fond" || f.Criteria[0].Points != 4 || f.Criteria[0].Comment != "Fond" ||
		f.Criteria[1].Level != "Bien" || f.Criteria[1].Points != 2.5 || f.Criteria[1].MaxPoints != 6 {
		t.Fatalf("feedback: %+v", f)
	}
	if f := rubrics.Feedback(snap, sc, 6); f == nil || !f.Capped {
		t.Errorf("capped: %+v", f)
	}
	stale := *sc
	stale.AttachedAt = at.Add(time.Second)
	unknown := *sc
	unknown.Criteria = append([]rubrics.CriterionScore(nil), sc.Criteria...)
	unknown.Criteria[0].LevelID = uuid.New()
	short := *sc
	short.Criteria = sc.Criteria[:1]
	for name, x := range map[string]*rubrics.Scores{"none": nil, "stale": &stale, "unknown level": &unknown, "a criterion missing": &short} {
		if f := rubrics.Feedback(snap, x, 10); f != nil {
			t.Errorf("%s: %+v", name, f)
		}
	}
	if f := rubrics.Feedback(nil, sc, 10); f != nil {
		t.Errorf("no snapshot: %+v", f)
	}
}
