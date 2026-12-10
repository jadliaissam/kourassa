package surveys

// The professor's routes: a class's surveys under
// /app/classes/{id}/surveys, the class owned by the caller in the active
// org (404 otherwise); writes lock the class (classes.Locked: 409
// class_read_only when archived, its org archived or its owner inactive),
// then the survey. Each handler takes the owner that resolves its holder
// (holder.go): the class of the path, or the caller for a global survey.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

func itoa(i int) string { return strconv.Itoa(i) }

func pathOf(page, question int) string {
	p := "pages[" + itoa(page) + "]"
	if question >= 0 {
		p += ".questions[" + itoa(question) + "]"
	}
	return p
}

// PublicLink is a public survey's link as its professor sees it.
type PublicLink struct {
	Token string `json:"token"`
	// Path is the web's address of the form (/s/{token}).
	Path   string `json:"path"`
	Paused bool   `json:"paused"`
	Cap    int32  `json:"cap"`
	// ProofOfWork: the form asks the browser for a proof-of-work.
	ProofOfWork bool `json:"proof_of_work"`
	// Answering: the link answers now (open, inside the window, not paused,
	// the org allowing public surveys, under the cap).
	Answering bool `json:"answering"`
}

// Counts are a survey's response counts (no content: results are SV-T02s).
type Counts struct {
	Class     int64 `json:"class"`
	Public    int64 `json:"public"`
	Drafts    int64 `json:"drafts"`
	Questions int64 `json:"questions"`
}

// Survey is a survey as the professor's routes answer it.
type Survey struct {
	ID            uuid.UUID  `json:"id"`
	ClassID       *uuid.UUID `json:"class_id"`
	Title         string     `json:"title"`
	Description   string     `json:"description"`
	ThanksMessage string     `json:"thanks_message"`
	Status        string     `json:"status"`
	// State is the status read with the dates: draft, scheduled (open,
	// before opens_at), open, ended (open, after closes_at) or closed.
	State         string      `json:"state"`
	OpensAt       *time.Time  `json:"opens_at"`
	ClosesAt      *time.Time  `json:"closes_at"`
	Timezone      string      `json:"timezone"`
	Anonymous     bool        `json:"anonymous"`
	MaxResponses  int16       `json:"max_responses"`
	AllowEdit     bool        `json:"allow_edit"`
	AllowDraft    bool        `json:"allow_draft"`
	GroupIDs      []uuid.UUID `json:"group_ids"`
	ReminderHours *int16      `json:"reminder_hours"`
	Access        string      `json:"access"`
	PublicLink    *PublicLink `json:"public_link"`
	// PublicAllowed: the org allows public surveys.
	PublicAllowed bool `json:"public_allowed"`
	// Locked: the survey has responses; only the wording of its form, its
	// texts and dates change.
	Locked    bool       `json:"locked"`
	Template  *string    `json:"template"`
	Counts    Counts     `json:"counts"`
	Form      *Form      `json:"form,omitempty"`
	OpenedAt  *time.Time `json:"opened_at"`
	ClosedAt  *time.Time `json:"closed_at"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// state reads a survey's status with its window at now.
func state(sv dbq.Survey, now time.Time) string {
	switch {
	case sv.Status != StatusOpen:
		return sv.Status
	case sv.OpensAt != nil && now.Before(*sv.OpensAt):
		return "scheduled"
	case sv.ClosesAt != nil && !now.Before(*sv.ClosesAt):
		return "ended"
	}
	return StatusOpen
}

func (s *Service) view(x dbq.ListSurveysRow, o dbq.Org) Survey {
	sv := x.Survey
	out := Survey{ID: sv.ID, ClassID: sv.ClassID, Title: sv.Title, Description: sv.Description, ThanksMessage: sv.ThanksMessage,
		Status: sv.Status, State: state(sv, s.now()), OpensAt: sv.OpensAt, ClosesAt: sv.ClosesAt, Timezone: o.Timezone, Anonymous: sv.Anonymous,
		MaxResponses: sv.MaxResponses, AllowEdit: sv.AllowEdit, AllowDraft: sv.AllowDraft, GroupIDs: sv.GroupIds, ReminderHours: sv.ReminderHours,
		Access: sv.Access, PublicAllowed: o.PublicSurveysEnabled, Locked: x.ClassResponses+x.PublicResponses > 0, Template: sv.Template,
		Counts:   Counts{Class: x.ClassResponses, Public: x.PublicResponses, Drafts: x.Drafts, Questions: x.Questions},
		OpenedAt: sv.OpenedAt, ClosedAt: sv.ClosedAt, CreatedAt: sv.CreatedAt, UpdatedAt: sv.UpdatedAt}
	if out.GroupIDs == nil {
		out.GroupIDs = []uuid.UUID{}
	}
	if sv.Access != AccessSignin && sv.PublicToken != nil && sv.PublicCap != nil {
		out.PublicLink = &PublicLink{Token: *sv.PublicToken, Path: "/s/" + *sv.PublicToken, Paused: sv.PublicPaused, Cap: *sv.PublicCap,
			ProofOfWork: sv.PublicPow, Answering: out.State == StatusOpen && !sv.PublicPaused && o.PublicSurveysEnabled && x.PublicResponses < int64(*sv.PublicCap)}
	}
	return out
}

// answer writes the professor's view of one survey with its form.
func (s *Service) answer(w http.ResponseWriter, r *http.Request, q *dbq.Queries, c holder, id uuid.UUID, status int) error {
	ctx := r.Context()
	xs, err := c.surveys(ctx, q, &id)
	if err != nil {
		return err
	}
	if len(xs) == 0 {
		return httpx.NotFound("not_found")
	}
	_, o, err := orgClock(ctx, q, c.OrgID)
	if err != nil {
		return err
	}
	cf, err := loadForm(ctx, q, c.OrgID, id)
	if err != nil {
		return err
	}
	v := s.view(xs[0], o)
	f := cf.api()
	v.Form = &f
	return httpx.JSON(w, status, map[string]Survey{"survey": v})
}

// list answers GET /app/classes/{id}/surveys: {surveys, public_allowed},
// newest first, without their forms.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	c, err := ow.read(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	xs, err := c.surveys(ctx, q, nil)
	if err != nil {
		return err
	}
	_, o, err := orgClock(ctx, q, c.OrgID)
	if err != nil {
		return err
	}
	out := make([]Survey, 0, len(xs))
	for _, x := range xs {
		out = append(out, s.view(x, o))
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"surveys": out, "public_allowed": o.PublicSurveysEnabled})
}

// get answers GET /app/classes/{id}/surveys/{sid}: {survey} with its form.
func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	c, err := ow.read(r, a, q)
	if err != nil {
		return err
	}
	sid, err := pathID(r, "sid")
	if err != nil {
		return err
	}
	return s.answer(w, r, q, c, sid, http.StatusOK)
}

// settingsInput is the body of a create (with template and locale) and of
// a settings replace.
type settingsInput struct {
	Title         string      `json:"title"`
	Description   string      `json:"description"`
	ThanksMessage string      `json:"thanks_message"`
	OpensAt       *string     `json:"opens_at"`
	ClosesAt      *string     `json:"closes_at"`
	Anonymous     bool        `json:"anonymous"`
	MaxResponses  *int        `json:"max_responses"`
	AllowEdit     bool        `json:"allow_edit"`
	AllowDraft    *bool       `json:"allow_draft"`
	GroupIDs      []uuid.UUID `json:"group_ids"`
	ReminderHours *int        `json:"reminder_hours"`
	// Template and Locale: a create from a built-in template.
	Template string `json:"template,omitempty"`
	Locale   string `json:"locale,omitempty"`
	// PublicCap and ProofOfWork: the link of a global survey being
	// created (default PublicDefaultCap and true).
	PublicCap   *int  `json:"public_cap,omitempty"`
	ProofOfWork *bool `json:"proof_of_work,omitempty"`
}

type settings struct {
	title, description, thanks string
	opensAt, closesAt          *time.Time
	anonymous, edit, draft     bool
	max                        int16
	groups                     []uuid.UUID
	reminder                   *int16
}

// check validates a settings body: 400 invalid_survey with what is wrong,
// 400 unknown_group for a group not of the class.
func (in settingsInput) check(ctx context.Context, q *dbq.Queries, c holder, loc *time.Location) (settings, error) {
	badIn := func(msg string) error { return httpx.BadRequest("invalid_survey", msg) }
	var st settings
	var ok bool
	if st.title, ok = line(in.Title, maxTitle, true); !ok {
		return st, badIn("title: 1 to 200 characters on one line")
	}
	if st.description, ok = text(in.Description, maxDescription, false); !ok {
		return st, badIn("description: at most 10,000 characters")
	}
	if st.thanks, ok = text(in.ThanksMessage, maxThanks, false); !ok {
		return st, badIn("thanks_message: at most 2,000 characters")
	}
	parse := func(name string, v *string) (*time.Time, error) {
		if v == nil || *v == "" {
			return nil, nil
		}
		t, err := time.ParseInLocation(localLayout, *v, loc)
		if err != nil || t.Year() < 2000 || t.Year() > 2100 {
			return nil, badIn(name + ": the org's local date and time, YYYY-MM-DDTHH:MM, or null")
		}
		return &t, nil
	}
	var err error
	if st.opensAt, err = parse("opens_at", in.OpensAt); err != nil {
		return st, err
	}
	if st.closesAt, err = parse("closes_at", in.ClosesAt); err != nil {
		return st, err
	}
	if st.opensAt != nil && st.closesAt != nil && !st.closesAt.After(*st.opensAt) {
		return st, badIn("closes_at: after opens_at")
	}
	if c.global() {
		// A global survey's fixed settings (surveys_global_shape_check).
		switch {
		case !in.Anonymous:
			return st, badIn("anonymous: always true on a global survey")
		case in.AllowEdit:
			return st, badIn("allow_edit: not on a global survey")
		case in.AllowDraft != nil && *in.AllowDraft:
			return st, badIn("allow_draft: not on a global survey")
		case in.MaxResponses != nil && *in.MaxResponses != 1:
			return st, badIn("max_responses: 1 on a global survey")
		case in.ReminderHours != nil:
			return st, badIn("reminder_hours: not on a global survey")
		case len(in.GroupIDs) > 0:
			return st, badIn("group_ids: not on a global survey")
		}
		if st.opensAt != nil && st.closesAt != nil && st.closesAt.After(st.opensAt.Add(MaxValidityDays*24*time.Hour)) {
			return st, badIn("closes_at: at most 366 days after the opening")
		}
		in.AllowDraft = new(false)
	}
	st.max = 1
	if in.MaxResponses != nil {
		if *in.MaxResponses < 1 || *in.MaxResponses > MaxPerStudent {
			return st, badIn("max_responses: 1 to 20")
		}
		st.max = int16(*in.MaxResponses)
	}
	st.anonymous, st.edit, st.draft = in.Anonymous, in.AllowEdit, true
	if in.AllowDraft != nil {
		st.draft = *in.AllowDraft
	}
	if st.anonymous && st.edit {
		return st, badIn("allow_edit: not on an anonymous survey (an edit needs the response's author)")
	}
	if in.ReminderHours != nil {
		if *in.ReminderHours < 1 || *in.ReminderHours > 168 {
			return st, badIn("reminder_hours: 1 to 168, or null")
		}
		h := int16(*in.ReminderHours)
		st.reminder = &h
	}
	st.groups = dedupe(in.GroupIDs)
	if len(st.groups) > 20 {
		return st, badIn("group_ids: at most 20")
	}
	if len(st.groups) > 0 {
		if c.global() {
			return st, badIn("group_ids: not on a global survey")
		}
		n, err := q.CountClassGroupsIn(ctx, dbq.CountClassGroupsInParams{ClassID: *c.ClassID, OrgID: c.OrgID, Ids: st.groups})
		if err != nil {
			return st, err
		}
		if n != int64(len(st.groups)) {
			return st, httpx.BadRequest("unknown_group", "group_ids: groups of this class")
		}
	}
	return st, nil
}

func dedupe(ids []uuid.UUID) []uuid.UUID {
	out := []uuid.UUID{}
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// create answers POST /app/classes/{id}/surveys: 201 {survey}, a draft
// with access signin and one empty page, or a template's form. 409
// too_many_surveys past MaxSurveys, anonymous_forbidden_question for an
// anonymous survey whose template asks for the institutional ID; 400
// unknown_template. Audited
// survey.created. A global survey (POST /app/global-surveys) is created
// with access public, a new token, public_cap (default PublicDefaultCap)
// and proof_of_work (default true): 409 public_surveys_off when the org
// does not allow public surveys, 400 invalid_access for a cap out of 1 to
// 5,000.
func (s *Service) create(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	var in settingsInput
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	ctx := r.Context()
	c, err := ow.write(r, a, q)
	if err != nil {
		return err
	}
	access, pcap, pow := AccessSignin, (*int32)(nil), true
	var token *string
	if !c.global() {
		if in.PublicCap != nil || in.ProofOfWork != nil {
			return httpx.BadRequest("invalid_survey", "public_cap, proof_of_work: only when creating a global survey")
		}
	} else {
		cp := PublicDefaultCap
		if in.PublicCap != nil {
			cp = *in.PublicCap
		}
		if cp < 1 || cp > MaxPublicCap {
			return httpx.BadRequest("invalid_access", "public_cap: 1 to 5,000 responses")
		}
		if in.ProofOfWork != nil {
			pow = *in.ProofOfWork
		}
		access, pcap, token = AccessPublic, new(int32(cp)), new(newToken())
	}
	form := &Form{Pages: []Page{{Questions: []Question{}}}}
	var tpl *string
	if in.Template != "" {
		t, ok := templateForm(in.Template, in.Locale)
		if !ok {
			return httpx.BadRequest("unknown_template", "template: one of GET /app/surveys/templates")
		}
		if in.Title == "" {
			in.Title = t.Title
		}
		if in.Description == "" {
			in.Description = t.Description
		}
		form, tpl = &t.Form, &in.Template
	}
	loc, o, err := orgClock(ctx, q, c.OrgID)
	if err != nil {
		return err
	}
	st, err := in.check(ctx, q, c, loc)
	if err != nil {
		return err
	}
	if c.global() && !o.PublicSurveysEnabled {
		return errPublicOff()
	}
	if err := checkCount(ctx, q, c); err != nil {
		return err
	}
	cf, err := checkInput(form, map[uuid.UUID]bool{})
	if err != nil {
		return err
	}
	if err := forbiddenQuestion(form, st.anonymous, access); err != nil {
		return err
	}
	id := db.NewID()
	if err := q.CreateSurvey(ctx, dbq.CreateSurveyParams{ID: id, OrgID: c.OrgID, ClassID: c.ClassID, OwnerID: c.globalOwner(), Title: st.title, Description: st.description,
		ThanksMessage: st.thanks, OpensAt: st.opensAt, ClosesAt: st.closesAt, Anonymous: st.anonymous, MaxResponses: st.max, AllowEdit: st.edit,
		AllowDraft: st.draft, GroupIds: st.groups, ReminderHours: st.reminder, Access: access, PublicToken: token, PublicCap: pcap, PublicPow: pow,
		Template: tpl}); err != nil {
		return err
	}
	if err := insertForm(ctx, q, c.OrgID, id, cf); err != nil {
		return err
	}
	meta := c.meta(nil)
	if tpl != nil {
		meta["template"] = *tpl
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "survey.created", "survey", id, meta); err != nil {
		return err
	}
	return s.answer(w, r, q, c, id, http.StatusCreated)
}

// checkCount refuses a new survey past MaxSurveys for its holder (409
// too_many_surveys), under the holder's lock (the class row, or the global
// owner's advisory lock).
func checkCount(ctx context.Context, q *dbq.Queries, c holder) error {
	if err := c.lockOwner(ctx, q); err != nil {
		return err
	}
	n, err := c.count(ctx, q)
	if err != nil {
		return err
	}
	if n >= MaxSurveys {
		return httpx.Conflict("too_many_surveys", "at most 200 surveys per "+c.boundName())
	}
	return nil
}

func errPublicOff() error {
	return httpx.Conflict("public_surveys_off", "the organisation does not allow public surveys")
}

// validityEnd is the latest closing date of a global survey opening at
// now (or its later opens_at): MaxValidityDays after it.
func validityEnd(opensAt *time.Time, now time.Time) time.Time {
	start := now
	if opensAt != nil && opensAt.After(now) {
		start = *opensAt
	}
	return start.Add(MaxValidityDays * 24 * time.Hour)
}

// checkInput assigns a written form's ids and checks it whole.
func checkInput(f *Form, known map[uuid.UUID]bool) (*compiled, error) {
	cf, err := checkForm(f, true)
	if err == nil {
		err = assignIDs(f, known)
	}
	if err == nil {
		for _, q := range cf.questions {
			q.id = *q.q.ID
		}
		err = cf.checkLogic(true)
	}
	if fe := (*formError)(nil); errors.As(err, &fe) {
		return nil, httpx.BadRequest("invalid_form", fe.Error())
	}
	return cf, err
}

// forbiddenQuestion refuses a form asking for the institutional ID on a
// survey that must not hold one: 409 public_forbidden_question on a public
// or both survey, 409 anonymous_forbidden_question on an anonymous one (the
// answer would name the author of every anonymous response).
func forbiddenQuestion(f *Form, anonymous bool, access string) error {
	if !f.hasInstitutionalID() {
		return nil
	}
	if access != AccessSignin {
		return httpx.Conflict("public_forbidden_question", "a public survey asks for no institutional ID")
	}
	if anonymous {
		return httpx.Conflict("anonymous_forbidden_question", "an anonymous survey asks for no institutional ID")
	}
	return nil
}

// update answers PUT /app/classes/{id}/surveys/{sid} (the settings, every
// field replaced): {survey}. 409 survey_has_responses for a change of
// anonymity once answered, anonymous_forbidden_question for a survey made
// anonymous while its form asks for the institutional ID (the survey row
// is locked, so a concurrent form write waits). Audited survey.updated.
func (s *Service) update(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	var in settingsInput
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	if in.Template != "" || in.Locale != "" {
		return httpx.BadRequest("invalid_survey", "template: only when creating")
	}
	if in.PublicCap != nil || in.ProofOfWork != nil {
		return httpx.BadRequest("invalid_survey", "public_cap, proof_of_work: through PUT …/access")
	}
	c, sv, err := locked(r, a, q, ow)
	if err != nil {
		return err
	}
	ctx := r.Context()
	loc, _, err := orgClock(ctx, q, c.OrgID)
	if err != nil {
		return err
	}
	st, err := in.check(ctx, q, c, loc)
	if err != nil {
		return err
	}
	// A public link always has a closing date; a global survey keeps its
	// validity date once opened (surveys_global_validity_check).
	if st.closesAt == nil && ((sv.Status == StatusOpen && sv.Access != AccessSignin) || (c.global() && sv.Status != StatusDraft)) {
		return httpx.BadRequest("closes_at_required", "closes_at: a survey with an open public link keeps a closing date")
	}
	if c.global() && sv.Status != StatusDraft && st.closesAt != nil && st.closesAt.After(validityEnd(st.opensAt, s.now())) {
		return httpx.BadRequest("invalid_survey", "closes_at: at most 366 days after the opening")
	}
	if st.anonymous != sv.Anonymous {
		answered, err := q.SurveyHasResponses(ctx, dbq.SurveyHasResponsesParams{SurveyID: sv.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		if answered {
			return httpx.Conflict("survey_has_responses", "anonymous: fixed once the survey has responses")
		}
		if st.anonymous {
			cur, err := loadForm(ctx, q, c.OrgID, sv.ID)
			if err != nil {
				return err
			}
			if err := forbiddenQuestion(cur.form, true, AccessSignin); err != nil {
				return err
			}
		}
	}
	if err := q.UpdateSurveySettings(ctx, dbq.UpdateSurveySettingsParams{Title: st.title, Description: st.description, ThanksMessage: st.thanks,
		OpensAt: st.opensAt, ClosesAt: st.closesAt, Anonymous: st.anonymous, MaxResponses: st.max, AllowEdit: st.edit, AllowDraft: st.draft,
		GroupIds: st.groups, ReminderHours: st.reminder, ID: sv.ID, ClassID: c.ClassID, OrgID: c.OrgID, OwnerID: c.globalOwner()}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "survey.updated", "survey", sv.ID, c.meta(nil)); err != nil {
		return err
	}
	return s.answer(w, r, q, c, sv.ID, http.StatusOK)
}

// delete answers DELETE /app/classes/{id}/surveys/{sid}: 204; its form,
// responses, drafts and recipes go with it. Audited survey.deleted.
func (s *Service) delete(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	c, sv, err := locked(r, a, q, ow)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.DeleteSurvey(ctx, dbq.DeleteSurveyParams{ID: sv.ID, ClassID: c.ClassID, OrgID: c.OrgID, OwnerID: c.globalOwner()}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "survey.deleted", "survey", sv.ID, c.meta(nil)); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// setForm answers PUT /app/classes/{id}/surveys/{sid}/form (the whole
// form): {survey}. Without responses the form is replaced; with responses
// only its wording changes (409 survey_has_responses otherwise). 400
// invalid_form; 409 public_forbidden_question for an institutional-ID
// question on a public survey, anonymous_forbidden_question on an
// anonymous one. Audited survey.form_changed.
func (s *Service) setForm(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	var in Form
	if err := httpx.DecodeJSONLimit(w, r, &in, formLimit); err != nil {
		return err
	}
	c, sv, err := locked(r, a, q, ow)
	if err != nil {
		return err
	}
	ctx := r.Context()
	cur, err := loadForm(ctx, q, c.OrgID, sv.ID)
	if err != nil {
		return err
	}
	cf, err := checkInput(&in, knownIDs(cur.form))
	if err != nil {
		return err
	}
	if err := forbiddenQuestion(&in, sv.Anonymous, sv.Access); err != nil {
		return err
	}
	answered, err := q.SurveyHasResponses(ctx, dbq.SurveyHasResponsesParams{SurveyID: sv.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if answered {
		if len(cur.form.Pages) == 0 || structure(cf) != structure(cur) {
			return httpx.Conflict("survey_has_responses", "the survey has responses: only the wording of its form changes")
		}
		if err := updateWording(ctx, q, c.OrgID, sv.ID, cf); err != nil {
			return err
		}
	} else {
		if err := q.DeleteSurveyForm(ctx, dbq.DeleteSurveyFormParams{SurveyID: sv.ID, OrgID: c.OrgID}); err != nil {
			return err
		}
		if err := insertForm(ctx, q, c.OrgID, sv.ID, cf); err != nil {
			return err
		}
	}
	if err := q.TouchSurvey(ctx, dbq.TouchSurveyParams{ID: sv.ID, ClassID: c.ClassID, OrgID: c.OrgID, OwnerID: c.globalOwner()}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "survey.form_changed", "survey", sv.ID,
		c.meta(map[string]any{"pages": len(in.Pages), "questions": len(cf.questions), "wording_only": answered})); err != nil {
		return err
	}
	return s.answer(w, r, q, c, sv.ID, http.StatusOK)
}

// accessInput is the body of PUT …/access.
type accessInput struct {
	Access      string `json:"access"`
	PublicCap   *int   `json:"public_cap"`
	ProofOfWork *bool  `json:"proof_of_work"`
}

// setAccess answers PUT /app/classes/{id}/surveys/{sid}/access: {survey}.
// public and both need the org's opt-in (409 public_surveys_off), a cap
// (400 invalid_access) and a form with no institutional-ID question (409
// public_forbidden_question). The mode changes only while the survey has
// no responses (409 survey_has_responses); the cap and the proof-of-work
// change any time. A survey made public gets a new token. Audited
// survey.access_changed.
func (s *Service) setAccess(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	var in accessInput
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	if !slices.Contains(accesses, in.Access) {
		return httpx.BadRequest("invalid_access", "access: signin, public or both")
	}
	c, sv, err := locked(r, a, q, ow)
	if err != nil {
		return err
	}
	if c.global() && in.Access != AccessPublic {
		return httpx.BadRequest("invalid_access", "access: public on a global survey")
	}
	ctx := r.Context()
	if in.Access != sv.Access {
		answered, err := q.SurveyHasResponses(ctx, dbq.SurveyHasResponsesParams{SurveyID: sv.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		if answered {
			return httpx.Conflict("survey_has_responses", "access: fixed once the survey has responses")
		}
	}
	// An omitted proof_of_work keeps the current setting.
	p := dbq.SetSurveyAccessParams{Access: in.Access, PublicPow: sv.PublicPow, ID: sv.ID, ClassID: c.ClassID, OrgID: c.OrgID, OwnerID: c.globalOwner()}
	if in.Access == AccessSignin {
		if in.PublicCap != nil || in.ProofOfWork != nil {
			return httpx.BadRequest("invalid_access", "public_cap, proof_of_work: only for a public survey")
		}
	} else {
		_, o, err := orgClock(ctx, q, c.OrgID)
		if err != nil {
			return err
		}
		// A global survey is public from its creation: its cap and
		// proof-of-work change even while the org's switch is off.
		if !o.PublicSurveysEnabled && !c.global() {
			return errPublicOff()
		}
		if in.PublicCap == nil || *in.PublicCap < 1 || *in.PublicCap > MaxPublicCap {
			return httpx.BadRequest("invalid_access", "public_cap: 1 to 5,000 responses")
		}
		cf, err := loadForm(ctx, q, c.OrgID, sv.ID)
		if err != nil {
			return err
		}
		if err := forbiddenQuestion(cf.form, sv.Anonymous, in.Access); err != nil {
			return err
		}
		cp := int32(*in.PublicCap)
		p.PublicCap = &cp
		if in.ProofOfWork != nil {
			p.PublicPow = *in.ProofOfWork
		}
		p.PublicToken, p.PublicPaused = sv.PublicToken, sv.PublicPaused
		if p.PublicToken == nil {
			t := newToken()
			p.PublicToken = &t
		}
		// A public link always has a closing date: an open survey made
		// public without one gets the opening's default.
		if sv.Status == StatusOpen && sv.ClosesAt == nil {
			p.ClosesAt = defaultClose(sv, s.now())
		}
	}
	if err := q.SetSurveyAccess(ctx, p); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "survey.access_changed", "survey", sv.ID,
		c.meta(map[string]any{"from": sv.Access, "to": in.Access})); err != nil {
		return err
	}
	return s.answer(w, r, q, c, sv.ID, http.StatusOK)
}

// regenerate answers POST …/{sid}/public-link/token: {survey} with a new
// token; the old link stops at once. 409 not_public for a signin survey.
// Audited survey.public_link_regenerated.
func (s *Service) regenerate(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	c, sv, err := locked(r, a, q, ow)
	if err != nil {
		return err
	}
	if sv.Access == AccessSignin {
		return httpx.Conflict("not_public", "the survey has no public link")
	}
	ctx := r.Context()
	if err := q.SetSurveyToken(ctx, dbq.SetSurveyTokenParams{PublicToken: new(newToken()), ID: sv.ID, ClassID: c.ClassID, OrgID: c.OrgID, OwnerID: c.globalOwner()}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "survey.public_link_regenerated", "survey", sv.ID, c.meta(nil)); err != nil {
		return err
	}
	return s.answer(w, r, q, c, sv.ID, http.StatusOK)
}

// setPaused answers PUT …/{sid}/public-link {paused}: {survey}. A paused
// link answers 404; the signed-in students keep answering. Resuming needs
// the org's opt-in (409 public_surveys_off). 409 not_public. Audited
// survey.public_link_paused.
func (s *Service) setPaused(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	var in struct {
		Paused *bool `json:"paused"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	if in.Paused == nil {
		return httpx.BadRequest("invalid_access", "paused: true or false")
	}
	c, sv, err := locked(r, a, q, ow)
	if err != nil {
		return err
	}
	if sv.Access == AccessSignin {
		return httpx.Conflict("not_public", "the survey has no public link")
	}
	ctx := r.Context()
	if !*in.Paused {
		_, o, err := orgClock(ctx, q, c.OrgID)
		if err != nil {
			return err
		}
		if !o.PublicSurveysEnabled {
			return errPublicOff()
		}
	}
	if *in.Paused != sv.PublicPaused {
		if err := q.SetSurveyPaused(ctx, dbq.SetSurveyPausedParams{PublicPaused: *in.Paused, ID: sv.ID, ClassID: c.ClassID, OrgID: c.OrgID, OwnerID: c.globalOwner()}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "survey.public_link_paused", "survey", sv.ID, c.meta(map[string]any{"paused": *in.Paused})); err != nil {
			return err
		}
	}
	return s.answer(w, r, q, c, sv.ID, http.StatusOK)
}

// open answers POST …/{sid}/open: {survey}, status open (idempotent). 409
// empty_survey without an answerable question, closes_at_passed when the
// closing date is behind, public_surveys_off for a public-only survey the
// org does not allow, public_forbidden_question or
// anonymous_forbidden_question for an institutional-ID question the survey
// may not hold. A public survey without a closing date gets one 30
// days ahead. A global survey needs its validity date (409
// closes_at_required), at most 366 days after the opening (400
// invalid_survey), and at most MaxOpenGlobal of its owner's are open at
// once (409 too_many_open_surveys). The first effective opening tells the targeted students
// (survey.opened; a later opens_at is told by the scheduled job,
// SV-T02s). Audited survey.opened.
func (s *Service) open(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	c, sv, err := locked(r, a, q, ow)
	if err != nil {
		return err
	}
	if sv.Status == StatusOpen {
		return s.answer(w, r, q, c, sv.ID, http.StatusOK)
	}
	ctx := r.Context()
	now := s.now()
	cf, err := loadForm(ctx, q, c.OrgID, sv.ID)
	if err != nil {
		return err
	}
	if cf.form.answerable() == 0 {
		return httpx.Conflict("empty_survey", "the survey has no question to answer")
	}
	// A survey saved before the rule held is not opened with the question.
	if err := forbiddenQuestion(cf.form, sv.Anonymous, sv.Access); err != nil {
		return err
	}
	if c.global() && sv.ClosesAt == nil {
		return httpx.Conflict("closes_at_required", "closes_at: a global survey opens with its validity date")
	}
	if sv.ClosesAt != nil && !now.Before(*sv.ClosesAt) {
		return httpx.Conflict("closes_at_passed", "closes_at: in the future, or null")
	}
	if c.global() && sv.ClosesAt.After(validityEnd(sv.OpensAt, now)) {
		return httpx.BadRequest("invalid_survey", "closes_at: at most 366 days after the opening")
	}
	if sv.Access == AccessPublic {
		_, o, err := orgClock(ctx, q, c.OrgID)
		if err != nil {
			return err
		}
		if !o.PublicSurveysEnabled {
			return errPublicOff()
		}
	}
	if c.global() {
		if err := c.lockOwner(ctx, q); err != nil {
			return err
		}
		n, err := q.CountOpenGlobalSurveys(ctx, dbq.CountOpenGlobalSurveysParams{OwnerID: c.OwnerID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		if n >= MaxOpenGlobal {
			return httpx.Conflict("too_many_open_surveys", "at most 20 global surveys open at once")
		}
	}
	closes := sv.ClosesAt
	if closes == nil && sv.Access != AccessSignin {
		closes = defaultClose(sv, now)
	}
	effective := sv.OpensAt == nil || !now.Before(*sv.OpensAt)
	tellNow := effective && sv.OpenNotifiedAt == nil && sv.Access != AccessPublic
	var notified *time.Time
	if tellNow {
		notified = &now
	}
	if err := q.OpenSurvey(ctx, dbq.OpenSurveyParams{ClosesAt: closes, OpenNotifiedAt: notified, ID: sv.ID, ClassID: c.ClassID, OrgID: c.OrgID, OwnerID: c.globalOwner()}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "survey.opened", "survey", sv.ID, c.meta(nil)); err != nil {
		return err
	}
	// A global survey has no students (and is public, so never told).
	if tellNow && !c.global() {
		accounts, err := q.SurveyTargetAccounts(ctx, dbq.SurveyTargetAccountsParams{ClassID: *c.ClassID, OrgID: c.OrgID, GroupIds: sv.GroupIds})
		if err != nil {
			return err
		}
		told, err := notify.Accounts(ctx, q, c.OrgID, c.ClassID, accounts, notify.SurveyOpened, notice(c.ClassID, c.Title, sv.ID, sv.Title), a.AccountID)
		if err != nil {
			return err
		}
		if err := notify.Tell(ctx, q, told, notify.SurveyOpened); err != nil {
			return err
		}
	}
	return s.answer(w, r, q, c, sv.ID, http.StatusOK)
}

// defaultClose is a public link's closing date when none is set:
// PublicDefaultDays after the opening (now, or a later opens_at).
func defaultClose(sv dbq.Survey, now time.Time) *time.Time {
	start := now
	if sv.OpensAt != nil && sv.OpensAt.After(now) {
		start = *sv.OpensAt
	}
	t := start.Add(PublicDefaultDays * 24 * time.Hour).Truncate(time.Minute)
	return &t
}

// notice is the payload of the survey notifications.
func notice(class *uuid.UUID, classTitle string, survey uuid.UUID, title string) map[string]any {
	return map[string]any{"class": class, "class_title": classTitle, "survey": survey, "survey_title": title}
}

// close answers POST …/{sid}/close: {survey}, status closed (idempotent).
// 409 not_open for a draft. Audited survey.closed.
func (s *Service) close(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	c, sv, err := locked(r, a, q, ow)
	if err != nil {
		return err
	}
	switch sv.Status {
	case StatusClosed:
		return s.answer(w, r, q, c, sv.ID, http.StatusOK)
	case StatusDraft:
		return httpx.Conflict("not_open", "the survey was never opened")
	}
	ctx := r.Context()
	if err := q.CloseSurvey(ctx, dbq.CloseSurveyParams{ID: sv.ID, ClassID: c.ClassID, OrgID: c.OrgID, OwnerID: c.globalOwner()}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "survey.closed", "survey", sv.ID, c.meta(nil)); err != nil {
		return err
	}
	return s.answer(w, r, q, c, sv.ID, http.StatusOK)
}

// duplicate answers POST …/{sid}/duplicate: 201 {survey}, a draft copy of
// the settings and the form (new ids, no dates, no response). A public
// survey's copy is public with a new token when the org allows it, else
// signin. 409 too_many_surveys; public_forbidden_question or
// anonymous_forbidden_question for a source holding an institutional-ID
// question it may not hold. Audited survey.duplicated. A global survey's
// copy is global, public with a new token (409 public_surveys_off when the
// org does not allow public surveys).
func (s *Service) duplicate(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, ow owner) error {
	c, sv, err := locked(r, a, q, ow)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if err := checkCount(ctx, q, c); err != nil {
		return err
	}
	cur, err := loadForm(ctx, q, c.OrgID, sv.ID)
	if err != nil {
		return err
	}
	// The copy goes through the input path: keys in the rules, fresh ids.
	f := cur.api()
	for pi := range f.Pages {
		f.Pages[pi].ID = nil
		for qi := range f.Pages[pi].Questions {
			qq := &f.Pages[pi].Questions[qi]
			qq.ID = nil
			for oi := range qq.Options {
				qq.Options[oi].ID = nil
			}
			for oi := range qq.Rows {
				qq.Rows[oi].ID = nil
			}
		}
	}
	if len(f.Pages) == 0 {
		f.Pages = []Page{{Questions: []Question{}}}
	}
	cf, err := checkInput(&f, map[uuid.UUID]bool{})
	if err != nil {
		return err
	}
	_, o, err := orgClock(ctx, q, c.OrgID)
	if err != nil {
		return err
	}
	p := dbq.CreateSurveyParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ClassID, OwnerID: c.globalOwner(), Title: sv.Title, Description: sv.Description,
		ThanksMessage: sv.ThanksMessage, Anonymous: sv.Anonymous, MaxResponses: sv.MaxResponses, AllowEdit: sv.AllowEdit, AllowDraft: sv.AllowDraft,
		GroupIds: sv.GroupIds, ReminderHours: sv.ReminderHours, Access: AccessSignin, PublicPow: sv.PublicPow, Template: sv.Template}
	if p.GroupIds == nil {
		p.GroupIds = []uuid.UUID{}
	}
	if c.global() && !o.PublicSurveysEnabled {
		return errPublicOff()
	}
	if sv.Access != AccessSignin && o.PublicSurveysEnabled {
		t := newToken()
		p.Access, p.PublicToken, p.PublicCap = sv.Access, &t, sv.PublicCap
	}
	if err := forbiddenQuestion(&f, p.Anonymous, p.Access); err != nil {
		return err
	}
	if err := q.CreateSurvey(ctx, p); err != nil {
		return err
	}
	if err := insertForm(ctx, q, c.OrgID, p.ID, cf); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "survey.duplicated", "survey", p.ID, c.meta(map[string]any{"from": sv.ID})); err != nil {
		return err
	}
	return s.answer(w, r, q, c, p.ID, http.StatusCreated)
}

// templates answers GET /app/surveys/templates?locale=fr|ar: {templates}.
func (s *Service) templates(w http.ResponseWriter, r *http.Request, _ auth.Actor, _ *dbq.Queries) error {
	return httpx.JSON(w, http.StatusOK, map[string]any{"templates": templateList(r.URL.Query().Get("locale"))})
}
