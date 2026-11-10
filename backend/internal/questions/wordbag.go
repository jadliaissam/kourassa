package questions

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Bounds of a word-bag question (M3-T03).
const (
	MaxBlanks      = 20
	MaxDistractors = 20
	MaxWordLen     = 60
)

// A professor writes a blank as its right word between double brackets:
// "Le tri [[fusion]] est en O(n [[log]] n)". The stored prompt holds numbered
// markers instead ("[[1]]", "[[2]]"), so it can be shown to a student as it
// is.
var (
	authoredBlank = regexp.MustCompile(`\[\[([^\[\]\n]*)\]\]`)
	storedBlank   = regexp.MustCompile(`\[\[(\d{1,2})\]\]`)
)

// word checks one word of the bag: 1 to MaxWordLen characters on one line.
func word(w string) (string, bool) {
	w = strings.Join(strings.Fields(w), " ")
	return w, w != "" && utf8.RuneCountInString(w) <= MaxWordLen && !invalidText(w, false) && !strings.ContainsAny(w, "[]")
}

// BuildWordBag checks a word-bag question and returns what to store: the
// prompt with numbered markers, the bag and the key. authored is the checked
// prompt (Prompt) with its blanks written as [[word]]. prev is the stored
// data on an update: a word still in the bag keeps its ID (the same text; one
// ID per copy when a word is there several times), a new one gets one from
// newID.
func BuildWordBag(authored string, distractors []string, prev *Data, newID func() string) (string, Data, Key, error) {
	fail := func(code, msg string) (string, Data, Key, error) { return "", Data{}, Key{}, bad(code, msg) }
	var right []string
	invalid := false
	stored := authoredBlank.ReplaceAllStringFunc(authored, func(m string) string {
		w, ok := word(m[2 : len(m)-2])
		if !ok {
			invalid = true
		}
		right = append(right, w)
		return "[[" + strconv.Itoa(len(right)) + "]]"
	})
	if invalid {
		return fail("invalid_blanks", "a blank holds its word: [[word]], 1 to 60 characters")
	}
	if len(right) == 0 || len(right) > MaxBlanks {
		return fail("invalid_blanks", "the prompt has 1 to 20 blanks, each written [[word]]")
	}
	if utf8.RuneCountInString(stored) > MaxPrompt {
		return fail("invalid_prompt", "a prompt of 1 to 20000 characters is required")
	}
	var extra []string
	for _, x := range distractors {
		w, ok := word(x)
		if strings.TrimSpace(x) == "" {
			continue
		}
		if !ok {
			return fail("invalid_distractors", "a distractor has 1 to 60 characters on one line")
		}
		// A distractor that is also a right word would be a second right
		// answer in the bag: refused rather than guessed.
		if slices.Contains(right, w) {
			return fail("invalid_distractors", "a distractor is not one of the blanks' words")
		}
		if !slices.Contains(extra, w) {
			extra = append(extra, w)
		}
	}
	if len(extra) > MaxDistractors {
		return fail("invalid_distractors", "a question has at most 20 distractors")
	}
	// The IDs of the words kept, by text: each stored copy serves once.
	free := map[string][]string{}
	if prev != nil {
		for _, w := range prev.Words {
			free[w.Text] = append(free[w.Text], w.ID)
		}
	}
	take := func(text string) string {
		if ids := free[text]; len(ids) > 0 {
			free[text] = ids[1:]
			return ids[0]
		}
		return newID()
	}
	// The bag in an order that says nothing about which words are right or
	// where they go: by text (an attempt shuffles it again for each student).
	// IDs are given in that order too, never in the order of the blanks: an
	// ID's rank must not tell a word's role (newID should be random besides).
	type entry struct {
		text  string
		blank int // -1: a distractor
	}
	entries := make([]entry, 0, len(right)+len(extra))
	for i, w := range right {
		entries = append(entries, entry{w, i})
	}
	for _, w := range extra {
		entries = append(entries, entry{w, -1})
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return strings.Compare(a.text, b.text) })
	d := Data{Blanks: len(right), Words: make([]Choice, 0, len(entries))}
	k := Key{Blanks: make([]string, len(right))}
	for _, e := range entries {
		id := take(e.text)
		d.Words = append(d.Words, Choice{ID: id, Text: e.text})
		if e.blank >= 0 {
			k.Blanks[e.blank] = id
		}
	}
	return stored, d, k, nil
}

// Authored returns a stored word-bag prompt as its professor wrote it (each
// blank with its right word), and the distractors: the bag's words no blank
// uses.
func Authored(stored string, d Data, k Key) (string, []string) {
	text := map[string]string{}
	for _, w := range d.Words {
		text[w.ID] = w.Text
	}
	prompt := storedBlank.ReplaceAllStringFunc(stored, func(m string) string {
		n, _ := strconv.Atoi(m[2 : len(m)-2])
		if n < 1 || n > len(k.Blanks) {
			return m
		}
		return "[[" + text[k.Blanks[n-1]] + "]]"
	})
	distractors := []string{}
	for _, w := range d.Words {
		if !slices.Contains(k.Blanks, w.ID) {
			distractors = append(distractors, w.Text)
		}
	}
	return prompt, distractors
}

// gradeWordBag is the share of the blanks filled with their word. A blank is
// right when the word put in it reads as its right word: when a word is in
// the bag twice, either copy fits either of its blanks. A copy counts once,
// in the first blank that names it (a bag's word is a single tile).
func gradeWordBag(d Data, k Key, a Answer) float64 {
	if len(k.Blanks) == 0 {
		return 0
	}
	text := map[string]string{}
	for _, w := range d.Words {
		text[w.ID] = w.Text
	}
	used := map[string]bool{}
	right := 0
	for i, want := range k.Blanks {
		if i >= len(a.Blanks) {
			break
		}
		got := a.Blanks[i]
		t, known := text[got]
		if _, keyed := text[want]; !keyed {
			continue
		}
		if got == "" || !known || used[got] {
			continue
		}
		used[got] = true
		if t == text[want] {
			right++
		}
	}
	return float64(right) / float64(len(k.Blanks))
}
