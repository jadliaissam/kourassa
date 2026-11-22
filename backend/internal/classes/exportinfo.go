package classes

import (
	"context"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// ExportInfo is what an export's file name needs besides the class title:
// the class's semester label followed by its academic year's label ("S1 2026-2027") and the org's time zone.
type ExportInfo struct {
	Semester string
	Zone     *time.Location
}

// LoadExportInfo reads them with three primary-key lookups (semesters, academic years and orgs,
// both under the caller's transaction, so under the same RLS settings). An
// unknown zone name falls back to UTC.
func LoadExportInfo(ctx context.Context, q *dbq.Queries, c dbq.Class) (ExportInfo, error) {
	sem, err := q.GetSemesterInOrg(ctx, dbq.GetSemesterInOrgParams{ID: c.SemesterID, OrgID: c.OrgID})
	if err != nil {
		return ExportInfo{}, err
	}
	year, err := q.GetAcademicYearInOrg(ctx, dbq.GetAcademicYearInOrgParams{ID: sem.YearID, OrgID: c.OrgID})
	if err != nil {
		return ExportInfo{}, err
	}
	org, err := q.GetOrg(ctx, c.OrgID)
	if err != nil {
		return ExportInfo{}, err
	}
	zone, err := time.LoadLocation(org.Timezone)
	if err != nil {
		zone = time.UTC
	}
	return ExportInfo{Semester: sem.Label + " " + year.Label, Zone: zone}, nil
}
