// Package grading holds a class's grading rules (M3-T04): its grade
// categories with their weights, and its config (pass mark, final rounding,
// rattrapage rule, release mode). The gradebook (M3-T13) computes with the
// pure functions of this file. Spec: docs/specs/grading.md.
package grading

import (
	"encoding/json"
	"math"
	"slices"
)

// Scale is the scale of every grade: /20.
const Scale = 20

// The rattrapage rules: how a rattrapage grade combines with the exam it
// replaces (M3-T15).
const (
	BestOfTwo    = "best_of_two"    // the better of the two
	ReplaceExam  = "replace_exam"   // the rattrapage, when there is one
	CappedAtPass = "capped_at_pass" // the better of the two, the rattrapage counted up to the pass mark
	AverageOfTwo = "average_of_two" // the mean of the two (UX11-T01s)
)

// RattrapageRules are the rules, in the order the form lists them.
var RattrapageRules = []string{BestOfTwo, ReplaceExam, CappedAtPass, AverageOfTwo}

// Roundings are the steps a grade may be rounded to: 0 is two decimals, the
// default (owner, Round 103); 0.25, 0.5 or 1 are a professor's choice.
var Roundings = []float64{0, 0.25, 0.5, 1}

// Release modes: grades reach students when the professor publishes them, or
// as soon as they exist.
var ReleaseModes = []string{"manual", ReleaseAuto}

// ReleaseAuto is the release mode that publishes columns by itself.
const ReleaseAuto = "auto"

// Config is a class's grading config (classes.grading_config).
type Config struct {
	Scale          int     `json:"scale"`
	PassMark       float64 `json:"pass_mark"`
	RattrapageRule string  `json:"rattrapage_rule"`
	FinalRounding  float64 `json:"final_rounding"`
}

// DefaultConfig is a new class's: pass at 10/20, the better of exam and
// rattrapage, finals rounded to two decimals.
func DefaultConfig() Config {
	return Config{Scale: Scale, PassMark: 10, RattrapageRule: BestOfTwo, FinalRounding: 0}
}

// ParseConfig reads a stored config; anything missing or out of the rules
// takes its default, so an old row never breaks a read.
func ParseConfig(raw []byte) Config {
	c := DefaultConfig()
	var in struct {
		PassMark       *float64 `json:"pass_mark"`
		RattrapageRule *string  `json:"rattrapage_rule"`
		FinalRounding  *float64 `json:"final_rounding"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return c
	}
	if in.PassMark != nil && ValidPassMark(*in.PassMark) {
		c.PassMark = *in.PassMark
	}
	if in.RattrapageRule != nil && slices.Contains(RattrapageRules, *in.RattrapageRule) {
		c.RattrapageRule = *in.RattrapageRule
	}
	if in.FinalRounding != nil && slices.Contains(Roundings, *in.FinalRounding) {
		c.FinalRounding = *in.FinalRounding
	}
	return c
}

// hundredths reports whether f has at most two decimals.
func hundredths(f float64) bool {
	return math.Abs(f*100-math.Round(f*100)) < 1e-6
}

// ValidPassMark: more than 0, at most the scale, two decimals at most.
func ValidPassMark(p float64) bool {
	return !math.IsNaN(p) && p > 0 && p <= Scale && hundredths(p)
}

// MaxWeight bounds a category's weight.
const MaxWeight = 1000

// ValidWeight: a weight is positive (a category that counts for nothing is
// not a category), at most MaxWeight, with two decimals at most. Weights are
// relative: 40 / 60, 2 / 3 or coefficients 1 / 2 / 1 all work.
func ValidWeight(w float64) bool {
	return !math.IsNaN(w) && w > 0 && w <= MaxWeight && hundredths(w)
}

// Shares returns each category's share of the final grade: its weight over
// the sum of the weights of the categories that count, 0 for one that does
// not. counted[i] says whether category i has something to count (the
// gradebook passes false for a category without a counted assessment, so an
// empty category does not pull the grade down); a nil counted counts all.
// The shares of the counted categories sum to 1; with none counted, all are
// 0.
func Shares(weights []float64, counted []bool) []float64 {
	out := make([]float64, len(weights))
	total := 0.0
	in := func(i int) bool { return (counted == nil || (i < len(counted) && counted[i])) && weights[i] > 0 }
	for i, w := range weights {
		if in(i) {
			total += w
		}
	}
	if total == 0 {
		return out
	}
	for i, w := range weights {
		if in(i) {
			out[i] = w / total
		}
	}
	return out
}

// Rattrapage combines a rattrapage grade with the grade of the column it
// replaces (both on 20) by the class's rule: what the column then counts
// for. exam is nil when the student has nothing counted there (no grade
// yet, or excused): the rattrapage then stands alone, still capped by
// capped_at_pass (and taken as it is by average_of_two).
//   - best_of_two: the better of the two;
//   - replace_exam: the rattrapage, even when it is lower;
//   - capped_at_pass: the better of the exam and of the rattrapage counted up
//     to the pass mark;
//   - average_of_two: the mean of the two.
func (c Config) Rattrapage(exam *float64, rattrapage float64) float64 {
	switch c.RattrapageRule {
	case ReplaceExam:
		return rattrapage
	case CappedAtPass:
		rattrapage = math.Min(rattrapage, c.PassMark)
	}
	if exam == nil {
		return rattrapage
	}
	if c.RattrapageRule == AverageOfTwo {
		return (*exam + rattrapage) / 2
	}
	return math.Max(*exam, rattrapage)
}

// RoundFinal rounds a grade by a rounding (Roundings): to the nearest
// multiple of the step, a half going up (9.875 at 0.25 is 10); step 0 is two
// decimals, the default (9.875 is 9.88). The value is first cleaned at the
// millionth, so a mean such as 9.8749999999 from 9.875 rounds as 9.875. A
// class's final grade goes through its rounding, a quiz's score through the
// quiz's (M3-T09).
func RoundFinal(v, step float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return v
	}
	if step <= 0 {
		step = 0.01
	}
	clean := math.Round(v*1e6) / 1e6
	return math.Round(math.Floor(clean/step+0.5+1e-9)*step*100) / 100
}

// Passed reports whether a final grade (after rounding) reaches the pass
// mark.
func (c Config) Passed(final float64) bool {
	return RoundFinal(final, c.FinalRounding) >= c.PassMark-1e-9
}
