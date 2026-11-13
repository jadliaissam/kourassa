package grading

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// TestLabDue (M4-T07): a lab's column counts its empty cells as 0 from the
// lab's end, mapped onto the manual column's date.
func TestLabDue(t *testing.T) {
	base := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	at := func(h int) *time.Time { x := base.Add(time.Duration(h) * time.Hour); return &x }
	str := func(v string) *string { return &v }
	lab := uuid.New()
	for _, tc := range []struct {
		name string
		row  dbq.GradebookColumnsRow
		want *time.Time
	}{
		{"a draft: never", dbq.GradebookColumnsRow{LabState: str("draft"), LabKind: str("normal"), LabClosesAt: at(-5)}, nil},
		{"an open normal lab: its due date", dbq.GradebookColumnsRow{LabState: str("open"), LabKind: str("normal"), LabClosesAt: at(3)}, at(3)},
		{"an open normal lab without one: never", dbq.GradebookColumnsRow{LabState: str("open"), LabKind: str("normal")}, nil},
		{"an open live lab: its open session's end", dbq.GradebookColumnsRow{LabState: str("open"), LabKind: str("live"), SessionStatus: str("open"), SessionEndsAt: at(2)}, at(2)},
		{"an open live lab of a planned session: never", dbq.GradebookColumnsRow{LabState: str("open"), LabKind: str("live"), SessionStatus: str("planned"), SessionEndsAt: at(-2)}, nil},
		{"a closed lab: its close", dbq.GradebookColumnsRow{LabState: str("closed"), LabKind: str("normal"), LabClosedAt: at(-1)}, at(-1)},
		{"a lab closed early: its close, not its due date", dbq.GradebookColumnsRow{LabState: str("closed"), LabKind: str("normal"), LabClosesAt: at(5), LabClosedAt: at(-1)}, at(-1)},
		{"a lab closed by the sweeper: its due date", dbq.GradebookColumnsRow{LabState: str("closed"), LabKind: str("normal"), LabClosesAt: at(-2), LabClosedAt: at(-1)}, at(-2)},
		{"a closed live lab: its close", dbq.GradebookColumnsRow{LabState: str("closed"), LabKind: str("live"), SessionStatus: str("closed"), SessionEndsAt: at(1), LabClosedAt: at(-1)}, at(-1)},
		{"the lab gone: the column's own date", dbq.GradebookColumnsRow{ClosesAt: at(4)}, at(4)},
	} {
		tc.row.LabID = &lab
		got := labDue(tc.row)
		if (got == nil) != (tc.want == nil) || (got != nil && !got.Equal(*tc.want)) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
