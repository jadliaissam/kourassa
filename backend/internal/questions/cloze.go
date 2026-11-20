package questions

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Bounds of a cloze question (M10-T03a). A typed blank has 1 to MaxAccepted
// answers of 1 to MaxAnswerText characters; a list blank one right option
// and 1 to MaxWrongOptions wrong ones of 1 to MaxOptionLen characters.
const (
	MaxClozeBlanks  = 20
	MaxWrongOptions = 9
	MaxOptionLen    = 100
)

// The kinds of a cloze blank.
const (
	ClozeText = "text" // typed by the student
	ClozeList = "list" // picked from a list
)

// ClozeBlank is a blank as a student may read it (a part of Data): never the
// answers of a typed blank, never which option of a list is right.
type ClozeBlank struct {
	Kind    string   `json:"kind"`
	Options []Choice `json:"options,omitempty"`
}

// ClozeKey is a blank's key: the accepted answers of a typed blank, the right
// option's ID of a list blank.
type ClozeKey struct {
	Accepted []string `json:"accepted,omitempty"`
	Correct  string   `json:"correct,omitempty"`
}

// AuthoredBlank is a blank as the professor reads it back (the form's
// summary): kind and accepted answers, or the options with the right one
// marked.
type AuthoredBlank struct {
	Kind     string           `json:"kind"`
	Accepted []string         `json:"accepted,omitempty"`
	Options  []AuthoredOption `json:"options,omitempty"`
}

// AuthoredOption is an option of a list blank as the professor reads it.
type AuthoredOption struct {
	Text    string `json:"text"`
	Correct bool   `json:"correct"`
}

// segment is a part of a prompt: some text, or the inside of a {{…}} blank.
type segment struct {
	text  string
	blank bool
}

// segments cuts a prompt at its {{…}} blanks. A backslash escapes the
// character after it when that is "{" or a backslash ("\{\{x}}" is text, the
// way Markdown reads it). A blank ends at the first "}}" of its line; a "{{"
// with none is malformed (false). The word bag's [[…]] is plain text here.
func segments(s string) ([]segment, bool) {
	var out []segment
	start := 0
	for i := 0; i < len(s); {
		switch {
		case s[i] == '\\' && i+1 < len(s) && (s[i+1] == '{' || s[i+1] == '\\'):
			i += 2
		case strings.HasPrefix(s[i:], "{{"):
			rest := s[i+2:]
			end := strings.Index(rest, "}}")
			if nl := strings.IndexByte(rest, '\n'); end < 0 || (nl >= 0 && nl < end) {
				return nil, false
			}
			if i > start {
				out = append(out, segment{text: s[start:i]})
			}
			out = append(out, segment{text: rest[:end], blank: true})
			i += 2 + end + 2
			start = i
		default:
			i++
		}
	}
	if start < len(s) {
		out = append(out, segment{text: s[start:]})
	}
	return out, true
}

// collapse trims a text and collapses its inner spaces.
func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// parsedBlank is a blank as written, checked.
type parsedBlank struct {
	typed  []string // a typed blank's accepted answers
	right  string   // a list blank's right option
	wrong  []string // and its wrong ones
	isList bool
}

// parseBlank checks the inside of one blank: "a" or "a|b" (typed),
// "right|~wrong|~wrong" (a list). Errors: invalid_blanks for the shape,
// invalid_answer for a bad accepted answer of a typed blank.
func parseBlank(body string) (parsedBlank, error) {
	var pb parsedBlank
	malformed := bad("invalid_blanks", "a blank is {{answer}}, {{answer|other answer}} or {{right|~wrong|~wrong}}: one line, no { or }, an empty part is not allowed")
	if invalidText(body, false) || strings.ContainsAny(body, "{}") {
		return pb, malformed
	}
	parts := strings.Split(body, "|")
	for i, p := range parts {
		parts[i] = collapse(p)
		if parts[i] == "" {
			return pb, malformed
		}
		if strings.HasPrefix(parts[i], "~") {
			pb.isList = true
		}
	}
	if !pb.isList {
		seen := map[string]bool{}
		for _, a := range parts {
			n := Normalize(a)
			if utf8.RuneCountInString(a) > MaxAnswerText || n == "" {
				return pb, bad("invalid_answer", "an accepted answer has 1 to 200 characters on one line")
			}
			if !seen[n] { // two spellings that compare equal are one answer
				seen[n] = true
				pb.typed = append(pb.typed, a)
			}
		}
		if len(pb.typed) > MaxAccepted {
			return pb, bad("invalid_answer", "a typed blank has 1 to 10 answers")
		}
		return pb, nil
	}
	seen := map[string]bool{}
	for _, p := range parts {
		wrong := strings.HasPrefix(p, "~")
		if wrong {
			p = collapse(p[1:])
		}
		n := Normalize(p)
		if p == "" || n == "" || utf8.RuneCountInString(p) > MaxOptionLen || seen[n] {
			return pb, bad("invalid_blanks", "the options of a list have 1 to 100 characters and none twice")
		}
		seen[n] = true
		switch {
		case wrong:
			pb.wrong = append(pb.wrong, p)
		case pb.right != "":
			return pb, bad("invalid_blanks", "a list has exactly one right option (the others start with ~)")
		default:
			pb.right = p
		}
	}
	if pb.right == "" || len(pb.wrong) < 1 || len(pb.wrong) > MaxWrongOptions {
		return pb, bad("invalid_blanks", "a list has one right option and 1 to 9 wrong ones (~wrong)")
	}
	return pb, nil
}

// BuildCloze checks a cloze question and returns what to store: the prompt
// with numbered markers ({{1}} … {{n}}, so it can go to a student as it is),
// the blanks and the key. authored is the checked prompt (Prompt) with its
// blanks written in place. prev is the stored data on an update: a list
// option still there keeps its ID (by text, one ID per copy), a new one gets
// one from newID. Options are stored ordered by text, an order that says
// nothing about which is right.
func BuildCloze(authored string, partialCredit bool, prev *Data, newID func() string) (string, Data, Key, error) {
	fail := func(err error) (string, Data, Key, error) { return "", Data{}, Key{}, err }
	segs, ok := segments(authored)
	if !ok {
		return fail(bad("invalid_blanks", "a blank starts with {{ and ends with }} on the same line (write \\{\\{ for the text)"))
	}
	free := map[string][]string{}
	if prev != nil {
		for _, b := range prev.Cloze {
			for _, o := range b.Options {
				free[o.Text] = append(free[o.Text], o.ID)
			}
		}
	}
	take := func(text string) string {
		if ids := free[text]; len(ids) > 0 {
			free[text] = ids[1:]
			return ids[0]
		}
		return newID()
	}
	var stored strings.Builder
	d := Data{PartialCredit: partialCredit}
	var k Key
	for _, sg := range segs {
		if !sg.blank {
			stored.WriteString(sg.text)
			continue
		}
		if len(d.Cloze) == MaxClozeBlanks {
			return fail(bad("invalid_blanks", "the prompt has 1 to 20 blanks"))
		}
		pb, err := parseBlank(sg.text)
		if err != nil {
			return fail(err)
		}
		stored.WriteString("{{" + strconv.Itoa(len(d.Cloze)+1) + "}}")
		if !pb.isList {
			d.Cloze = append(d.Cloze, ClozeBlank{Kind: ClozeText})
			k.Cloze = append(k.Cloze, ClozeKey{Accepted: pb.typed})
			continue
		}
		opts := make([]Choice, 0, 1+len(pb.wrong))
		for _, t := range append([]string{pb.right}, pb.wrong...) {
			opts = append(opts, Choice{Text: t})
		}
		slices.SortFunc(opts, func(a, b Choice) int { return strings.Compare(a.Text, b.Text) })
		correct := ""
		for i := range opts {
			opts[i].ID = take(opts[i].Text)
			if opts[i].Text == pb.right {
				correct = opts[i].ID
			}
		}
		d.Cloze = append(d.Cloze, ClozeBlank{Kind: ClozeList, Options: opts})
		k.Cloze = append(k.Cloze, ClozeKey{Correct: correct})
	}
	if len(d.Cloze) == 0 {
		return fail(bad("invalid_blanks", "the prompt has 1 to 20 blanks"))
	}
	if utf8.RuneCountInString(stored.String()) > MaxPrompt {
		return fail(bad("invalid_prompt", "a prompt of 1 to 20000 characters is required"))
	}
	return stored.String(), d, k, nil
}

// AuthoredCloze returns a stored cloze prompt as its professor wrote it
// (each marker replaced by its blank), and a summary of the blanks for the
// form. A list's right option comes first, then the wrong ones.
func AuthoredCloze(stored string, d Data, k Key) (string, []AuthoredBlank) {
	blanks := make([]AuthoredBlank, 0, len(d.Cloze))
	written := make([]string, 0, len(d.Cloze))
	for i, b := range d.Cloze {
		if i >= len(k.Cloze) {
			break
		}
		ab := AuthoredBlank{Kind: b.Kind}
		if b.Kind == ClozeList {
			var right, wrong []AuthoredOption
			for _, o := range b.Options {
				if o.ID == k.Cloze[i].Correct {
					right = append(right, AuthoredOption{Text: o.Text, Correct: true})
				} else {
					wrong = append(wrong, AuthoredOption{Text: o.Text})
				}
			}
			ab.Options = append(right, wrong...)
			parts := make([]string, 0, len(ab.Options))
			for _, o := range ab.Options {
				if o.Correct {
					parts = append(parts, o.Text)
				} else {
					parts = append(parts, "~"+o.Text)
				}
			}
			written = append(written, strings.Join(parts, "|"))
		} else {
			ab.Accepted = k.Cloze[i].Accepted
			written = append(written, strings.Join(k.Cloze[i].Accepted, "|"))
		}
		blanks = append(blanks, ab)
	}
	segs, ok := segments(stored)
	if !ok {
		return stored, blanks
	}
	var out strings.Builder
	for _, sg := range segs {
		if !sg.blank {
			out.WriteString(sg.text)
			continue
		}
		if n, err := strconv.Atoi(sg.text); err == nil && n >= 1 && n <= len(written) {
			out.WriteString("{{" + written[n-1] + "}}")
		} else {
			out.WriteString("{{" + sg.text + "}}")
		}
	}
	return out.String(), blanks
}

// gradeCloze is the share of the blanks answered right (all or nothing
// without partial credit). A typed blank is right when its text, normalized
// (Normalize), equals an accepted answer normalized; a list blank when the
// option's ID is the right one of that very blank (another blank's option is
// wrong). An empty blank is wrong.
func gradeCloze(d Data, k Key, a Answer) float64 {
	n := len(k.Cloze)
	if n == 0 || len(d.Cloze) != n {
		return 0
	}
	right := 0
	for i, kb := range k.Cloze {
		if i >= len(a.Cloze) {
			break
		}
		got := a.Cloze[i]
		if d.Cloze[i].Kind == ClozeList {
			if got != "" && got == kb.Correct && slices.ContainsFunc(d.Cloze[i].Options, func(o Choice) bool { return o.ID == got }) {
				right++
			}
			continue
		}
		if ng := Normalize(got); ng != "" && slices.ContainsFunc(kb.Accepted, func(x string) bool { return Normalize(x) == ng }) {
			right++
		}
	}
	if !d.PartialCredit {
		if right == n {
			return 1
		}
		return 0
	}
	return float64(right) / float64(n)
}
