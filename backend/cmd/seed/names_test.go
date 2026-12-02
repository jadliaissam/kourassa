package main

import (
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/names"
)

// TestSeedNames: the seeded names pass the rules a person's own entry
// passes, and each Latin name has its Arabic form.
func TestSeedNames(t *testing.T) {
	for _, l := range [][2][]string{{firstNames, firstNamesAr}, {lastNames, lastNamesAr}} {
		if len(l[0]) != len(l[1]) {
			t.Fatalf("%d Latin names, %d Arabic", len(l[0]), len(l[1]))
		}
		for i := range l[0] {
			if got, err := names.Latin(l[0][i]); err != nil || got != l[0][i] {
				t.Errorf("Latin %q: %q %v", l[0][i], got, err)
			}
			if got, err := names.Arabic(l[1][i]); err != nil || got == nil || *got != l[1][i] {
				t.Errorf("Arabic %q: %v", l[1][i], err)
			}
		}
	}
}

// TestSeedProfessorName: the professor's Arabic name passes the rules too.
func TestSeedProfessorName(t *testing.T) {
	if got, err := names.Arabic(seedProfNadiaAr); err != nil || got == nil || *got != seedProfNadiaAr {
		t.Errorf("Arabic %q: %v", seedProfNadiaAr, err)
	}
}
