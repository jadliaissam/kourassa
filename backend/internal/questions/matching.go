package questions

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Bounds of a matching or an ordering question (M10-T02a).
const (
	MinPairs         = 2
	MaxPairs         = 10
	MaxMatchDistract = 5
	MaxPartText      = 300 // characters of a premise, a response or an item
	MinItems         = 2
	MaxItems         = 10
)

// PairInput is a matching pair as the form sends it: ID is the premise's
// (empty for a new one, the stored one for a premise kept).
type PairInput struct {
	ID       string `json:"id"`
	Premise  string `json:"premise"`
	Response string `json:"response"`
}

// ItemInput is an ordering item as the form sends it, in the right order.
type ItemInput struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// part checks one premise, response or item: 1 to MaxPartText characters on
// one line, inner spaces collapsed.
func part(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > MaxPartText || invalidText(s, false) {
		return "", false
	}
	return strings.Join(strings.Fields(s), " "), true
}

func knownIDs(list []Choice) map[string]bool {
	m := make(map[string]bool, len(list))
	for _, c := range list {
		m[c.ID] = true
	}
	return m
}

// buildMatching checks a matching question: 2 to 10 pairs (one response per
// premise, one to one) and 0 to 5 more responses that fit no premise. A
// premise sent with its ID keeps it; a response keeps its ID by its text
// (as the bag's words do). The responses are stored ordered by text, which
// says nothing about the pairs; an attempt shuffles them anyway.
func buildMatching(in Input, prev *Data, newID func() string) (Data, Key, error) {
	fail := func(code, msg string) (Data, Key, error) { return Data{}, Key{}, bad(code, msg) }
	if n := len(in.Pairs); n < MinPairs || n > MaxPairs {
		return fail("invalid_pairs", "a matching question has 2 to 10 pairs")
	}
	knownPremise := map[string]bool{}
	oldResponse := map[string]string{}
	if prev != nil {
		knownPremise = knownIDs(prev.Premises)
		for _, r := range prev.Responses {
			oldResponse[r.Text] = r.ID
		}
	}
	idOf := func(text string) string {
		if id, ok := oldResponse[text]; ok {
			delete(oldResponse, text)
			return id
		}
		return newID()
	}
	d := Data{Premises: make([]Choice, 0, len(in.Pairs)), PartialCredit: in.PartialCredit}
	k := Key{Pairs: make(map[string]string, len(in.Pairs))}
	usedID, usedPremise, usedResponse := map[string]bool{}, map[string]bool{}, map[string]bool{}
	var responses []Choice
	for _, p := range in.Pairs {
		prem, ok1 := part(p.Premise)
		resp, ok2 := part(p.Response)
		if !ok1 || !ok2 {
			return fail("invalid_pairs", "a premise and a response have 1 to 300 characters on one line")
		}
		if usedPremise[prem] || usedResponse[resp] {
			return fail("duplicate_pairs", "two premises or two responses have the same text")
		}
		usedPremise[prem], usedResponse[resp] = true, true
		id := p.ID
		if id == "" {
			id = newID()
		} else if !knownPremise[id] || usedID[id] {
			return fail("invalid_pairs", "unknown or repeated premise id")
		}
		usedID[id] = true
		rid := idOf(resp)
		d.Premises = append(d.Premises, Choice{ID: id, Text: prem})
		responses = append(responses, Choice{ID: rid, Text: resp})
		k.Pairs[id] = rid
	}
	extra := 0
	seenExtra := map[string]bool{}
	for _, x := range in.Distractors {
		if strings.TrimSpace(x) == "" {
			continue
		}
		w, ok := part(x)
		if !ok {
			return fail("invalid_distractors", "an extra response has 1 to 300 characters on one line")
		}
		if usedResponse[w] {
			// Equal to a right response: a second right one.
			return fail("invalid_distractors", "an extra response is not one of the right responses")
		}
		if seenExtra[w] {
			continue // a repeated extra response is kept once
		}
		seenExtra[w] = true
		extra++
		if extra > MaxMatchDistract {
			return fail("invalid_distractors", "a matching question has at most 5 extra responses")
		}
		responses = append(responses, Choice{ID: idOf(w), Text: w})
	}
	slices.SortFunc(responses, func(a, b Choice) int { return strings.Compare(a.Text, b.Text) })
	d.Responses = responses
	return d, k, nil
}

// buildOrdering checks an ordering question: 2 to 10 items written in the
// right order. The key holds that order; the items are stored sorted by
// their random IDs, a stored order that says nothing (an attempt shuffles
// them again and never shows the right order).
func buildOrdering(in Input, prev *Data, newID func() string) (Data, Key, error) {
	fail := func(code, msg string) (Data, Key, error) { return Data{}, Key{}, bad(code, msg) }
	if n := len(in.Items); n < MinItems || n > MaxItems {
		return fail("invalid_items", "an ordering question has 2 to 10 items")
	}
	known := map[string]bool{}
	if prev != nil {
		known = knownIDs(prev.Items)
	}
	d := Data{Items: make([]Choice, 0, len(in.Items)), PartialCredit: in.PartialCredit}
	k := Key{Order: make([]string, 0, len(in.Items))}
	usedID, usedText := map[string]bool{}, map[string]bool{}
	for _, it := range in.Items {
		text, ok := part(it.Text)
		if !ok {
			return fail("invalid_items", "an item has 1 to 300 characters on one line")
		}
		if usedText[text] {
			return fail("duplicate_items", "two items have the same text")
		}
		usedText[text] = true
		id := it.ID
		if id == "" {
			id = newID()
		} else if !known[id] || usedID[id] {
			return fail("invalid_items", "unknown or repeated item id")
		}
		usedID[id] = true
		d.Items = append(d.Items, Choice{ID: id, Text: text})
		k.Order = append(k.Order, id)
	}
	slices.SortFunc(d.Items, func(a, b Choice) int { return strings.Compare(a.ID, b.ID) })
	return d, k, nil
}

// AuthoredPair is a matching pair as the professor reads it.
type AuthoredPair struct {
	ID       string `json:"id"`
	Premise  string `json:"premise"`
	Response string `json:"response"`
}

// AuthoredPairs returns a matching question's pairs (in the premises' order)
// and its extra responses, as the professor wrote them.
func AuthoredPairs(d Data, k Key) ([]AuthoredPair, []string) {
	text := map[string]string{}
	for _, r := range d.Responses {
		text[r.ID] = r.Text
	}
	pairs := make([]AuthoredPair, 0, len(d.Premises))
	used := map[string]bool{}
	for _, p := range d.Premises {
		pairs = append(pairs, AuthoredPair{ID: p.ID, Premise: p.Text, Response: text[k.Pairs[p.ID]]})
		used[k.Pairs[p.ID]] = true
	}
	extra := []string{}
	for _, r := range d.Responses {
		if !used[r.ID] {
			extra = append(extra, r.Text)
		}
	}
	return pairs, extra
}

// AuthoredItems returns an ordering question's items in the right order.
func AuthoredItems(d Data, k Key) []Choice {
	text := map[string]string{}
	for _, it := range d.Items {
		text[it.ID] = it.Text
	}
	out := make([]Choice, 0, len(k.Order))
	for _, id := range k.Order {
		out = append(out, Choice{ID: id, Text: text[id]})
	}
	return out
}

// gradeMatching is the share of the premises given their response (all or
// nothing without partial credit). A response given to two premises can be
// right for one only (the key is one to one).
func gradeMatching(d Data, k Key, a Answer) float64 {
	if len(k.Pairs) == 0 {
		return 0
	}
	right := 0
	for p, want := range k.Pairs {
		if got, ok := a.Pairs[p]; ok && got == want {
			right++
		}
	}
	if !d.PartialCredit {
		if right == len(k.Pairs) {
			return 1
		}
		return 0
	}
	return float64(right) / float64(len(k.Pairs))
}

// gradeOrdering: the answer must be a permutation of the key's items (else
// 0). Without partial credit, 1 only for the exact order. With it, the share
// of the n-1 neighbouring pairs of the right order that stand next to each
// other, in that order, in the answer.
func gradeOrdering(d Data, k Key, a Answer) float64 {
	n := len(k.Order)
	if n < 2 || len(a.Order) != n {
		return 0
	}
	pos := make(map[string]int, n)
	for i, id := range a.Order {
		if _, dup := pos[id]; dup {
			return 0
		}
		pos[id] = i
	}
	right := 0
	for i := 0; i+1 < n; i++ {
		p, ok1 := pos[k.Order[i]]
		q, ok2 := pos[k.Order[i+1]]
		if !ok1 || !ok2 {
			return 0 // not a permutation of the key's items
		}
		if q == p+1 {
			right++
		}
	}
	if !d.PartialCredit {
		if right == n-1 {
			return 1
		}
		return 0
	}
	return float64(right) / float64(n-1)
}
