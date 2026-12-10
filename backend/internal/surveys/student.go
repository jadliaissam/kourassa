package surveys

// The students' routes: under /app/me/classes/{id}/surveys, the surveys
// open now to the caller as an active member of the class they target
// (access signin or both; 404 otherwise: a draft, closed or other class's
// survey, a class they left, a group they are not in). Writes refuse a
// read-only class (409 class_read_only).

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Draft is a student's saved draft.
type Draft struct {
	Answers   map[string]json.RawMessage `json:"answers"`
	UpdatedAt time.Time                  `json:"updated_at"`
}

// MyResponse is one of an identified student's submitted responses.
type MyResponse struct {
	ID          uuid.UUID                  `json:"id"`
	SubmittedAt time.Time                  `json:"submitted_at"`
	UpdatedAt   time.Time                  `json:"updated_at"`
	Editable    bool                       `json:"editable"`
	Answers     map[string]json.RawMessage `json:"answers"`
}

// StudentSurvey is a survey as a student reads it.
type StudentSurvey struct {
	ID            uuid.UUID  `json:"id"`
	ClassID       uuid.UUID  `json:"class_id"`
	Title         string     `json:"title"`
	Description   string     `json:"description"`
	ThanksMessage string     `json:"thanks_message"`
	ClosesAt      *time.Time `json:"closes_at"`
	Timezone      string     `json:"timezone"`
	// Anonymous: the response keeps no link to the student (told before
	// the first question).
	Anonymous    bool  `json:"anonymous"`
	MaxResponses int16 `json:"max_responses"`
	AllowEdit    bool  `json:"allow_edit"`
	AllowDraft   bool  `json:"allow_draft"`
	// Submitted counts the caller's responses; CanSubmit: below the cap.
	Submitted int16        `json:"submitted"`
	CanSubmit bool         `json:"can_submit"`
	HasDraft  bool         `json:"has_draft"`
	Form      *Form        `json:"form,omitempty"`
	Draft     *Draft       `json:"draft,omitempty"`
	Responses []MyResponse `json:"responses,omitempty"`
}

func studentView(x dbq.MySurveysRow, tz string) StudentSurvey {
	sv := x.Survey
	return StudentSurvey{ID: sv.ID, ClassID: *sv.ClassID, Title: sv.Title, Description: sv.Description, ThanksMessage: sv.ThanksMessage,
		ClosesAt: sv.ClosesAt, Timezone: tz, Anonymous: sv.Anonymous, MaxResponses: sv.MaxResponses, AllowEdit: sv.AllowEdit,
		AllowDraft: sv.AllowDraft, Submitted: x.Submitted, CanSubmit: x.Submitted < sv.MaxResponses, HasDraft: x.HasDraft}
}

// mine answers GET /app/me/classes/{id}/surveys: {surveys} open to the
// caller (an empty list in a class they are not an active member of).
func (s *Service) mine(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	xs, err := q.MySurveys(ctx, dbq.MySurveysParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if err != nil {
		return err
	}
	_, o, err := orgClock(ctx, q, a.ActiveOrgID)
	if err != nil {
		return err
	}
	out := make([]StudentSurvey, 0, len(xs))
	for _, x := range xs {
		out = append(out, studentView(x, o.Timezone))
	}
	return httpx.JSON(w, http.StatusOK, map[string][]StudentSurvey{"surveys": out})
}

// myAnswer writes the student's view of one survey: its form, their draft
// and, identified, their responses.
func (s *Service) myAnswer(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, sid uuid.UUID, status int) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	xs, err := q.MySurveys(ctx, dbq.MySurveysParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID, ID: &sid})
	if err != nil {
		return err
	}
	if len(xs) == 0 {
		return httpx.NotFound("not_found")
	}
	x := xs[0]
	_, o, err := orgClock(ctx, q, a.ActiveOrgID)
	if err != nil {
		return err
	}
	cf, err := loadForm(ctx, q, a.ActiveOrgID, sid)
	if err != nil {
		return err
	}
	v := studentView(x, o.Timezone)
	f := cf.api()
	v.Form = &f
	if x.HasDraft {
		d, err := q.MyDraft(ctx, dbq.MyDraftParams{SurveyID: sid, MemberID: x.MemberID, OrgID: a.ActiveOrgID})
		if err != nil {
			return noRows(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(d.Answers, &m); err != nil {
			return err
		}
		// Keys the form no longer has are left out.
		for k := range m {
			if cf.byKey[k] == nil {
				delete(m, k)
			}
		}
		v.Draft = &Draft{Answers: m, UpdatedAt: d.UpdatedAt}
	}
	if !x.Survey.Anonymous {
		if v.Responses, err = myResponses(ctx, q, cf, x.Survey, x.MemberID); err != nil {
			return err
		}
	}
	return httpx.JSON(w, status, map[string]StudentSurvey{"survey": v})
}

// myResponses reads an identified student's responses with their answers
// (two statements).
func myResponses(ctx context.Context, q *dbq.Queries, cf *compiled, sv dbq.Survey, member uuid.UUID) ([]MyResponse, error) {
	rs, err := q.MyResponses(ctx, dbq.MyResponsesParams{SurveyID: sv.ID, MemberID: &member, OrgID: sv.OrgID})
	if err != nil || len(rs) == 0 {
		return []MyResponse{}, err
	}
	ids := make([]uuid.UUID, len(rs))
	for i, x := range rs {
		ids[i] = x.ID
	}
	as, err := q.SurveyAnswers(ctx, dbq.SurveyAnswersParams{ResponseIds: ids, SurveyID: sv.ID, OrgID: sv.OrgID})
	if err != nil {
		return nil, err
	}
	by := answersOf(cf, as)
	out := make([]MyResponse, 0, len(rs))
	for _, x := range rs {
		m := by[x.ID]
		if m == nil {
			m = map[string]json.RawMessage{}
		}
		out = append(out, MyResponse{ID: x.ID, SubmittedAt: x.SubmittedAt, UpdatedAt: x.UpdatedAt, Editable: sv.AllowEdit, Answers: m})
	}
	return out, nil
}

// myOne answers GET /app/me/classes/{id}/surveys/{sid}: {survey}.
func (s *Service) myOne(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	sid, err := pathID(r, "sid")
	if err != nil {
		return err
	}
	return s.myAnswer(w, r, a, q, sid, http.StatusOK)
}

// myContext loads the caller's open survey of the path for a write, locked
// until the commit (exclusive for a submit or an edit, shared for a draft),
// and refuses a read-only class.
func myContext(r *http.Request, a auth.Actor, q *dbq.Queries, draft bool) (dbq.MySurveyContextRow, error) {
	var x dbq.MySurveyContextRow
	cid, err := pathID(r, "id")
	if err != nil {
		return x, err
	}
	sid, err := pathID(r, "sid")
	if err != nil {
		return x, err
	}
	if draft {
		var d dbq.MySurveyDraftContextRow
		d, err = q.MySurveyDraftContext(r.Context(), dbq.MySurveyDraftContextParams{SurveyID: sid, ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
		x = dbq.MySurveyContextRow(d)
	} else {
		x, err = q.MySurveyContext(r.Context(), dbq.MySurveyContextParams{SurveyID: sid, ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	}
	if err != nil {
		return x, noRows(err)
	}
	if reason := classes.ReadOnlyReason(dbq.Class{ArchivedAt: x.ClassArchivedAt}, dbq.Org{ArchivedAt: x.OrgArchivedAt}, x.OwnerStatus); reason != "" {
		return x, classes.ErrReadOnly(reason)
	}
	return x, nil
}

// answersInput is the body of a draft, a submit and an edit.
type answersInput struct {
	Answers map[string]json.RawMessage `json:"answers"`
}

// checked validates answers for sv: the result, or an answerErrors.
func (s *Service) checked(ctx context.Context, q *dbq.Queries, sv dbq.Survey, in answersInput, submit bool) (*compiled, Result, error) {
	loc, _, err := orgClock(ctx, q, sv.OrgID)
	if err != nil {
		return nil, Result{}, err
	}
	cf, err := loadForm(ctx, q, sv.OrgID, sv.ID)
	if err != nil {
		return nil, Result{}, err
	}
	if in.Answers == nil {
		in.Answers = map[string]json.RawMessage{}
	}
	res := cf.Check(in.Answers, submit, s.now(), loc)
	if len(res.Errors) > 0 {
		return cf, res, &answerErrors{fields: res.Errors}
	}
	return cf, res, nil
}

// saveDraft answers PUT …/{sid}/draft {answers}: {survey}. The answers
// given are checked (not the required ones) and kept as the draft. 409
// drafts_off, already_answered (the cap reached); 400 invalid_answers.
func (s *Service) saveDraft(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in answersInput
	if err := httpx.DecodeJSONLimit(w, r, &in, answersLimit); err != nil {
		return err
	}
	x, err := myContext(r, a, q, true)
	if err != nil {
		return err
	}
	sv := x.Survey
	if !sv.AllowDraft {
		return httpx.Conflict("drafts_off", "this survey keeps no draft")
	}
	ctx := r.Context()
	n, err := q.MyRespondent(ctx, dbq.MyRespondentParams{SurveyID: sv.ID, MemberID: x.MemberID, OrgID: sv.OrgID})
	if err != nil {
		return err
	}
	if n >= sv.MaxResponses {
		return httpx.Conflict("already_answered", "you have given every response this survey takes")
	}
	_, res, err := s.checked(ctx, q, sv, in, false)
	if err != nil {
		return err
	}
	b, err := json.Marshal(res.Answers)
	if err != nil {
		return err
	}
	if err := q.SaveDraft(ctx, dbq.SaveDraftParams{SurveyID: sv.ID, MemberID: x.MemberID, OrgID: sv.OrgID, ClassID: *sv.ClassID, Answers: b}); err != nil {
		return err
	}
	return s.myAnswer(w, r, a, q, sv.ID, http.StatusOK)
}

// submit answers POST …/{sid}/responses {answers}: 201 {survey}. Every
// answer is checked (required ones too); the draft goes. An anonymous
// response keeps no member (and its time to the day); the respondent count
// says the student answered. 409 already_answered (the student's cap),
// survey_full (2,000 class responses); 400 invalid_answers.
func (s *Service) submit(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in answersInput
	if err := httpx.DecodeJSONLimit(w, r, &in, answersLimit); err != nil {
		return err
	}
	x, err := myContext(r, a, q, false)
	if err != nil {
		return err
	}
	sv := x.Survey
	ctx := r.Context()
	n, err := q.MyRespondent(ctx, dbq.MyRespondentParams{SurveyID: sv.ID, MemberID: x.MemberID, OrgID: sv.OrgID})
	if err != nil {
		return err
	}
	if n >= sv.MaxResponses {
		return httpx.Conflict("already_answered", "you have given every response this survey takes")
	}
	total, err := q.CountSurveyResponses(ctx, dbq.CountSurveyResponsesParams{SurveyID: sv.ID, OrgID: sv.OrgID, Source: SourceClass})
	if err != nil {
		return err
	}
	if total >= MaxClassResponses {
		return httpx.Conflict("survey_full", "the survey takes no more responses")
	}
	_, res, err := s.checked(ctx, q, sv, in, true)
	if err != nil {
		return err
	}
	var member *uuid.UUID
	id := uuid.New() // random: an anonymous response's id says nothing of its time
	if !sv.Anonymous {
		member, id = &x.MemberID, db.NewID()
	}
	if err := storeResponse(ctx, q, sv, id, SourceClass, member, res.Values); err != nil {
		return err
	}
	if err := q.AddRespondent(ctx, dbq.AddRespondentParams{SurveyID: sv.ID, MemberID: x.MemberID, OrgID: sv.OrgID, ClassID: *sv.ClassID}); err != nil {
		return err
	}
	if err := q.DeleteDraft(ctx, dbq.DeleteDraftParams{SurveyID: sv.ID, MemberID: x.MemberID, OrgID: sv.OrgID}); err != nil {
		return err
	}
	return s.myAnswer(w, r, a, q, sv.ID, http.StatusCreated)
}

// edit answers PUT …/{sid}/responses/{rid} {answers}: {survey}, the
// response's answers replaced (checked as a submit) while the survey is
// open. 409 edit_off (not allowed, or anonymous); 404 for a response not
// the caller's; 400 invalid_answers.
func (s *Service) edit(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in answersInput
	if err := httpx.DecodeJSONLimit(w, r, &in, answersLimit); err != nil {
		return err
	}
	x, err := myContext(r, a, q, false)
	if err != nil {
		return err
	}
	sv := x.Survey
	if !sv.AllowEdit || sv.Anonymous {
		return httpx.Conflict("edit_off", "this survey's responses cannot be edited")
	}
	rid, err := pathID(r, "rid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.LockMyResponse(ctx, dbq.LockMyResponseParams{ID: rid, SurveyID: sv.ID, MemberID: &x.MemberID, OrgID: sv.OrgID}); err != nil {
		return noRows(err)
	}
	_, res, err := s.checked(ctx, q, sv, in, true)
	if err != nil {
		return err
	}
	if err := q.DeleteSurveyAnswers(ctx, dbq.DeleteSurveyAnswersParams{ResponseID: rid, SurveyID: sv.ID, OrgID: sv.OrgID}); err != nil {
		return err
	}
	if err := insertAnswers(ctx, q, sv, rid, res.Values); err != nil {
		return err
	}
	if err := q.TouchSurveyResponse(ctx, dbq.TouchSurveyResponseParams{ID: rid, SurveyID: sv.ID, OrgID: sv.OrgID}); err != nil {
		return err
	}
	return s.myAnswer(w, r, a, q, sv.ID, http.StatusOK)
}
