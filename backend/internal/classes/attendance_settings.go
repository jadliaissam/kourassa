package classes

import (
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// setAttendance answers PUT /app/classes/{id}/attendance-settings
// {attendance_auto_open}: {class} (UX5-T01s). The switch is required and is
// true or false (null and other types are 400 invalid_settings). The owner's
// class only (another's 404), refused on a read-only class (409
// class_read_only) and under impersonation (403, authz). A save that changes
// nothing writes nothing; a change is audited class.attendance_settings_changed
// {attendance_auto_open}. Spec: docs/specs/attendance.md ("Automation").
func (s *Service) setAttendance(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := classID(r)
	if err != nil {
		return err
	}
	var in struct {
		AutoOpen json.RawMessage `json:"attendance_auto_open"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	bad := httpx.BadRequest("invalid_settings", "attendance_auto_open is true or false")
	var on bool
	if len(in.AutoOpen) == 0 || json.Unmarshal(in.AutoOpen, &on) != nil || string(in.AutoOpen) == "null" {
		return bad
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	if c.AttendanceAutoOpen != on {
		if c, err = q.SetClassAttendanceAutoOpen(ctx, dbq.SetClassAttendanceAutoOpenParams{AttendanceAutoOpen: on, ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "class.attendance_settings_changed", "class", id, map[string]any{"attendance_auto_open": on}); err != nil {
			return err
		}
	}
	course, semester, err := names(ctx, q, a, c)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"class": s.view(c, course, semester)})
}
