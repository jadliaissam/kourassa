// Package surveys serves the surveys of a class (SV-T01s,
// docs/plans/SURVEYS.md). The class's professor builds a survey (pages,
// questions with their validation rules, options, show and hide rules),
// chooses who answers it (the class's signed-in students, anyone with its
// public link, or both), opens and closes it, duplicates it or starts from
// a template; the targeted active students answer it (draft, submit, edit
// when allowed); a public respondent answers it with no account. The answer
// validation engine (validate.go) is the authority on every answer. Spec:
// docs/specs/surveys.md.
package surveys

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	// MaxSurveys bounds a class's surveys.
	MaxSurveys = 200
	// MaxClassResponses bounds a survey's class responses (the class size cap).
	MaxClassResponses = 2000
	// MaxPublicCap bounds a public link's response cap.
	MaxPublicCap = 5000
	// MaxPerStudent bounds the responses one student may give.
	MaxPerStudent = 20
	// PublicDefaultDays is the closing date a public survey gets when it
	// opens without one.
	PublicDefaultDays = 30
	// MaxOpenGlobal bounds an owner's open global surveys (their public
	// links answering at once).
	MaxOpenGlobal = 20
	// PublicDefaultCap is a new global survey's response cap.
	PublicDefaultCap = 500
	// MaxValidityDays bounds a global survey's validity: its closing date
	// is at most this many days after its opening.
	MaxValidityDays = 366

	maxTitle       = 200
	maxDescription = 10000
	maxThanks      = 2000
	localLayout    = "2006-01-02T15:04"
	// bodyLimit caps a settings body; formLimit a form (200 questions,
	// 5,000 options); answersLimit an answers body.
	bodyLimit    = 64 << 10
	formLimit    = 1 << 20
	answersLimit = 256 << 10
)

// The states and access modes.
const (
	StatusDraft  = "draft"
	StatusOpen   = "open"
	StatusClosed = "closed"

	AccessSignin = "signin"
	AccessPublic = "public"
	AccessBoth   = "both"

	SourceClass  = "class"
	SourcePublic = "public"

	ScopeClass  = "class"
	ScopeGlobal = "global"
)

var accesses = []string{AccessSignin, AccessPublic, AccessBoth}

// Config bounds the public routes. Zero fields take the defaults.
type Config struct {
	// TrustProxyHeaders: the client IP from X-Real-IP (auth.ClientIP).
	TrustProxyHeaders bool
	// CookieSecure: the device cookie's Secure flag.
	CookieSecure bool
	// ReadPerIPMin, ReadPerLinkMin: reads of a public link per client IP
	// (or IPv6 /64) and per link, per minute.
	ReadPerIPMin, ReadPerLinkMin int
	// SubmitPerIPMin, SubmitPerLinkMin: submits, likewise.
	SubmitPerIPMin, SubmitPerLinkMin int
	// SubmitGlobalPerLinkMin: submits per minute through the link of a
	// global survey (no class), on top of SubmitPerLinkMin (SG-T02h).
	SubmitGlobalPerLinkMin int
	// MissPerIPMin: distinct unknown, closed or malformed tokens a client IP
	// may try per minute; past it every public survey request from it is refused
	// (anti-enumeration, SG-T02h).
	MissPerIPMin int
	// MinFill is the least time between reading the form and submitting it.
	MinFill time.Duration
	// PowBits is the proof-of-work's difficulty (leading zero bits).
	PowBits int
	// Secret signs the form tokens; empty: a random one per process (a
	// restart asks the open forms to fetch a new token).
	Secret []byte
}

func (c Config) withDefaults() Config {
	def := func(v *int, d int) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&c.ReadPerIPMin, 60)
	def(&c.ReadPerLinkMin, 600)
	def(&c.SubmitPerIPMin, 10)
	def(&c.SubmitPerLinkMin, 120)
	def(&c.SubmitGlobalPerLinkMin, 60)
	def(&c.MissPerIPMin, 20)
	def(&c.PowBits, 16)
	if c.MinFill <= 0 {
		c.MinFill = 3 * time.Second
	}
	if len(c.Secret) == 0 {
		c.Secret = make([]byte, 32)
		_, _ = rand.Read(c.Secret)
	}
	return c
}

// Service serves the survey routes on the request pool.
type Service struct {
	pool   *pgxpool.Pool
	cfg    Config
	now    func() time.Time
	public *publicGuard
}

// New returns a Service.
func New(pool *pgxpool.Pool, cfg Config) *Service {
	cfg = cfg.withDefaults()
	return &Service{pool: pool, cfg: cfg, now: time.Now, public: newPublicGuard(cfg)}
}

// WithClock sets the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; s.public.now = now; return s }

// Routes registers the professor's, the students' and the public routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/surveys/templates", authz.Professor, s.run(authz.Read, s.templates))
	base := "/app/classes/{id}/surveys"
	reg.Handle("GET "+base, authz.Professor, s.run(authz.Read, with(classOwner, s.list)))
	reg.Handle("POST "+base, authz.Professor, s.run(authz.Create, with(classOwner, s.create)))
	reg.Handle("GET "+base+"/{sid}", authz.Professor, s.run(authz.Read, with(classOwner, s.get)))
	reg.Handle("PUT "+base+"/{sid}", authz.Professor, s.run(authz.Update, with(classOwner, s.update)))
	reg.Handle("DELETE "+base+"/{sid}", authz.Professor, s.run(authz.Delete, with(classOwner, s.delete)))
	reg.Handle("PUT "+base+"/{sid}/form", authz.Professor, s.run(authz.Update, with(classOwner, s.setForm)))
	reg.Handle("PUT "+base+"/{sid}/access", authz.Professor, s.run(authz.Update, with(classOwner, s.setAccess)))
	reg.Handle("POST "+base+"/{sid}/public-link/token", authz.Professor, s.run(authz.Update, with(classOwner, s.regenerate)))
	reg.Handle("PUT "+base+"/{sid}/public-link", authz.Professor, s.run(authz.Update, with(classOwner, s.setPaused)))
	reg.Handle("POST "+base+"/{sid}/open", authz.Professor, s.run(authz.Update, with(classOwner, s.open)))
	reg.Handle("POST "+base+"/{sid}/close", authz.Professor, s.run(authz.Update, with(classOwner, s.close)))
	reg.Handle("POST "+base+"/{sid}/duplicate", authz.Professor, s.run(authz.Create, with(classOwner, s.duplicate)))
	// Results (SV-T02s).
	reg.Handle("GET "+base+"/{sid}/results", authz.Professor, s.run(authz.Read, with(classOwner, s.results)))
	reg.Handle("GET "+base+"/{sid}/responses", authz.Professor, s.run(authz.Read, with(classOwner, s.responses)))
	reg.Handle("GET "+base+"/{sid}/responses/{rid}", authz.Professor, s.run(authz.Read, with(classOwner, s.response)))
	reg.Handle("GET "+base+"/{sid}/respondents", authz.Professor, s.run(authz.Read, with(classOwner, s.respondents)))
	// The export and its recipes (SV-T05s). The export is audited (a
	// write); the preview reads in a read-only transaction. Both are
	// POSTs (the configuration is a body), refused under impersonation.
	reg.Handle("POST "+base+"/{sid}/export", authz.Professor, s.run(authz.Create, with(classOwner, s.export)))
	reg.Handle("POST "+base+"/{sid}/export/preview", authz.Professor, s.run(authz.Read, with(classOwner, s.exportPreview)))
	reg.Handle("GET "+base+"/{sid}/export/recipes", authz.Professor, s.run(authz.Read, with(classOwner, s.listRecipes)))
	reg.Handle("POST "+base+"/{sid}/export/recipes", authz.Professor, s.run(authz.Create, with(classOwner, s.createRecipe)))
	reg.Handle("PUT "+base+"/{sid}/export/recipes/{rid}", authz.Professor, s.run(authz.Update, with(classOwner, s.updateRecipe)))
	reg.Handle("DELETE "+base+"/{sid}/export/recipes/{rid}", authz.Professor, s.run(authz.Delete, with(classOwner, s.deleteRecipe)))
	reg.Handle("GET /app/surveys/export-recipes", authz.Professor, s.run(authz.Read, s.myRecipes))

	// Global surveys (SG-T02s, docs/plans/SURVEYS-GLOBAL.md §2): the same
	// handlers with the caller as the owner. No respondents route: a
	// global survey has no members.
	g := "/app/global-surveys"
	reg.Handle("GET "+g, authz.Professor, s.run(authz.Read, with(globalOwner, s.list)))
	reg.Handle("POST "+g, authz.Professor, s.run(authz.Create, with(globalOwner, s.create)))
	reg.Handle("GET "+g+"/{sid}", authz.Professor, s.run(authz.Read, with(globalOwner, s.get)))
	reg.Handle("PUT "+g+"/{sid}", authz.Professor, s.run(authz.Update, with(globalOwner, s.update)))
	reg.Handle("DELETE "+g+"/{sid}", authz.Professor, s.run(authz.Delete, with(globalOwner, s.delete)))
	reg.Handle("PUT "+g+"/{sid}/form", authz.Professor, s.run(authz.Update, with(globalOwner, s.setForm)))
	reg.Handle("PUT "+g+"/{sid}/access", authz.Professor, s.run(authz.Update, with(globalOwner, s.setAccess)))
	reg.Handle("POST "+g+"/{sid}/public-link/token", authz.Professor, s.run(authz.Update, with(globalOwner, s.regenerate)))
	reg.Handle("PUT "+g+"/{sid}/public-link", authz.Professor, s.run(authz.Update, with(globalOwner, s.setPaused)))
	reg.Handle("POST "+g+"/{sid}/open", authz.Professor, s.run(authz.Update, with(globalOwner, s.open)))
	reg.Handle("POST "+g+"/{sid}/close", authz.Professor, s.run(authz.Update, with(globalOwner, s.close)))
	reg.Handle("POST "+g+"/{sid}/duplicate", authz.Professor, s.run(authz.Create, with(globalOwner, s.duplicate)))
	reg.Handle("GET "+g+"/{sid}/results", authz.Professor, s.run(authz.Read, with(globalOwner, s.results)))
	reg.Handle("GET "+g+"/{sid}/responses", authz.Professor, s.run(authz.Read, with(globalOwner, s.responses)))
	reg.Handle("GET "+g+"/{sid}/responses/{rid}", authz.Professor, s.run(authz.Read, with(globalOwner, s.response)))
	reg.Handle("POST "+g+"/{sid}/export", authz.Professor, s.run(authz.Create, with(globalOwner, s.export)))
	reg.Handle("POST "+g+"/{sid}/export/preview", authz.Professor, s.run(authz.Read, with(globalOwner, s.exportPreview)))
	reg.Handle("GET "+g+"/{sid}/export/recipes", authz.Professor, s.run(authz.Read, with(globalOwner, s.listRecipes)))
	reg.Handle("POST "+g+"/{sid}/export/recipes", authz.Professor, s.run(authz.Create, with(globalOwner, s.createRecipe)))
	reg.Handle("PUT "+g+"/{sid}/export/recipes/{rid}", authz.Professor, s.run(authz.Update, with(globalOwner, s.updateRecipe)))
	reg.Handle("DELETE "+g+"/{sid}/export/recipes/{rid}", authz.Professor, s.run(authz.Delete, with(globalOwner, s.deleteRecipe)))

	me := "/app/me/classes/{id}/surveys"
	reg.Handle("GET "+me, authz.Student, s.run(authz.Read, s.mine))
	reg.Handle("GET "+me+"/{sid}", authz.Student, s.run(authz.Read, s.myOne))
	reg.Handle("PUT "+me+"/{sid}/draft", authz.Student, s.run(authz.Update, s.saveDraft))
	reg.Handle("POST "+me+"/{sid}/responses", authz.Student, s.run(authz.Create, s.submit))
	reg.Handle("PUT "+me+"/{sid}/responses/{rid}", authz.Student, s.run(authz.Update, s.edit))

	reg.Handle("GET /public/surveys/{token}", authz.Public, s.publicRead)
	reg.Handle("POST /public/surveys/{token}/responses", authz.Public, s.publicSubmit)
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error

// answerErrors rolls a submit back and answers 400 invalid_answers with
// the refused answers.
type answerErrors struct{ fields []FieldError }

func (e *answerErrors) Error() string { return "invalid_answers" }

// writeAnswerErrors answers a refused set of answers: 400 with
// {error: {code: invalid_answers, message, fields: [{key, item, code}]}}.
func writeAnswerErrors(w http.ResponseWriter, ae *answerErrors) error {
	var b struct {
		Error struct {
			Code    string       `json:"code"`
			Message string       `json:"message"`
			Fields  []FieldError `json:"fields"`
		} `json:"error"`
	}
	b.Error.Code, b.Error.Message, b.Error.Fields = "invalid_answers", "some answers are not valid", ae.fields
	return httpx.JSON(w, http.StatusBadRequest, &b)
}

// run checks the actor works in an active org (writes refused under
// impersonation), then runs h in its scope, read-only for reads.
func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		scope := a.Scope()
		scope.ReadOnly = scope.ReadOnly || !act.IsWrite()
		err := db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, dbq.New(tx)) })
		if ae := (*answerErrors)(nil); errors.As(err, &ae) {
			return writeAnswerErrors(w, ae)
		}
		return err
	}
}

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

func noRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	return err
}

// newToken is a public link's token: 192 random bits, base64url.
func newToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// orgClock is the org's zone (dates are entered and checked in it) and
// whether it allows public surveys.
func orgClock(ctx context.Context, q *dbq.Queries, org uuid.UUID) (*time.Location, dbq.Org, error) {
	o, err := q.GetOrg(ctx, org)
	if err != nil {
		return time.UTC, o, err
	}
	loc, err := time.LoadLocation(o.Timezone)
	if err != nil {
		loc = time.UTC
	}
	return loc, o, nil
}

// ---- The form in the database ----

// loadForm reads a survey's form (four statements) and compiles it.
func loadForm(ctx context.Context, q *dbq.Queries, org, survey uuid.UUID) (*compiled, error) {
	pages, err := q.SurveyPages(ctx, dbq.SurveyPagesParams{SurveyID: survey, OrgID: org})
	if err != nil {
		return nil, err
	}
	qs, err := q.SurveyQuestions(ctx, dbq.SurveyQuestionsParams{SurveyID: survey, OrgID: org})
	if err != nil {
		return nil, err
	}
	os, err := q.SurveyOptions(ctx, dbq.SurveyOptionsParams{SurveyID: survey, OrgID: org})
	if err != nil {
		return nil, err
	}
	rules, err := q.SurveyLogic(ctx, dbq.SurveyLogicParams{SurveyID: survey, OrgID: org})
	if err != nil {
		return nil, err
	}
	f := &Form{Pages: make([]Page, 0, len(pages))}
	pageIdx := map[uuid.UUID]int{}
	for _, p := range pages {
		id := p.ID
		pageIdx[p.ID] = len(f.Pages)
		f.Pages = append(f.Pages, Page{ID: &id, Title: p.Title, Description: p.Description, Questions: []Question{}})
	}
	type at struct{ page, q int }
	where := map[uuid.UUID]at{}
	for _, x := range qs {
		pi, ok := pageIdx[x.PageID]
		if !ok {
			continue
		}
		id := x.ID
		var st Settings
		if err := json.Unmarshal(x.Settings, &st); err != nil {
			return nil, err
		}
		where[x.ID] = at{pi, len(f.Pages[pi].Questions)}
		f.Pages[pi].Questions = append(f.Pages[pi].Questions, Question{ID: &id, Key: x.Key, Type: x.Type, Label: x.Label, Help: x.Help,
			Placeholder: x.Placeholder, Required: x.Required, DefaultValue: x.DefaultValue, InstitutionalID: x.InstitutionalID,
			Settings: st, Options: []Option{}, Rows: []Option{}})
	}
	for _, o := range os {
		w, ok := where[o.QuestionID]
		if !ok {
			continue
		}
		id := o.ID
		qq := &f.Pages[w.page].Questions[w.q]
		opt := Option{ID: &id, Value: o.Value, Label: o.Label, Exclusive: o.Exclusive}
		if o.Kind == "row" {
			qq.Rows = append(qq.Rows, opt)
		} else {
			qq.Options = append(qq.Options, opt)
		}
	}
	for _, r := range rules {
		var cond Condition
		if err := json.Unmarshal(r.Condition, &cond); err != nil {
			return nil, err
		}
		rule := &Rule{Action: r.Action, When: cond}
		switch {
		case r.QuestionID != nil:
			if w, ok := where[*r.QuestionID]; ok {
				f.Pages[w.page].Questions[w.q].Logic = rule
			}
		case r.PageID != nil:
			if pi, ok := pageIdx[*r.PageID]; ok {
				f.Pages[pi].Logic = rule
			}
		}
	}
	if len(f.Pages) == 0 {
		return &compiled{form: f, byKey: map[string]*cquestion{}, byID: map[uuid.UUID]*cquestion{}}, nil
	}
	c, err := checkForm(f, false)
	if err != nil {
		return nil, err
	}
	if err := c.checkLogic(false); err != nil {
		return nil, err
	}
	return c, nil
}

// api is the form as the routes serve it: rules name keys.
func (c *compiled) api() Form {
	out := Form{Pages: make([]Page, len(c.form.Pages))}
	for pi, p := range c.form.Pages {
		np := p
		np.Questions = make([]Question, len(p.Questions))
		if p.Logic != nil {
			np.Logic = &Rule{Action: p.Logic.Action, When: c.conditionKeys(p.Logic.When)}
		}
		for qi, q := range p.Questions {
			nq := q
			if q.Logic != nil {
				nq.Logic = &Rule{Action: q.Logic.Action, When: c.conditionKeys(q.Logic.When)}
			}
			np.Questions[qi] = nq
		}
		out.Pages[pi] = np
	}
	return out
}

// Rows written by saveForm (jsonb_to_recordset).
type pageRow struct {
	ID          uuid.UUID `json:"id"`
	Position    int       `json:"position"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
}

type questionRow struct {
	ID              uuid.UUID       `json:"id"`
	PageID          uuid.UUID       `json:"page_id"`
	Position        int             `json:"position"`
	Key             string          `json:"key"`
	Type            string          `json:"type"`
	Label           string          `json:"label"`
	Help            string          `json:"help"`
	Placeholder     string          `json:"placeholder"`
	Required        bool            `json:"required"`
	DefaultValue    *string         `json:"default_value"`
	InstitutionalID bool            `json:"institutional_id"`
	Settings        json.RawMessage `json:"settings"`
}

type optionRow struct {
	ID         uuid.UUID `json:"id"`
	QuestionID uuid.UUID `json:"question_id"`
	Kind       string    `json:"kind"`
	Position   int       `json:"position"`
	Value      string    `json:"value"`
	Label      string    `json:"label"`
	Exclusive  bool      `json:"exclusive"`
}

type logicRow struct {
	ID         uuid.UUID       `json:"id"`
	QuestionID *uuid.UUID      `json:"question_id"`
	PageID     *uuid.UUID      `json:"page_id"`
	Action     string          `json:"action"`
	Condition  json.RawMessage `json:"condition"`
}

// assignIDs gives every page, question and option of f an id: the given
// one when known (an item of the survey's current form), else a new one.
// 400 invalid_form for an id that is not the survey's or given twice.
func assignIDs(f *Form, known map[uuid.UUID]bool) error {
	seen := map[uuid.UUID]bool{}
	take := func(path string, id **uuid.UUID) error {
		if *id == nil {
			n := db.NewID()
			*id = &n
			return nil
		}
		if !known[**id] || seen[**id] {
			return bad(path+".id", "an id of this survey's form, once, or null for a new item")
		}
		seen[**id] = true
		return nil
	}
	for pi := range f.Pages {
		p := &f.Pages[pi]
		if err := take(pathOf(pi, -1), &p.ID); err != nil {
			return err
		}
		for qi := range p.Questions {
			q := &p.Questions[qi]
			if err := take(pathOf(pi, qi), &q.ID); err != nil {
				return err
			}
			for oi := range q.Options {
				if err := take(pathOf(pi, qi)+".options["+itoa(oi)+"]", &q.Options[oi].ID); err != nil {
					return err
				}
			}
			for oi := range q.Rows {
				if err := take(pathOf(pi, qi)+".rows["+itoa(oi)+"]", &q.Rows[oi].ID); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// knownIDs lists every id of a form.
func knownIDs(f *Form) map[uuid.UUID]bool {
	out := map[uuid.UUID]bool{}
	for _, p := range f.Pages {
		if p.ID != nil {
			out[*p.ID] = true
		}
		for _, q := range p.Questions {
			if q.ID != nil {
				out[*q.ID] = true
			}
			for _, o := range slices.Concat(q.Options, q.Rows) {
				if o.ID != nil {
					out[*o.ID] = true
				}
			}
		}
	}
	return out
}

// insertForm writes a checked form with its ids (four statements).
func insertForm(ctx context.Context, q *dbq.Queries, org, survey uuid.UUID, c *compiled) error {
	var pages []pageRow
	var questions []questionRow
	var options []optionRow
	var rules []logicRow
	pos := 0
	for pi, p := range c.form.Pages {
		pages = append(pages, pageRow{ID: *p.ID, Position: pi, Title: p.Title, Description: p.Description})
		if r := c.pageRules[pi]; r != nil {
			cond, _ := json.Marshal(r.when)
			rules = append(rules, logicRow{ID: db.NewID(), PageID: p.ID, Action: p.Logic.Action, Condition: cond})
		}
		for _, qq := range p.Questions {
			st, err := json.Marshal(qq.Settings)
			if err != nil {
				return err
			}
			questions = append(questions, questionRow{ID: *qq.ID, PageID: *p.ID, Position: pos, Key: qq.Key, Type: qq.Type, Label: qq.Label,
				Help: qq.Help, Placeholder: qq.Placeholder, Required: qq.Required, DefaultValue: qq.DefaultValue,
				InstitutionalID: qq.InstitutionalID, Settings: st})
			cq := c.questions[pos]
			if cq.rule != nil {
				cond, _ := json.Marshal(cq.rule.when)
				rules = append(rules, logicRow{ID: db.NewID(), QuestionID: qq.ID, Action: qq.Logic.Action, Condition: cond})
			}
			for oi, o := range qq.Options {
				options = append(options, optionRow{ID: *o.ID, QuestionID: *qq.ID, Kind: "option", Position: oi, Value: o.Value, Label: o.Label,
					Exclusive: o.Exclusive})
			}
			for oi, o := range qq.Rows {
				options = append(options, optionRow{ID: *o.ID, QuestionID: *qq.ID, Kind: "row", Position: oi, Value: o.Value, Label: o.Label})
			}
			pos++
		}
	}
	rows := func(v any) []byte {
		b, _ := json.Marshal(v)
		if string(b) == "null" {
			return []byte("[]")
		}
		return b
	}
	if err := q.InsertSurveyPages(ctx, dbq.InsertSurveyPagesParams{SurveyID: survey, OrgID: org, Rows: rows(pages)}); err != nil {
		return err
	}
	if len(questions) > 0 {
		if err := q.InsertSurveyQuestions(ctx, dbq.InsertSurveyQuestionsParams{SurveyID: survey, OrgID: org, Rows: rows(questions)}); err != nil {
			return err
		}
	}
	if len(options) > 0 {
		if err := q.InsertSurveyOptions(ctx, dbq.InsertSurveyOptionsParams{SurveyID: survey, OrgID: org, Rows: rows(options)}); err != nil {
			return err
		}
	}
	if len(rules) > 0 {
		if err := q.InsertSurveyLogic(ctx, dbq.InsertSurveyLogicParams{SurveyID: survey, OrgID: org, Rows: rows(rules)}); err != nil {
			return err
		}
	}
	return nil
}

// structure is a form without its wording: what may not change once a
// survey has responses.
func structure(c *compiled) string {
	type opt struct {
		ID        uuid.UUID
		Value     string
		Exclusive bool
	}
	type qs struct {
		ID                    uuid.UUID
		Page                  int
		Key, Type             string
		Required, Institution bool
		Settings              Settings
		Options, Rows         []opt
		Rule                  *crule
	}
	type ps struct {
		ID   uuid.UUID
		Rule *crule
	}
	var out struct {
		Pages     []ps
		Questions []qs
	}
	for pi, p := range c.form.Pages {
		out.Pages = append(out.Pages, ps{ID: *p.ID, Rule: c.pageRules[pi]})
	}
	for _, q := range c.questions {
		// The scale's end labels are wording, not structure.
		st := q.q.Settings
		st.MinLabel, st.MaxLabel = "", ""
		x := qs{ID: q.id, Page: q.page, Key: q.q.Key, Type: q.q.Type, Required: q.q.Required, Institution: q.q.InstitutionalID,
			Settings: st, Rule: q.rule}
		for _, o := range q.q.Options {
			x.Options = append(x.Options, opt{*o.ID, o.Value, o.Exclusive})
		}
		for _, o := range q.q.Rows {
			x.Rows = append(x.Rows, opt{*o.ID, o.Value, false})
		}
		out.Questions = append(out.Questions, x)
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// MarshalJSON lets structure compare rules.
func (r *crule) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Show bool
		When Condition
	}{r.show, r.when})
}

// updateWording writes the labels, help texts, placeholders, defaults and
// titles of a form whose structure is unchanged (three statements).
func updateWording(ctx context.Context, q *dbq.Queries, org, survey uuid.UUID, c *compiled) error {
	type pw struct {
		ID          uuid.UUID `json:"id"`
		Title       string    `json:"title"`
		Description string    `json:"description"`
	}
	type qw struct {
		ID           uuid.UUID       `json:"id"`
		Label        string          `json:"label"`
		Help         string          `json:"help"`
		Placeholder  string          `json:"placeholder"`
		DefaultValue *string         `json:"default_value"`
		Settings     json.RawMessage `json:"settings"` // only its labels differ (structure)
	}
	type ow struct {
		ID    uuid.UUID `json:"id"`
		Label string    `json:"label"`
	}
	var pages []pw
	var questions []qw
	var options []ow
	for _, p := range c.form.Pages {
		pages = append(pages, pw{*p.ID, p.Title, p.Description})
		for _, qq := range p.Questions {
			st, err := json.Marshal(qq.Settings)
			if err != nil {
				return err
			}
			questions = append(questions, qw{*qq.ID, qq.Label, qq.Help, qq.Placeholder, qq.DefaultValue, st})
			for _, o := range slices.Concat(qq.Options, qq.Rows) {
				options = append(options, ow{*o.ID, o.Label})
			}
		}
	}
	b, _ := json.Marshal(pages)
	if err := q.UpdateSurveyPagesWording(ctx, dbq.UpdateSurveyPagesWordingParams{Rows: b, SurveyID: survey, OrgID: org}); err != nil {
		return err
	}
	if len(questions) > 0 {
		b, _ = json.Marshal(questions)
		if err := q.UpdateSurveyQuestionsWording(ctx, dbq.UpdateSurveyQuestionsWordingParams{Rows: b, SurveyID: survey, OrgID: org}); err != nil {
			return err
		}
	}
	if len(options) > 0 {
		b, _ = json.Marshal(options)
		if err := q.UpdateSurveyOptionsWording(ctx, dbq.UpdateSurveyOptionsWordingParams{Rows: b, SurveyID: survey, OrgID: org}); err != nil {
			return err
		}
	}
	return nil
}

// storeResponse writes a checked response and its answers.
func storeResponse(ctx context.Context, q *dbq.Queries, sv dbq.Survey, id uuid.UUID, source string, member *uuid.UUID, vals []Value) error {
	if err := q.CreateSurveyResponse(ctx, dbq.CreateSurveyResponseParams{ID: id, SurveyID: sv.ID, OrgID: sv.OrgID,
		Source: source, MemberID: member, DayOnly: member == nil}); err != nil {
		return err
	}
	return insertAnswers(ctx, q, sv, id, vals)
}

func insertAnswers(ctx context.Context, q *dbq.Queries, sv dbq.Survey, response uuid.UUID, vals []Value) error {
	if len(vals) == 0 {
		return nil
	}
	b, err := json.Marshal(vals)
	if err != nil {
		return err
	}
	return q.InsertSurveyAnswers(ctx, dbq.InsertSurveyAnswersParams{ResponseID: response, SurveyID: sv.ID, OrgID: sv.OrgID, Rows: b})
}

// answersOf rebuilds stored answers as the API writes them, by response.
func answersOf(c *compiled, rows []dbq.SurveyAnswersRow) map[uuid.UUID]map[string]json.RawMessage {
	byResp := map[uuid.UUID]map[uuid.UUID][]Value{}
	for _, x := range rows {
		v := Value{QuestionID: x.QuestionID, Item: x.Item, Text: x.ValueText, Bool: x.ValueBool, Choices: x.ValueChoices, Other: x.ValueOther}
		set := func(p **string, s string) {
			if s != "" {
				*p = &s
			}
		}
		set(&v.Number, x.ValueNumber)
		set(&v.Date, x.ValueDate)
		set(&v.Time, x.ValueTime)
		set(&v.DateTime, x.ValueDatetime)
		if byResp[x.ResponseID] == nil {
			byResp[x.ResponseID] = map[uuid.UUID][]Value{}
		}
		byResp[x.ResponseID][x.QuestionID] = append(byResp[x.ResponseID][x.QuestionID], v)
	}
	out := map[uuid.UUID]map[string]json.RawMessage{}
	for rid, qs := range byResp {
		m := map[string]json.RawMessage{}
		for qid, vals := range qs {
			if q := c.byID[qid]; q != nil {
				m[q.q.Key] = toJSON(q, vals)
			}
		}
		out[rid] = m
	}
	return out
}
