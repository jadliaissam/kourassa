package labs

// Lab stats (UX10-T01s): the list's progress per lab (one read for the
// whole list, LabListProgress) and the grid's stats (computed from the
// grid's own rows: its students, its cells and the lab's exercises): who
// started, finished or answered nothing, per exercise the answers, those
// with several versions and, in a live lab, the median time to a first
// answer, and the hardest exercise. Spec: docs/specs/labs.md (Lab stats).

import (
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// Progress is a lab's students' progress, over the students expected to
// answer (the grid's rows) and the exercises open to answering (every
// exercise of a normal lab, the released ones of a live lab):
//   - Finished: answered every one of them (at least one open);
//   - InProgress: answered some, not all;
//   - Started: Finished + InProgress; NotStarted: Students - Started.
type Progress struct {
	Students   int `json:"students"`
	Exercises  int `json:"exercises"`
	Started    int `json:"started"`
	Finished   int `json:"finished"`
	InProgress int `json:"in_progress"`
	NotStarted int `json:"not_started"`
}

func progress(students, exercises, finished, inProgress int) Progress {
	started := finished + inProgress
	return Progress{Students: students, Exercises: exercises, Started: started, Finished: finished,
		InProgress: inProgress, NotStarted: max(0, students-started)}
}

// ExerciseStats is one exercise's numbers over the listed students.
//   - Answers: students with an answer; Revised: of them, with more than one
//     version (rev > 1).
//   - MedianSeconds: a live lab's median time from the exercise's start
//     (its release, or the lab's opening to students when later) to each
//     answer's first save; null for a normal lab and without answers.
type ExerciseStats struct {
	ExerciseID    uuid.UUID `json:"exercise_id"`
	Open          bool      `json:"open"`
	Answers       int       `json:"answers"`
	Revised       int       `json:"revised"`
	MedianSeconds *int64    `json:"median_seconds"`
}

// Stats are the grid's numbers: the progress, each exercise in the lab's
// order, and the hardest one (null: no signal).
type Stats struct {
	Progress
	PerExercise []ExerciseStats `json:"per_exercise"`
	Hardest     *uuid.UUID      `json:"hardest"`
}

// ListItem is a lab of the class's list with its grade (M4-T07's column;
// null: not graded) and its progress (null for a draft).
type ListItem struct {
	Summary
	Grade    *Grade    `json:"grade"`
	Progress *Progress `json:"progress"`
}

// median is the median of xs in whole seconds (an even count: the mean of
// the two middle values, rounded down); nil without values.
func median(xs []int64) *int64 {
	if len(xs) == 0 {
		return nil
	}
	s := slices.Clone(xs)
	slices.Sort(s)
	m := s[len(s)/2]
	if len(s)%2 == 0 {
		a, b := s[len(s)/2-1], s[len(s)/2]
		m = a + (b-a)/2
	}
	return &m
}

// gridStats computes the grid's stats from its rows: the listed students,
// the lab's answers (anyone's: a student no longer listed is not counted)
// and its exercises. seen is when the lab's students first saw it open
// (labs.opened_notified_at; nil: unknown).
func gridStats(kind string, seen *time.Time, students []dbq.LabStudentsRow, rows []dbq.LabSubmissionsRow, ex []dbq.ListLabExercisesRow) Stats {
	listed := make(map[uuid.UUID]bool, len(students))
	for _, x := range students {
		listed[x.MemberID] = true
	}
	open := make(map[uuid.UUID]bool, len(ex))
	start := make(map[uuid.UUID]time.Time, len(ex))
	nOpen := 0
	for _, e := range ex {
		if kind == Normal || e.ReleasedAt != nil {
			open[e.ID] = true
			nOpen++
		}
		if kind == Live && e.ReleasedAt != nil {
			t := *e.ReleasedAt
			if seen != nil && seen.After(t) {
				t = *seen
			}
			start[e.ID] = t
		}
	}
	answered := map[uuid.UUID]int{}
	per := map[uuid.UUID]*ExerciseStats{}
	times := map[uuid.UUID][]int64{}
	for _, e := range ex {
		per[e.ID] = &ExerciseStats{ExerciseID: e.ID, Open: open[e.ID]}
	}
	for _, x := range rows {
		st := per[x.ExerciseID]
		if !listed[x.MemberID] || st == nil {
			continue
		}
		st.Answers++
		if x.Rev > 1 {
			st.Revised++
		}
		if open[x.ExerciseID] {
			answered[x.MemberID]++
		}
		if t, ok := start[x.ExerciseID]; ok {
			times[x.ExerciseID] = append(times[x.ExerciseID], max(0, int64(x.CreatedAt.Sub(t)/time.Second)))
		}
	}
	finished, inProgress := 0, 0
	for _, n := range answered {
		if n >= nOpen {
			finished++
		} else {
			inProgress++
		}
	}
	out := Stats{Progress: progress(len(students), nOpen, finished, inProgress), PerExercise: make([]ExerciseStats, 0, len(ex))}
	for _, e := range ex {
		st := per[e.ID]
		st.MedianSeconds = median(times[e.ID])
		out.PerExercise = append(out.PerExercise, *st)
	}
	out.Hardest = hardest(out.PerExercise, out.Started)
	return out
}

// hardest is the open exercise with the fewest answers (the earliest in the
// lab's order on a tie), when there is a signal: at least two open
// exercises, a student who started, and not every open exercise with the
// same count.
func hardest(per []ExerciseStats, started int) *uuid.UUID {
	if started == 0 {
		return nil
	}
	var best *ExerciseStats
	n, same := 0, true
	for i := range per {
		x := &per[i]
		if !x.Open {
			continue
		}
		n++
		if best == nil {
			best = x
			continue
		}
		if x.Answers != best.Answers {
			same = false
		}
		if x.Answers < best.Answers {
			best = x
		}
	}
	if n < 2 || same {
		return nil
	}
	id := best.ExerciseID
	return &id
}
