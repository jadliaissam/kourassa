package datarights

import (
	"encoding/json"
	"testing"
)

// TestClozeAnswerCell (M10-T03a): a cloze answer is stored as a JSON array
// of strings, so its cell in answers.csv starts with "[" whatever the
// student typed: a typed "=1+1" or "@x" stays inside a JSON string and is
// never read as a formula.
func TestClozeAnswerCell(t *testing.T) {
	raw, err := json.Marshal([]string{"=1+1", "@SUM(A1)", "-2", "+3", ""})
	if err != nil {
		t.Fatal(err)
	}
	if got := cell(string(raw)); got != string(raw) || got[0] != '[' {
		t.Errorf("cell: %q", got)
	}
}
