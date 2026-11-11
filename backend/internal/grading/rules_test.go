package grading_test

import (
	"math"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/grading"
)

// TestShares is M3-T04's acceptance check: weights are positive and
// normalized over the categories that count.
func TestShares(t *testing.T) {
	for name, tc := range map[string]struct {
		weights []float64
		counted []bool
		want    []float64
	}{
		"percentages":                   {[]float64{40, 60}, nil, []float64{0.4, 0.6}},
		"coefficients":                  {[]float64{1, 2, 1}, nil, []float64{0.25, 0.5, 0.25}},
		"not summing to 100":            {[]float64{30, 30}, nil, []float64{0.5, 0.5}},
		"one category":                  {[]float64{7}, nil, []float64{1}},
		"an empty category is left out": {[]float64{20, 30, 50}, []bool{true, false, true}, []float64{2.0 / 7, 0, 5.0 / 7}},
		"only one counts":               {[]float64{20, 30, 50}, []bool{false, true, false}, []float64{0, 1, 0}},
		"none counts":                   {[]float64{20, 30}, []bool{false, false}, []float64{0, 0}},
		"a short counted list":          {[]float64{1, 1, 2}, []bool{true}, []float64{1, 0, 0}},
		"decimals":                      {[]float64{0.5, 1.5}, nil, []float64{0.25, 0.75}},
		"no category":                   {nil, nil, []float64{}},
	} {
		got := grading.Shares(tc.weights, tc.counted)
		if len(got) != len(tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
			continue
		}
		sum := 0.0
		for i := range got {
			if math.Abs(got[i]-tc.want[i]) > 1e-12 {
				t.Errorf("%s: %v, want %v", name, got, tc.want)
				break
			}
			sum += got[i]
		}
		if sum != 0 && math.Abs(sum-1) > 1e-12 {
			t.Errorf("%s: the shares sum to %v", name, sum)
		}
	}
	for w, want := range map[float64]bool{1: true, 0.01: true, 40: true, 1000: true, 2.5: true, 0: false, -1: false, 1000.01: false, 0.001: false, 33.333: false, math.NaN(): false, math.Inf(1): false} {
		if got := grading.ValidWeight(w); got != want {
			t.Errorf("ValidWeight(%v) = %v", w, got)
		}
	}
}

func TestRoundFinal(t *testing.T) {
	for _, tc := range []struct{ v, step, want float64 }{
		{9.874, 0.25, 9.75}, {9.875, 0.25, 10}, {9.876, 0.25, 10}, {9.8749999999, 0.25, 10}, {9.99, 0.25, 10}, {10.12, 0.25, 10}, {10.125, 0.25, 10.25},
		{9.74, 0.5, 9.5}, {9.75, 0.5, 10}, {11.2, 0.5, 11}, {11.25, 0.5, 11.5},
		{9.49, 1, 9}, {9.5, 1, 10}, {19.5, 1, 20}, {0.4, 1, 0},
		// Step 0: two decimals, the default.
		{9.8749, 0, 9.87}, {9.875, 0, 9.88}, {13.333333, 0, 13.33}, {9.995, 0, 10}, {9.994, 0, 9.99}, {0.005, 0, 0.01},
		{0, 0.25, 0}, {20, 0.25, 20}, {19.99, 0.25, 20},
	} {
		if got := grading.RoundFinal(tc.v, tc.step); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("RoundFinal(%v, %v) = %v, want %v", tc.v, tc.step, got, tc.want)
		}
	}
	c := grading.DefaultConfig()
	// The default: two decimals.
	for v, want := range map[float64]bool{10: true, 9.995: true, 9.994: false, 9.875: false, 9.99: false, 0: false, 20: true} {
		if got := c.Passed(v); got != want {
			t.Errorf("Passed(%v) = %v", v, got)
		}
	}
	// A professor's quarter: 9.875 is 10.
	quarter := grading.Config{PassMark: 10, FinalRounding: 0.25}
	if !quarter.Passed(9.875) || quarter.Passed(9.874) {
		t.Error("at 0.25, 9.875 passes and 9.874 fails")
	}
}

func TestParseConfig(t *testing.T) {
	def := grading.DefaultConfig()
	if def != (grading.Config{Scale: 20, PassMark: 10, RattrapageRule: "best_of_two", FinalRounding: 0}) {
		t.Fatalf("default: %+v", def)
	}
	for raw, want := range map[string]grading.Config{
		`{"scale": 20, "pass_mark": 10, "rattrapage_rule": "best_of_two", "final_rounding": 0}`: def,
		`{"pass_mark": 10, "rattrapage_rule": "best_of_two", "final_rounding": 0.25}`:           {Scale: 20, PassMark: 10, RattrapageRule: "best_of_two", FinalRounding: 0.25},
		`{}`:       def,
		`not json`: def,
		`null`:     def,
		`{"pass_mark": 12, "rattrapage_rule": "capped_at_pass", "final_rounding": 0}`:          {Scale: 20, PassMark: 12, RattrapageRule: "capped_at_pass", FinalRounding: 0},
		`{"pass_mark": 25, "rattrapage_rule": "average", "final_rounding": 0.1, "scale": 100}`: def,
		`{"pass_mark": "ten"}`: def,
	} {
		if got := grading.ParseConfig([]byte(raw)); got != want {
			t.Errorf("ParseConfig(%s) = %+v, want %+v", raw, got, want)
		}
	}
	for p, want := range map[float64]bool{10: true, 12.5: true, 20: true, 0.01: true, 0: false, 20.01: false, -5: false, 10.005: false} {
		if got := grading.ValidPassMark(p); got != want {
			t.Errorf("ValidPassMark(%v) = %v", p, got)
		}
	}
}
