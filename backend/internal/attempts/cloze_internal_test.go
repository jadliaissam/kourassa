package attempts

import (
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

// TestFreshCloze (M10-T03a): list options get fresh ids, the key's right
// option follows, a typed blank's key is untouched; with shuffle_choices the
// options move, without it they stay.
func TestFreshCloze(t *testing.T) {
	bank := func() snapshot {
		sn := snapshot{Kind: questions.Cloze}
		sn.Data.Cloze = []questions.ClozeBlank{
			{Kind: questions.ClozeText},
			{Kind: questions.ClozeList, Options: []questions.Choice{{ID: "o1", Text: "Fès"}, {ID: "o2", Text: "Rabat"}, {ID: "o3", Text: "Tanger"}, {ID: "o4", Text: "Oujda"}}},
		}
		sn.Key.Cloze = []questions.ClozeKey{{Accepted: []string{"Rabat"}}, {Correct: "o2"}}
		return sn
	}
	s := New(nil).WithSeed(7, 8)
	moved := false
	for range 200 {
		sn := bank()
		s.shuffleParts(&sn, true)
		fresh(&sn)
		right := ""
		for _, o := range sn.Data.Cloze[1].Options {
			if len(o.ID) < 20 {
				t.Fatalf("not renewed: %s", o.ID)
			}
			if o.Text == "Rabat" {
				right = o.ID
			}
		}
		if sn.Key.Cloze[1].Correct != right || sn.Key.Cloze[0].Accepted[0] != "Rabat" || sn.Key.Cloze[0].Correct != "" {
			t.Fatalf("key %+v does not follow %+v", sn.Key.Cloze, sn.Data.Cloze)
		}
		if sn.Data.Cloze[1].Options[0].Text != "Fès" {
			moved = true
		}
	}
	if !moved {
		t.Error("the options were never shuffled")
	}
	sn := bank()
	s.shuffleParts(&sn, false)
	if sn.Data.Cloze[1].Options[0].Text != "Fès" {
		t.Error("options moved without shuffle_choices")
	}
	if v := keyView(questions.Cloze, questions.Key{Cloze: []questions.ClozeKey{{Accepted: []string{"a"}}}}); v == nil || len(v.Cloze) != 1 || v.Pairs != nil {
		t.Errorf("key view: %+v", v)
	}
}
