package calendar

// Student presentations (PR-T01s, docs/specs/presentations.md): a dated
// presentation that is not cancelled or excused, to its active assignees
// and the class's professor. Start is its date, End its date plus its
// duration (a point without one), Status its status, the room in
// Presentation.

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// PresentationKind is a student presentation (PR-T01s).
const PresentationKind = "presentation"

// PresentationInfo is a presentation's room ("" when none).
type PresentationInfo struct {
	Room string `json:"room"`
}

// maxPresentationMinutes is the longest duration (the professor's read
// scans from this far before the window).
const maxPresentationMinutes = 600

func presentationItem(id uuid.UUID, title string, start time.Time, minutes *int16, room *string, status string, class uuid.UUID, classTitle, tz string) Item {
	x := Item{Kind: PresentationKind, ID: id, ClassID: idPtr(class), ClassTitle: classTitle, Title: title, Start: start, Status: status,
		TimeZone: tz, Presentation: &PresentationInfo{}}
	if minutes != nil {
		x.End = ptr(start.Add(time.Duration(*minutes) * time.Minute))
	}
	if room != nil {
		x.Presentation.Room = *room
	}
	return x
}

func studentPresentations(ctx context.Context, q *dbq.Queries, org, account uuid.UUID, w Window) ([]Item, error) {
	rows, err := q.StudentCalendarPresentations(ctx, dbq.StudentCalendarPresentationsParams{OrgID: org, AccountID: account, FromAt: w.From, ToAt: w.To})
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(rows))
	for _, x := range rows {
		items = append(items, presentationItem(x.ID, x.Title, x.StartsAt, x.DurationMinutes, x.Room, x.Status, x.ClassID, x.ClassTitle, x.Timezone))
	}
	return items, nil
}

func professorPresentations(ctx context.Context, q *dbq.Queries, org, account uuid.UUID, w Window) ([]Item, error) {
	rows, err := q.ProfessorCalendarPresentations(ctx, dbq.ProfessorCalendarPresentationsParams{OrgID: org, AccountID: account,
		ScanFrom: w.From.Add(-maxPresentationMinutes * time.Minute), FromAt: w.From, ToAt: w.To})
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(rows))
	for _, x := range rows {
		items = append(items, presentationItem(x.ID, x.Title, x.StartsAt, x.DurationMinutes, x.Room, x.Status, x.ClassID, x.ClassTitle, x.Timezone))
	}
	return items, nil
}
