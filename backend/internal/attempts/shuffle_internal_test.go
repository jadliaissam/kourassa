package attempts

import (
	"slices"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

// TestOrderingNeverShownInOrder (M10-T02a): whatever the seed, an attempt's
// items are never in the right order (shuffled again while equal), the key
// follows the fresh ids, and the responses are always shuffled.
func TestOrderingNeverShownInOrder(t *testing.T) {
	bank := func(n int) snapshot {
		var sn snapshot
		sn.Kind = questions.Ordering
		for i := range n {
			id := string(rune('a' + i))
			sn.Data.Items = append(sn.Data.Items, questions.Choice{ID: id, Text: id})
			sn.Key.Order = append(sn.Key.Order, id)
		}
		return sn
	}
	for _, n := range []int{2, 3, 5, 10} {
		s := New(nil).WithSeed(uint64(n), 99)
		movedResponses := false
		for range 600 {
			sn := bank(n)
			sn.Data.Responses = []questions.Choice{{ID: "r1", Text: "1"}, {ID: "r2", Text: "2"}, {ID: "r3", Text: "3"}}
			s.shuffleParts(&sn, false)
			fresh(&sn)
			shown := make([]string, 0, n)
			for _, it := range sn.Data.Items {
				shown = append(shown, it.ID)
			}
			if slices.Equal(shown, sn.Key.Order) {
				t.Fatalf("n=%d: items shown in the right order", n)
			}
			// Same set of ids in the key and the screen.
			if !slices.Equal(slices.Sorted(slices.Values(shown)), slices.Sorted(slices.Values(sn.Key.Order))) {
				t.Fatalf("n=%d: key %v does not name the shown items %v", n, sn.Key.Order, shown)
			}
			if sn.Data.Responses[0].Text != "1" {
				movedResponses = true
			}
		}
		if !movedResponses {
			t.Errorf("n=%d: the responses were never shuffled", n)
		}
	}
}

// TestFreshMatching: premises, responses and the pairs of the key are
// renewed together.
func TestFreshMatching(t *testing.T) {
	sn := snapshot{Kind: questions.Matching}
	sn.Data.Premises = []questions.Choice{{ID: "p1", Text: "A"}, {ID: "p2", Text: "B"}}
	sn.Data.Responses = []questions.Choice{{ID: "r1", Text: "1"}, {ID: "r2", Text: "2"}, {ID: "r3", Text: "3"}}
	sn.Key.Pairs = map[string]string{"p1": "r2", "p2": "r1"}
	fresh(&sn)
	text := map[string]string{}
	for _, c := range append(slices.Clone(sn.Data.Premises), sn.Data.Responses...) {
		text[c.ID] = c.Text
		if len(c.ID) < 20 {
			t.Errorf("not renewed: %s", c.ID)
		}
	}
	got := map[string]string{}
	for p, r := range sn.Key.Pairs {
		got[text[p]] = text[r]
	}
	if len(got) != 2 || got["A"] != "2" || got["B"] != "1" {
		t.Errorf("key %v", got)
	}
}

// TestKeyView: the student's key view carries pairs and order, nothing else.
func TestKeyView(t *testing.T) {
	if v := keyView(questions.Matching, questions.Key{Pairs: map[string]string{"p": "r"}}); v == nil || v.Pairs["p"] != "r" || v.Order != nil {
		t.Errorf("matching: %+v", v)
	}
	if v := keyView(questions.Ordering, questions.Key{Order: []string{"a", "b"}}); v == nil || len(v.Order) != 2 || v.Pairs != nil {
		t.Errorf("ordering: %+v", v)
	}
}
